package server

import (
	"net/http"
	"time"
)

// handleGetAppUpdate returns the xrayGOUI update state: the running version
// and the latest release available on GitHub. It never starts a download.
func (s *Server) handleGetAppUpdate(w http.ResponseWriter, _ *http.Request) {
	if s.appUpd == nil {
		writeError(w, http.StatusServiceUnavailable, "обновление недоступно")
		return
	}
	writeJSON(w, http.StatusOK, s.appUpd.Status())
}

// handleCheckAppUpdate forces an immediate check for a fresh xrayGOUI release.
func (s *Server) handleCheckAppUpdate(w http.ResponseWriter, _ *http.Request) {
	if s.appUpd == nil {
		writeError(w, http.StatusServiceUnavailable, "обновление недоступно")
		return
	}
	_ = s.appUpd.Check(true)
	writeJSON(w, http.StatusOK, s.appUpd.Status())
}

// handleInstallAppUpdate downloads, verifies and stages the latest xrayGOUI
// release, starts the helper that replaces the application files after this
// process exits and then asks the application to shut down gracefully. It is
// only called on an explicit user command.
func (s *Server) handleInstallAppUpdate(w http.ResponseWriter, r *http.Request) {
	if s.appUpd == nil {
		writeError(w, http.StatusServiceUnavailable, "обновление недоступно")
		return
	}
	// Remember the running profile so the restarted application resumes it.
	profile := s.runner.CurrentProfile()
	wasRunning := profile != ""
	if wasRunning {
		_ = s.store.SaveLastProfile(profile)
		// Stop Xray before the process exits so the helper does not leave an
		// orphaned core behind (the exit hook stops it as well).
		_ = s.runner.Stop()
		time.Sleep(300 * time.Millisecond)
	}

	version, err := s.appUpd.Install()
	if err != nil {
		// Bring Xray back if the update could not be staged.
		if wasRunning {
			_ = s.runner.Start(profile, s.store.ProfileConfigPath(profile))
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    version,
		"restarting": true,
		"status":     s.appUpd.Status(),
	})
	// Flush the response body before the shutdown begins so the web UI
	// receives the answer even though the process is about to exit.
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	// Shut down after the response has been sent: OnExit stops Xray (already
	// stopped), shuts the HTTP server down and returns from the tray loop.
	if s.appQuit != nil {
		go func() {
			time.Sleep(400 * time.Millisecond)
			s.appQuit()
		}()
	}
}
