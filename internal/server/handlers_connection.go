package server

import (
	"context"
	"net/http"
	"time"

	"xraygoui/internal/tester"
)

// handleTestConnection checks the profile connection: DNS, server (TCP/TLS)
// and a control HTTP request via the proxy or directly.
func (s *Server) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	p, err := s.store.GetProfile(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "err.profileNotFound")
		return
	}
	st, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	px := tester.ProxyInfo{
		Listen: st.MixedListen,
		Port:   st.MixedPort,
		User:   st.MixedUser,
		Pass:   st.MixedPass,
		// Testing via the proxy only makes sense if Xray is running
		// with exactly this profile.
		Running: s.runner.Status().Running && s.runner.CurrentProfile() == name,
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, tester.Run(ctx, p, px))
}
