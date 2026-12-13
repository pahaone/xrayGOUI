// Package geodata manages the dedicated geo data folder: it downloads
// geoip.dat and geosite.dat from configurable URLs, refreshes them on a
// schedule (48 hours by default) and migrates pre-existing files from the
// Xray folder. Xray finds the files through the xray.location.asset
// environment variable set by the runner.
package geodata

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultGeoIPURL / DefaultGeoSiteURL are the preset download links.
	DefaultGeoIPURL      = "https://github.com/v2rayA/dist-v2ray-rules-dat/raw/refs/heads/master/geoip.dat"
	DefaultGeoSiteURL    = "https://github.com/v2rayA/dist-v2ray-rules-dat/raw/refs/heads/master/geosite.dat"
	DefaultIntervalHours = 48

	// maxDownload limits a single file download (256 MB).
	maxDownload = 256 << 20
	// retryDelay is the pause after a failed download before the next attempt.
	retryDelay = 10 * time.Minute
)

// fileEntry is one managed geo data file.
type fileEntry struct {
	name  string
	urlOf func(*Config) string
}

var fileEntries = []fileEntry{
	{name: "geoip.dat", urlOf: func(c *Config) string { return c.GeoipURL }},
	{name: "geosite.dat", urlOf: func(c *Config) string { return c.GeositeURL }},
}

// Config holds the download settings, stored in data/geodata.json.
type Config struct {
	GeoipURL      string `json:"geoipUrl"`
	GeositeURL    string `json:"geositeUrl"`
	IntervalHours int    `json:"intervalHours"`
	Enabled       bool   `json:"enabled"`
}

// DefaultConfig returns the settings used on the first start.
func DefaultConfig() Config {
	return Config{
		GeoipURL:      DefaultGeoIPURL,
		GeositeURL:    DefaultGeoSiteURL,
		IntervalHours: DefaultIntervalHours,
		Enabled:       true,
	}
}

// Normalize fills empty/invalid fields with defaults.
func (c *Config) Normalize() {
	if c.GeoipURL == "" {
		c.GeoipURL = DefaultGeoIPURL
	}
	if c.GeositeURL == "" {
		c.GeositeURL = DefaultGeoSiteURL
	}
	if c.IntervalHours <= 0 || c.IntervalHours > 24*365 {
		c.IntervalHours = DefaultIntervalHours
	}
}

// UpdateState is the result of the last download attempt of one file.
type UpdateState struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Size  int64     `json:"size"`
	Error string    `json:"error,omitempty"`
}

// FileState describes one geo data file in the folder.
type FileState struct {
	File       string       `json:"file"`
	URL        string       `json:"url"`
	Exists     bool         `json:"exists"`
	Size       int64        `json:"size"`
	Modified   time.Time    `json:"modified,omitempty"`
	LastUpdate *UpdateState `json:"lastUpdate,omitempty"`
}

// Status is the API representation of the geodata section: the effective
// settings plus the state of both files.
type Status struct {
	Dir           string       `json:"dir"`
	GeoipURL      string       `json:"geoipUrl"`
	GeositeURL    string       `json:"geositeUrl"`
	IntervalHours int          `json:"intervalHours"`
	Enabled       bool         `json:"enabled"`
	Files         []*FileState `json:"files"`
}

// Manager downloads and refreshes the geo data files.
type Manager struct {
	dir        string // the dedicated geo data folder
	configPath string // data/geodata.json
	legacyDir  string // the Xray folder — migration source for existing files
	client     *http.Client

	mu         sync.Mutex
	cfg        Config               // the effective settings
	lastAt     map[string]time.Time // last download attempt per file
	lastResult map[string]UpdateState

	syncMu sync.Mutex // serializes downloads

	// OnUpdated is called after at least one file was successfully updated;
	// the server restarts the running Xray so it picks up the new files.
	OnUpdated func()
}

// NewManager creates the manager: the folder is created, existing files are
// migrated from the legacy (Xray) folder and the settings are loaded
// (defaults are written on the first start).
func NewManager(dataDir, dir, legacyDir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	m := &Manager{
		dir:        dir,
		configPath: filepath.Join(dataDir, "geodata.json"),
		legacyDir:  legacyDir,
		client:     &http.Client{Timeout: 5 * time.Minute},
		lastAt:     map[string]time.Time{},
		lastResult: map[string]UpdateState{},
	}
	m.migrateLegacy()
	cfg, err := m.loadConfig()
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.cfg = cfg
	m.mu.Unlock()
	return m, nil
}

// Dir returns the geo data folder.
func (m *Manager) Dir() string { return m.dir }

// migrateLegacy copies geoip.dat/geosite.dat from the Xray folder into the
// dedicated folder when they are missing there (one-time migration).
func (m *Manager) migrateLegacy() {
	if m.legacyDir == "" {
		return
	}
	for _, f := range fileEntries {
		dst := filepath.Join(m.dir, f.name)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		src := filepath.Join(m.legacyDir, f.name)
		data, err := os.ReadFile(src)
		if err != nil {
			continue // no legacy copy — the download will provide the file
		}
		_ = os.WriteFile(dst, data, 0o644)
	}
}

func (m *Manager) loadConfig() (Config, error) {
	data, err := os.ReadFile(m.configPath)
	if errors.Is(err, os.ErrNotExist) {
		cfg := DefaultConfig()
		if err := writeJSONFile(m.configPath, &cfg); err != nil {
			return cfg, err
		}
		return cfg, nil
	}
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := jsonUnmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	cfg.Normalize()
	return cfg, nil
}

// UpdateConfig applies the patch, validates it and saves the settings.
func (m *Manager) UpdateConfig(geoipURL, geositeURL *string, interval *int, enabled *bool) Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	if geoipURL != nil {
		m.cfg.GeoipURL = strings.TrimSpace(*geoipURL)
	}
	if geositeURL != nil {
		m.cfg.GeositeURL = strings.TrimSpace(*geositeURL)
	}
	if interval != nil && *interval > 0 {
		m.cfg.IntervalHours = *interval
	}
	if enabled != nil {
		m.cfg.Enabled = *enabled
	}
	m.cfg.Normalize()
	_ = writeJSONFile(m.configPath, &m.cfg)
	return m.cfg
}

// Config returns the current settings.
func (m *Manager) Config() Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// Status returns the settings plus the state of both files.
func (m *Manager) Status() *Status {
	cfg := m.Config()
	st := &Status{
		Dir:           m.dir,
		GeoipURL:      cfg.GeoipURL,
		GeositeURL:    cfg.GeositeURL,
		IntervalHours: cfg.IntervalHours,
		Enabled:       cfg.Enabled,
	}
	for _, f := range fileEntries {
		fs := &FileState{File: f.name, URL: f.urlOf(&cfg)}
		if info, err := os.Stat(filepath.Join(m.dir, f.name)); err == nil {
			fs.Exists = true
			fs.Size = info.Size()
			fs.Modified = info.ModTime()
		}
		m.mu.Lock()
		if res, ok := m.lastResult[f.name]; ok {
			resCopy := res
			fs.LastUpdate = &resCopy
		}
		m.mu.Unlock()
		st.Files = append(st.Files, fs)
	}
	return st
}
