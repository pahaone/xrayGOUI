package awg

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"xraygoui/internal/config"
)

// TestLiveTunnel is a manual integration test: it reads a vpn:// link from
// the AWG_TEST_LINK environment variable (or a file path in AWG_TEST_LINK_FILE),
// starts the tunnel and fetches generate_204 through the local SOCKS5 port.
// Skipped when the variable is not set.
func TestLiveTunnel(t *testing.T) {
	link := os.Getenv("AWG_TEST_LINK")
	if path := os.Getenv("AWG_TEST_LINK_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read link file: %v", err)
		}
		link = string(data)
	}
	if link == "" {
		t.Skip("AWG_TEST_LINK not set")
	}
	_, ob, err := config.ParseShareLink(link)
	if err != nil {
		t.Fatalf("parse link: %v", err)
	}
	spec := config.SpecFromXray(ob)
	// Pick a free local port.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	e, err := Start(spec, port, "")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer e.Stop()
	// Give the handshake a moment.
	time.Sleep(2 * time.Second)
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return socksDial(ctx, port, addr)
		},
	}
	client := &http.Client{Timeout: 20 * time.Second, Transport: tr}
	resp, err := client.Get("http://www.gstatic.com/generate_204")
	if err != nil {
		t.Fatalf("request via tunnel: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != 204 {
		t.Fatalf("status = %s", resp.Status)
	}
	fmt.Println("live tunnel OK, status", resp.Status)
}

// socksDial performs a SOCKS5 CONNECT handshake against 127.0.0.1:port.
func socksDial(ctx context.Context, port int, target string) (net.Conn, error) {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	host, portStr, err := net.SplitHostPort(target)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	var p int
	if _, err := fmt.Sscanf(portStr, "%d", &p); err != nil {
		_ = c.Close()
		return nil, err
	}
	if _, err := c.Write([]byte{5, 1, 0}); err != nil {
		_ = c.Close()
		return nil, err
	}
	reply := make([]byte, 2)
	if _, err := io.ReadFull(c, reply); err != nil || reply[1] != 0 {
		_ = c.Close()
		return nil, fmt.Errorf("socks greeting failed: %v %v", reply, err)
	}
	req := []byte{5, 1, 0, 3, byte(len(host))}
	req = append(req, host...)
	req = append(req, byte(p>>8), byte(p))
	if _, err := c.Write(req); err != nil {
		_ = c.Close()
		return nil, err
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(c, head); err != nil || head[1] != 0 {
		_ = c.Close()
		return nil, fmt.Errorf("socks connect failed: %v %v", head, err)
	}
	var skip int
	switch head[3] {
	case 1:
		skip = 4 + 2
	case 3:
		l := make([]byte, 1)
		if _, err := io.ReadFull(c, l); err != nil {
			_ = c.Close()
			return nil, err
		}
		skip = int(l[0]) + 2
	case 4:
		skip = 16 + 2
	}
	if _, err := io.ReadFull(c, make([]byte, skip)); err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}
