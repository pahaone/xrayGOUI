package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"xraygoui/internal/config"
	"xraygoui/internal/runner"
	"xraygoui/internal/tester"
	"xraygoui/internal/xrayapi"
)

// This file implements the per-profile traffic statistics tab. Xray collects
// the counters internally (the "stats" section + the system policy flags in
// the generated config.json) and exposes them through its gRPC API
// (https://xtls.github.io/en/config/stats.html#retrieving-statistics). The
// counters are queried directly over the wire by the minimal gRPC client in
// internal/xrayapi (no grpc-go dependency); the "xray api statsquery"
// subprocess remains only as a fallback. Successful queries are cached for a
// couple of seconds and the snapshot on disk is written at most every
// statsSaveInterval, so the web UI polling does not hammer the API.
//
// The counters live in the Xray process memory and reset on every restart,
// so the last successful query is also persisted to the profile folder
// (stats.json) and shown as "stale" data while the profile is not running.

// statsRow is the uplink/downlink pair of one counter group (an inbound tag,
// an outbound tag or a user email).
type statsRow struct {
	Tag      string `json:"tag"`
	Uplink   int64  `json:"uplink"`
	Downlink int64  `json:"downlink"`
}

// statsView is the API representation of the profile statistics.
type statsView struct {
	Running   bool       `json:"running"`
	Stale     bool       `json:"stale,omitempty"` // data from the last run, Xray stopped
	Profile   string     `json:"profile"`
	UpdatedAt time.Time  `json:"updatedAt"`
	Inbound   []statsRow `json:"inbound"`
	Outbound  []statsRow `json:"outbound"`
	Users     []statsRow `json:"users"`
	// Check is the persisted result of the last connection check
	// (conncheck.json); it is attached on read and not part of the
	// persisted stats.json snapshot.
	Check *connCheck `json:"check,omitempty"`
	// Speed is the persisted result of the last download speed test
	// (speedtest.json); it is attached on read like Check.
	Speed *tester.SpeedResult `json:"speed,omitempty"`
}

// namedStat is one raw counter from the Xray stats API.
type namedStat struct {
	Name  string
	Value int64
}

// statsQueryTimeout bounds the whole "xray api statsquery" call.
const statsQueryTimeout = 8 * time.Second

// statsCacheTTL is how long a live stats query result is reused without
// hitting the Xray API again (the web UI polls every few seconds).
const statsCacheTTL = 2 * time.Second

// statsSaveInterval throttles the stats.json snapshot writes.
const statsSaveInterval = 30 * time.Second

// handleProfileStats returns the traffic statistics of a profile: live
// counters while the profile is running, the last persisted snapshot
// afterwards.
func (s *Server) handleProfileStats(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !s.store.ProfileExists(name) {
		writeError(w, http.StatusNotFound, "err.profileNotFound")
		return
	}
	if s.runner.CurrentProfile() == name {
		if cached, ok := s.cachedStats(name); ok {
			cached.Running = true
			s.attachConnCheck(cached, name)
			s.attachSpeedtest(cached, name)
			writeJSON(w, http.StatusOK, cached)
			return
		}
		view, err := s.queryProfileStats(r.Context(), name)
		if err == nil {
			view.Running = true
			s.cacheStats(name, view)
			s.maybeSaveStatsSnapshot(name, view) // best effort, throttled
			s.attachConnCheck(view, name)
			s.attachSpeedtest(view, name)
			writeJSON(w, http.StatusOK, view)
			return
		}
		// The live query failed (API not up yet, …): fall back to the
		// snapshot below instead of reporting an error.
	}
	if snap, err := loadStatsSnapshot(s.store, name); err == nil {
		snap.Running = false
		snap.Stale = true
		s.attachConnCheck(snap, name)
		s.attachSpeedtest(snap, name)
		writeJSON(w, http.StatusOK, snap)
		return
	}
	empty := &statsView{Profile: name, Inbound: []statsRow{}, Outbound: []statsRow{}, Users: []statsRow{}}
	s.attachConnCheck(empty, name)
	s.attachSpeedtest(empty, name)
	writeJSON(w, http.StatusOK, empty)
}

// attachConnCheck adds the persisted result of the last connection check to a
// stats view (kept in a separate conncheck.json file, see conncheck.go).
func (s *Server) attachConnCheck(v *statsView, name string) {
	if cc, err := loadConnCheck(s.store, name); err == nil {
		v.Check = cc
	}
}

// attachSpeedtest adds the persisted result of the last download speed test to
// a stats view (kept in a separate speedtest.json file, see speedtest.go).
func (s *Server) attachSpeedtest(v *statsView, name string) {
	if res, err := loadSpeedtest(s.store, name); err == nil {
		v.Speed = res
	}
}

// queryProfileStats retrieves the live counters of a running profile from
// its Xray stats API and stamps the view with the current time. The counters
// are queried directly over gRPC (internal/xrayapi); the "xray api
// statsquery" subprocess is kept as a fallback for the window right after a
// restart, when the API server may not be up yet.
func (s *Server) queryProfileStats(ctx context.Context, name string) (*statsView, error) {
	port, err := s.store.ProfileStatsPort(name)
	if err != nil {
		return nil, err
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	counters, err := queryStatsCounters(ctx, s.exe, addr)
	if err != nil {
		return nil, err
	}
	view := buildStatsView(name, counters)
	view.UpdatedAt = time.Now()
	return view, nil
}

// queryStatsCounters retrieves the counters directly over gRPC
// (internal/xrayapi); the "xray api statsquery" subprocess is kept as a
// fallback for the window right after a restart, when the API server may
// not be up yet.
func queryStatsCounters(ctx context.Context, exe, addr string) ([]namedStat, error) {
	grpcStats, err := xrayapi.QueryStats(ctx, addr)
	if err == nil {
		out := make([]namedStat, 0, len(grpcStats))
		for _, c := range grpcStats {
			out = append(out, namedStat{Name: c.Name, Value: c.Value})
		}
		return out, nil
	}
	return queryXrayStats(exe, addr)
}

// cachedStats returns the last live stats query result of a profile when it
// is fresher than statsCacheTTL.
func (s *Server) cachedStats(name string) (*statsView, bool) {
	s.statsCacheMu.Lock()
	defer s.statsCacheMu.Unlock()
	v, ok := s.statsCache[name]
	if !ok || time.Since(v.UpdatedAt) >= statsCacheTTL {
		return nil, false
	}
	out := *v
	return &out, true
}

// cacheStats stores the result of a live stats query for statsCacheTTL.
func (s *Server) cacheStats(name string, v *statsView) {
	s.statsCacheMu.Lock()
	defer s.statsCacheMu.Unlock()
	if s.statsCache == nil {
		s.statsCache = map[string]*statsView{}
	}
	copied := *v
	s.statsCache[name] = &copied
}

// clearStatsCache drops the cached live stats of a profile; the counters
// reset when Xray restarts, so the cache must not survive a restart.
func (s *Server) clearStatsCache(name string) {
	s.statsCacheMu.Lock()
	defer s.statsCacheMu.Unlock()
	delete(s.statsCache, name)
}

// maybeSaveStatsSnapshot persists the snapshot, but at most every
// statsSaveInterval unless the counters changed since the last save (the web
// UI polls every few seconds; the file does not need to be written that
// often).
func (s *Server) maybeSaveStatsSnapshot(name string, v *statsView) {
	s.statsSaveMu.Lock()
	defer s.statsSaveMu.Unlock()
	if s.statsSaveAt == nil {
		s.statsSaveAt = map[string]time.Time{}
		s.statsSaveSum = map[string]int64{}
	}
	now := time.Now()
	sum := statsTotal(v)
	if last, ok := s.statsSaveAt[name]; ok &&
		now.Sub(last) < statsSaveInterval && sum == s.statsSaveSum[name] {
		return
	}
	s.statsSaveAt[name] = now
	s.statsSaveSum[name] = sum
	saveStatsSnapshot(s.store, name, v)
}

// statsTotal is the sum of all uplink+downlink counters (a cheap change
// detector for the snapshot throttling).
func statsTotal(v *statsView) int64 {
	var sum int64
	for _, list := range [][]statsRow{v.Inbound, v.Outbound, v.Users} {
		for _, row := range list {
			sum += row.Uplink + row.Downlink
		}
	}
	return sum
}

// queryXrayStats runs "xray api statsquery" against the given API address
// and parses the counter list from its JSON output.
func queryXrayStats(exe, addr string) ([]namedStat, error) {
	ctx, cancel := context.WithTimeout(context.Background(), statsQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "api", "statsquery", "--server="+addr, "-timeout", "5")
	runner.HideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("xray api statsquery: %w", err)
	}
	return parseStatsJSON(out)
}

// parseStatsJSON parses the "xray api statsquery" JSON output:
// {"stat": [{"name": "outbound>>>proxy>>>traffic>>>uplink", "value": 123}]}.
// The value may arrive as a JSON number or a string depending on the marshaling.
func parseStatsJSON(data []byte) ([]namedStat, error) {
	var resp struct {
		Stat []struct {
			Name  string `json:"name"`
			Value any    `json:"value"`
		} `json:"stat"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("некорректный ответ stats API: %w", err)
	}
	out := make([]namedStat, 0, len(resp.Stat))
	for _, e := range resp.Stat {
		out = append(out, namedStat{Name: e.Name, Value: statValueToInt(e.Value)})
	}
	return out, nil
}

// statValueToInt converts a stats API value (number or string) to int64.
func statValueToInt(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	default:
		return 0
	}
}

// buildStatsView groups the raw counters by kind (inbound / outbound / user)
// and tag. Counter names have the form "<kind>>>[tag|email]>>>traffic>>>
// <uplink|downlink>" (see the Xray stats documentation).
func buildStatsView(profile string, counters []namedStat) *statsView {
	v := &statsView{Profile: profile}
	rows := map[string]*[]statsRow{
		"inbound":  &v.Inbound,
		"outbound": &v.Outbound,
		"user":     &v.Users,
	}
	byTag := func(list *[]statsRow, tag string) *statsRow {
		for i := range *list {
			if (*list)[i].Tag == tag {
				return &(*list)[i]
			}
		}
		*list = append(*list, statsRow{Tag: tag})
		return &(*list)[len(*list)-1]
	}
	for _, c := range counters {
		parts := strings.Split(c.Name, ">>>")
		if len(parts) < 4 || parts[2] != "traffic" {
			continue
		}
		list, ok := rows[parts[0]]
		if !ok {
			continue
		}
		row := byTag(list, parts[1])
		if parts[3] == "uplink" {
			row.Uplink = c.Value
		} else if parts[3] == "downlink" {
			row.Downlink = c.Value
		}
	}
	for _, list := range rows {
		sort.Slice(*list, func(i, j int) bool { return (*list)[i].Tag < (*list)[j].Tag })
	}
	return v
}

// statsSnapshotPath returns the path of the persisted stats snapshot.
func statsSnapshotPath(store *config.Store, name string) string {
	return filepath.Join(store.ProfileDir(name), "stats.json")
}

// saveStatsSnapshot persists the stats view so that the last known counters
// remain visible after Xray stops (the in-memory counters reset on restart).
func saveStatsSnapshot(store *config.Store, name string, v *statsView) {
	v.Stale = false
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(statsSnapshotPath(store, name), data, 0o644)
}

// loadStatsSnapshot reads the persisted stats snapshot of a profile.
func loadStatsSnapshot(store *config.Store, name string) (*statsView, error) {
	data, err := os.ReadFile(statsSnapshotPath(store, name))
	if err != nil {
		return nil, err
	}
	var v statsView
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	return &v, nil
}
