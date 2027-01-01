package server

import (
	"log"
	"time"
)

// AutoStartProfile launches Xray with the given profile at application start
// — the profile that was running when the previous instance was shut down.
// It mirrors the manual start (handleStart) but only logs the outcome: there
// is no HTTP client to answer an error to.
func (s *Server) AutoStartProfile(name string) {
	p, err := s.store.GetProfile(name)
	if err != nil {
		log.Printf("xrayGOUI: failed to auto-start profile %q: %v", name, err)
		return
	}
	// The global routing rules may reference the proxy outbound, which a
	// direct profile does not have (same check as the manual start).
	if key := s.checkProxyRules(p.Outbound); key != "" {
		log.Printf("xrayGOUI: skipped auto-start of profile %q: %s", name, key)
		return
	}
	// Regenerate config.json to apply the current settings.
	if err := s.store.SaveProfile(p); err != nil {
		log.Printf("xrayGOUI: failed to auto-start profile %q: %v", name, err)
		return
	}
	// AmneziaWG and SSH profiles need the in-process tunnel engine before
	// Xray.
	if err := s.startTunnelFor(name, p.Outbound); err != nil {
		log.Printf("xrayGOUI: failed to auto-start profile %q: %v", name, err)
		return
	}
	if err := s.runner.Start(name, s.store.ProfileConfigPath(name)); err != nil {
		s.stopTunnelFor(name)
		log.Printf("xrayGOUI: failed to auto-start profile %q: %v", name, err)
		return
	}
	// Give the process a moment: with a configuration error Xray exits
	// immediately (there is no `xray test` command in recent versions).
	time.Sleep(600 * time.Millisecond)
	if st := s.runner.Status(); !st.Running {
		s.stopTunnelFor(name)
		log.Printf("xrayGOUI: failed to auto-start profile %q: %s", name, st.LastExit)
		return
	}
	log.Printf("xrayGOUI: automatically started profile %q", name)
}
