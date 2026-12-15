package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// okHandler stands for the protected endpoint: it answers 200 when the
// middleware lets the request through.
func okHandler() http.Handler {
	return securityMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func doReq(t *testing.T, h http.Handler, method, target, host string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if host != "" {
		req.Host = host
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSecurityMiddleware(t *testing.T) {
	h := okHandler()
	tests := []struct {
		name    string
		method  string
		host    string // Host header
		headers map[string]string
		want    int
	}{
		// DNS rebinding: the browser resolves evil.com to 127.0.0.1 but the
		// Host header keeps the attacker's domain.
		{"rebinding GET", http.MethodGet, "evil.example.com:8899", nil, http.StatusForbidden},
		{"rebinding POST", http.MethodPost, "evil.example.com", nil, http.StatusForbidden},
		// CSRF: a cross-origin mutation from a page in the browser.
		{"cross-origin POST", http.MethodPost, "127.0.0.1:8899",
			map[string]string{"Origin": "http://evil.example.com"}, http.StatusForbidden},
		{"cross-origin DELETE", http.MethodDelete, "localhost:8899",
			map[string]string{"Origin": "https://evil.example.com"}, http.StatusForbidden},
		// Origin mismatch even with a loopback-looking attacker origin.
		{"wrong-port origin", http.MethodPut, "localhost:8899",
			map[string]string{"Origin": "http://localhost:9999"}, http.StatusForbidden},
		// Sec-Fetch-Site reveals a cross-site request that skipped Origin
		// (e.g. a CORS-safelisted form POST without Origin in old UAs).
		{"cross-site no origin", http.MethodPost, "127.0.0.1:8899",
			map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		// Legitimate traffic.
		{"same-origin POST", http.MethodPost, "127.0.0.1:8899",
			map[string]string{"Origin": "http://127.0.0.1:8899"}, http.StatusOK},
		{"same-origin localhost", http.MethodPost, "localhost:8899",
			map[string]string{"Origin": "http://localhost:8899"}, http.StatusOK},
		{"curl POST (no Origin)", http.MethodPost, "127.0.0.1:8899", nil, http.StatusOK},
		{"same-site origin (other port of UI)", http.MethodDelete, "localhost:9000",
			map[string]string{"Origin": "http://localhost:9000"}, http.StatusOK},
		{"GET status", http.MethodGet, "127.0.0.1:8899", nil, http.StatusOK},
		{"brackets IPv6", http.MethodPost, "[::1]:8899",
			map[string]string{"Origin": "http://[::1]:8899"}, http.StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := doReq(t, h, tc.method, "/api/x", tc.host, tc.headers)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.want, rec.Body.String())
			}
			if tc.want == http.StatusForbidden && !strings.Contains(rec.Body.String(), "err.forbidden") {
				t.Errorf("forbidden body = %s, want the err.forbidden key", rec.Body.String())
			}
		})
	}
}

func TestSecurityHeaders(t *testing.T) {
	rec := doReq(t, okHandler(), http.MethodGet, "/", "127.0.0.1:8899", nil)
	for name, want := range map[string]string{
		"Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'",
		"X-Frame-Options":         "DENY",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("header %s = %q, want %q", name, got, want)
		}
	}
}

func TestIsLoopbackHost(t *testing.T) {
	// The whole 127.0.0.0/8 block is loopback (RFC 6890), so 127.5.5.5 is accepted.
	good := []string{"localhost", "localhost:8899", "127.0.0.1", "127.0.0.1:8899",
		"[::1]:8899", "::1", "LocalHost", "127.5.5.5"}
	bad := []string{"evil.example.com", "10.0.0.5:8899", "0.0.0.0:8899", "", "localhost.evil.com"}
	for _, h := range good {
		if !isLoopbackHost(h) {
			t.Errorf("isLoopbackHost(%q) = false, want true", h)
		}
	}
	for _, h := range bad {
		if isLoopbackHost(h) {
			t.Errorf("isLoopbackHost(%q) = true, want false", h)
		}
	}
}
