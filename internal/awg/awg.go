// Package awg runs an AmneziaWG tunnel in-process (amneziawg-go with a
// gVisor netstack TUN — no system adapter, no administrator rights) and
// exposes it as a local SOCKS5 proxy (TCP CONNECT + UDP ASSOCIATE). Xray
// chains through this proxy for "amneziawg" profiles, so the routing rules,
// statistics and the mixed port keep working unchanged.
package awg

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/amnezia-vpn/amneziawg-go/v3/conn"
	"github.com/amnezia-vpn/amneziawg-go/v3/device"
	"github.com/amnezia-vpn/amneziawg-go/v3/tun/netstack"

	"xraygoui/internal/config"
)

// Engine is a running AmneziaWG tunnel with its local SOCKS5 listener.
type Engine struct {
	mu      sync.Mutex
	dev     *device.Device
	tun     *netstack.Net
	ln      net.Listener
	port    int
	logFile *os.File
	closed  bool
}

// Start brings up the tunnel described by the profile spec and listens with
// SOCKS5 on 127.0.0.1:port. logPath receives the device log (may be empty).
func Start(o config.OutboundSpec, port int, logPath string) (*Engine, error) {
	if o.Protocol != "amneziawg" {
		return nil, fmt.Errorf("профиль не является AmneziaWG")
	}
	addrs, err := parseCIDRList(o.AwgAddress)
	if err != nil {
		return nil, fmt.Errorf("некорректный Address: %w", err)
	}
	dns, err := parseAddrList(o.AwgDNS)
	if err != nil {
		return nil, fmt.Errorf("некорректный DNS: %w", err)
	}
	mtu := o.AwgMTU
	if mtu == 0 {
		mtu = 1420
	}
	tdev, tnet, err := netstack.CreateNetTUN(addrs, dns, mtu)
	if err != nil {
		return nil, fmt.Errorf("не удалось создать TUN: %w", err)
	}
	e := &Engine{tun: tnet, port: port}
	logger := device.NewLogger(device.LogLevelError, "awg: ")
	if logPath != "" {
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			e.logFile = f
			logger = &device.Logger{
				Verbosef: func(format string, args ...any) {},
				Errorf: func(format string, args ...any) {
					fmt.Fprintf(f, format+"\n", args...)
				},
			}
		}
	}
	e.dev = device.NewDevice(tdev, conn.NewDefaultBind(), logger)
	// Resolve the endpoint with a public DNS fallback: the local router DNS
	// may refuse external names (the UAPI endpoint setter resolves the host
	// synchronously and fails on "no such host").
	if net.ParseIP(o.Address) == nil {
		if ip, err := resolveHost(o.Address); err == nil {
			o.Address = ip
		}
	}
	uapi, err := BuildUAPI(o)
	if err != nil {
		e.closeDevice()
		return nil, err
	}
	if err := e.dev.IpcSet(uapi); err != nil {
		e.closeDevice()
		return nil, fmt.Errorf("не удалось применить конфигурацию AmneziaWG: %w", err)
	}
	if err := e.dev.Up(); err != nil {
		e.closeDevice()
		return nil, fmt.Errorf("не удалось поднять AmneziaWG: %w", err)
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		e.closeDevice()
		return nil, fmt.Errorf("не удалось занять локальный порт %d: %w", port, err)
	}
	e.ln = ln
	go e.serve()
	return e, nil
}

// Port returns the local SOCKS5 port of the engine.
func (e *Engine) Port() int { return e.port }

// Stop shuts the SOCKS5 listener and the tunnel device down.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	e.closed = true
	if e.ln != nil {
		_ = e.ln.Close()
	}
	e.closeDevice()
}

// closeDevice releases the device, TUN and log file (Stop holds the lock;
// the Start error paths call it before the engine is published).
func (e *Engine) closeDevice() {
	if e.dev != nil {
		e.dev.Close()
		e.dev = nil
	}
	if e.tun != nil {
		// The netstack TUN is closed by Device.Close via its tun.Device.
		e.tun = nil
	}
	if e.logFile != nil {
		_ = e.logFile.Close()
		e.logFile = nil
	}
}

// serve accepts SOCKS5 clients until the listener is closed.
func (e *Engine) serve() {
	for {
		c, err := e.ln.Accept()
		if err != nil {
			return
		}
		go e.handleConn(c)
	}
}

// BuildUAPI renders the amneziawg-go UAPI configuration (the "wg setconf"
// text protocol with the AmneziaWG extensions) from an outbound spec. Keys
// are converted from base64 to hex; the numeric obfuscation values pass
// through as-is ("5", "50-130").
func BuildUAPI(o config.OutboundSpec) (string, error) {
	priv, err := awgKeyHex(o.AwgPrivateKey)
	if err != nil {
		return "", fmt.Errorf("некорректный PrivateKey: %w", err)
	}
	pub, err := awgKeyHex(o.AwgPublicKey)
	if err != nil {
		return "", fmt.Errorf("некорректный PublicKey: %w", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", priv)
	// Device-level AmneziaWG obfuscation parameters.
	for _, kv := range [][2]string{
		{"jc", o.AwgJc}, {"jmin", o.AwgJmin}, {"jmax", o.AwgJmax},
		{"s1", o.AwgS1}, {"s2", o.AwgS2}, {"s3", o.AwgS3}, {"s4", o.AwgS4},
		{"h1", o.AwgH1}, {"h2", o.AwgH2}, {"h3", o.AwgH3}, {"h4", o.AwgH4},
		{"i1", o.AwgI1}, {"i2", o.AwgI2}, {"i3", o.AwgI3}, {"i4", o.AwgI4}, {"i5", o.AwgI5},
		{"content_padding_addition", o.AwgContentPadding},
		{"rekey_after_time", o.AwgRekeyAfterTime},
		{"rekey_timeout", o.AwgRekeyTimeout},
		{"reject_after_time", o.AwgRejectAfterTime},
		{"keepalive_timeout", o.AwgKeepaliveTimeout},
		{"max_handshake_attempts", o.AwgMaxHandshakeAttempts},
	} {
		if v := strings.TrimSpace(kv[1]); v != "" {
			fmt.Fprintf(&b, "%s=%s\n", kv[0], v)
		}
	}
	if o.AwgHeaderProtectionKey != "" {
		hpk, err := awgKeyHex(o.AwgHeaderProtectionKey)
		if err != nil {
			return "", fmt.Errorf("некорректный HeaderProtectionKey: %w", err)
		}
		fmt.Fprintf(&b, "header_protection_key=%s\n", hpk)
	}
	for _, kv := range [][2]string{
		{"random_trailers", o.AwgRandomTrailers},
		{"disable_cookies", o.AwgDisableCookies},
	} {
		if v := awgBool(kv[1]); v != "" {
			fmt.Fprintf(&b, "%s=%s\n", kv[0], v)
		}
	}
	fmt.Fprintf(&b, "public_key=%s\n", pub)
	if o.AwgPresharedKey != "" {
		psk, err := awgKeyHex(o.AwgPresharedKey)
		if err != nil {
			return "", fmt.Errorf("некорректный PresharedKey: %w", err)
		}
		fmt.Fprintf(&b, "preshared_key=%s\n", psk)
	}
	fmt.Fprintf(&b, "endpoint=%s\n", net.JoinHostPort(o.Address, fmt.Sprint(o.Port)))
	allowed := o.AwgAllowedIPs
	if strings.TrimSpace(allowed) == "" {
		allowed = "0.0.0.0/0, ::/0"
	}
	for _, part := range strings.Split(allowed, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, err := netip.ParsePrefix(part); err != nil {
			return "", fmt.Errorf("некорректный AllowedIPs %q: %w", part, err)
		}
		fmt.Fprintf(&b, "allowed_ip=%s\n", part)
	}
	if v := strings.TrimSpace(o.AwgKeepalive); v != "" {
		fmt.Fprintf(&b, "persistent_keepalive_interval=%s\n", v)
	}
	return b.String(), nil
}

// resolveHost resolves a host name via the system resolver and, when that
// fails, via public DNS servers (some local routers refuse external queries).
func resolveHost(host string) (string, error) {
	if ips, err := net.LookupHost(host); err == nil && len(ips) > 0 {
		return ips[0], nil
	}
	for _, server := range []string{"8.8.8.8:53", "1.1.1.1:53"} {
		r := &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "udp", server)
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		ips, err := r.LookupHost(ctx, host)
		cancel()
		if err == nil && len(ips) > 0 {
			return ips[0], nil
		}
	}
	return "", fmt.Errorf("не удалось разрешить имя %q", host)
}

// awgKeyHex decodes a base64 32-byte key into the hex form UAPI expects.
func awgKeyHex(s string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return "", err
	}
	if len(raw) != 32 {
		return "", fmt.Errorf("ожидается 32-байтный ключ, получено %d байт", len(raw))
	}
	return hex.EncodeToString(raw), nil
}

// awgBool normalizes an on/off (true/false) INI toggle to the UAPI form;
// an empty value returns "" (the line is omitted).
func awgBool(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "on", "true", "1", "yes":
		return "true"
	case "off", "false", "0", "no":
		return "false"
	}
	return ""
}

// parseCIDRList parses a comma-separated CIDR list into host addresses
// (the netstack TUN takes the interface addresses without the mask).
func parseCIDRList(s string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(part)
		if err != nil {
			return nil, err
		}
		out = append(out, prefix.Addr())
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("пустой список адресов")
	}
	return out, nil
}

// parseAddrList parses a comma-separated list of plain IP addresses
// (the DNS servers of the interface).
func parseAddrList(s string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		addr, err := netip.ParseAddr(part)
		if err != nil {
			return nil, err
		}
		out = append(out, addr)
	}
	return out, nil
}
