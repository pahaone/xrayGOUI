package server

import (
	"fmt"
	"path/filepath"
	"sync"

	"xraygoui/internal/awg"
	"xraygoui/internal/config"
	"xraygoui/internal/sshtun"
)

// This file manages the lifecycle of the in-process tunnel engines
// (AmneziaWG and SSH). An engine must run before Xray starts with such a
// profile (the generated config chains through its local SOCKS5 port) and is
// stopped whenever Xray stops or switches to another profile.

// tunnelEngine is the common interface of the in-process tunnel engines.
type tunnelEngine interface {
	Port() int
	Stop()
}

// tunnelState holds the running tunnel engine and the profile it serves.
type tunnelState struct {
	mu      sync.Mutex
	engine  tunnelEngine
	proto   string
	profile string
}

// startTunnelFor ensures the tunnel engine runs for the given profile. It is
// a no-op for the protocols without an in-process engine (a running engine of
// another profile is stopped). The profile must be saved already (the SOCKS5
// port is cached in its folder by SaveProfile).
func (s *Server) startTunnelFor(name string, ob map[string]any) error {
	s.tunnel.mu.Lock()
	defer s.tunnel.mu.Unlock()
	proto := config.OutboundProtocol(ob)
	if proto != "amneziawg" && proto != "ssh" {
		s.tunnel.stopLocked()
		return nil
	}
	if s.tunnel.engine != nil && s.tunnel.profile == name && s.tunnel.proto == proto {
		return nil // already running for this profile
	}
	s.tunnel.stopLocked()
	spec := config.SpecFromXray(ob)
	dir := s.store.ProfileDir(name)
	var (
		engine tunnelEngine
		err    error
	)
	switch proto {
	case "amneziawg":
		port, perr := s.store.ProfileAwgPort(name)
		if perr != nil {
			return fmt.Errorf("AWG-порт профиля не выделен: %w", perr)
		}
		engine, err = awg.Start(spec, port, filepath.Join(dir, "awg.log"))
	case "ssh":
		port, perr := s.store.ProfileSshPort(name)
		if perr != nil {
			return fmt.Errorf("SSH-порт профиля не выделен: %w", perr)
		}
		engine, err = sshtun.Start(spec, port, filepath.Join(dir, "ssh.log"))
	}
	if err != nil {
		return err
	}
	s.tunnel.engine = engine
	s.tunnel.proto = proto
	s.tunnel.profile = name
	return nil
}

// StopTunnel shuts the tunnel engine down; main calls it on application exit.
func (s *Server) StopTunnel() { s.stopTunnel() }

// stopTunnel shuts the tunnel engine down (no-op when nothing runs).
func (s *Server) stopTunnel() {
	s.tunnel.mu.Lock()
	defer s.tunnel.mu.Unlock()
	s.tunnel.stopLocked()
}

// stopTunnelFor stops the engine only when it serves the given profile.
func (s *Server) stopTunnelFor(name string) {
	s.tunnel.mu.Lock()
	defer s.tunnel.mu.Unlock()
	if s.tunnel.profile == name {
		s.tunnel.stopLocked()
	}
}

// resumeProfile brings a stopped profile back after an update flow: it starts
// the in-process tunnel engine when needed and then Xray itself.
func (s *Server) resumeProfile(name string) {
	if p, err := s.store.GetProfile(name); err == nil {
		if err := s.startTunnelFor(name, p.Outbound); err != nil {
			return
		}
	}
	if err := s.runner.Start(name, s.store.ProfileConfigPath(name)); err != nil {
		s.stopTunnelFor(name)
	}
}

func (t *tunnelState) stopLocked() {
	if t.engine != nil {
		t.engine.Stop()
		t.engine = nil
		t.proto = ""
		t.profile = ""
	}
}
