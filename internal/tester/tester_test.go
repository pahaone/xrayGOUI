package tester

import (
	"context"
	"net"
	"testing"
	"time"
)

// TestWaitProxyReadyAlreadyUp: an already-listening port is ready at once.
func TestWaitProxyReadyAlreadyUp(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := waitProxyReady(context.Background(), ln.Addr().String()); err != nil {
		t.Errorf("waitProxyReady on a live listener = %v, want nil", err)
	}
}

// TestWaitProxyReadyDelayedListener reproduces the restart race: the port
// appears only after a short delay, and waitProxyReady must tolerate it
// instead of failing with "connection refused".
func TestWaitProxyReadyDelayedListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close() // free the port; it will be "re-bound" after a delay

	go func() {
		time.Sleep(600 * time.Millisecond)
		ln2, err := net.Listen("tcp", addr)
		if err != nil {
			return
		}
		// Hold the listener just long enough for the check to connect.
		time.Sleep(3 * time.Second)
		ln2.Close()
	}()

	done := make(chan error, 1)
	go func() { done <- waitProxyReady(context.Background(), addr) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("waitProxyReady with a delayed listener = %v, want nil", err)
		}
	case <-time.After(proxyReadyTimeout + 2*time.Second):
		t.Fatal("waitProxyReady did not return in time")
	}
}

// TestWaitProxyReadyNoListener: with nothing listening the wait gives up
// with the last dial error (or the context error) instead of hanging.
func TestWaitProxyReadyNoListener(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	err := waitProxyReady(ctx, "127.0.0.1:1")
	if err == nil {
		t.Error("waitProxyReady with no listener = nil, want an error")
	}
}
