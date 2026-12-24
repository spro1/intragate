package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// 프록시 통계를 두 번 읽어 누적값, 오류 분류, 분당 요청 수가 맞는지 본다.
func TestSample(t *testing.T) {
	ok, bad := 10, 2
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `# HELP ...
traefik_router_requests_total{code="200",method="GET",protocol="http",router="shop@docker",service="shop@docker"} %d
traefik_router_requests_total{code="404",method="GET",protocol="http",router="shop@docker",service="shop@docker"} 3
traefik_router_requests_total{code="502",method="GET",protocol="http",router="shop@docker",service="shop@docker"} %d
traefik_router_request_duration_seconds_sum{code="200",method="GET",protocol="http",router="shop@docker",service="shop@docker"} 1.5
traefik_router_responses_bytes_total{code="200",method="GET",protocol="http",router="shop@docker",service="shop@docker"} 2097152
traefik_service_requests_total{code="200",service="shop@docker"} 999
`, ok, bad)
	}))
	defer srv.Close()

	sample(srv.URL, 10*time.Second)
	ok, bad = 40, 5 // 10초 동안 33건(그중 5xx 3건) → 분당 198건, 오류율 9.1%
	sample(srv.URL, 10*time.Second)

	got := traffics["shop"]
	if got == nil {
		t.Fatal("shop 통계가 없습니다")
	}
	if got.Req != 48 || got.Err4 != 3 || got.Err5 != 5 {
		t.Errorf("누적값: 요청 %v, 4xx %v, 5xx %v", got.Req, got.Err4, got.Err5)
	}
	if got.RPM != 198 || len(got.hist) != 1 || got.ErrRate() != "9.1%" || !got.ErrHigh() {
		t.Errorf("분당 요청 %v, 기록 %v", got.RPM, got.hist)
	}
	if got.Codes["502"] != 5 || got.Codes["404"] != 3 || len(got.msHist) != 1 {
		t.Errorf("코드별 %v, 응답 시간 기록 %v", got.Codes, got.msHist)
	}
	if c := newChart("x", "%", keep([]float64{1, 2, 3}, 9, 3)); c.Now != "9.0%" || c.Peak != "9.0%" || strings.Count(c.Points, ",") != 3 {
		t.Errorf("그래프: %+v", c)
	}
	if got.Size() != "2.0 MB" || got.AvgMs() != "31 ms" {
		t.Errorf("표시값: %s, %s", got.Size(), got.AvgMs())
	}
}

func TestParseAccess(t *testing.T) {
	hits, top := parseAccess(`10.0.0.5 - - [03/Dec/2026:10:00:00 +0000] "GET /a HTTP/2.0" 200 12 "-" "curl/8" 7 "websecure-shop@docker" "http://172.18.0.5:80" 3ms
잘못된 줄
10.0.0.9 - - [03/Dec/2026:10:00:01 +0000] "POST /b?x=1 HTTP/1.1" 403 9 "-" "-" 8 "websecure-shop@docker" "-" 0ms
10.0.0.9 - - [03/Dec/2026:10:00:02 +0000] "GET / HTTP/1.1" 502 9 "-" "-" 9 "websecure-shop@docker" "-" 41ms`)
	if len(hits) != 3 || hits[0].Code != "502" || hits[0].Ms != "41" || hits[2].IP != "10.0.0.5" || hits[1].Path != "/b?x=1" {
		t.Errorf("접속 기록: %+v", hits)
	}
	if len(top) != 2 || top[0] != (ipCount{"10.0.0.9", 2}) {
		t.Errorf("IP 순위: %+v", top)
	}
}

// 영어 화면에 한국어가 남지 않았는지, 서버가 만드는 문구에 번역이 모두 있는지 본다.
func TestEnglishComplete(t *testing.T) {
	hangul := regexp.MustCompile(`\p{Hangul}`)
	comment := regexp.MustCompile(`(?s)/\*.*?\*/|(?m)^\s*//.*$`)
	for _, line := range strings.Split(comment.ReplaceAllString(toEN(pageHTML), ""), "\n") {
		if hangul.MatchString(line) {
			t.Errorf("영어 화면에 번역되지 않은 문구: %s", strings.TrimSpace(line))
		}
	}
	var src []byte
	for _, f := range []string{"main.go", "auth.go", "deploy.go", "monitor.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src = append(src, b...)
	}
	lit := regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
	for _, line := range strings.Split(string(src), "\n") {
		if l := strings.TrimSpace(line); strings.HasPrefix(l, "//") || strings.Contains(l, "log.") || strings.Contains(l, "ko-only") {
			continue
		}
		for _, m := range lit.FindAllStringSubmatch(line, -1) {
			if key := strings.TrimPrefix(m[1], "!"); hangul.MatchString(key) && enMsg[key] == "" {
				t.Errorf("서버 문구에 영어 번역이 없음: %s", key)
			}
		}
	}
	var b bytes.Buffer
	if err := tmplEN.Execute(&b, map[string]any{"View": "account", "User": "admin", "Admin": true, "F": map[string]string{}, "Other": "ko"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<html lang="en">`, "Change password", `href="/lang/ko"`, "Log out"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("영어 화면에 %q 가 없습니다", want)
		}
	}
}

// 모니터링 화면이 통계가 있는 앱과 없는 앱을 모두 오류 없이 그리는지 본다.
// PREVIEW_OUT을 주면 결과 HTML을 그 파일에 쓴다(눈으로 확인할 때).
func TestMonitorPage(t *testing.T) {
	hist := []float64{2, 4, 3, 9, 14, 8, 12, 20, 16, 11, 18, 25}
	rows := []appRow{
		{Name: "shop", Status: "Up 3 hours", Owner: "dev1", Mine: true, Up: true, CPU: "12.40%", Mem: "210MiB", CPUPct: 12.4, MemPct: 5.4,
			Restarts: "3", Cert: "82일 남음",
			T: &traffic{Req: 18234, Err4: 41, Err5: 3, Bytes: 734003200, durSum: 820, RPM: 25, hist: hist, errHist: make([]float64, len(hist))}},
		{Name: "old-wiki", Status: "Exited (1) 5 minutes ago", Owner: "dev2", Mine: true},
	}
	var b bytes.Buffer
	err := tmpl.Execute(&b, map[string]any{"View": "monitor", "User": "admin", "Admin": true, "Domain": "apps.custom.internal",
		"Apps": rows, "UpCount": 1, "DownCount": 1, "CPU": "12.4%", "Mem": "210 MiB", "RPM": "25", "Now": "14:31:07", "F": map[string]string{},
		"Host": map[string]any{"Disk": "41.2 GB", "DiskPct": "48%", "Mem": "3.1 / 7.8 GB", "Load": "0.42", "Cores": 4}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"18234", "<polyline", "45 ms", "700.0 MB", "41.2 GB", "82일 남음", "다시 뜬 횟수 3", "오류율 0.0%"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("화면에 %q 가 없습니다", want)
		}
	}
	b.Reset()
	err = tmpl.Execute(&b, map[string]any{"View": "detail", "User": "admin", "Admin": true, "Now": "14:31:07", "F": map[string]string{},
		"A": rows[0], "Charts": []chart{newChart("분당 요청", " /분", hist)}, "Logs": "listening on :80"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"지금 25.0 /분", "최고 25.0 /분", "spark big", "listening on :80", "82일 남음"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("상세 화면에 %q 가 없습니다", want)
		}
	}
	if p := os.Getenv("PREVIEW_OUT"); p != "" {
		os.WriteFile(p, b.Bytes(), 0o644)
	}
}
