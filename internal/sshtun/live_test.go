package sshtun

import (
	"bufio"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"xraygoui/internal/config"
)

// TestLiveTunnel is a manual integration test: it reads an ssh:// link from
// the SSH_TEST_LINK environment variable (or a file path in SSH_TEST_LINK_FILE),
// starts the tunnel and fetches generate_204 through the local SOCKS5 port.
// Skipped when neither variable is set.
func TestLiveTunnel(t *testing.T) {
	link := os.Getenv("SSH_TEST_LINK")
	if path := os.Getenv("SSH_TEST_LINK_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read link file: %v", err)
		}
		link = string(data)
	}
	if link == "" {
		t.Skip("SSH_TEST_LINK not set")
	}
	_, ob, err := config.ParseShareLink(link)
	if err != nil {
		t.Fatalf("parse link: %v", err)
	}
	spec := config.SpecFromXray(ob)
	e, err := Start(spec, 0, "")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer e.Stop()

	c, code, _, _ := socksRequest(t, e.Port(), connectRequest("www.gstatic.com", 80))
	if code != 0 {
		t.Fatalf("CONNECT www.gstatic.com:80 failed with reply code %d", code)
	}
	_ = c.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err := io.WriteString(c, "GET /generate_204 HTTP/1.1\r\nHost: www.gstatic.com\r\nConnection: close\r\n\r\n"); err != nil {
		t.Fatalf("write request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %s", resp.Status)
	}
	t.Logf("live ssh tunnel OK, status %s", resp.Status)
}
