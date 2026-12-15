package server

import (
	"net"
	"net/http"
	"strings"
)

// securityMiddleware guards the local web interface against cross-site request
// forgery and DNS rebinding:
//
//   - the Host header must be a loopback name, so a page on evil.com cannot
//     reach the API even if its DNS record points at 127.0.0.1 (rebinding);
//   - mutating requests (POST/PUT/PATCH/DELETE) from a browser must carry an
//     Origin matching this server, which blocks cross-site fetch/form calls;
//     requests without an Origin (curl, PowerShell, the stop scripts shipped
//     in the dist) are still allowed unless Sec-Fetch-Site says otherwise;
//   - defense-in-depth headers: the UI refuses to be framed and loads only
//     same-origin resources.
//
// The response body is a standard error payload so that the web UI can
// translate "err.forbidden" like any other backend error.
func securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if !allowedRequest(r) {
			writeError(w, http.StatusForbidden, "err.forbidden")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allowedRequest reports whether the request may be served.
func allowedRequest(r *http.Request) bool {
	if !isLoopbackHost(r.Host) {
		return false
	}
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return true // safe methods: only this server's own UI consumes them
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		return strings.EqualFold(origin, "http://"+r.Host)
	}
	// No Origin: a non-browser client (script, curl) or a browser that did
	// not send one; Sec-Fetch-Site still reveals a cross-site navigation.
	switch sfs := r.Header.Get("Sec-Fetch-Site"); sfs {
	case "", "none", "same-origin", "same-site":
		return true
	default:
		return false
	}
}

// isLoopbackHost reports whether the Host header (with an optional port) is
// "localhost" or a loopback IP address.
func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(host), "["), "]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
