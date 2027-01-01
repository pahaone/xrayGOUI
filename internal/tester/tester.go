// Package tester implements connection checking for an xrayGOUI profile:
// server name resolution, TCP connection, TLS handshake and a control
// HTTP request via the proxy (or directly).
package tester

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"xraygoui/internal/config"
	"xraygoui/internal/sshtun"
)

const (
	// testURL is an endpoint that responds with code 204 and generates almost no traffic.
	testURL = "http://www.gstatic.com/generate_204"

	dialTimeout    = 5 * time.Second
	requestTimeout = 10 * time.Second

	// proxyReadyTimeout is how long checkViaProxy waits for the Xray mixed
	// port to accept connections. Saving a profile restarts a running Xray
	// asynchronously (process spawn + config load + port bind), so a check
	// issued right after a save would otherwise hit "connection refused".
	proxyReadyTimeout = 5 * time.Second

	proxyReadyRetry = 200 * time.Millisecond
)

// ProxyInfo holds the local proxy parameters (Xray mixed port).
type ProxyInfo struct {
	Listen  string
	Port    int
	User    string
	Pass    string
	Running bool // Xray is currently running with exactly the profile being tested
}

// StepResult is the result of a single check.
// Name and Detail hold Russian text for backward compatibility; Key, Args,
// DetailKey and DetailArgs let the web UI localize the step in any language.
type StepResult struct {
	Name       string            `json:"name"`
	Key        string            `json:"key,omitempty"`
	Args       map[string]string `json:"args,omitempty"`
	OK         bool              `json:"ok"`
	Skipped    bool              `json:"skipped,omitempty"`
	LatencyMs  int64             `json:"latencyMs,omitempty"`
	Detail     string            `json:"detail,omitempty"`
	DetailKey  string            `json:"detailKey,omitempty"`
	DetailArgs map[string]string `json:"detailArgs,omitempty"`
}

// Result is the full result of the profile connection check.
type Result struct {
	Profile string       `json:"profile"`
	Success bool         `json:"success"`
	Steps   []StepResult `json:"steps"`
}

// Run performs the sequence of connection checks for a profile.
func Run(ctx context.Context, p *config.Profile, px ProxyInfo) *Result {
	res := &Result{Profile: p.Name}
	o := config.SpecFromXray(p.Outbound)
	direct := o.Protocol == "" || o.Protocol == "direct"

	if direct {
		res.Steps = append(res.Steps, StepResult{
			Name:      "DNS",
			Key:       "dnsSkipped",
			Skipped:   true,
			Detail:    "прямое соединение, сервер не задан",
			DetailKey: "directNoServer",
		})
	} else {
		res.Steps = append(res.Steps, checkDNS(ctx, o.Address))
		if o.Protocol == "hysteria" {
			// Hysteria2 works over QUIC/UDP, so the TCP-based checks below
			// are not applicable; the real verification happens via the
			// running Xray (checkViaProxy).
			res.Steps = append(res.Steps, StepResult{
				Name:      "TCP/TLS-проверка пропущена",
				Key:       "tcpSkippedHy2",
				Skipped:   true,
				Detail:    "Hysteria2 использует QUIC/UDP, TCP-проверка неприменима",
				DetailKey: "tcpSkippedHy2",
			})
		} else if o.Protocol == "amneziawg" {
			// AmneziaWG is a UDP tunnel with obfuscated handshakes; a plain
			// TCP connect proves nothing. The real verification happens via
			// the running Xray chained through the tunnel (checkViaProxy).
			res.Steps = append(res.Steps, StepResult{
				Name:      "TCP/TLS-проверка пропущена",
				Key:       "tcpSkippedAwg",
				Skipped:   true,
				Detail:    "AmneziaWG использует UDP, TCP-проверка неприменима",
				DetailKey: "tcpSkippedAwg",
			})
		} else if o.Protocol == "ssh" {
			// SSH profiles are served by the in-process SSH engine: the check
			// dials the server and authenticates over SSH, which a plain TCP
			// connect cannot do.
			res.Steps = append(res.Steps, checkSSH(ctx, o))
		} else {
			res.Steps = append(res.Steps, checkTCP(ctx, o))
			if o.Security == "tls" || o.Security == "reality" {
				res.Steps = append(res.Steps, checkTLS(ctx, o))
			}
		}
	}

	if px.Running {
		res.Steps = append(res.Steps, checkViaProxy(ctx, px))
	} else {
		res.Steps = append(res.Steps, checkDirect(ctx))
	}

	res.Success = len(res.Steps) > 0
	for _, s := range res.Steps {
		if !s.Skipped && !s.OK {
			res.Success = false
			break
		}
	}
	return res
}

// checkDNS checks the resolution of the server domain name.
func checkDNS(ctx context.Context, address string) StepResult {
	step := StepResult{
		Name: "DNS " + address,
		Key:  "dns",
		Args: map[string]string{"address": address},
	}
	if net.ParseIP(address) != nil {
		step.Skipped = true
		step.Detail = "адрес уже является IP"
		step.DetailKey = "dnsIsIP"
		return step
	}
	start := time.Now()
	addrs, err := net.DefaultResolver.LookupHost(ctx, address)
	step.LatencyMs = msSince(start)
	if err != nil {
		step.Detail = err.Error()
		return step
	}
	step.OK = true
	step.Detail = strings.Join(addrs, ", ")
	return step
}

// checkTCP checks the TCP connection to the server.
func checkTCP(ctx context.Context, o config.OutboundSpec) StepResult {
	addr := net.JoinHostPort(o.Address, strconv.Itoa(o.Port))
	step := StepResult{
		Name: "TCP-подключение " + addr,
		Key:  "tcp",
		Args: map[string]string{"addr": addr},
	}
	start := time.Now()
	d := net.Dialer{Timeout: dialTimeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	step.LatencyMs = msSince(start)
	if err != nil {
		step.Detail = err.Error()
		return step
	}
	_ = conn.Close()
	step.OK = true
	return step
}

// checkTLS performs a TLS handshake with the server (for security tls/reality).
func checkTLS(ctx context.Context, o config.OutboundSpec) StepResult {
	serverName := o.ServerName
	if serverName == "" {
		serverName = o.Address
	}
	step := StepResult{
		Name: "TLS-handshake (" + o.Security + ")",
		Key:  "tls",
		Args: map[string]string{"security": o.Security},
	}
	cfg := &tls.Config{ServerName: serverName}
	switch {
	case o.Security == "reality":
		// REALITY disguises the connection as someone else's site,
		// so we skip certificate verification.
		cfg.InsecureSkipVerify = true
	case o.PinnedPeerCertSha256 != "":
		// The certificate is pinned (pinnedPeerCertSha256 replaced the
		// removed "allowInsecure"); verify the pin instead of the chain,
		// so self-signed certificates with a matching pin still pass.
		cfg.InsecureSkipVerify = true
		cfg.VerifyConnection = pinnedCertVerifier(o.PinnedPeerCertSha256)
	}
	d := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: dialTimeout},
		Config:    cfg,
	}
	start := time.Now()
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(o.Address, strconv.Itoa(o.Port)))
	step.LatencyMs = msSince(start)
	if err != nil {
		step.Detail = err.Error()
		return step
	}
	_ = conn.Close()
	step.OK = true
	return step
}

// pinnedCertVerifier returns a VerifyConnection callback that accepts the
// connection only when one of the peer certificates matches one of the pinned
// SHA256 fingerprints. The pin is a comma-separated list (as in
// tlsSettings.pinnedPeerCertSha256); separators (":" , "-" , spaces) and
// letter case are ignored.
func pinnedCertVerifier(pins string) func(tls.ConnectionState) error {
	want := map[string]bool{}
	for _, part := range strings.FieldsFunc(pins, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n'
	}) {
		part = strings.Map(func(r rune) rune {
			if r == ':' || r == '-' {
				return -1
			}
			return r
		}, part)
		if part != "" {
			want[strings.ToLower(part)] = true
		}
	}
	return func(cs tls.ConnectionState) error {
		for _, cert := range cs.PeerCertificates {
			sum := sha256.Sum256(cert.Raw)
			if want[strings.ToLower(hex.EncodeToString(sum[:]))] {
				return nil
			}
		}
		return fmt.Errorf("certificate does not match pinnedPeerCertSha256")
	}
}

// checkSSH dials the server and authenticates over SSH (the "ssh" profiles are
// served by the in-process SSH engine, so a plain TCP connect proves nothing).
func checkSSH(ctx context.Context, o config.OutboundSpec) StepResult {
	port := o.Port
	if port <= 0 {
		port = 22
	}
	addr := net.JoinHostPort(o.Address, strconv.Itoa(port))
	step := StepResult{
		Name: "SSH-подключение " + o.SshUser + "@" + addr,
		Key:  "ssh",
		Args: map[string]string{"user": o.SshUser, "addr": addr},
	}
	start := time.Now()
	err := sshtun.Check(ctx, o)
	step.LatencyMs = msSince(start)
	if err != nil {
		step.Detail = err.Error()
		return step
	}
	step.OK = true
	return step
}

// checkViaProxy sends a control request via the Xray mixed port.
func checkViaProxy(ctx context.Context, px ProxyInfo) StepResult {
	addr := fmt.Sprintf("%s:%d", px.Listen, px.Port)
	step := StepResult{
		Name: "Запрос через прокси " + addr,
		Key:  "viaProxy",
		Args: map[string]string{"addr": addr},
	}
	// Xray may still be restarting (the check is usually preceded by a
	// profile save, which restarts a running Xray asynchronously). Wait for
	// the port to accept connections before sending the request.
	if err := waitProxyReady(ctx, addr); err != nil {
		step.Detail = err.Error()
		return step
	}
	return doTestRequest(ctx, step, proxyTransport(px))
}

// proxyTransport builds an HTTP transport that routes requests through the
// Xray mixed port (HTTP CONNECT), with optional proxy authentication.
func proxyTransport(px ProxyInfo) *http.Transport {
	proxyURL := &url.URL{Scheme: "http", Host: net.JoinHostPort(px.Listen, strconv.Itoa(px.Port))}
	if px.User != "" {
		proxyURL.User = url.UserPassword(px.User, px.Pass)
	}
	return &http.Transport{Proxy: http.ProxyURL(proxyURL)}
}

// waitProxyReady waits until a TCP connection to the proxy can be
// established, polling every proxyReadyRetry until proxyReadyTimeout.
// It tolerates the window between "Xray process spawned" and "port bound",
// which happens after a profile save restarts a running Xray.
func waitProxyReady(ctx context.Context, addr string) error {
	deadline := time.Now().Add(proxyReadyTimeout)
	var lastErr error
	for {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !time.Now().Before(deadline) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(proxyReadyRetry):
		}
	}
}

// checkDirect sends a control request directly (without Xray).
func checkDirect(ctx context.Context) StepResult {
	step := StepResult{Name: "Запрос напрямую (Xray не запущен)", Key: "directRequest"}
	return doTestRequest(ctx, step, &http.Transport{})
}

// doTestRequest performs a GET to testURL using the given transport and records the result.
func doTestRequest(ctx context.Context, step StepResult, tr *http.Transport) StepResult {
	c := &http.Client{Timeout: requestTimeout, Transport: tr}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	if err != nil {
		step.Detail = err.Error()
		return step
	}
	start := time.Now()
	resp, err := c.Do(req)
	step.LatencyMs = msSince(start)
	if err != nil {
		step.Detail = err.Error()
		return step
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		step.Detail = "неожиданный ответ: " + resp.Status
		step.DetailKey = "unexpected"
		step.DetailArgs = map[string]string{"status": resp.Status}
		return step
	}
	step.OK = true
	return step
}

func msSince(t time.Time) int64 { return time.Since(t).Milliseconds() }
