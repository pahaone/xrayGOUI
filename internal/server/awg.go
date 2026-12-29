package server

import (
	"fmt"
	"path/filepath"
	"sync"

	"xraygoui/internal/awg"
	"xraygoui/internal/config"
)

// This file manages the lifecycle of the in-process AmneziaWG tunnel engine.
// The engine must run before Xray starts with an "amneziawg" profile (the
// generated config chains through its local SOCKS5 port) and is stopped
// whenever Xray stops or switches to another profile.

// awgState holds the running tunnel engine and the profile it serves.
type awgState struct {
	mu      sync.Mutex
	engine  *awg.Engine
	profile string
}

// startAwgFor ensures the AmneziaWG engine runs for the given profile. It is
// a no-op for other protocols (a running engine of another profile is
// stopped). The profile must be saved already (the SOCKS5 port is cached in
// its folder by SaveProfile).
func (s *Server) startAwgFor(name string, ob map[string]any) error {
	s.awg.mu.Lock()
	defer s.awg.mu.Unlock()
	if config.OutboundProtocol(ob) != "amneziawg" {
		s.awg.stopLocked()
		return nil
	}
	if s.awg.engine != nil && s.awg.profile == name {
		return nil // already running for this profile
	}
	s.awg.stopLocked()
	port, err := s.store.ProfileAwgPort(name)
	if err != nil {
		return fmt.Errorf("AWG-порт профиля не выделен: %w", err)
	}
	spec := config.SpecFromXray(ob)
	engine, err := awg.Start(spec, port, filepath.Join(s.store.ProfileDir(name), "awg.log"))
	if err != nil {
		return err
	}
	s.awg.engine = engine
	s.awg.profile = name
	return nil
}

// StopAwg shuts the tunnel engine down; main calls it on application exit.
func (s *Server) StopAwg() { s.stopAwg() }

// stopAwg shuts the tunnel engine down (no-op when nothing runs).
func (s *Server) stopAwg() {
	s.awg.mu.Lock()
	defer s.awg.mu.Unlock()
	s.awg.stopLocked()
}

// stopAwgFor stops the engine only when it serves the given profile.
func (s *Server) stopAwgFor(name string) {
	s.awg.mu.Lock()
	defer s.awg.mu.Unlock()
	if s.awg.profile == name {
		s.awg.stopLocked()
	}
}

// resumeProfile brings a stopped profile back after an update flow: it
// starts the AmneziaWG engine when needed and then Xray itself.
func (s *Server) resumeProfile(name string) {
	if p, err := s.store.GetProfile(name); err == nil {
		if err := s.startAwgFor(name, p.Outbound); err != nil {
			return
		}
	}
	if err := s.runner.Start(name, s.store.ProfileConfigPath(name)); err != nil {
		s.stopAwgFor(name)
	}
}

func (a *awgState) stopLocked() {
	if a.engine != nil {
		a.engine.Stop()
		a.engine = nil
		a.profile = ""
	}
}
