package server

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"xraygoui/internal/config"
)

// handleStart launches Xray with the given profile. If another profile is
// running, it is stopped first, so the UI can switch profiles in one click.
func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	p, err := s.store.GetProfile(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "err.profileNotFound")
		return
	}
	// The global routing rules may reference the proxy outbound, which a
	// direct profile does not have.
	if key := s.checkProxyRules(p.Outbound); key != "" {
		writeError(w, http.StatusBadRequest, key)
		return
	}
	// A blank profile (created empty from the web UI) has no server port yet:
	// report it instead of letting Xray fail on port 0.
	if port, ok := config.OutboundPort(p.Outbound); ok && (port < 1 || port > 65535) {
		writeError(w, http.StatusBadRequest, "err.badPort", map[string]string{"port": strconv.Itoa(port)})
		return
	}
	// Regenerate config.json to apply the current settings.
	if err := s.store.SaveProfile(p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cfgPath := s.store.ProfileConfigPath(name)
	// One-click profile switching: when Xray is running with a different
	// profile, stop it first (same pause as handleRestart).
	if cur := s.runner.CurrentProfile(); cur != "" && cur != name {
		_ = s.runner.Stop()
		s.stopTunnel()
		time.Sleep(300 * time.Millisecond)
	}
	// AmneziaWG and SSH profiles need the in-process tunnel engine before
	// Xray starts (the config chains through its local SOCKS5 port).
	if err := s.startTunnelFor(name, p.Outbound); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err := s.runner.Start(name, cfgPath); err != nil {
		s.stopTunnelFor(name)
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	// Give the process a moment: with a configuration error Xray
	// exits immediately (there is no `xray test` command in recent versions).
	time.Sleep(600 * time.Millisecond)
	if st := s.runner.Status(); !st.Running {
		s.stopTunnelFor(name)
		msg := st.LastExit
		if text, err := tailFile(filepath.Join(s.store.ProfileDir(name), "error.log"), 64*1024, 20); err == nil && text != "" {
			msg += "\n" + text
		}
		// An empty msg is replaced with the "err.unknown" text on the frontend.
		writeError(w, http.StatusBadRequest, "err.startFailed", map[string]string{"msg": msg})
		return
	}
	// The counters reset with the new process: drop any cached stats of
	// the previous one.
	s.clearStatsCache(name)
	// Run the connection check automatically and keep its result for the
	// profile statistics tab (the check itself runs in the background).
	s.startConnCheck(name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "started", "profile": name})
}

// handleStop stops Xray.
func (s *Server) handleStop(w http.ResponseWriter, _ *http.Request) {
	if err := s.runner.Stop(); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.stopTunnel()
	writeJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
}

// handleRestart restarts the current profile.
func (s *Server) handleRestart(w http.ResponseWriter, _ *http.Request) {
	name := s.runner.CurrentProfile()
	if name == "" {
		writeError(w, http.StatusConflict, "err.noRunningProfile")
		return
	}
	_ = s.runner.Stop()
	s.stopTunnel()
	time.Sleep(300 * time.Millisecond)
	// Regenerate config.json so the current settings are applied.
	_ = s.store.RegenerateConfigs()
	if p, err := s.store.GetProfile(name); err == nil {
		if err := s.startTunnelFor(name, p.Outbound); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := s.runner.Start(name, s.store.ProfileConfigPath(name)); err != nil {
		s.stopTunnelFor(name)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// The check result of the statistics tab must reflect the new process.
	s.clearStatsCache(name)
	s.startConnCheck(name)
	writeJSON(w, http.StatusOK, map[string]string{"status": "restarted", "profile": name})
}

// handleLogs returns the tail of the profile log file.
func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	target := q.Get("target")
	if target != "error" && target != "access" {
		target = "error"
	}
	profile := q.Get("profile")
	if profile == "" {
		profile = s.runner.CurrentProfile()
	}
	if profile == "" {
		writeJSON(w, http.StatusOK, map[string]string{"text": ""})
		return
	}
	tail := 200
	if v, err := strconv.Atoi(q.Get("tail")); err == nil && v > 0 {
		tail = v
		if tail > 5000 {
			tail = 5000
		}
	}
	path := filepath.Join(s.store.ProfileDir(profile), target+".log")
	text, err := tailFile(path, 256*1024, tail)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text})
}

// handleGetProxy returns the system proxy state.
func (s *Server) handleGetProxy(w http.ResponseWriter, _ *http.Request) {
	enabled, server, err := s.proxy.State()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "server": server})
}

// handleSetProxy enables/disables the system proxy pointing to the mixed port.
func (s *Server) handleSetProxy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enable bool `json:"enable"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	server := fmt.Sprintf("%s:%d", st.MixedListen, st.MixedPort)
	if body.Enable {
		err = s.proxy.Enable(server)
	} else {
		err = s.proxy.Disable()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": body.Enable, "server": server})
}
