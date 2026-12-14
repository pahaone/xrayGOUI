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
)

// This file implements the per-profile traffic statistics tab. Xray collects
// the counters internally (the "stats" section + the system policy flags in
// the generated config.json) and exposes them through its gRPC API
// (https://xtls.github.io/en/config/stats.html#retrieving-statistics). The
// application has no gRPC dependency, so the counters are retrieved with the
// Xray binary itself: "xray api statsquery --server=127.0.0.1:<port>".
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
}

// namedStat is one raw counter from the Xray stats API.
type namedStat struct {
	Name  string
	Value int64
}

// statsQueryTimeout bounds the whole "xray api statsquery" call.
const statsQueryTimeout = 8 * time.Second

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
		view, err := s.queryProfileStats(name)
		if err == nil {
			view.Running = true
			saveStatsSnapshot(s.store, name, view) // best effort
			s.attachConnCheck(view, name)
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
		writeJSON(w, http.StatusOK, snap)
		return
	}
	empty := &statsView{Profile: name, Inbound: []statsRow{}, Outbound: []statsRow{}, Users: []statsRow{}}
	s.attachConnCheck(empty, name)
	writeJSON(w, http.StatusOK, empty)
}

// attachConnCheck adds the persisted result of the last connection check to a
// stats view (kept in a separate conncheck.json file, see conncheck.go).
func (s *Server) attachConnCheck(v *statsView, name string) {
	if cc, err := loadConnCheck(s.store, name); err == nil {
		v.Check = cc
	}
}

// queryProfileStats retrieves the live counters of a running profile from
// its Xray stats API and stamps the view with the current time.
func (s *Server) queryProfileStats(name string) (*statsView, error) {
	port, err := s.store.ProfileStatsPort(name)
	if err != nil {
		return nil, err
	}
	counters, err := queryXrayStats(s.exe, fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return nil, err
	}
	view := buildStatsView(name, counters)
	view.UpdatedAt = time.Now()
	return view, nil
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
