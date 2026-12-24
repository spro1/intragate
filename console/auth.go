package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
	"time"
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
func save() error {
	b, _ := json.MarshalIndent(db, "", "  ")
	err := os.WriteFile(dbPath+".tmp", b, 0o600)
	if err == nil {
		err = os.Rename(dbPath+".tmp", dbPath)
	}
	if err != nil {
		log.Print("저장 실패: ", err)
	}
	return err
}

// saved는 저장에 실패했으면 그 사실을, 아니면 ok를 화면 문구로 돌려준다.
func saved(err error, ok string) string {
	if err != nil {
		return "!저장하지 못했습니다. 서버 로그를 확인하세요."
	}
	return ok
}

// dropSessions는 mu를 잡은 상태에서 부른다. 비밀번호가 바뀐 사용자의 세션을 keep만 남기고 끊는다.
func dropSessions(name, keep string) {
	for tok, s := range sessions {
		if s.user == name && tok != keep {
			delete(sessions, tok)
		}
	}
}

var loginMu sync.Mutex // 비밀번호 확인을 한 번에 하나씩만 한다.

// login은 아이디와 비밀번호를 확인한다. 틀리면 1초 쉬고, 없는 아이디도 같은 계산을 해서
// 동시에 여러 개를 대입하거나 응답 시간으로 아이디가 있는지 알아낼 수 없다.
func login(name, pw string) bool {
	loginMu.Lock()
	mu.Lock()
	u, ok := db.Users[name]
	mu.Unlock()
	if !ok {
		u.Salt = "0000000000000000"
	}
	good := u.check(pw) && ok
	loginMu.Unlock() // 쉬는 동안은 잠금을 놓는다. 잡고 쉬면 틀린 시도 하나마다 다른 사람의 로그인이 1초씩 밀린다.
	if !good {
		time.Sleep(time.Second)
	}
	return good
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
			http.Error(w, tr(langOf(r), "관리자만 쓸 수 있습니다."), http.StatusForbidden)
			return
		}
		h(w, r, name, u)
	})
}

// canManage: 관리자이거나 그 앱의 소유자일 때만 교체·재시작·삭제·로그 보기를 허용한다.
func canManage(app, name string, u user) bool {
	mu.Lock()
	defer mu.Unlock()
	return u.Admin || db.Owners[app] == name
}

// managed는 주소의 {app}을 확인하고, 내 앱일 때만 h를 부른다.
func managed(h func(w http.ResponseWriter, r *http.Request, app, name string)) http.HandlerFunc {
	return authed(func(w http.ResponseWriter, r *http.Request, name string, u user) {
		app := r.PathValue("app")
		if !nameRe.MatchString(app) || !canManage(app, name, u) {
			http.Error(w, tr(langOf(r), "내 앱만 관리할 수 있습니다."), http.StatusForbidden)
			return
		}
		h(w, r, app, name)
	})
}
