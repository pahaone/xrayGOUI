package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"xraygoui/internal/config"
	"xraygoui/internal/tester"
)

// This file implements the persisted result of the last profile connection
// check ("📡 Проверить соединение"). The check runs automatically right after
// a profile (re)start and whenever the user triggers it manually; the result
// is stored in the profile folder (conncheck.json) and shown in the profile
// statistics tab (kept in a separate file so the stats.json snapshot of the
// traffic counters stays clean).

// connCheck is the persisted result of a connection check.
type connCheck struct {
	Profile   string              `json:"profile"`
	CheckedAt time.Time           `json:"checkedAt"`
	Success   bool                `json:"success"`
	Steps     []tester.StepResult `json:"steps"`
}

// connCheckPath returns the path of the persisted connection-check result.
func connCheckPath(store *config.Store, name string) string {
	return filepath.Join(store.ProfileDir(name), "conncheck.json")
}

// saveConnCheck persists the result of a connection check of a profile.
func saveConnCheck(store *config.Store, name string, res *tester.Result) {
	cc := connCheck{
		Profile:   name,
		CheckedAt: time.Now(),
		Success:   res.Success,
		Steps:     res.Steps,
	}
	data, err := json.MarshalIndent(cc, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(connCheckPath(store, name), data, 0o644)
}

// loadConnCheck reads the persisted connection-check result of a profile.
func loadConnCheck(store *config.Store, name string) (*connCheck, error) {
	data, err := os.ReadFile(connCheckPath(store, name))
	if err != nil {
		return nil, err
	}
	var cc connCheck
	if err := json.Unmarshal(data, &cc); err != nil {
		return nil, err
	}
	return &cc, nil
}

// proxyInfoFor builds the tester proxy info for a profile: testing via the
// proxy only makes sense while Xray runs with exactly this profile.
func (s *Server) proxyInfoFor(name string) (tester.ProxyInfo, error) {
	st, err := s.store.LoadSettings()
	if err != nil {
		return tester.ProxyInfo{}, err
	}
	return tester.ProxyInfo{
		Listen:  st.MixedListen,
		Port:    st.MixedPort,
		User:    st.MixedUser,
		Pass:    st.MixedPass,
		Running: s.runner.Status().Running && s.runner.CurrentProfile() == name,
	}, nil
}

// startConnCheck runs the profile connection check in the background right
// after a (re)start and persists the result for the statistics tab. The check
// waits for the mixed port to come up, so it must not block the start request.
// Overlapping checks are skipped: they would only race for the same file.
func (s *Server) startConnCheck(name string) {
	if !s.connCheckMu.TryLock() {
		return
	}
	go func() {
		defer s.connCheckMu.Unlock()
		s.runConnCheck(name)
	}()
}

// runConnCheck performs the connection check of a profile and stores its
// result. A profile that is currently running is checked via the proxy.
func (s *Server) runConnCheck(name string) {
	p, err := s.store.GetProfile(name)
	if err != nil {
		return
	}
	px, err := s.proxyInfoFor(name)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	saveConnCheck(s.store, name, tester.Run(ctx, p, px))
}
