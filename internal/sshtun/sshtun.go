// Package sshtun dials an SSH server in-process (golang.org/x/crypto/ssh,
// like `ssh -D`) and exposes the dynamic port forwarding as a loopback SOCKS5
// proxy. Xray chains through this proxy for "ssh" profiles, so the routing
// rules, statistics and the mixed port keep working unchanged.
package sshtun

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"xraygoui/internal/config"
	"xraygoui/internal/socks5"
)

const (
	// dialTimeout bounds the TCP connect plus the SSH handshake.
	dialTimeout = 15 * time.Second
	// keepaliveInterval is how often the tunnel pings the server; a failed
	// ping drops the connection and the next dial reconnects.
	keepaliveInterval = 30 * time.Second
	// defaultPort is the SSH port used when the profile has none.
	defaultPort = 22
)

// Engine is a running SSH tunnel with its local SOCKS5 listener.
type Engine struct {
	spec config.OutboundSpec
	cfg  *ssh.ClientConfig

	sock *socks5.Server
	port int

	mu     sync.Mutex
	client *ssh.Client
	closed bool
	stopCh chan struct{}

	logMu   sync.Mutex
	logFile *os.File
}

// Start connects to the SSH server of the profile and listens with SOCKS5 on
// 127.0.0.1:port. logPath receives the tunnel diagnostics (may be empty).
func Start(o config.OutboundSpec, port int, logPath string) (*Engine, error) {
	if o.Protocol != "ssh" {
		return nil, fmt.Errorf("профиль не является SSH")
	}
	cfg, err := clientConfig(o)
	if err != nil {
		return nil, err
	}
	e := &Engine{spec: o, cfg: cfg, port: port, stopCh: make(chan struct{})}
	if logPath != "" {
		if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			e.logFile = f
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	client, err := dial(ctx, o, cfg)
	cancel()
	if err != nil {
		e.closeLog()
		return nil, fmt.Errorf("не удалось подключиться к SSH-серверу %s: %w", serverAddr(o), err)
	}
	e.client = client
	e.logf("ssh: подключено к %s как %s", serverAddr(o), o.SshUser)
	sock, err := socks5.Listen(port, e, e.logf)
	if err != nil {
		_ = client.Close()
		e.closeLog()
		return nil, fmt.Errorf("не удалось занять локальный порт %d: %w", port, err)
	}
	e.sock = sock
	e.port = sock.Port()
	go e.keepalive(client)
	return e, nil
}

// Port returns the local SOCKS5 port of the engine.
func (e *Engine) Port() int { return e.port }

// Stop closes the SOCKS5 listener and the SSH connection.
func (e *Engine) Stop() {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.closed = true
	client := e.client
	e.client = nil
	close(e.stopCh)
	e.mu.Unlock()
	if e.sock != nil {
		e.sock.Stop()
	}
	if client != nil {
		_ = client.Close()
	}
	e.logf("ssh: туннель остановлен")
	e.closeLog()
}

// keepalive pings the server and drops the connection when it stops
// answering, so that the next dial opens a fresh SSH connection.
func (e *Engine) keepalive(client *ssh.Client) {
	t := time.NewTicker(keepaliveInterval)
	defer t.Stop()
	for {
		select {
		case <-e.stopCh:
			return
		case <-t.C:
			done := make(chan error, 1)
			go func() {
				_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					e.dropClient(client, err)
					return
				}
			case <-time.After(keepaliveInterval):
				e.dropClient(client, errors.New("нет ответа на keepalive"))
				return
			case <-e.stopCh:
				return
			}
		}
	}
}

// dropClient forgets the given client (closing it) so that the next dial
// opens a fresh SSH connection.
func (e *Engine) dropClient(client *ssh.Client, err error) {
	e.mu.Lock()
	if e.client == client {
		e.client = nil
	}
	e.mu.Unlock()
	_ = client.Close()
	e.logf("ssh: соединение закрыто (%v), следующее подключение переподключится", err)
}

// getClient returns the live SSH client or dials a new one (lazy reconnect
// after a dropped connection).
func (e *Engine) getClient(ctx context.Context) (*ssh.Client, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errors.New("SSH-туннель остановлен")
	}
	if e.client != nil {
		return e.client, nil
	}
	client, err := dial(ctx, e.spec, e.cfg)
	if err != nil {
		return nil, err
	}
	e.client = client
	e.logf("ssh: подключено к %s как %s", serverAddr(e.spec), e.spec.SshUser)
	go e.keepalive(client)
	return client, nil
}

// DialContext opens the outbound connection through the SSH server: a "tcp"
// target becomes a direct-tcpip channel (the server resolves the host name,
// like `ssh -D`) and "udp" is served for port 53 only, as DNS-over-TCP (see
// dialDNS) — the SSH protocol has no UDP forwarding.
func (e *Engine) DialContext(ctx context.Context, network, target string) (net.Conn, error) {
	switch network {
	case "tcp", "tcp4", "tcp6":
		return e.dialTCP(ctx, target)
	case "udp", "udp4", "udp6":
		return e.dialDNS(ctx, target)
	}
	return nil, fmt.Errorf("сеть %s не поддерживается через SSH-туннель", network)
}

// dialTCP opens a direct-tcpip channel to the target. A dead SSH connection
// is replaced with a fresh one and the dial is retried once; a channel the
// server refused means the connection is fine, so the error is returned
// as-is.
func (e *Engine) dialTCP(ctx context.Context, target string) (net.Conn, error) {
	client, err := e.getClient(ctx)
	if err != nil {
		return nil, err
	}
	conn, err := client.DialContext(ctx, "tcp", target)
	if err == nil {
		return conn, nil
	}
	var openErr *ssh.OpenChannelError
	if errors.As(err, &openErr) || ctx.Err() != nil {
		return nil, err
	}
	e.dropClient(client, err)
	client, err = e.getClient(ctx)
	if err != nil {
		return nil, err
	}
	return client.DialContext(ctx, "tcp", target)
}

// dialDNS serves a SOCKS5 UDP association of port 53 over TCP DNS: the SSH
// protocol has no UDP forwarding, so the resolver queries are sent as
// DNS-over-TCP messages (RFC 1035 §4.2.2). Any other UDP target is refused.
func (e *Engine) dialDNS(ctx context.Context, target string) (net.Conn, error) {
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		return nil, err
	}
	if portStr != "53" {
		return nil, fmt.Errorf("через SSH доступен только TCP: UDP %s:%s не проксируется (порт 53 идёт как DNS-over-TCP)", host, portStr)
	}
	conn, err := e.dialTCP(ctx, target)
	if err != nil {
		return nil, err
	}
	return &dnsTCPConn{Conn: conn}, nil
}

// dnsTCPConn wraps a TCP connection to a DNS server (each message is prefixed
// with its 2-byte length) into a datagram-like net.Conn for the SOCKS5 UDP
// relay: one Write is one query, one Read is one answer. The SSH channels do
// not support deadlines, so they are accepted and ignored.
type dnsTCPConn struct {
	net.Conn
	mu      sync.Mutex
	pending []byte
}

func (c *dnsTCPConn) Write(b []byte) (int, error) {
	if len(b) > 0xffff {
		return 0, fmt.Errorf("DNS-сообщение слишком велико: %d байт", len(b))
	}
	pkt := make([]byte, 2+len(b))
	binary.BigEndian.PutUint16(pkt, uint16(len(b)))
	copy(pkt[2:], b)
	if _, err := c.Conn.Write(pkt); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (c *dnsTCPConn) Read(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.pending) == 0 {
		lenBuf := make([]byte, 2)
		if _, err := io.ReadFull(c.Conn, lenBuf); err != nil {
			return 0, err
		}
		msg := make([]byte, int(binary.BigEndian.Uint16(lenBuf)))
		if _, err := io.ReadFull(c.Conn, msg); err != nil {
			return 0, err
		}
		c.pending = msg
	}
	n := copy(b, c.pending)
	c.pending = c.pending[n:]
	return n, nil
}

// CloseWrite half-closes the underlying channel.
func (c *dnsTCPConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

func (c *dnsTCPConn) SetDeadline(time.Time) error      { return nil }
func (c *dnsTCPConn) SetReadDeadline(time.Time) error  { return nil }
func (c *dnsTCPConn) SetWriteDeadline(time.Time) error { return nil }

// Check dials the server and authenticates (the SSH step of the profile
// connection test); the connection is closed immediately.
func Check(ctx context.Context, o config.OutboundSpec) error {
	cfg, err := clientConfig(o)
	if err != nil {
		return err
	}
	client, err := dial(ctx, o, cfg)
	if err != nil {
		return err
	}
	_ = client.Close()
	return nil
}

// clientConfig builds the SSH client configuration of the profile: the
// password (plus keyboard-interactive answers, which many servers offer
// instead of "password" auth), an optional private key, the host key
// verification and the handshake timeout.
func clientConfig(o config.OutboundSpec) (*ssh.ClientConfig, error) {
	user := strings.TrimSpace(o.SshUser)
	if user == "" {
		return nil, errors.New("не задан пользователь SSH")
	}
	var auth []ssh.AuthMethod
	if key := strings.TrimSpace(o.SshPrivateKey); key != "" {
		signer, err := parsePrivateKey(key, o.SshPrivateKeyPassphrase)
		if err != nil {
			return nil, err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if pw := o.SshPassword; pw != "" {
		auth = append(auth, ssh.Password(pw), ssh.KeyboardInteractive(keyboardAnswers(pw)))
	}
	if len(auth) == 0 {
		return nil, errors.New("не заданы учётные данные SSH: нужен пароль или приватный ключ")
	}
	hostKey, err := hostKeyCallback(o.SshHostKey)
	if err != nil {
		return nil, err
	}
	return &ssh.ClientConfig{
		User:            user,
		Auth:            auth,
		HostKeyCallback: hostKey,
		Timeout:         dialTimeout,
	}, nil
}

// parsePrivateKey parses an OpenSSH/PEM private key; a protected key needs
// the passphrase of the profile.
func parsePrivateKey(key, passphrase string) (ssh.Signer, error) {
	if passphrase == "" {
		signer, err := ssh.ParsePrivateKey([]byte(key))
		if err != nil {
			var missing *ssh.PassphraseMissingError
			if errors.As(err, &missing) {
				return nil, errors.New("приватный ключ SSH защищён паролем: укажите passphrase")
			}
			return nil, fmt.Errorf("некорректный приватный ключ SSH: %w", err)
		}
		return signer, nil
	}
	signer, err := ssh.ParsePrivateKeyWithPassphrase([]byte(key), []byte(passphrase))
	if err != nil {
		return nil, fmt.Errorf("не удалось расшифровать приватный ключ SSH: %w", err)
	}
	return signer, nil
}

// keyboardAnswers answers the keyboard-interactive prompts with the password.
func keyboardAnswers(password string) ssh.KeyboardInteractiveChallenge {
	return func(_, _ string, questions []string, _ []bool) ([]string, error) {
		answers := make([]string, len(questions))
		for i := range answers {
			answers[i] = password
		}
		return answers, nil
	}
}

// hostKeyCallback returns the host key verification of the profile: an empty
// pin accepts any key (like the first connection of an SSH client), a
// "SHA256:…", "MD5:…" or hex SHA-256 fingerprint restricts it to that key.
func hostKeyCallback(pin string) (ssh.HostKeyCallback, error) {
	pin = strings.TrimSpace(pin)
	if pin == "" {
		return ssh.InsecureIgnoreHostKey(), nil
	}
	if !config.ValidSshHostKey(pin) {
		return nil, fmt.Errorf("некорректный отпечаток ключа сервера SSH %q", pin)
	}
	wantSHA, wantMD5, wantHex := "", "", ""
	if rest, ok := cutPrefixFold(pin, "SHA256:"); ok {
		wantSHA = strings.TrimRight(rest, "=")
	} else if rest, ok := cutPrefixFold(pin, "MD5:"); ok {
		wantMD5 = strings.ToLower(rest)
	} else {
		wantHex = strings.ToLower(strings.NewReplacer(":", "", "-", "", " ", "").Replace(pin))
	}
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		switch {
		case wantSHA != "":
			got := strings.TrimPrefix(ssh.FingerprintSHA256(key), "SHA256:")
			if strings.TrimRight(got, "=") == wantSHA {
				return nil
			}
			return fmt.Errorf("отпечаток ключа сервера SHA256:%s не совпадает с заданным", got)
		case wantMD5 != "":
			got := strings.TrimPrefix(strings.ToLower(ssh.FingerprintLegacyMD5(key)), "md5:")
			if got == wantMD5 {
				return nil
			}
			return fmt.Errorf("отпечаток ключа сервера MD5:%s не совпадает с заданным", got)
		default:
			sum := sha256.Sum256(key.Marshal())
			got := hex.EncodeToString(sum[:])
			if got == wantHex {
				return nil
			}
			return fmt.Errorf("SHA-256 ключа сервера %s не совпадает с заданным %s", got, wantHex)
		}
	}, nil
}

// cutPrefixFold is strings.CutPrefix with a case-insensitive prefix.
func cutPrefixFold(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || !strings.EqualFold(s[:len(prefix)], prefix) {
		return s, false
	}
	return s[len(prefix):], true
}

// dial connects to the SSH server of the profile and authenticates.
func dial(ctx context.Context, o config.OutboundSpec, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	addr := serverAddr(o)
	d := net.Dialer{Timeout: dialTimeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

// serverAddr returns the host:port of the SSH server (port 22 by default).
func serverAddr(o config.OutboundSpec) string {
	port := o.Port
	if port <= 0 {
		port = defaultPort
	}
	return net.JoinHostPort(o.Address, strconv.Itoa(port))
}

// logf appends a line to the engine log (no-op when it was not opened).
func (e *Engine) logf(format string, args ...any) {
	e.logMu.Lock()
	defer e.logMu.Unlock()
	if e.logFile == nil {
		return
	}
	fmt.Fprintf(e.logFile, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// closeLog flushes and closes the engine log.
func (e *Engine) closeLog() {
	e.logMu.Lock()
	defer e.logMu.Unlock()
	if e.logFile != nil {
		_ = e.logFile.Close()
		e.logFile = nil
	}
}
