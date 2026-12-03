// 웹 콘솔: 로그인한 사용자가 브라우저에서 앱을 배포·관리한다.
// 실제 배포는 같은 폴더의 ./app 스크립트가 하고, 콘솔은 계정과 소유자만 관리한다.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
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

func runAppTo(out *lockedBuf, stdin io.Reader, args ...string) error {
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

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// probe는 프록시를 거쳐 앱을 한 번 불러 본다. 502·504면 컨테이너는 떠 있어도 뒤의 서비스가 답하지 않는 것이다.
// 프록시로 가는 내부 구간이고 상태 코드만 보므로 인증서는 검증하지 않는다.
var probeClient = &http.Client{
	Timeout: 2 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, "traefik:443")
		},
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func probe(app string) bool {
	req, _ := http.NewRequest("GET", "https://"+app+"."+os.Getenv("DOMAIN")+"/", nil)
	req.Header.Set("User-Agent", "console-health") // ./app access가 이 이름으로 접속 기록에서 뺀다.
	resp, err := probeClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode != http.StatusBadGateway && resp.StatusCode != http.StatusGatewayTimeout
}

// addHealth는 실행 중인 앱이 실제로 답하는지 동시에 확인해 Dead를 채운다.
func addHealth(rows []appRow) {
	var wg sync.WaitGroup
	for i := range rows {
		if rows[i].Up && rows[i].Name != "console" {
			wg.Add(1)
			go func() { defer wg.Done(); rows[i].Dead = !probe(rows[i].Name) }()
		}
	}
	wg.Wait()
}

type appRow struct {
	Name, URL, Image, Status, Owner string
	Mine, Up, Ext, Dead             bool    // Dead: 컨테이너는 떠 있지만 서비스가 답하지 않는다.
	CPU, Mem, Restarts, Cert        string  // 모니터링 화면에서만 채운다. Cert는 인증서의 남은 기간.
	CertWarn                        bool    // 인증서가 없거나 만료가 14일 안쪽이다.
	CPUPct, MemPct                  float64 // 막대 길이(0~100)
	T                               *traffic
}

// traffic은 프록시(Traefik)가 센 앱별 누적값과, 콘솔이 10초마다 재서 만든 분당 요청 기록이다.
type traffic struct {
	Req, Err4, Err5, Bytes, durSum float64
	RPM                            float64            // 가장 최근의 분당 요청 수
	hist                           []float64          // 분당 요청 수, 최근 1시간
	errHist                        []float64          // 분당 5xx 수, 최근 1시간
	msHist                         []float64          // 구간별 평균 응답 시간(ms), 최근 1시간
	Codes                          map[string]float64 // 응답 코드별 누적 요청 수
}

// errPct는 최근 5분 동안 5xx로 끝난 요청의 비율(%)이다.
func (t *traffic) errPct() float64 {
	var req, bad float64
	for i := max(len(t.hist)-30, 0); i < len(t.hist); i++ {
		req += t.hist[i]
		bad += t.errHist[i]
	}
	if req == 0 {
		return 0
	}
	return bad / req * 100
}

func (t *traffic) ErrRate() string { return fmt.Sprintf("%.1f%%", t.errPct()) }
func (t *traffic) ErrHigh() bool   { return t.errPct() >= 5 }

func (t *traffic) AvgMs() string {
	if t.Req == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f ms", t.durSum/t.Req*1000)
}

func (t *traffic) Size() string {
	switch b := t.Bytes; {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", b/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", b/(1<<20))
	default:
		return fmt.Sprintf("%.0f KB", b/(1<<10))
	}
}

func (t *traffic) Spark() string { return spark(t.hist) }

// spark는 기록을 120x28 SVG 꺾은선의 좌표로 바꾼다.
func spark(hist []float64) string {
	peak := 1.0
	for _, v := range hist {
		peak = max(peak, v)
	}
	var b strings.Builder
	for i, v := range hist {
		fmt.Fprintf(&b, "%.1f,%.1f ", float64(i)*120/float64(max(len(hist)-1, 1)), 26-v/peak*24)
	}
	return b.String()
}

// keep은 기록 끝에 v를 붙이고 최근 n개만 남긴다.
func keep(hist []float64, v float64, n int) []float64 {
	hist = append(hist, v)
	return hist[max(len(hist)-n, 0):]
}

// chart는 상세 화면의 추이 그래프 하나다.
type chart struct{ Title, Now, Peak, Points string }

func newChart(title, unit string, hist []float64) chart {
	var last, peak float64
	for _, v := range hist {
		last, peak = v, max(peak, v)
	}
	return chart{title, fmt.Sprintf("%.1f%s", last, unit), fmt.Sprintf("%.1f%s", peak, unit), spark(hist)}
}

// hit은 접근 로그 한 줄이다.
type hit struct{ Time, IP, Method, Path, Code, Ms string }

type ipCount struct {
	IP string
	N  int
}

// 예: 10.0.0.5 - - [03/Dec/2026:10:00:00 +0000] "GET /a HTTP/2.0" 200 12 "-" "curl/8" 7 "websecure-shop@docker" "http://172.18.0.5:80" 3ms
var hitRe = regexp.MustCompile(`^(\S+) \S+ \S+ \[([^\]]+)\] "(\S+) (\S+)[^"]*" (\d+) .* (\d+)ms$`)

// parseAccess는 접근 로그를 최근 100건(새것부터)과 요청이 많은 IP 10개로 바꾼다.
func parseAccess(out string) (hits []hit, top []ipCount) {
	n := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		m := hitRe.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		when := m[2]
		if t, err := time.Parse("02/Jan/2006:15:04:05 -0700", when); err == nil {
			when = t.Local().Format("01-02 15:04:05")
		}
		hits = append(hits, hit{when, m[1], m[3], m[4], m[5], m[6]})
		n[m[1]]++
	}
	for ip, c := range n {
		top = append(top, ipCount{ip, c})
	}
	sort.Slice(top, func(i, j int) bool { return top[i].N > top[j].N || top[i].N == top[j].N && top[i].IP < top[j].IP })
	hits, top = hits[max(len(hits)-100, 0):], top[:min(len(top), 10)]
	for i, j := 0, len(hits)-1; i < j; i, j = i+1, j-1 {
		hits[i], hits[j] = hits[j], hits[i]
	}
	return
}

// usage는 앱의 CPU(%)와 메모리(MiB) 기록이다. 30초마다 재서 최근 1시간을 둔다.
type usage struct{ cpu, mem []float64 }

var usages = map[string]*usage{} // trafficMu가 보호한다.

func sampleUsage() {
	out, _ := runApp(nil, "stats")
	trafficMu.Lock()
	defer trafficMu.Unlock()
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			continue
		}
		u := usages[f[0]]
		if u == nil {
			u = &usage{}
			usages[f[0]] = u
		}
		c, _ := strconv.ParseFloat(strings.TrimSuffix(f[1], "%"), 64)
		u.cpu, u.mem = keep(u.cpu, c, 120), keep(u.mem, memMiB(f[2]), 120)
	}
}

var (
	metricRe  = regexp.MustCompile(`^traefik_router_(requests_total|request_duration_seconds_sum|responses_bytes_total)\{(.*)\} (\S+)$`)
	routerRe  = regexp.MustCompile(`router="([^"@]+)@`)
	codeRe    = regexp.MustCompile(`code="(\d+)"`)
	trafficMu sync.Mutex
	traffics  = map[string]*traffic{}
)

// sample은 프록시의 누적 통계를 읽어 traffics를 갱신한다. 누적값은 프록시가 재시작하면 0부터 다시 센다.
func sample(url string, dt time.Duration) {
	resp, err := http.Get(url)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	now := map[string]*traffic{}
	for _, line := range strings.Split(string(body), "\n") {
		m := metricRe.FindStringSubmatch(line)
		r := routerRe.FindStringSubmatch(line)
		if m == nil || r == nil {
			continue
		}
		v, _ := strconv.ParseFloat(m[3], 64)
		t := now[r[1]]
		if t == nil {
			t = &traffic{Codes: map[string]float64{}}
			now[r[1]] = t
		}
		switch m[1] {
		case "requests_total":
			t.Req += v
			if c := codeRe.FindStringSubmatch(m[2]); c != nil {
				t.Codes[c[1]] += v
				switch c[1][0] {
				case '4':
					t.Err4 += v
				case '5':
					t.Err5 += v
				}
			}
		case "request_duration_seconds_sum":
			t.durSum += v
		case "responses_bytes_total":
			t.Bytes += v
		}
	}
	trafficMu.Lock()
	defer trafficMu.Unlock()
	for name, t := range now {
		if old := traffics[name]; old != nil {
			t.RPM = max(t.Req-old.Req, 0) / dt.Minutes()
			ms := 0.0
			if d := t.Req - old.Req; d > 0 {
				ms = max(t.durSum-old.durSum, 0) / d * 1000
			}
			t.hist = keep(old.hist, t.RPM, 360)
			t.errHist = keep(old.errHist, max(t.Err5-old.Err5, 0)/dt.Minutes(), 360)
			t.msHist = keep(old.msHist, ms, 360)
		}
		traffics[name] = t
	}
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
		rows = append(rows, appRow{Name: f[0], URL: f[1], Image: f[2], Status: f[3], Owner: owner,
			// 시스템 앱(apps/ 폴더가 없다)은 건드리지 않는다. 명령줄로 올린 앱은 소유자가 없어 관리자만 관리한다.
			Mine: owner != "" && owner == name || u.Admin && isDir("apps/"+f[0]),
			Up:   strings.HasPrefix(f[3], "Up"), Ext: strings.HasPrefix(f[2], "http://")})
	}
	return rows
}

func pct(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(s), "%"), 64)
	return min(max(v, 0), 100)
}

// memMiB는 "12.5MiB", "1.2GB" 같은 표기를 MiB로 바꾼다(합계용이라 MB와 MiB의 차이는 무시한다).
func memMiB(s string) float64 {
	s = strings.TrimSpace(s)
	i := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' })
	if i <= 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(s[:i], 64)
	switch strings.ToLower(s[i:])[0] {
	case 'k':
		return v / 1024
	case 'g':
		return v * 1024
	case 'b':
		return v / 1024 / 1024
	}
	return v
}

// addStats는 실행 중인 앱에 CPU·메모리·트래픽을 채우고 합계를 돌려준다.
func addStats(rows []appRow) (cpu, mem, rpm float64) {
	trafficMu.Lock()
	for i := range rows {
		// 프록시는 진입점별로 "websecure-이름"처럼 앞에 붙여 센다. https 쪽이 실제 트래픽이다.
		t := traffics["websecure-"+rows[i].Name]
		if t == nil {
			t = traffics[rows[i].Name]
		}
		if t != nil {
			c := *t // 화면을 그리는 동안 값이 바뀌지 않게 복사한다.
			rows[i].T = &c
			rpm += c.RPM
		}
	}
	trafficMu.Unlock()
	out, _ := runApp(nil, "stats")
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			continue
		}
		for i := range rows {
			if rows[i].Name == f[0] {
				rows[i].CPU, rows[i].Mem, rows[i].Restarts = f[1], f[2], f[4]
				rows[i].CPUPct, rows[i].MemPct = pct(f[1]), pct(f[3])
				c, _ := strconv.ParseFloat(strings.TrimSuffix(f[1], "%"), 64)
				cpu += c
				mem += memMiB(f[2])
			}
		}
	}
	return
}

// addCerts는 프록시가 앱 주소에 내주는 인증서의 남은 기간을 채운다. TLS 연결만 맺어 요청 통계에는 잡히지 않는다.
func addCerts(rows []appRow, lang string) {
	var wg sync.WaitGroup
	for i := range rows {
		if !rows[i].Up {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			host := rows[i].Name + "." + os.Getenv("DOMAIN")
			// 남은 기간만 읽으므로 검증은 끈다. 이름이 맞는지는 아래에서 직접 본다.
			c, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", "traefik:443",
				&tls.Config{ServerName: host, InsecureSkipVerify: true})
			if err != nil {
				return
			}
			defer c.Close()
			crt := c.ConnectionState().PeerCertificates[0]
			if crt.VerifyHostname(host) != nil { // 프록시의 임시 인증서: 아직 발급받지 못했다.
				rows[i].Cert, rows[i].CertWarn = tr(lang, "발급 안 됨"), true
				return
			}
			days := int(time.Until(crt.NotAfter).Hours() / 24)
			rows[i].Cert, rows[i].CertWarn = fmt.Sprintf(tr(lang, "%d일 남음"), days), days < 14
		}()
	}
	wg.Wait()
}

// hostStats는 서버 전체의 디스크·메모리·부하다. 컨테이너 안에서도 /proc과 배포 폴더는 서버의 것이 보인다.
func hostStats() map[string]any {
	h := map[string]any{}
	var st syscall.Statfs_t
	if syscall.Statfs(".", &st) == nil && st.Blocks > 0 {
		free, total := float64(st.Bavail)*float64(st.Bsize), float64(st.Blocks)*float64(st.Bsize)
		h["Disk"] = fmt.Sprintf("%.1f GB", free/(1<<30))
		h["DiskPct"] = fmt.Sprintf("%.0f%%", 100-free/total*100)
		h["DiskWarn"] = free/total < 0.15
	}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		kb := map[string]float64{}
		for _, line := range strings.Split(string(b), "\n") {
			if f := strings.Fields(line); len(f) >= 2 {
				kb[f[0]], _ = strconv.ParseFloat(f[1], 64)
			}
		}
		if total := kb["MemTotal:"]; total > 0 {
			used := total - kb["MemAvailable:"]
			h["Mem"] = fmt.Sprintf("%.1f / %.1f GB", used/(1<<20), total/(1<<20))
			h["MemWarn"] = used/total > 0.9
		}
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			load, _ := strconv.ParseFloat(f[0], 64)
			h["Load"], h["Cores"] = f[0], runtime.NumCPU()
			h["LoadWarn"] = load > float64(runtime.NumCPU())
		}
	}
	return h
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
		rows := listApps(name, u)
		if view == "apps" || view == "portal" {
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
	progs[app] = progress{name, buf}
	progMu.Unlock()
	err := runAppTo(buf, stdin, args...)
	progMu.Lock()
	delete(progs, app)
	progMu.Unlock()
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
	save()
	mu.Unlock()
	log.Printf("배포: %s (사용자 %s)", app, name)
	open := ""
	const done = "배포됨: " // ko-only: ./app이 마지막에 찍는 줄
	if i := strings.LastIndex(out, done); i >= 0 {
		if f := strings.Fields(out[i+len(done):]); len(f) > 0 {
			open = f[0]
		}
	}
	render(w, r, "apps", msgf(r, "%s 앱을 배포했습니다.", app), out, map[string]any{"Open": open})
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
		save()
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
		mu.Lock()
		u, ok := db.Users[name]
		mu.Unlock()
		if !ok || !u.check(r.FormValue("password")) {
			time.Sleep(time.Second) // 무차별 대입을 늦춘다.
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
		save()
		mu.Unlock()
		log.Printf("삭제: %s (사용자 %s)", app, name)
		render(w, r, "apps", msgf(r, "%s 앱을 삭제했습니다.", app), "")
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
			mu.Lock()
			db.Users[name] = newUser(pw, u.Admin)
			save()
			mu.Unlock()
			render(w, r, "account", "비밀번호를 바꿨습니다.", "")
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
			save()
			mu.Unlock()
			render(w, r, "users", msgf(r, "%s 계정을 추가했습니다.", n), "")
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
		if ok {
			db.Users[n] = newUser(pw, target.Admin)
			save()
		}
		mu.Unlock()
		if !ok {
			render(w, r, "users", "!없는 계정입니다.", "")
			return
		}
		render(w, r, "users", msgf(r, "%s 계정의 비밀번호를 바꿨습니다.", n), "")
	}))
	mux.HandleFunc("POST /users/{user}/delete", admin(func(w http.ResponseWriter, r *http.Request, name string, _ user) {
		n := r.PathValue("user")
		if n == name {
			render(w, r, "users", "!자기 자신은 삭제할 수 없습니다.", "")
			return
		}
		mu.Lock()
		delete(db.Users, n)
		save()
		mu.Unlock()
		render(w, r, "users", msgf(r, "%s 계정을 삭제했습니다. 이 사용자의 앱은 남아 있고 관리자가 관리합니다.", n), "")
	}))

	log.Print("콘솔 시작: :8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}
