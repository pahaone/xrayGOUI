package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"xraygoui/internal/config"
	"xraygoui/internal/tester"
)

// This file implements the download speed test of a profile ("⚡ Тест
// скорости" in the statistics tab). The test runs asynchronously through the
// running Xray mixed port; the web UI polls its progress. The last result is
// stored in the profile folder (speedtest.json) and stays visible after Xray
// stops, like the conncheck.json snapshot of the connection check.

// speedtestTimeout bounds the whole test: latency probes + download + margin.
const speedtestTimeout = 110 * time.Second

// speedtestJob is the single active speed test (guarded by Server.speedMu).
type speedtestJob struct {
	profile   string
	startedAt time.Time
	progress  tester.SpeedProgress
	cancel    context.CancelFunc
}

// speedtestView is the API representation of the speed test state: the live
// progress while a test of this profile is running, the last persisted result
// otherwise. Busy marks a running test of a different profile.
type speedtestView struct {
	Running   bool                  `json:"running"`
	Busy      bool                  `json:"busy,omitempty"`
	Profile   string                `json:"profile,omitempty"`
	StartedAt *time.Time            `json:"startedAt,omitempty"`
	Progress  *tester.SpeedProgress `json:"progress,omitempty"`
	Result    *tester.SpeedResult   `json:"result,omitempty"`
}

// handleStartSpeedtest starts the asynchronous download speed test of a
// profile. The profile must be running: the test goes through its proxy. The
// download URL (and thus the payload volume) comes from the settings.
func (s *Server) handleStartSpeedtest(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !s.store.ProfileExists(name) {
		writeError(w, http.StatusNotFound, "err.profileNotFound")
		return
	}
	st, err := s.store.LoadSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	url, err := config.NormalizeSpeedtestURL(st.SpeedtestURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, "err.speedtestUrl")
		return
	}
	px, err := s.proxyInfoFor(name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !px.Running {
		writeError(w, http.StatusConflict, "err.speedtestNotRunning")
		return
	}
	s.speedMu.Lock()
	if s.speedJob != nil {
		s.speedMu.Unlock()
		writeError(w, http.StatusConflict, "err.speedtestBusy")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), speedtestTimeout)
	job := &speedtestJob{
		profile:   name,
		startedAt: time.Now(),
		progress:  tester.SpeedProgress{Phase: "latency"},
		cancel:    cancel,
	}
	s.speedJob = job
	s.speedMu.Unlock()

	go func() {
		res := tester.RunSpeed(ctx, name, px, tester.SpeedOptions{URL: url}, func(p tester.SpeedProgress) {
			s.speedMu.Lock()
			job.progress = p
			s.speedMu.Unlock()
		})
		cancel()
		// A user-canceled test is not a result worth persisting.
		if res.ErrorKey != "speed.canceled" {
			saveSpeedtest(s.store, name, res)
		}
		s.speedMu.Lock()
		s.speedJob = nil
		s.speedMu.Unlock()
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true})
}

// handleGetSpeedtest returns the live progress of the running test of this
// profile or its last persisted result.
func (s *Server) handleGetSpeedtest(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !s.store.ProfileExists(name) {
		writeError(w, http.StatusNotFound, "err.profileNotFound")
		return
	}
	var view speedtestView
	s.speedMu.Lock()
	if job := s.speedJob; job != nil {
		if job.profile == name {
			view.Running = true
			view.Profile = name
			view.StartedAt = &job.startedAt
			p := job.progress
			view.Progress = &p
		} else {
			view.Busy = true
		}
	}
	s.speedMu.Unlock()
	if !view.Running {
		if res, err := loadSpeedtest(s.store, name); err == nil {
			view.Result = res
		}
	}
	writeJSON(w, http.StatusOK, view)
}

// handleCancelSpeedtest cancels the running speed test of this profile.
func (s *Server) handleCancelSpeedtest(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s.speedMu.Lock()
	canceled := s.speedJob != nil && s.speedJob.profile == name
	if canceled {
		s.speedJob.cancel()
	}
	s.speedMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"canceled": canceled})
}

// speedtestPath returns the path of the persisted speed test result.
func speedtestPath(store *config.Store, name string) string {
	return filepath.Join(store.ProfileDir(name), "speedtest.json")
}

// saveSpeedtest persists the result of a speed test of a profile.
func saveSpeedtest(store *config.Store, name string, res *tester.SpeedResult) {
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(speedtestPath(store, name), data, 0o644)
}

// loadSpeedtest reads the persisted speed test result of a profile.
func loadSpeedtest(store *config.Store, name string) (*tester.SpeedResult, error) {
	data, err := os.ReadFile(speedtestPath(store, name))
	if err != nil {
		return nil, err
	}
	var res tester.SpeedResult
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	return &res, nil
}
