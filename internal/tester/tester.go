// Package tester implements connection checking for an xrayGOUI profile:
// server name resolution, TCP connection, TLS handshake and a control
// HTTP request via the proxy (or directly).
package tester

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"xraygoui/internal/config"
)

const (
	// testURL is an endpoint that responds with code 204 and generates almost no traffic.
	testURL = "http://www.gstatic.com/generate_204"

	dialTimeout    = 5 * time.Second
	requestTimeout = 10 * time.Second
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
		res.Steps = append(res.Steps, checkTCP(ctx, o))
		if o.Security == "tls" || o.Security == "reality" {
			res.Steps = append(res.Steps, checkTLS(ctx, o))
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
	d := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: dialTimeout},
		Config: &tls.Config{
			ServerName: serverName,
			// REALITY disguises the connection as someone else's site,
			// so we skip certificate verification.
			InsecureSkipVerify: o.AllowInsecure || o.Security == "reality",
		},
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

// checkViaProxy sends a control request via the Xray mixed port.
func checkViaProxy(ctx context.Context, px ProxyInfo) StepResult {
	addr := fmt.Sprintf("%s:%d", px.Listen, px.Port)
	step := StepResult{
		Name: "Запрос через прокси " + addr,
		Key:  "viaProxy",
		Args: map[string]string{"addr": addr},
	}
	proxyURL := &url.URL{Scheme: "http", Host: net.JoinHostPort(px.Listen, strconv.Itoa(px.Port))}
	if px.User != "" {
		proxyURL.User = url.UserPassword(px.User, px.Pass)
	}
	tr := &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	return doTestRequest(ctx, step, tr)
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
