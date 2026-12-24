package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 잘못된 입력은 ./app을 부르기 전에 걸러져야 한다. 모든 경우가 실행 없이 오류 화면으로 끝난다.
func TestDeployValidation(t *testing.T) {
	mu.Lock()
	db.Owners["taken"] = "dev1"
	mu.Unlock()
	progs["busy"] = progress{}
	defer func() { delete(db.Owners, "taken"); delete(progs, "busy") }()
	for _, c := range []struct {
		form map[string]string
		want string
	}{
		{map[string]string{"name": "Bad_Name", "kind": "image", "image": "nginx"}, "이름은 소문자"},
		{map[string]string{"name": "taken", "kind": "image", "image": "nginx"}, "다른 사용자의 앱"},
		{map[string]string{"name": "a", "kind": "proxy", "target": "example.com:80"}, "서비스 위치는"},
		{map[string]string{"name": "a", "kind": "image", "image": "-v /:/host"}, "이미지 이름이 잘못"},
		{map[string]string{"name": "a", "kind": "git", "git": "ext::sh -c id"}, "Git 주소는"},
		{map[string]string{"name": "a", "kind": "git", "git": "https://example.com/r.git", "branch": "--upload-pack=x y"}, "Git 주소는"},
		{map[string]string{"name": "a", "kind": "upload"}, "올릴 파일을 고르세요"},
		{map[string]string{"name": "a", "kind": ""}, "배포 방식을 고르세요"},
		{map[string]string{"name": "a", "kind": "image", "image": "nginx", "port": "80a"}, "포트는 숫자"},
		{map[string]string{"name": "a", "kind": "image", "image": "nginx", "allow": "10.0.0.0/8, office"}, "접속 허용 대역"},
		{map[string]string{"name": "a", "kind": "image", "image": "nginx", "env": "A=1\n--privileged"}, "환경변수는"},
		{map[string]string{"name": "busy", "kind": "image", "image": "nginx"}, "지금 배포 중"},
	} {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		for k, v := range c.form {
			mw.WriteField(k, v)
		}
		mw.Close()
		r := httptest.NewRequest("POST", "/deploy", &body)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.AddCookie(&http.Cookie{Name: "lang", Value: "ko"})
		w := httptest.NewRecorder()
		deploy(w, r, "dev2", user{})
		if !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%v: 화면에 %q 가 없습니다", c.form, c.want)
		}
	}
}

type memFile struct{ *bytes.Reader }

func (memFile) Close() error { return nil }

// zip을 tar로 바꿀 때 폴더 밖을 가리키는 경로는 빠져야 한다.
func TestToTarDropsPathsOutsideFolder(t *testing.T) {
	var z bytes.Buffer
	zw := zip.NewWriter(&z)
	for _, n := range []string{"ok/Dockerfile", "../evil", "/etc/passwd", "a/../../b"} {
		f, _ := zw.Create(n)
		f.Write([]byte("x"))
	}
	zw.Close()
	rc, err := toTar(memFile{bytes.NewReader(z.Bytes())}, &multipart.FileHeader{Filename: "Src.ZIP", Size: int64(z.Len())})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tr := tar.NewReader(rc); ; {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
	if len(names) != 1 || names[0] != "ok/Dockerfile" {
		t.Errorf("tar에 담긴 경로: %v", names)
	}
	if _, err := toTar(memFile{}, &multipart.FileHeader{Filename: "a.exe"}); err == nil {
		t.Error("모르는 형식을 받았습니다")
	}
}

func TestCanManage(t *testing.T) {
	mu.Lock()
	db.Owners["shop"] = "dev1"
	mu.Unlock()
	defer delete(db.Owners, "shop")
	if !canManage("shop", "dev1", user{}) || canManage("shop", "dev2", user{}) || !canManage("shop", "dev2", user{Admin: true}) || canManage("cli-app", "dev1", user{}) {
		t.Error("소유자와 관리자만 관리할 수 있어야 합니다")
	}
}

// 비밀번호가 바뀌면 그 사용자의 다른 세션은 끊기고, 없는 아이디는 로그인하지 못한다.
func TestLoginAndDropSessions(t *testing.T) {
	db.Users["dev1"] = newUser("correct-horse", false)
	defer delete(db.Users, "dev1")
	if !login("dev1", "correct-horse") || login("nobody", "correct-horse") {
		t.Error("로그인 확인이 틀렸습니다")
	}
	sessions["a"], sessions["b"], sessions["c"] = session{user: "dev1"}, session{user: "dev1"}, session{user: "dev2"}
	defer clear(sessions)
	dropSessions("dev1", "a")
	if _, a := sessions["a"]; len(sessions) != 2 || !a || sessions["c"].user != "dev2" {
		t.Errorf("남은 세션: %v", sessions)
	}
}

// 읽기 명령은 ttl 동안 한 번만 실행하고, 앱을 바꾼 뒤(drop)에는 다시 실행한다.
func TestCmdCache(t *testing.T) {
	runs := 0
	c := &cmdCache{ttl: time.Hour, run: func() string { runs++; return "out" }}
	if c.get() != "out" || c.get() != "out" || runs != 1 {
		t.Errorf("ttl 안에 %d번 실행했습니다", runs)
	}
	c.drop()
	if c.get(); runs != 2 {
		t.Errorf("drop 뒤 실행 횟수: %d", runs)
	}
	c.ttl = 0
	if c.get(); runs != 3 {
		t.Errorf("ttl이 지난 뒤 실행 횟수: %d", runs)
	}
}
