// 웹 콘솔: 로그인한 사용자가 브라우저에서 앱을 배포·관리한다.
// 실제 배포는 같은 폴더의 ./app 스크립트가 하고, 콘솔은 계정과 소유자만 관리한다.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const dbPath = "console-data/users.json"

type user struct {
	Salt, Hash string
	Admin      bool
}

type session struct {
	user    string
	expires time.Time
}

var (
	//go:embed page.html
	pageHTML string
	tmpl     = template.Must(template.New("page").Parse(pageHTML))

	nameRe  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	userRe  = regexp.MustCompile(`^[a-z0-9._-]{1,32}$`)
	imageRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)
	gitRe   = regexp.MustCompile(`^https?://[A-Za-z0-9._~:/@%+-]+$`)
	refRe   = regexp.MustCompile(`^[A-Za-z0-9._/-]*$`)
	portRe  = regexp.MustCompile(`^[0-9]*$`)
	envRe   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

	mu sync.Mutex // db와 sessions를 보호한다.
	db = struct {
		Users  map[string]user
		Owners map[string]string // 앱 이름 → 사용자
	}{map[string]user{}, map[string]string{}}
	// shortcut: 세션이 메모리에만 있어 콘솔을 재시작하면 모두 로그아웃된다, 불편해지면 파일에 저장한다.
	sessions = map[string]session{}
)

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func hashPw(pw, salt string) string {
	k, err := pbkdf2.Key(sha256.New, pw, []byte(salt), 600_000, 32)
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(k)
}

func newUser(pw string, admin bool) user {
	salt := randHex(16)
	return user{Salt: salt, Hash: hashPw(pw, salt), Admin: admin}
}

func (u user) check(pw string) bool {
	return subtle.ConstantTimeCompare([]byte(hashPw(pw, u.Salt)), []byte(u.Hash)) == 1
}

// save는 mu를 잡은 상태에서 부른다. 임시 파일에 쓰고 바꿔 끼워 중간에 죽어도 파일이 깨지지 않는다.
func save() {
	b, _ := json.MarshalIndent(db, "", "  ")
	if err := os.WriteFile(dbPath+".tmp", b, 0o600); err != nil {
		log.Print("저장 실패: ", err)
		return
	}
	if err := os.Rename(dbPath+".tmp", dbPath); err != nil {
		log.Print("저장 실패: ", err)
	}
}

func current(r *http.Request) (string, user, bool) {
	c, err := r.Cookie("session")
	if err != nil {
		return "", user{}, false
	}
	mu.Lock()
	defer mu.Unlock()
	s, ok := sessions[c.Value]
	if !ok || time.Now().After(s.expires) {
		delete(sessions, c.Value)
		return "", user{}, false
	}
	u, ok := db.Users[s.user]
	return s.user, u, ok
}

func runApp(stdin io.Reader, args ...string) (string, error) {
	cmd := exec.Command("./app", args...)
	cmd.Stdin = stdin
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

type appRow struct {
	Name, URL, Image, Status, Owner string
	Mine                            bool
}

func listApps(name string, u user) []appRow {
	out, _ := runApp(nil, "list")
	mu.Lock()
	defer mu.Unlock()
	var rows []appRow
	for _, line := range strings.Split(out, "\n")[1:] {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			continue
		}
		owner := db.Owners[f[0]]
		rows = append(rows, appRow{f[0], f[1], f[2], f[3], owner, u.Admin || owner == name})
	}
	return rows
}

type userRow struct {
	Name  string
	Admin bool
}

func render(w http.ResponseWriter, r *http.Request, view, msg, out string) {
	name, u, _ := current(r)
	data := map[string]any{
		"View": view, "Msg": msg, "Out": out,
		"User": name, "Admin": u.Admin, "Domain": os.Getenv("DOMAIN"),
	}
	switch {
	case name == "":
	case view == "apps":
		data["Apps"] = listApps(name, u)
	case view == "users":
		mu.Lock()
		var rows []userRow
		for n, x := range db.Users {
			rows = append(rows, userRow{n, x.Admin})
		}
		mu.Unlock()
		sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
		data["Users"] = rows
	}
	if err := tmpl.Execute(w, data); err != nil {
		log.Print(err)
	}
}

type handler func(w http.ResponseWriter, r *http.Request, name string, u user)

func authed(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, u, ok := current(r)
		if !ok {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		h(w, r, name, u)
	}
}

func admin(h handler) http.HandlerFunc {
	return authed(func(w http.ResponseWriter, r *http.Request, name string, u user) {
		if !u.Admin {
			http.Error(w, "관리자만 쓸 수 있습니다.", http.StatusForbidden)
			return
		}
		h(w, r, name, u)
	})
}

// canManage: 관리자이거나 그 앱의 소유자일 때만 교체·삭제·로그 보기를 허용한다.
func canManage(app, name string, u user) bool {
	mu.Lock()
	defer mu.Unlock()
	return u.Admin || db.Owners[app] == name
}

// toTar는 올린 파일을 ./app이 받는 tar 스트림으로 바꾼다.
// shortcut: 압축을 푼 뒤의 크기는 제한하지 않는다, 신뢰할 수 없는 사용자가 생기면 상한을 둔다.
func toTar(f multipart.File, h *multipart.FileHeader) (io.ReadCloser, error) {
	n := strings.ToLower(h.Filename)
	switch {
	case strings.HasSuffix(n, ".tar.gz"), strings.HasSuffix(n, ".tgz"):
		return gzip.NewReader(f)
	case strings.HasSuffix(n, ".tar"):
		return f, nil
	case strings.HasSuffix(n, ".zip"):
		zr, err := zip.NewReader(f, h.Size)
		if err != nil {
			return nil, err
		}
		pr, pw := io.Pipe()
		go func() {
			tw := tar.NewWriter(pw)
			pw.CloseWithError(func() error {
				for _, zf := range zr.File {
					// 일반 파일만, 폴더 밖으로 나가지 않는 경로만 옮긴다.
					if !zf.Mode().IsRegular() || !fs.ValidPath(zf.Name) {
						continue
					}
					hdr := &tar.Header{Name: zf.Name, Mode: int64(zf.Mode().Perm()), Size: int64(zf.UncompressedSize64)}
					if err := tw.WriteHeader(hdr); err != nil {
						return err
					}
					rc, err := zf.Open()
					if err != nil {
						return err
					}
					_, err = io.Copy(tw, rc)
					rc.Close()
					if err != nil {
						return err
					}
				}
				return tw.Close()
			}())
		}()
		return pr, nil
	}
	return nil, errors.New("zip, tar, tar.gz 파일만 올릴 수 있습니다")
}

func deploy(w http.ResponseWriter, r *http.Request, name string, u user) {
	fail := func(msg string) { render(w, r, "apps", "배포 실패: "+msg, "") }
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		fail("요청을 읽지 못했습니다(파일은 512MB까지).")
		return
	}
	defer r.MultipartForm.RemoveAll()
	val := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }

	app := val("name")
	if !nameRe.MatchString(app) {
		fail("이름은 소문자, 숫자, 하이픈만 쓸 수 있습니다.")
		return
	}
	mu.Lock()
	owner, exists := db.Owners[app]
	mu.Unlock()
	if exists && !canManage(app, name, u) {
		fail("'" + app + "' 은 다른 사용자의 앱입니다. 다른 이름을 고르세요.")
		return
	}

	// 모든 값은 형식을 확인한 뒤 인자로만 넘긴다(셸을 거치지 않는다).
	args := []string{"deploy", app}
	var stdin io.Reader
	switch val("kind") {
	case "image":
		if !imageRe.MatchString(val("image")) {
			fail("이미지 이름이 잘못됐습니다.")
			return
		}
		args = append(args, val("image"))
	case "git":
		if !gitRe.MatchString(val("git")) || !refRe.MatchString(val("branch")) {
			fail("git 주소는 http(s):// 로 시작해야 합니다.")
			return
		}
		src := val("git")
		if b := val("branch"); b != "" {
			src += "#" + b
		}
		args = append(args, src)
	case "upload":
		f, h, err := r.FormFile("file")
		if err != nil {
			fail("파일을 고르세요.")
			return
		}
		defer f.Close()
		t, err := toTar(f, h)
		if err != nil {
			fail(err.Error())
			return
		}
		defer t.Close() // ./app이 먼저 끝나도 변환 고루틴이 남지 않게 한다.
		stdin = t
		args = append(args, "-")
	default:
		fail("배포 방식을 고르세요.")
		return
	}
	if !portRe.MatchString(val("port")) {
		fail("포트는 숫자여야 합니다.")
		return
	}
	if p := val("port"); p != "" {
		args = append(args, "--port", p)
	}
	for _, line := range strings.Split(r.FormValue("env"), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if !envRe.MatchString(line) {
			fail("환경변수는 한 줄에 KEY=값 형식으로 씁니다.")
			return
		}
		args = append(args, "-e", line)
	}
	if exists {
		args = append(args, "--replace")
	}

	out, err := runApp(stdin, args...)
	if err != nil {
		render(w, r, "apps", "배포 실패", out)
		return
	}
	if !exists {
		owner = name
	}
	mu.Lock()
	db.Owners[app] = owner
	save()
	mu.Unlock()
	log.Printf("배포: %s (사용자 %s)", app, name)
	render(w, r, "apps", "배포했습니다.", out)
}

func main() {
	if err := os.MkdirAll("console-data", 0o700); err != nil {
		log.Fatal(err)
	}
	if b, err := os.ReadFile(dbPath); err == nil {
		if err := json.Unmarshal(b, &db); err != nil {
			log.Fatal("계정 파일을 읽지 못했습니다: ", err)
		}
	}
	if len(db.Users) == 0 {
		pw := randHex(12)
		db.Users["admin"] = newUser(pw, true)
		save()
		log.Printf("초기 관리자 계정 — 아이디: admin, 비밀번호: %s (로그인 후 바꾸세요)", pw)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) { render(w, r, "", "", "") })
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		name := r.FormValue("user")
		mu.Lock()
		u, ok := db.Users[name]
		mu.Unlock()
		if !ok || !u.check(r.FormValue("password")) {
			time.Sleep(time.Second) // 무차별 대입을 늦춘다.
			render(w, r, "", "아이디 또는 비밀번호가 틀렸습니다.", "")
			return
		}
		token := randHex(32)
		mu.Lock()
		sessions[token] = session{name, time.Now().Add(12 * time.Hour)}
		mu.Unlock()
		// SameSite=Strict라 다른 사이트에서 보낸 요청에는 쿠키가 붙지 않는다(CSRF 방지).
		http.SetCookie(w, &http.Cookie{Name: "session", Value: token, Path: "/", MaxAge: 12 * 3600,
			HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
		http.Redirect(w, r, "/", http.StatusSeeOther)
	})
	mux.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("session"); err == nil {
			mu.Lock()
			delete(sessions, c.Value)
			mu.Unlock()
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})

	mux.HandleFunc("GET /{$}", authed(func(w http.ResponseWriter, r *http.Request, _ string, _ user) {
		render(w, r, "apps", "", "")
	}))
	mux.HandleFunc("POST /deploy", authed(deploy))
	mux.HandleFunc("GET /apps/{app}/logs", authed(func(w http.ResponseWriter, r *http.Request, name string, u user) {
		app := r.PathValue("app")
		if !nameRe.MatchString(app) || !canManage(app, name, u) {
			http.Error(w, "내 앱의 로그만 볼 수 있습니다.", http.StatusForbidden)
			return
		}
		out, _ := runApp(nil, "logs", app)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, out)
	}))
	mux.HandleFunc("POST /apps/{app}/remove", authed(func(w http.ResponseWriter, r *http.Request, name string, u user) {
		app := r.PathValue("app")
		if !nameRe.MatchString(app) || !canManage(app, name, u) {
			http.Error(w, "내 앱만 삭제할 수 있습니다.", http.StatusForbidden)
			return
		}
		out, err := runApp(nil, "remove", app)
		if err != nil {
			render(w, r, "apps", "삭제 실패", out)
			return
		}
		mu.Lock()
		delete(db.Owners, app)
		save()
		mu.Unlock()
		log.Printf("삭제: %s (사용자 %s)", app, name)
		render(w, r, "apps", "삭제했습니다: "+app, "")
	}))

	mux.HandleFunc("GET /account", authed(func(w http.ResponseWriter, r *http.Request, _ string, _ user) {
		render(w, r, "account", "", "")
	}))
	mux.HandleFunc("POST /account", authed(func(w http.ResponseWriter, r *http.Request, name string, u user) {
		pw := r.FormValue("new")
		switch {
		case !u.check(r.FormValue("current")):
			render(w, r, "account", "현재 비밀번호가 틀렸습니다.", "")
		case len(pw) < 8:
			render(w, r, "account", "새 비밀번호는 8자 이상이어야 합니다.", "")
		default:
			mu.Lock()
			db.Users[name] = newUser(pw, u.Admin)
			save()
			mu.Unlock()
			render(w, r, "account", "비밀번호를 바꿨습니다.", "")
		}
	}))

	mux.HandleFunc("GET /users", admin(func(w http.ResponseWriter, r *http.Request, _ string, _ user) {
		render(w, r, "users", "", "")
	}))
	mux.HandleFunc("POST /users", admin(func(w http.ResponseWriter, r *http.Request, _ string, _ user) {
		n, pw := r.FormValue("user"), r.FormValue("password")
		mu.Lock()
		_, taken := db.Users[n]
		mu.Unlock()
		switch {
		case !userRe.MatchString(n):
			render(w, r, "users", "아이디는 소문자, 숫자, 점, 밑줄, 하이픈 32자까지입니다.", "")
		case taken:
			render(w, r, "users", "이미 있는 아이디입니다.", "")
		case len(pw) < 8:
			render(w, r, "users", "비밀번호는 8자 이상이어야 합니다.", "")
		default:
			mu.Lock()
			db.Users[n] = newUser(pw, r.FormValue("admin") != "")
			save()
			mu.Unlock()
			render(w, r, "users", "추가했습니다: "+n, "")
		}
	}))
	mux.HandleFunc("POST /users/{user}/delete", admin(func(w http.ResponseWriter, r *http.Request, name string, _ user) {
		n := r.PathValue("user")
		if n == name {
			render(w, r, "users", "자기 자신은 삭제할 수 없습니다.", "")
			return
		}
		mu.Lock()
		delete(db.Users, n)
		save()
		mu.Unlock()
		render(w, r, "users", "삭제했습니다: "+n+" (이 사용자의 앱은 남아 있고 관리자가 관리합니다)", "")
	}))

	log.Print("콘솔 시작: :8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}
