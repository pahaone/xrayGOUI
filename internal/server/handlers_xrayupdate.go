package server

import (
	"net/http"
	"time"
)

// handleGetXrayUpdate returns the state of the Xray core: whether it is
// installed, its version and the latest release available on GitHub.
func (s *Server) handleGetXrayUpdate(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.xrayUpd.Status())
}

// handleCheckXrayUpdate forces an immediate check for a fresh release.
func (s *Server) handleCheckXrayUpdate(w http.ResponseWriter, _ *http.Request) {
	_ = s.xrayUpd.Check(true)
	writeJSON(w, http.StatusOK, s.xrayUpd.Status())
}

// handleInstallXrayUpdate installs or updates the Xray binary. A running
// Xray is stopped first (Windows cannot replace a running executable) and
// restarted afterwards on the same profile.
func (s *Server) handleInstallXrayUpdate(w http.ResponseWriter, _ *http.Request) {
	profile := s.runner.CurrentProfile()
	wasRunning := profile != ""
	if wasRunning {
		_ = s.runner.Stop()
		time.Sleep(300 * time.Millisecond)
	}
	version, err := s.xrayUpd.Install()
	s.runner.ResetVersionCache()
	if err != nil {
		// Keep the previous behavior available: try to bring Xray back.
		if wasRunning {
			_ = s.runner.Start(profile, s.store.ProfileConfigPath(profile))
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if wasRunning {
		_ = s.runner.Start(profile, s.store.ProfileConfigPath(profile))
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": version, "status": s.xrayUpd.Status()})
}
