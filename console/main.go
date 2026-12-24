// 웹 콘솔: 로그인한 사용자가 브라우저에서 앱을 배포·관리한다.
// 실제 배포는 같은 폴더의 ./app 스크립트가 하고, 콘솔은 계정과 소유자만 관리한다.
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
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
	Initial    bool `json:",omitempty"` // 자동으로 만든 초기 비밀번호를 아직 안 바꿨다.
}

type session struct {
	user    string
	expires time.Time
}

var (
	//go:embed page.html
	pageHTML string
	tmpl     = template.Must(template.New("page").Parse(pageHTML))
	tmplEN   = template.Must(template.New("page").Parse(toEN(pageHTML)))

	nameRe  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	userRe  = regexp.MustCompile(`^[a-z0-9._-]{1,32}$`)
	imageRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)
	gitRe   = regexp.MustCompile(`^https?://[A-Za-z0-9._~:/@%+-]+$`)
	refRe   = regexp.MustCompile(`^[A-Za-z0-9._/-]*$`)
	portRe  = regexp.MustCompile(`^[0-9]*$`)
	hostRe  = regexp.MustCompile(`^([0-9]{1,3}\.){3}[0-9]{1,3}:[0-9]{1,5}$`)
	envRe   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

	mu sync.Mutex // db와 sessions를 보호한다.
	db = struct {
		Users  map[string]user
		Owners map[string]string            // 앱 이름 → 사용자
		Specs  map[string]map[string]string // 앱 이름 → 마지막 배포 때 입력한 값(수정 화면을 채운다)
	}{map[string]user{}, map[string]string{}, map[string]map[string]string{}}
	// shortcut: 세션이 메모리에만 있어 콘솔을 재시작하면 모두 로그아웃된다, 불편해지면 파일에 저장한다.
	sessions = map[string]session{}
)

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

type userRow struct {
	Name  string
	Admin bool
}

// langOf는 화면 언어를 고른다. 사용자가 고른 값(쿠키)이 먼저고, 없으면 브라우저 설정을 따른다.
func langOf(r *http.Request) string {
	if c, err := r.Cookie("lang"); err == nil && (c.Value == "ko" || c.Value == "en") {
		return c.Value
	}
	if strings.HasPrefix(r.Header.Get("Accept-Language"), "ko") {
		return "ko"
	}
	return "en"
}

// msgf는 이름이 들어가는 안내 문구를 고른 언어로 만든다. "!"로 시작하면 오류 표시를 그대로 둔다.
func msgf(r *http.Request, format string, args ...any) string {
	f, bad := strings.CutPrefix(format, "!")
	out := fmt.Sprintf(tr(langOf(r), f), args...)
	if bad {
		return "!" + out
	}
	return out
}

// render: msg가 "!"로 시작하면 오류로 표시한다. extra는 화면별 추가 값이다.
func render(w http.ResponseWriter, r *http.Request, view, msg, out string, extra ...map[string]any) {
	name, u, _ := current(r)
	lang, page := langOf(r), tmpl
	data := map[string]any{
		"View": view, "Msg": tr(lang, strings.TrimPrefix(msg, "!")), "Bad": strings.HasPrefix(msg, "!"), "Out": out,
		"User": name, "Admin": u.Admin, "Initial": u.Initial, "Domain": os.Getenv("DOMAIN"),
		"F": map[string]string{}, "Other": "en", "OtherName": "English",
	}
	if lang == "en" {
		page, data["Other"], data["OtherName"] = tmplEN, "ko", "한국어" // ko-only
	}
	// 온보딩 스크립트가 있으면 PC 설정 명령을 보여 준다.
	if ip := os.Getenv("EDGE_IP"); ip != "" && isDir("onboarding") {
		data["Onboard"] = "http://" + ip + "/onboard"
	}
	data["Dir"], _ = os.Getwd() // 서버의 배포 폴더(컨테이너 안팎의 경로가 같다)
	switch {
	case name == "" && view != "portal":
	case view == "apps", view == "new", view == "monitor", view == "portal":
		var rows []appRow
		if view == "portal" {
			rows = portalApps()
		} else if rows = listApps(name, u); view == "apps" {
			addHealth(rows)
		}
		up := 0
		for _, a := range rows {
			if a.Up {
				up++
			}
		}
		data["Apps"], data["UpCount"], data["DownCount"] = rows, up, len(rows)-up
		if view == "monitor" {
			cpu, mem, rpm := addStats(rows)
			addCerts(rows, lang)
			data["Host"] = hostStats()
			data["CPU"], data["Mem"], data["RPM"] = fmt.Sprintf("%.1f%%", cpu), fmt.Sprintf("%.0f MiB", mem), fmt.Sprintf("%.0f", rpm)
			data["Now"] = time.Now().Format("15:04:05")
		}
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
	for _, e := range extra {
		for k, v := range e {
			data[k] = v
		}
	}
	if err := page.Execute(w, data); err != nil {
		log.Print(err)
	}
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
	if db.Specs == nil { // 이전 버전이 쓴 파일에는 없다.
		db.Specs = map[string]map[string]string{}
	}
	if len(db.Users) == 0 {
		pw := randHex(12)
		u := newUser(pw, true)
		u.Initial = true
		db.Users["admin"] = u
		if err := save(); err != nil { // 저장하지 못하면 아래 비밀번호가 재시작 때 사라진다.
			log.Fatal(err)
		}
		log.Printf("초기 관리자 계정 — 아이디: admin, 비밀번호: %s (로그인 후 바꾸세요)", pw)
	}

	// 10초마다 프록시 통계를 읽어 분당 요청 수 기록을 쌓는다.
	go func() {
		url := "http://traefik:8080/metrics"
		const every = 10 * time.Second
		for {
			sample(url, every)
			time.Sleep(every)
		}
	}()
	go func() {
		for {
			sampleUsage()
			time.Sleep(30 * time.Second)
		}
	}()

	mux := http.NewServeMux()
	view := func(v string) handler {
		return func(w http.ResponseWriter, r *http.Request, _ string, _ user) { render(w, r, v, "", "") }
	}
	// 언어를 바꾸고 보던 화면으로 돌아간다.
	mux.HandleFunc("GET /lang/{lang}", func(w http.ResponseWriter, r *http.Request) {
		if l := r.PathValue("lang"); l == "ko" || l == "en" {
			http.SetCookie(w, &http.Cookie{Name: "lang", Value: l, Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode})
		}
		back := "/"
		if u, err := url.Parse(r.Referer()); err == nil && u.Host == r.Host && u.Path != "" {
			back = u.Path // 같은 사이트의 경로로만 돌아간다.
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
	})
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) { render(w, r, "", "", "") })
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, r *http.Request) {
		name := r.FormValue("user")
		if !login(name, r.FormValue("password")) {
			render(w, r, "", "!아이디 또는 비밀번호가 틀렸습니다.", "")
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

	// 로그인하지 않은 사람에게는 앱 주소 목록(포털)만 보여 준다.
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := current(r); ok {
			render(w, r, "apps", "", "")
		} else {
			render(w, r, "portal", "", "")
		}
	})
	// PC 온보딩 스크립트. 아직 이름도 못 풀고 CA도 안 믿는 PC가 받아야 하므로 로그인 없이, http://<엣지 IP>로도 준다.
	mux.HandleFunc("GET /onboard/{os}", func(w http.ResponseWriter, r *http.Request) {
		file, ok := map[string]string{"macos": "install-macos.sh", "linux": "install-linux.sh", "windows": "install-windows.ps1"}[r.PathValue("os")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		http.ServeFile(w, r, "onboarding/"+file)
	})
	// 수정: 마지막 배포 때 넣은 값으로 배포 화면을 채운다. 그대로 배포하면 다시 배포가 된다.
	mux.HandleFunc("GET /apps/{app}/edit", managed(func(w http.ResponseWriter, r *http.Request, app, _ string) {
		mu.Lock()
		f := map[string]string{"name": app}
		for k, v := range db.Specs[app] {
			f[k] = v
		}
		mu.Unlock()
		if f["kind"] == "" { // 기록이 없는 앱(이전 버전이나 명령줄로 올린 것). 연결한 서비스만 목록에서 알아낸다.
			for _, a := range listApps("", user{}) {
				if a.Name == app && a.Ext {
					f["kind"], f["target"] = "proxy", strings.TrimPrefix(a.Image, "http://")
				}
			}
		}
		render(w, r, "new", "", "", map[string]any{"F": f, "Edit": true})
	}))
	// 진행 중인 배포의 출력. 시작한 사람과 관리자만 본다.
	mux.HandleFunc("GET /progress/{app}", authed(func(w http.ResponseWriter, r *http.Request, name string, u user) {
		progMu.Lock()
		p, ok := progs[r.PathValue("app")]
		progMu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if ok && (u.Admin || p.user == name) {
			io.WriteString(w, p.out.String())
		}
	}))
	mux.HandleFunc("GET /new", authed(view("new")))
	mux.HandleFunc("GET /monitor", authed(view("monitor")))
	// 앱 하나의 상세 모니터링. 수치는 로그인한 누구나 보고, 로그는 관리할 수 있는 사람만 본다.
	mux.HandleFunc("GET /monitor/{app}", authed(func(w http.ResponseWriter, r *http.Request, name string, u user) {
		rows := listApps(name, u)
		i := 0
		for i < len(rows) && rows[i].Name != r.PathValue("app") {
			i++
		}
		if i == len(rows) {
			http.NotFound(w, r)
			return
		}
		one := rows[i : i+1]
		addHealth(one)
		addStats(one)
		l := langOf(r)
		addCerts(one, l)
		a := one[0]
		var charts []chart
		type code struct {
			Code string
			N    float64
		}
		var codes []code
		if t := a.T; t != nil {
			charts = append(charts, newChart(tr(l, "분당 요청"), tr(l, " /분"), t.hist), newChart(tr(l, "분당 서버 오류(5xx)"), tr(l, " /분"), t.errHist),
				newChart(tr(l, "평균 응답 시간"), " ms", t.msHist))
			for c, n := range t.Codes {
				codes = append(codes, code{c, n})
			}
			sort.Slice(codes, func(i, j int) bool { return codes[i].Code < codes[j].Code })
		}
		trafficMu.Lock()
		if us := usages[a.Name]; us != nil {
			charts = append(charts, newChart("CPU", "%", us.cpu), newChart(tr(l, "메모리"), " MiB", us.mem))
		}
		trafficMu.Unlock()
		extra := map[string]any{"A": a, "Charts": charts, "Codes": codes, "Now": time.Now().Format("15:04:05")}
		if a.Mine {
			extra["Logs"], _ = runApp(nil, "logs", a.Name)
			out, _ := runApp(nil, "access", a.Name)
			extra["Hits"], extra["TopIPs"] = parseAccess(out)
		}
		render(w, r, "detail", "", "", extra)
	}))
	mux.HandleFunc("POST /deploy", authed(deploy))
	mux.HandleFunc("GET /apps/{app}/logs", managed(func(w http.ResponseWriter, r *http.Request, app, _ string) {
		out, _ := runApp(nil, "logs", app)
		render(w, r, "logs", "", "", map[string]any{"App": app, "Logs": out})
	}))
	mux.HandleFunc("POST /apps/{app}/restart", managed(func(w http.ResponseWriter, r *http.Request, app, name string) {
		if out, err := runApp(nil, "restart", app); err != nil {
			render(w, r, "apps", msgf(r, "!%s 앱을 재시작하지 못했습니다.", app), out)
			return
		}
		log.Printf("재시작: %s (사용자 %s)", app, name)
		render(w, r, "apps", msgf(r, "%s 앱을 재시작했습니다.", app), "")
	}))
	mux.HandleFunc("POST /apps/{app}/remove", managed(func(w http.ResponseWriter, r *http.Request, app, name string) {
		if out, err := runApp(nil, "remove", app); err != nil {
			render(w, r, "apps", msgf(r, "!%s 앱을 삭제하지 못했습니다.", app), out)
			return
		}
		mu.Lock()
		delete(db.Owners, app)
		delete(db.Specs, app)
		err := save()
		mu.Unlock()
		log.Printf("삭제: %s (사용자 %s)", app, name)
		render(w, r, "apps", saved(err, msgf(r, "%s 앱을 삭제했습니다.", app)), "")
	}))

	mux.HandleFunc("GET /account", authed(view("account")))
	mux.HandleFunc("POST /account", authed(func(w http.ResponseWriter, r *http.Request, name string, u user) {
		pw := r.FormValue("new")
		switch {
		case !u.check(r.FormValue("current")):
			render(w, r, "account", "!현재 비밀번호가 틀렸습니다.", "")
		case len(pw) < 8:
			render(w, r, "account", "!새 비밀번호는 8자 이상이어야 합니다.", "")
		case pw != r.FormValue("confirm"):
			render(w, r, "account", "!새 비밀번호와 확인이 서로 다릅니다.", "")
		default:
			c, _ := r.Cookie("session")
			mu.Lock()
			db.Users[name] = newUser(pw, u.Admin)
			dropSessions(name, c.Value) // 지금 이 브라우저만 남긴다.
			err := save()
			mu.Unlock()
			render(w, r, "account", saved(err, "비밀번호를 바꿨습니다."), "")
		}
	}))

	mux.HandleFunc("GET /users", admin(view("users")))
	mux.HandleFunc("POST /users", admin(func(w http.ResponseWriter, r *http.Request, _ string, _ user) {
		n, pw := r.FormValue("user"), r.FormValue("password")
		mu.Lock()
		_, taken := db.Users[n]
		mu.Unlock()
		switch {
		case !userRe.MatchString(n):
			render(w, r, "users", "!아이디는 소문자, 숫자, 점, 밑줄, 하이픈으로 32자까지 씁니다.", "")
		case taken:
			render(w, r, "users", "!이미 있는 아이디입니다.", "")
		case len(pw) < 8:
			render(w, r, "users", "!비밀번호는 8자 이상이어야 합니다.", "")
		default:
			mu.Lock()
			db.Users[n] = newUser(pw, r.FormValue("admin") != "")
			err := save()
			mu.Unlock()
			render(w, r, "users", saved(err, msgf(r, "%s 계정을 추가했습니다.", n)), "")
		}
	}))
	// 관리자가 다른 사용자의 비밀번호를 새로 정한다(잊어버렸을 때).
	mux.HandleFunc("POST /users/{user}/password", admin(func(w http.ResponseWriter, r *http.Request, _ string, _ user) {
		n, pw := r.PathValue("user"), r.FormValue("password")
		if len(pw) < 8 {
			render(w, r, "users", "!비밀번호는 8자 이상이어야 합니다.", "")
			return
		}
		mu.Lock()
		target, ok := db.Users[n]
		var err error
		if ok {
			db.Users[n] = newUser(pw, target.Admin)
			c, _ := r.Cookie("session") // 자기 비밀번호를 바꾼 관리자의 지금 세션은 남긴다. 남의 계정이면 이 토큰은 해당이 없다.
			dropSessions(n, c.Value)
			err = save()
		}
		mu.Unlock()
		if !ok {
			render(w, r, "users", "!없는 계정입니다.", "")
			return
		}
		render(w, r, "users", saved(err, msgf(r, "%s 계정의 비밀번호를 바꿨습니다.", n)), "")
	}))
	mux.HandleFunc("POST /users/{user}/delete", admin(func(w http.ResponseWriter, r *http.Request, name string, _ user) {
		n := r.PathValue("user")
		if n == name {
			render(w, r, "users", "!자기 자신은 삭제할 수 없습니다.", "")
			return
		}
		mu.Lock()
		delete(db.Users, n)
		err := save()
		mu.Unlock()
		render(w, r, "users", saved(err, msgf(r, "%s 계정을 삭제했습니다. 이 사용자의 앱은 남아 있고 관리자가 관리합니다.", n)), "")
	}))

	log.Print("콘솔 시작: :8080")
	// 읽기·쓰기 전체 시간은 제한하지 않는다: 큰 파일 올리기와 배포가 몇 분씩 걸린다.
	srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	log.Fatal(srv.ListenAndServe())
}
