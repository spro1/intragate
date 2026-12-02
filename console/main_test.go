package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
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
	if got.Size() != "2.0 MB" || got.AvgMs() != "31 ms" {
		t.Errorf("표시값: %s, %s", got.Size(), got.AvgMs())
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
	if p := os.Getenv("PREVIEW_OUT"); p != "" {
		os.WriteFile(p, b.Bytes(), 0o644)
	}
}
