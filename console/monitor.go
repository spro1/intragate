package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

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
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(url) // 프록시가 멈춰도 다음 주기에 다시 잰다.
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

var (
	portalMu   sync.Mutex
	portalRows []appRow
	portalAt   time.Time
)

// portalApps는 로그인 없이 보는 포털의 앱 목록이다. 누구나 부를 수 있으므로 5초 동안은 다시 재지 않는다.
func portalApps() []appRow {
	portalMu.Lock()
	defer portalMu.Unlock()
	if time.Since(portalAt) > 5*time.Second {
		portalRows = listApps("", user{})
		addHealth(portalRows)
		portalAt = time.Now()
	}
	return append([]appRow(nil), portalRows...)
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
