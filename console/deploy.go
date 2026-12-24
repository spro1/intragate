package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// lockedBuf는 명령이 쓰는 동안 다른 요청이 읽을 수 있는 출력 버퍼다(배포 진행 상황 표시).
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// cmdCache는 ./app의 읽기 명령 결과를 잠깐 기억한다. 화면을 그릴 때마다 실행하면 모니터 화면이
// 10초마다, 보는 사람마다 docker를 여러 번 부른다(stats는 한 번에 1~2초).
type cmdCache struct {
	ttl time.Duration
	run func() string
	mu  sync.Mutex
	at  time.Time
	out string
}

// get은 동시에 여러 요청이 와도 한 번만 실행하고 나머지는 그 결과를 기다려 받는다.
func (c *cmdCache) get() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at.IsZero() || time.Since(c.at) > c.ttl {
		c.out, c.at = c.run(), time.Now()
	}
	return c.out
}

func (c *cmdCache) drop() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

var (
	listCache  = &cmdCache{ttl: 5 * time.Second}
	statsCache = &cmdCache{ttl: 10 * time.Second}
)

func init() { // runAppTo가 이 캐시를 비우므로 run은 여기서 잇는다(초기화 순환을 피한다).
	listCache.run = func() string { out, _ := runApp(nil, "list"); return out }
	statsCache.run = func() string { out, _ := runApp(nil, "stats"); return out }
}

func runAppTo(out *lockedBuf, stdin io.Reader, args ...string) error {
	if len(args) > 0 && (args[0] == "deploy" || args[0] == "restart" || args[0] == "remove") {
		defer func() { listCache.drop(); statsCache.drop() }() // 방금 바꾼 것은 바로 보여야 한다.
	}
	cmd := exec.Command("./app", args...)
	cmd.Stdin = stdin
	cmd.Stdout, cmd.Stderr = out, out
	return cmd.Run()
}

func runApp(stdin io.Reader, args ...string) (string, error) {
	var out lockedBuf
	err := runAppTo(&out, stdin, args...)
	return out.String(), err
}

// 진행 중인 배포의 출력. 앱 이름 → 시작한 사용자와 버퍼.
type progress struct {
	user string
	out  *lockedBuf
}

var (
	progMu sync.Mutex
	progs  = map[string]progress{}
)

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
	form := map[string]string{} // 실패하면 입력한 값을 그대로 다시 보여 준다.
	fail := func(msg, out string) { render(w, r, "new", "!"+msg, out, map[string]any{"F": form}) }
	r.Body = http.MaxBytesReader(w, r.Body, 512<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		fail("요청을 읽지 못했습니다. 파일은 512MB까지 올릴 수 있습니다.", "")
		return
	}
	defer r.MultipartForm.RemoveAll()
	val := func(k string) string { return strings.TrimSpace(r.FormValue(k)) }
	for _, k := range []string{"name", "kind", "target", "git", "branch", "image", "port", "allow"} {
		form[k] = val(k)
	}
	form["env"] = r.FormValue("env")

	app := val("name")
	if !nameRe.MatchString(app) {
		fail("이름은 소문자, 숫자, 하이픈만 쓸 수 있습니다.", "")
		return
	}
	mu.Lock()
	owner := db.Owners[app]
	mu.Unlock()
	exists := owner != "" || isDir("apps/"+app) // 명령줄로 올린 앱은 소유자 없이 폴더만 있다.
	if exists && !canManage(app, name, u) {
		fail(msgf(r, "'%s' 은 다른 사용자의 앱입니다. 다른 이름을 고르세요.", app), "")
		return
	}

	// 모든 값은 형식을 확인한 뒤 인자로만 넘긴다(셸을 거치지 않는다).
	args := []string{"deploy", app}
	var stdin io.Reader
	switch val("kind") {
	case "proxy":
		target := val("target")
		if p, ok := strings.CutPrefix(target, "localhost:"); ok {
			target = "127.0.0.1:" + p
		}
		if !hostRe.MatchString(target) {
			fail("서비스 위치는 IP:포트 형식입니다. 예: 10.0.0.21:8080 (이 서버의 서비스는 localhost:포트)", "")
			return
		}
		args = append(args, target)
	case "image":
		if !imageRe.MatchString(val("image")) {
			fail("이미지 이름이 잘못됐습니다.", "")
			return
		}
		args = append(args, val("image"))
	case "git":
		if !gitRe.MatchString(val("git")) || !refRe.MatchString(val("branch")) {
			fail("Git 주소는 http:// 또는 https:// 로 시작해야 합니다.", "")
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
			fail("올릴 파일을 고르세요.", "")
			return
		}
		defer f.Close()
		t, err := toTar(f, h)
		if err != nil {
			fail(err.Error(), "")
			return
		}
		defer t.Close() // ./app이 먼저 끝나도 변환 고루틴이 남지 않게 한다.
		stdin = t
		args = append(args, "-")
	default:
		fail("배포 방식을 고르세요.", "")
		return
	}
	if !portRe.MatchString(val("port")) {
		fail("포트는 숫자여야 합니다.", "")
		return
	}
	if p := val("port"); p != "" {
		args = append(args, "--port", p)
	}
	if allow := strings.FieldsFunc(val("allow"), func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\r' }); len(allow) > 0 {
		for _, a := range allow {
			if _, _, err := net.ParseCIDR(a); err != nil && net.ParseIP(a) == nil {
				fail("접속 허용 대역은 IP나 CIDR 형식입니다. 예: 10.0.0.0/8, 192.168.1.7", "")
				return
			}
		}
		args = append(args, "--allow", strings.Join(allow, ","))
	}
	for _, line := range strings.Split(r.FormValue("env"), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		if !envRe.MatchString(line) {
			fail("환경변수는 한 줄에 KEY=값 형식으로 씁니다.", "")
			return
		}
		args = append(args, "-e", line)
	}
	if exists {
		args = append(args, "--replace")
	}

	buf := &lockedBuf{}
	progMu.Lock()
	if _, busy := progs[app]; busy { // 같은 폴더에서 두 배포가 동시에 돌면 서로의 파일을 지운다.
		progMu.Unlock()
		fail(msgf(r, "'%s' 은 지금 배포 중입니다. 끝난 뒤에 다시 하세요.", app), "")
		return
	}
	progs[app] = progress{name, buf}
	progMu.Unlock()
	err := func() error {
		defer func() { // 실행 중에 panic이 나도 잠금이 남지 않게 한다.
			progMu.Lock()
			delete(progs, app)
			progMu.Unlock()
		}()
		return runAppTo(buf, stdin, args...)
	}()
	out := buf.String()
	if err != nil {
		fail("배포하지 못했습니다. 아래 로그를 확인하세요.", out)
		return
	}
	if owner == "" {
		owner = name
	}
	spec := map[string]string{}
	for k, v := range form {
		spec[k] = v
	}
	// 주소에 넣은 토큰은 저장하지 않는다. 비공개 저장소는 수정할 때 다시 넣는다.
	if g, err := url.Parse(spec["git"]); err == nil && g.User != nil {
		g.User = nil
		spec["git"] = g.String()
	}
	mu.Lock()
	db.Owners[app] = owner
	db.Specs[app] = spec
	err = save()
	mu.Unlock()
	log.Printf("배포: %s (사용자 %s)", app, name)
	open := ""
	const done = "배포됨: " // ko-only: ./app이 마지막에 찍는 줄
	if i := strings.LastIndex(out, done); i >= 0 {
		if f := strings.Fields(out[i+len(done):]); len(f) > 0 {
			open = f[0]
		}
	}
	render(w, r, "apps", saved(err, msgf(r, "%s 앱을 배포했습니다.", app)), out, map[string]any{"Open": open})
}
