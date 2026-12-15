package tester

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"
)

// TestSpeedMbpsSkipsWarmup: the slow-start part of the download must not
// affect the final speed.
func TestSpeedMbpsSkipsWarmup(t *testing.T) {
	start := time.Now()
	samples := []speedSample{
		{at: start, bytes: 0},
		{at: start.Add(500 * time.Millisecond), bytes: 1_000_000}, // slow start
		{at: start.Add(1500 * time.Millisecond), bytes: 3_500_000},
		{at: start.Add(2500 * time.Millisecond), bytes: 6_000_000},
	}
	// Steady window: 1.5s (3.5 MB) → 2.5s (6 MB) = 2.5 MB/s = 20 Mbps.
	if got := speedMbps(samples, time.Second); got < 19.9 || got > 20.1 {
		t.Errorf("speedMbps = %v, want ~20", got)
	}
}

// TestSpeedMbpsShortDownload: a download shorter than the warmup window is
// measured over its full duration.
func TestSpeedMbpsShortDownload(t *testing.T) {
	start := time.Now()
	samples := []speedSample{
		{at: start, bytes: 0},
		{at: start.Add(500 * time.Millisecond), bytes: 1_250_000},
	}
	// 1.25 MB in 0.5 s = 20 Mbps.
	if got := speedMbps(samples, time.Second); got < 19.9 || got > 20.1 {
		t.Errorf("speedMbps = %v, want ~20", got)
	}
}

// TestRecentMbps: the live rate uses only the last window of samples.
func TestRecentMbps(t *testing.T) {
	start := time.Now()
	samples := []speedSample{
		{at: start, bytes: 0},
		{at: start.Add(2 * time.Second), bytes: 10_000_000},
		{at: start.Add(3 * time.Second), bytes: 11_250_000},
	}
	// Last window: 2s → 3s, 1.25 MB/s = 10 Mbps.
	if got := recentMbps(samples, time.Second); got < 9.9 || got > 10.1 {
		t.Errorf("recentMbps = %v, want ~10", got)
	}
}

// speedtestProxy starts a local HTTP server that plays both the proxy and the
// origin (the transport sends absolute-URI requests to it) and returns its
// host and port. The handler answers HEAD and GET of /__down?bytes=N.
func speedtestProxy(t *testing.T, handler http.HandlerFunc) (string, int) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portStr)
	return host, port
}

// TestRunSpeedLocalProxy runs the whole measurement against a local endpoint
// with a known Content-Length: HEAD probes measure the latency, the GET
// downloads the requested byte count.
func TestRunSpeedLocalProxy(t *testing.T) {
	payload := make([]byte, 64*1024)
	host, port := speedtestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
		w.Header().Set("Content-Length", strconv.Itoa(n))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return
		}
		for n > 0 {
			chunk := min(n, len(payload))
			if _, err := w.Write(payload[:chunk]); err != nil {
				return
			}
			n -= chunk
		}
	})

	var phases []string
	res := RunSpeed(context.Background(), "test",
		ProxyInfo{Listen: host, Port: port, Running: true},
		SpeedOptions{URL: "http://" + host + ":" + strconv.Itoa(port) + "/__down?bytes=2000000"},
		func(p SpeedProgress) { phases = append(phases, p.Phase) })
	if !res.OK {
		t.Fatalf("RunSpeed not OK: %+v", res)
	}
	if res.Bytes != 2_000_000 || res.TargetBytes != 2_000_000 {
		t.Errorf("bytes = %d, target = %d, want 2000000", res.Bytes, res.TargetBytes)
	}
	if res.Mbps <= 0 {
		t.Errorf("Mbps = %v, want > 0", res.Mbps)
	}
	if res.DurationMs <= 0 {
		t.Errorf("DurationMs = %d, want > 0", res.DurationMs)
	}
	if len(phases) < 2 || phases[0] != "latency" || phases[len(phases)-1] != "done" {
		t.Errorf("phases = %v, want latency … done", phases)
	}
}

// TestRunSpeedHeadUnsupportedChunked: an endpoint that rejects HEAD and
// streams without Content-Length still works — the latency falls back to the
// download TTFB and the target volume stays unknown (0).
func TestRunSpeedHeadUnsupportedChunked(t *testing.T) {
	payload := make([]byte, 64*1024)
	host, port := speedtestProxy(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		for i := 0; i < 4; i++ {
			if _, err := w.Write(payload); err != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
	})

	res := RunSpeed(context.Background(), "test",
		ProxyInfo{Listen: host, Port: port, Running: true},
		SpeedOptions{URL: "http://" + host + ":" + strconv.Itoa(port) + "/file"}, nil)
	if !res.OK {
		t.Fatalf("RunSpeed not OK: %+v", res)
	}
	if res.Bytes != int64(4*len(payload)) {
		t.Errorf("bytes = %d, want %d", res.Bytes, 4*len(payload))
	}
	if res.TargetBytes != 0 {
		t.Errorf("target = %d, want 0 (unknown length)", res.TargetBytes)
	}
	if res.LatencyMs < 0 {
		t.Errorf("latency = %d, want >= 0 (TTFB fallback)", res.LatencyMs)
	}
}

// TestRunSpeedCanceled: a canceled context marks the result as user-canceled
// so the server does not persist it.
func TestRunSpeedCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := RunSpeed(ctx, "test",
		ProxyInfo{Listen: "127.0.0.1", Port: 1, Running: true},
		SpeedOptions{URL: "http://127.0.0.1/file"}, nil)
	if res.OK || res.ErrorKey != "speed.canceled" {
		t.Errorf("canceled result = %+v, want ErrorKey speed.canceled", res)
	}
}
