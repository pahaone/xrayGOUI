// Package server implements the web interface HTTP server and the REST API.
package server

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"xraygoui/internal/appupdate"
	"xraygoui/internal/config"
	"xraygoui/internal/geodata"
	"xraygoui/internal/proxy"
	"xraygoui/internal/runner"
	"xraygoui/internal/subscription"
	"xraygoui/internal/xrayupdate"
)

// Server is the application HTTP server.
type Server struct {
	store   *config.Store
	runner  *runner.Runner
	exe     string
	webDir  string
	proxy   proxy.Controller
	subs    *subscription.Manager
	geo     *geodata.Manager
	xrayUpd *xrayupdate.Manager
	appUpd  *appupdate.Manager
	// appQuit asks the tray loop to shut the application down (after the
	// self-update helper was started); set by main.
	appQuit func()

	// foreignMu guards foreign: xray.exe processes of other applications
	// that occupied our mixed port at startup (found by the orphan scan).
	foreignMu sync.Mutex
	foreign   []runner.ForeignXray

	// connCheckMu serializes the background connection checks started
	// after a profile (re)start (see conncheck.go).
	connCheckMu sync.Mutex

	// statsCacheMu guards statsCache: the last live stats query result per
	// profile, reused for statsCacheTTL so the web UI polling does not hit
	// the Xray API on every request.
	statsCacheMu sync.Mutex
	statsCache   map[string]*statsView
	// statsSaveMu guards the stats.json snapshot write throttling.
	statsSaveMu  sync.Mutex
	statsSaveAt  map[string]time.Time
	statsSaveSum map[string]int64

	// speedMu guards speedJob: the single active download speed test
	// (see speedtest.go).
	speedMu  sync.Mutex
	speedJob *speedtestJob

	// tunnel is the in-process tunnel engine state (AmneziaWG, SSH; see
	// tunnel.go).
	tunnel tunnelState
}

// SetAppQuit registers the callback that asks the application to shut down
// gracefully (used by the self-update flow after the helper is started).
func (s *Server) SetAppQuit(fn func()) {
	s.appQuit = fn
}

// SetForeignXray records the foreign xray.exe processes found by the startup
// orphan scan (other applications listening on our mixed port). They are
// exposed via /api/status so the web UI can warn about the port conflict.
func (s *Server) SetForeignXray(list []runner.ForeignXray) {
	s.foreignMu.Lock()
	defer s.foreignMu.Unlock()
	s.foreign = list
}

// foreignXray returns the recorded foreign processes (nil when there are
// none).
func (s *Server) foreignXray() []runner.ForeignXray {
	s.foreignMu.Lock()
	defer s.foreignMu.Unlock()
	return s.foreign
}

// New creates the server and starts the subscription background updater.
func New(store *config.Store, rn *runner.Runner, exe, webDir string, geo *geodata.Manager, xrayUpd *xrayupdate.Manager, appUpd *appupdate.Manager) *Server {
	s := &Server{
		store:   store,
		runner:  rn,
		exe:     exe,
		webDir:  webDir,
		proxy:   proxy.NewController(),
		geo:     geo,
		xrayUpd: xrayUpd,
		appUpd:  appUpd,
	}
	s.subs = subscription.NewManager(store.DataDir(), store)
	s.subs.IsRunning = func(name string) bool { return rn.CurrentProfile() == name }
	s.subs.OnProfileChanged = s.restartIfRunning
	s.subs.Start()
	// Picking up freshly downloaded geo files requires an Xray restart.
	if geo != nil {
		geo.OnUpdated = func() { s.restartIfRunning(s.runner.CurrentProfile()) }
	}
	return s
}

// Router returns an http.Handler with all routes, wrapped in the security
// middleware (loopback Host / Origin checks; see security.go).
func (s *Server) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.handleStatus)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	mux.HandleFunc("GET /api/routing", s.handleGetRouting)
	mux.HandleFunc("PUT /api/routing", s.handlePutRouting)
	mux.HandleFunc("GET /api/profiles", s.handleListProfiles)
	mux.HandleFunc("POST /api/profiles", s.handleCreateProfile)
	mux.HandleFunc("POST /api/profiles/import", s.handleImportProfile)
	mux.HandleFunc("GET /api/profiles/{name}", s.handleGetProfile)
	mux.HandleFunc("PUT /api/profiles/{name}", s.handleUpdateProfile)
	mux.HandleFunc("DELETE /api/profiles/{name}", s.handleDeleteProfile)
	mux.HandleFunc("GET /api/profiles/{name}/stats", s.handleProfileStats)
	mux.HandleFunc("POST /api/profiles/{name}/speedtest", s.handleStartSpeedtest)
	mux.HandleFunc("GET /api/profiles/{name}/speedtest", s.handleGetSpeedtest)
	mux.HandleFunc("DELETE /api/profiles/{name}/speedtest", s.handleCancelSpeedtest)
	mux.HandleFunc("GET /api/profiles/{name}/fullconfig", s.handleGetFullConfig)
	mux.HandleFunc("POST /api/profiles/convert", s.handleConvertProfile)
	mux.HandleFunc("POST /api/start/{name}", s.handleStart)
	mux.HandleFunc("POST /api/stop", s.handleStop)
	mux.HandleFunc("POST /api/restart", s.handleRestart)
	mux.HandleFunc("POST /api/test/{name}", s.handleTestConnection)
	mux.HandleFunc("GET /api/logs", s.handleLogs)
	mux.HandleFunc("GET /api/systemproxy", s.handleGetProxy)
	mux.HandleFunc("POST /api/systemproxy", s.handleSetProxy)
	mux.HandleFunc("GET /api/subscriptions", s.handleListSubscriptions)
	mux.HandleFunc("POST /api/subscriptions", s.handleCreateSubscription)
	mux.HandleFunc("PUT /api/subscriptions/{id}", s.handleUpdateSubscription)
	mux.HandleFunc("DELETE /api/subscriptions/{id}", s.handleDeleteSubscription)
	mux.HandleFunc("POST /api/subscriptions/{id}/update", s.handleSyncSubscription)
	mux.HandleFunc("GET /api/geodata", s.handleGetGeodata)
	mux.HandleFunc("PUT /api/geodata", s.handlePutGeodata)
	mux.HandleFunc("POST /api/geodata/update", s.handleUpdateGeodata)
	mux.HandleFunc("GET /api/xrayupdate", s.handleGetXrayUpdate)
	mux.HandleFunc("POST /api/xrayupdate/check", s.handleCheckXrayUpdate)
	mux.HandleFunc("POST /api/xrayupdate/install", s.handleInstallXrayUpdate)
	mux.HandleFunc("GET /api/appupdate", s.handleGetAppUpdate)
	mux.HandleFunc("POST /api/appupdate/check", s.handleCheckAppUpdate)
	mux.HandleFunc("POST /api/appupdate/install", s.handleInstallAppUpdate)
	mux.Handle("/", http.FileServer(http.Dir(s.webDir)))
	return securityMiddleware(mux)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes an error response. key is either an i18n key for the web
// UI (e.g. "err.profileNotFound") or a raw message; the frontend translates
// known keys and displays unknown ones as-is. args holds placeholder values
// for the key (optional).
func writeError(w http.ResponseWriter, code int, key string, args ...map[string]string) {
	resp := map[string]any{"error": key}
	if len(args) > 0 && args[0] != nil {
		resp["errorArgs"] = args[0]
	}
	writeJSON(w, code, resp)
}

// restartIfRunning restarts Xray if the given profile is currently running.
// An empty name (nothing running — CurrentProfile() returns "" in that case)
// is a no-op.
func (s *Server) restartIfRunning(name string) {
	if name == "" || s.runner.CurrentProfile() != name {
		return
	}
	_ = s.runner.Stop()
	s.stopTunnel()
	time.Sleep(300 * time.Millisecond)
	// The counters reset with the new process: drop any cached stats.
	s.clearStatsCache(name)
	if p, err := s.store.GetProfile(name); err == nil {
		if err := s.startTunnelFor(name, p.Outbound); err != nil {
			return
		}
	}
	if err := s.runner.Start(name, s.store.ProfileConfigPath(name)); err != nil {
		s.stopTunnelFor(name)
	}
}
