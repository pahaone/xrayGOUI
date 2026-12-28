package runner

import (
	"testing"
	"time"
)

// TestStartWaitsForCleanup verifies that Start blocks until the startup
// orphan cleanup is signalled: an orphaned Xray may still hold the ports.
func TestStartWaitsForCleanup(t *testing.T) {
	r := New("definitely-missing-xray.exe")
	done := make(chan error, 1)
	go func() { done <- r.Start("p", "config.json") }()
	select {
	case <-done:
		t.Fatal("Start returned before CleanupDone was called")
	case <-time.After(150 * time.Millisecond):
	}
	r.CleanupDone()
	r.CleanupDone() // must be safe to call twice
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Start with a missing executable must fail")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Start did not proceed after CleanupDone")
	}
}

func TestParseXrayVersion(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			"real output",
			"Xray 26.11.9 (Xray, Penetrates Everything.) 676eaf6 (go1.27.3 windows/amd64)\nA unified platform for anti-censorship.\n",
			"26.11.9",
		},
		{
			"crlf line endings",
			"Xray 25.10.15 (Xray, Penetrates Everything.) abc1234 (go1.24.0 linux/amd64)\r\n",
			"25.10.15",
		},
		{
			"lowercase prefix",
			"xray 24.11.10 (Xray, Penetrates Everything.) Custom\n",
			"24.11.10",
		},
		{
			"empty output",
			"",
			"",
		},
		{
			"unexpected output",
			"some error happened\n",
			"",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseXrayVersion(tc.in); got != tc.want {
				t.Errorf("parseXrayVersion(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
