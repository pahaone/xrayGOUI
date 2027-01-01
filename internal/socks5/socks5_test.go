package socks5

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strconv"
	"testing"
	"time"
)

// directDialer dials the targets directly: the tests cover the SOCKS5 framing
// only, the tunnel is replaced with a plain dial.
type directDialer struct{}

func (directDialer) DialContext(ctx context.Context, network, target string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, target)
}

func startTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := Listen(0, directDialer{}, nil)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(s.Stop)
	if s.Port() == 0 {
		t.Fatal("Port() = 0, want the bound port")
	}
	return s
}

// readSocksReply reads a full reply (VER REP RSV ATYP ADDR PORT) and returns
// the code plus the bound host/port.
func readSocksReply(c net.Conn) (byte, string, int, error) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(c, head); err != nil {
		return 0, "", 0, err
	}
	if head[0] != 5 {
		return head[1], "", 0, fmt.Errorf("версия ответа SOCKS5: %d", head[0])
	}
	host, err := readSocksAddr(c, head[3])
	if err != nil {
		return head[1], "", 0, err
	}
	portBuf := make([]byte, 2)
	if _, err := io.ReadFull(c, portBuf); err != nil {
		return head[1], "", 0, err
	}
	return head[1], host, int(binary.BigEndian.Uint16(portBuf)), nil
}

// socksHandshake performs the greeting and sends the request, returning the
// connection, the reply code and the bound address of the reply.
func socksHandshake(t *testing.T, port int, req []byte) (net.Conn, byte, string, int) {
	t.Helper()
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 3*time.Second)
	if err != nil {
		t.Fatalf("dial proxy: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		t.Fatalf("greeting: %v", err)
	}
	method := make([]byte, 2)
	if _, err := io.ReadFull(c, method); err != nil {
		t.Fatalf("method reply: %v", err)
	}
	if method[0] != 5 || method[1] != 0 {
		t.Fatalf("method reply = %v, want [5 0]", method)
	}
	if _, err := c.Write(req); err != nil {
		t.Fatalf("request: %v", err)
	}
	code, host, boundPort, err := readSocksReply(c)
	if err != nil {
		t.Fatalf("reply: %v", err)
	}
	return c, code, host, boundPort
}

// echoTCPServer accepts one connection at a time and echoes the bytes back.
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

func TestSocksConnectRelaysTCP(t *testing.T) {
	echoPort := echoTCPServer(t)
	s := startTestServer(t)
	req := []byte{5, 1, 0, 1, 127, 0, 0, 1, byte(echoPort >> 8), byte(echoPort)}
	c, code, _, _ := socksHandshake(t, s.Port(), req)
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
}

func TestSocksConnectRejectsUnsupportedCommand(t *testing.T) {
	s := startTestServer(t)
	req := []byte{5, 2, 0, 1, 127, 0, 0, 1, 0, 80} // BIND is not supported
	if _, code, _, _ := socksHandshake(t, s.Port(), req); code != 7 {
		t.Errorf("reply code = %d, want 7 (command not supported)", code)
	}
}

func TestSocksUDPAssociate(t *testing.T) {
	echo, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("udp echo: %v", err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := echo.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = echo.WriteToUDP(buf[:n], from)
		}
	}()
	echoPort := echo.LocalAddr().(*net.UDPAddr).Port

	s := startTestServer(t)
	c, code, relayHost, relayPort := socksHandshake(t, s.Port(), []byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0})
	if code != 0 {
		t.Fatalf("UDP ASSOCIATE reply code = %d, want 0", code)
	}
	if relayPort == 0 {
		t.Fatalf("relay address = %s:%d, want the bound UDP port", relayHost, relayPort)
	}
	uc, err := net.Dial("udp", net.JoinHostPort(relayHost, strconv.Itoa(relayPort)))
	if err != nil {
		t.Fatalf("dial relay: %v", err)
	}
	defer uc.Close()
	_ = uc.SetDeadline(time.Now().Add(5 * time.Second))
	// The relay must stay alive: it ends with the TCP control connection.
	_ = c
	packet := append(socksUDPHeader("127.0.0.1", echoPort), []byte("hello")...)
	if _, err := uc.Write(packet); err != nil {
		t.Fatalf("write datagram: %v", err)
	}
	buf := make([]byte, 2048)
	n, err := uc.Read(buf)
	if err != nil {
		t.Fatalf("read datagram: %v", err)
	}
	host, off, err := parseSocksUDPAddr(buf[3:n])
	if err != nil {
		t.Fatalf("parse reply header: %v", err)
	}
	gotPort := int(binary.BigEndian.Uint16(buf[3+off : 3+off+2]))
	if host != "127.0.0.1" || gotPort != echoPort {
		t.Errorf("reply source = %s:%d, want 127.0.0.1:%d", host, gotPort, echoPort)
	}
	if got := string(buf[3+off+2 : n]); got != "hello" {
		t.Errorf("reply payload = %q, want hello", got)
	}
}
