package sshtun

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"xraygoui/internal/config"
)

// testSSHConfig parameterizes the in-process SSH server.
type testSSHConfig struct {
	user      string
	password  string
	publicKey []byte // raw authorized key (ssh.PublicKey.Marshal) when public key auth is tested
	dnsPort   int    // direct-tcpip requests for port 53 are mapped here
}

// testSSHServer is a minimal in-process SSH server: password/public key auth,
// direct-tcpip forwarding (the dynamic forwarding of `ssh -D`) and replies to
// the global requests (the keepalive ping of the engine).
type testSSHServer struct {
	addr     string
	signer   ssh.Signer
	cfg      testSSHConfig
	ln       net.Listener
	mu       sync.Mutex
	targets  []string
	channels int
}

func newTestSSHServer(t *testing.T, cfg testSSHConfig) *testSSHServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &testSSHServer{addr: ln.Addr().String(), signer: signer, cfg: cfg, ln: ln}
	go s.serve()
	return s
}

func (s *testSSHServer) serve() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handleConn(c)
	}
}

func (s *testSSHServer) handleConn(c net.Conn) {
	defer c.Close()
	scfg := &ssh.ServerConfig{}
	if s.cfg.password != "" {
		scfg.PasswordCallback = func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == s.cfg.user && string(pass) == s.cfg.password {
				return nil, nil
			}
			return nil, errors.New("bad password")
		}
	}
	if s.cfg.publicKey != nil {
		scfg.PublicKeyCallback = func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == s.cfg.user && bytes.Equal(key.Marshal(), s.cfg.publicKey) {
				return nil, nil
			}
			return nil, errors.New("unknown key")
		}
	}
	scfg.AddHostKey(s.signer)
	conn, chans, reqs, err := ssh.NewServerConn(c, scfg)
	if err != nil {
		return
	}
	defer conn.Close()
	go func() {
		for req := range reqs {
			if req.WantReply {
				_ = req.Reply(true, nil)
			}
		}
	}()
	for newCh := range chans {
		if newCh.ChannelType() != "direct-tcpip" {
			_ = newCh.Reject(ssh.UnknownChannelType, "only direct-tcpip is served")
			continue
		}
		var payload struct {
			DestAddr   string
			DestPort   uint32
			OriginAddr string
			OriginPort uint32
		}
		if err := ssh.Unmarshal(newCh.ExtraData(), &payload); err != nil {
			_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}
		go s.forward(newCh, payload.DestAddr, payload.DestPort)
	}
}

// forward dials the requested target and pipes the channel into it.
func (s *testSSHServer) forward(newCh ssh.NewChannel, host string, port uint32) {
	target := net.JoinHostPort(host, strconv.Itoa(int(port)))
	s.mu.Lock()
	s.targets = append(s.targets, target)
	s.channels++
	s.mu.Unlock()
	if port == 53 && s.cfg.dnsPort > 0 {
		target = net.JoinHostPort("127.0.0.1", strconv.Itoa(s.cfg.dnsPort))
	}
	remote, err := net.DialTimeout("tcp", target, 3*time.Second)
	if err != nil {
		_ = newCh.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, chReqs, err := newCh.Accept()
	if err != nil {
		_ = remote.Close()
		return
	}
	go ssh.DiscardRequests(chReqs)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(remote, ch); closeWrite(remote) }()
	go func() { defer wg.Done(); _, _ = io.Copy(ch, remote); _ = ch.CloseWrite() }()
	wg.Wait()
	_ = ch.Close()
	_ = remote.Close()
}

// recordedTargets returns the direct-tcpip targets the server was asked for.
func (s *testSSHServer) recordedTargets() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.targets...)
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

// startEngine builds the SSH profile of the test server and starts the engine.
func startEngine(t *testing.T, s *testSSHServer, mutate func(*config.OutboundSpec)) *Engine {
	t.Helper()
	host, portStr, err := net.SplitHostPort(s.addr)
	if err != nil {
		t.Fatalf("server addr: %v", err)
	}
	port, _ := strconv.Atoi(portStr)
	spec := config.OutboundSpec{
		Protocol:    "ssh",
		Address:     host,
		Port:        port,
		SshUser:     s.cfg.user,
		SshPassword: s.cfg.password,
	}
	if mutate != nil {
		mutate(&spec)
	}
	e, err := Start(spec, 0, "")
	if err != nil {
		t.Fatalf("start engine: %v", err)
	}
	t.Cleanup(e.Stop)
	if e.Port() == 0 {
		t.Fatal("Port() = 0, want the bound SOCKS5 port")
	}
	return e
}

// socksRequest performs the SOCKS5 greeting, sends the request and returns the
// control connection, the reply code and the bound host/port of the reply.
func socksRequest(t *testing.T, proxyPort int, req []byte) (net.Conn, byte, string, int) {
	t.Helper()
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(proxyPort)), 3*time.Second)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		t.Fatalf("greeting: %v", err)
	}
	method := make([]byte, 2)
	if _, err := io.ReadFull(c, method); err != nil {
		t.Fatalf("method reply: %v", err)
	}
	if method[0] != 5 || method[1] != 0 {
		t.Fatalf("method reply = %v", method)
	}
	if _, err := c.Write(req); err != nil {
		t.Fatalf("request: %v", err)
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(c, head); err != nil {
		t.Fatalf("reply: %v", err)
	}
	if head[0] != 5 {
		t.Fatalf("reply version = %d", head[0])
	}
	var host string
	switch head[3] {
	case 1:
		b := make([]byte, 4)
		_, _ = io.ReadFull(c, b)
		host = net.IP(b).String()
	case 3:
		l := make([]byte, 1)
		_, _ = io.ReadFull(c, l)
		b := make([]byte, int(l[0]))
		_, _ = io.ReadFull(c, b)
		host = string(b)
	case 4:
		b := make([]byte, 16)
		_, _ = io.ReadFull(c, b)
		host = net.IP(b).String()
	}
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(c, portBuf); err != nil {
		t.Fatalf("reply port: %v", err)
	}
	return c, head[1], host, int(binary.BigEndian.Uint16(portBuf))
}

// connectRequest builds a SOCKS5 CONNECT request with a domain target (ATYP 3).
func connectRequest(host string, port int) []byte {
	req := []byte{5, 1, 0, 3, byte(len(host))}
	req = append(req, host...)
	return append(req, byte(port>>8), byte(port))
}

// echoTCPServer echoes the bytes back to the client.
func echoTCPServer(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listener: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// startFakeDNS accepts DNS-over-TCP messages (2-byte length prefix) and
// echoes the payload back.
func startFakeDNS(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("dns listener: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				for {
					lenBuf := make([]byte, 2)
					if _, err := io.ReadFull(c, lenBuf); err != nil {
						return
					}
					msg := make([]byte, binary.BigEndian.Uint16(lenBuf))
					if _, err := io.ReadFull(c, msg); err != nil {
						return
					}
					if _, err := c.Write(append(lenBuf, msg...)); err != nil {
						return
					}
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestEngineSocksConnect(t *testing.T) {
	echoPort := echoTCPServer(t)
	srv := newTestSSHServer(t, testSSHConfig{user: "alice", password: "s3cret"})
	e := startEngine(t, srv, nil)

	// A domain target: the SSH server resolves it (like `ssh -D`).
	c, code, _, _ := socksRequest(t, e.Port(), connectRequest("localhost", echoPort))
	if code != 0 {
		t.Fatalf("CONNECT reply code = %d, want 0", code)
	}
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := make([]byte, 4)
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(got) != "ping" {
		t.Errorf("echo = %q, want ping", got)
	}
	want := "localhost:" + strconv.Itoa(echoPort)
	if targets := srv.recordedTargets(); len(targets) != 1 || targets[0] != want {
		t.Errorf("direct-tcpip targets = %v, want [%s]", targets, want)
	}
}

func TestEngineSocksUDPDNSOverTCP(t *testing.T) {
	dnsPort := startFakeDNS(t)
	srv := newTestSSHServer(t, testSSHConfig{user: "alice", password: "s3cret", dnsPort: dnsPort})
	e := startEngine(t, srv, nil)

	c, code, relayHost, relayPort := socksRequest(t, e.Port(), []byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	if code != 0 {
		t.Fatalf("UDP ASSOCIATE reply code = %d, want 0", code)
	}
	_ = c // the association lives as long as this control connection
	uc, err := net.Dial("udp", net.JoinHostPort(relayHost, strconv.Itoa(relayPort)))
	if err != nil {
		t.Fatalf("dial relay: %v", err)
	}
	defer uc.Close()
	_ = uc.SetDeadline(time.Now().Add(10 * time.Second))
	query := []byte{0x12, 0x34, 0x01, 0x00, 0x00, 0x01}
	packet := append([]byte{0, 0, 0, 1, 127, 0, 0, 1, 0, 53}, query...)
	if _, err := uc.Write(packet); err != nil {
		t.Fatalf("write datagram: %v", err)
	}
	buf := make([]byte, 2048)
	n, err := uc.Read(buf)
	if err != nil {
		t.Fatalf("read datagram: %v", err)
	}
	// Reply header: RSV FRAG ATYP=1 127.0.0.1 53, then the DNS answer.
	wantHeader := []byte{0, 0, 0, 1, 127, 0, 0, 1, 0, 53}
	if n < len(wantHeader) || !bytes.Equal(buf[:len(wantHeader)], wantHeader) {
		t.Fatalf("reply header = %v, want %v", buf[:min(n, len(wantHeader))], wantHeader)
	}
	if got := buf[len(wantHeader):n]; !bytes.Equal(got, query) {
		t.Errorf("DNS answer = %v, want the echoed query %v", got, query)
	}
	if targets := srv.recordedTargets(); len(targets) == 0 || targets[0] != "127.0.0.1:53" {
		t.Errorf("direct-tcpip targets = %v, want 127.0.0.1:53", targets)
	}
}

func TestEngineUDPNonDNSPortRefused(t *testing.T) {
	srv := newTestSSHServer(t, testSSHConfig{user: "alice", password: "s3cret"})
	e := startEngine(t, srv, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := e.DialContext(ctx, "udp", "8.8.8.8:443"); err == nil {
		t.Fatal("expected an error for a non-DNS UDP target")
	}
}

func TestEngineWrongPassword(t *testing.T) {
	srv := newTestSSHServer(t, testSSHConfig{user: "alice", password: "s3cret"})
	spec := config.OutboundSpec{
		Protocol:    "ssh",
		Address:     "127.0.0.1",
		Port:        portOf(t, srv.addr),
		SshUser:     "alice",
		SshPassword: "wrong",
	}
	if _, err := Start(spec, 0, ""); err == nil {
		t.Fatal("expected an authentication error")
	}
}

func TestEngineHostKeyPin(t *testing.T) {
	srv := newTestSSHServer(t, testSSHConfig{user: "alice", password: "s3cret"})
	pub := srv.signer.PublicKey()
	for _, pin := range []string{ssh.FingerprintSHA256(pub), "MD5:" + ssh.FingerprintLegacyMD5(pub)} {
		pin := pin
		t.Run(pin[:6], func(t *testing.T) {
			startEngine(t, srv, func(o *config.OutboundSpec) { o.SshHostKey = pin })
		})
	}
	// A pin of another key must be rejected.
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	other, err := ssh.NewSignerFromKey(otherPriv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	spec := config.OutboundSpec{
		Protocol:    "ssh",
		Address:     "127.0.0.1",
		Port:        portOf(t, srv.addr),
		SshUser:     "alice",
		SshPassword: "s3cret",
		SshHostKey:  ssh.FingerprintSHA256(other.PublicKey()),
	}
	if _, err := Start(spec, 0, ""); err == nil {
		t.Fatal("expected the host key pin mismatch to fail the handshake")
	}
}

func TestEnginePrivateKeyAuth(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, "xrayGOUI test", []byte("key-pass"))
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	keyPEM := string(pem.EncodeToMemory(block))
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	srv := newTestSSHServer(t, testSSHConfig{user: "alice", publicKey: signer.PublicKey().Marshal()})
	e := startEngine(t, srv, func(o *config.OutboundSpec) {
		o.SshPassword = ""
		o.SshPrivateKey = keyPEM
		o.SshPrivateKeyPassphrase = "key-pass"
	})
	echoPort := echoTCPServer(t)
	c, code, _, _ := socksRequest(t, e.Port(), connectRequest("127.0.0.1", echoPort))
	if code != 0 {
		t.Fatalf("CONNECT reply code = %d, want 0", code)
	}
	if _, err := c.Write([]byte("key")); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := make([]byte, 3)
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(got) != "key" {
		t.Errorf("echo = %q, want key", got)
	}
	// Without the passphrase the key cannot be used.
	spec := config.OutboundSpec{
		Protocol:      "ssh",
		Address:       "127.0.0.1",
		Port:          portOf(t, srv.addr),
		SshUser:       "alice",
		SshPrivateKey: keyPEM,
	}
	if _, err := Start(spec, 0, ""); err == nil {
		t.Fatal("expected an error for a protected key without a passphrase")
	}
}

func TestEngineReconnectsAfterDrop(t *testing.T) {
	echoPort := echoTCPServer(t)
	srv := newTestSSHServer(t, testSSHConfig{user: "alice", password: "s3cret"})
	e := startEngine(t, srv, nil)

	// Drop the SSH connection the way the keepalive ping does: the next dial
	// must open a fresh connection instead of failing.
	e.mu.Lock()
	client := e.client
	e.mu.Unlock()
	if client == nil {
		t.Fatal("the engine has no SSH client after Start")
	}
	e.dropClient(client, errors.New("test drop"))

	c, code, _, _ := socksRequest(t, e.Port(), connectRequest("127.0.0.1", echoPort))
	if code != 0 {
		t.Fatalf("CONNECT reply code = %d, want 0", code)
	}
	if _, err := c.Write([]byte("again")); err != nil {
		t.Fatalf("write: %v", err)
	}
	got := make([]byte, 5)
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(got) != "again" {
		t.Errorf("echo = %q, want again", got)
	}
}

func TestCheck(t *testing.T) {
	srv := newTestSSHServer(t, testSSHConfig{user: "alice", password: "s3cret"})
	spec := config.OutboundSpec{
		Protocol:    "ssh",
		Address:     "127.0.0.1",
		Port:        portOf(t, srv.addr),
		SshUser:     "alice",
		SshPassword: "s3cret",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Check(ctx, spec); err != nil {
		t.Fatalf("Check: %v", err)
	}
	spec.SshPassword = "wrong"
	if err := Check(ctx, spec); err == nil {
		t.Fatal("expected an authentication error")
	}
	spec.Protocol = "vless"
	if _, err := Start(spec, 0, ""); err == nil {
		t.Fatal("expected an error for a non-SSH profile")
	}
}

// portOf returns the port of a host:port address.
func portOf(t *testing.T, addr string) int {
	t.Helper()
	_, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split %q: %v", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("port of %q: %v", addr, err)
	}
	return port
}

// ensure fmt stays used when the assertions above are edited.
var _ = fmt.Sprintf
