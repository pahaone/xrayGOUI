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
	px, err := s.proxyInfoFor(name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res := tester.Run(ctx, p, px)
	// Keep the manual result as the last check for the statistics tab.
	saveConnCheck(s.store, name, res)
	writeJSON(w, http.StatusOK, res)
}
