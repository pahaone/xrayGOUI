package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xraygoui/internal/config"
	"xraygoui/internal/runner"
	"xraygoui/internal/tester"
)

// newSpeedtestStore creates a store with one existing profile "p".
func newSpeedtestStore(t *testing.T) *config.Store {
	t.Helper()
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := store.ProfileDir("p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "profile.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	return store
}

// TestSpeedtestPersistence checks the speedtest.json round trip.
func TestSpeedtestPersistence(t *testing.T) {
	store := newSpeedtestStore(t)
	res := &tester.SpeedResult{
		Profile: "p", TestedAt: time.Now(), OK: true,
		LatencyMs: 42, Mbps: 12.5, Bytes: 25_000_000, TargetBytes: 25_000_000, DurationMs: 16_000,
	}
	saveSpeedtest(store, "p", res)
	got, err := loadSpeedtest(store, "p")
	if err != nil {
		t.Fatalf("loadSpeedtest: %v", err)
	}
	if got.Profile != "p" || !got.OK || got.LatencyMs != 42 || got.Mbps != 12.5 ||
		got.Bytes != 25_000_000 || got.DurationMs != 16_000 {
		t.Errorf("loaded result = %+v", got)
	}
	if _, err := loadSpeedtest(store, "missing"); err == nil {
		t.Error("loadSpeedtest of a profile without a result = nil error, want an error")
	}
}

// TestAttachSpeedtest checks that the persisted result lands in the stats view.
func TestAttachSpeedtest(t *testing.T) {
	store := newSpeedtestStore(t)
	s := &Server{store: store}
	v := &statsView{}
	s.attachSpeedtest(v, "p")
	if v.Speed != nil {
		t.Error("Speed attached without a saved result")
	}
	saveSpeedtest(store, "p", &tester.SpeedResult{Profile: "p", OK: true, Mbps: 7})
	s.attachSpeedtest(v, "p")
	if v.Speed == nil || v.Speed.Mbps != 7 {
		t.Errorf("Speed = %+v, want the saved result", v.Speed)
	}
}

// TestHandleGetSpeedtest checks the three states of the GET endpoint: the
// saved result, a running test of this profile and a busy different profile.
func TestHandleGetSpeedtest(t *testing.T) {
	store := newSpeedtestStore(t)
	s := &Server{store: store}
	saveSpeedtest(store, "p", &tester.SpeedResult{Profile: "p", OK: true, Mbps: 12.5})

	get := func(name string) speedtestView {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/profiles/"+name+"/speedtest", nil)
		req.SetPathValue("name", name)
		rec := httptest.NewRecorder()
		s.handleGetSpeedtest(rec, req)
		if rec.Code != 200 {
			t.Fatalf("GET %s: code = %d, want 200", name, rec.Code)
		}
		var v speedtestView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}

	v := get("p")
	if v.Running || v.Busy || v.Result == nil || v.Result.Mbps != 12.5 {
		t.Errorf("idle view = %+v", v)
	}

	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.speedJob = &speedtestJob{profile: "p", cancel: cancel,
		progress: tester.SpeedProgress{Phase: "download", Mbps: 5, Bytes: 100, TargetBytes: 200}}
	v = get("p")
	if !v.Running || v.Progress == nil || v.Progress.Phase != "download" || v.Result != nil {
		t.Errorf("running view = %+v", v)
	}

	s.speedJob.profile = "other"
	v = get("p")
	if v.Running || !v.Busy || v.Result == nil {
		t.Errorf("busy view = %+v", v)
	}
	s.speedJob = nil

	req := httptest.NewRequest("GET", "/api/profiles/missing/speedtest", nil)
	req.SetPathValue("name", "missing")
	rec := httptest.NewRecorder()
	s.handleGetSpeedtest(rec, req)
	if rec.Code != 404 {
		t.Errorf("GET missing profile: code = %d, want 404", rec.Code)
	}
}

// TestHandleStartSpeedtestValidation checks the request validation: a missing
// profile is a 404, a stopped profile a 409; the request body is ignored (the
// download URL comes from the settings).
func TestHandleStartSpeedtestValidation(t *testing.T) {
	s := &Server{store: newSpeedtestStore(t), runner: runner.New("")}
	cases := []struct {
		name, body string
		want       int
	}{
		{"missing", `{}`, 404},
		{"p", `{}`, 409}, // the profile is not running
		{"p", ``, 409},   // an empty body is fine
	}
	for _, c := range cases {
		req := httptest.NewRequest("POST", "/api/profiles/"+c.name+"/speedtest", strings.NewReader(c.body))
		req.SetPathValue("name", c.name)
		rec := httptest.NewRecorder()
		s.handleStartSpeedtest(rec, req)
		if rec.Code != c.want {
			t.Errorf("POST %s %q: code = %d, want %d", c.name, c.body, rec.Code, c.want)
		}
	}
}

// TestHandleCancelSpeedtest checks the cancel endpoint with and without a job.
func TestHandleCancelSpeedtest(t *testing.T) {
	s := &Server{store: newSpeedtestStore(t)}
	cancel := func() map[string]any {
		t.Helper()
		req := httptest.NewRequest("DELETE", "/api/profiles/p/speedtest", nil)
		req.SetPathValue("name", "p")
		rec := httptest.NewRecorder()
		s.handleCancelSpeedtest(rec, req)
		var v map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := cancel(); v["canceled"] != false {
		t.Errorf("cancel without a job = %v, want canceled=false", v)
	}
	_, cancelFn := context.WithCancel(context.Background())
	defer cancelFn()
	s.speedJob = &speedtestJob{profile: "p", cancel: cancelFn}
	if v := cancel(); v["canceled"] != true {
		t.Errorf("cancel with a job = %v, want canceled=true", v)
	}
}
