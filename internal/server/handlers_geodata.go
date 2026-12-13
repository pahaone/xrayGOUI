package server

import (
	"net/http"
)

// handleGetGeodata returns the geodata settings and the state of both files.
func (s *Server) handleGetGeodata(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.geo.Status())
}

// handlePutGeodata updates the download settings (URLs, interval, enabled).
func (s *Server) handlePutGeodata(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GeoipURL      *string `json:"geoipUrl"`
		GeositeURL    *string `json:"geositeUrl"`
		IntervalHours *int    `json:"intervalHours"`
		Enabled       *bool   `json:"enabled"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.geo.UpdateConfig(body.GeoipURL, body.GeositeURL, body.IntervalHours, body.Enabled)
	writeJSON(w, http.StatusOK, s.geo.Status())
}

// handleUpdateGeodata forces an immediate download of both files; download
// errors are reported per file in the response, not via HTTP status.
func (s *Server) handleUpdateGeodata(w http.ResponseWriter, _ *http.Request) {
	s.geo.Sync(true)
	writeJSON(w, http.StatusOK, s.geo.Status())
}
