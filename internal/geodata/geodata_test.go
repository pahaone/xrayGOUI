package geodata

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigNormalizeDefaults(t *testing.T) {
	cfg := Config{}
	cfg.Normalize()
	if cfg.GeoipURL != DefaultGeoIPURL || cfg.GeositeURL != DefaultGeoSiteURL {
		t.Fatalf("empty URLs were not filled with the presets: %+v", cfg)
	}
	if cfg.IntervalHours != DefaultIntervalHours {
		t.Fatalf("interval = %d, want %d", cfg.IntervalHours, DefaultIntervalHours)
	}
}

func TestUpdateConfigClampsAndSaves(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir, filepath.Join(dir, "geodata"), "")
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	url := "http://example.com/geoip.dat"
	m.UpdateConfig(&url, nil, &zero, nil)
	cfg := m.Config()
	if cfg.GeoipURL != url {
		t.Fatalf("geoipUrl = %q, want %q", cfg.GeoipURL, url)
	}
	if cfg.IntervalHours != DefaultIntervalHours {
		t.Fatalf("interval = %d, want the default %d", cfg.IntervalHours, DefaultIntervalHours)
	}
	if _, err := os.Stat(filepath.Join(dir, "geodata.json")); err != nil {
		t.Fatalf("geodata.json was not saved: %v", err)
	}
}

func TestMigrateLegacyCopiesMissingFiles(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "Xray")
	geoDir := filepath.Join(dir, "geodata")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "geoip.dat"), []byte("legacy-ip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewManager(dir, geoDir, legacy); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(geoDir, "geoip.dat"))
	if err != nil || string(data) != "legacy-ip" {
		t.Fatalf("geoip.dat was not migrated: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(geoDir, "geosite.dat")); !os.IsNotExist(err) {
		t.Fatal("geosite.dat must not be created from nothing")
	}
}

func TestSyncDownloadsMissingFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("data-for-" + filepath.Base(r.URL.Path)))
	}))
	defer srv.Close()

	dir := t.TempDir()
	m, err := NewManager(dir, filepath.Join(dir, "geodata"), "")
	if err != nil {
		t.Fatal(err)
	}
	ipURL := srv.URL + "/geoip.dat"
	siteURL := srv.URL + "/geosite.dat"
	m.UpdateConfig(&ipURL, &siteURL, nil, nil)

	var notified bool
	m.OnUpdated = func() { notified = true }
	if !m.Sync(true) {
		t.Fatal("Sync did not download the missing files")
	}
	if !notified {
		t.Fatal("OnUpdated was not called after a successful update")
	}
	st := m.Status()
	if len(st.Files) != 2 {
		t.Fatalf("files = %d, want 2", len(st.Files))
	}
	for _, f := range st.Files {
		if !f.Exists || f.LastUpdate == nil || !f.LastUpdate.OK {
			t.Fatalf("file %s was not recorded as updated: %+v", f.File, f)
		}
	}
	// A second Sync without force must not re-download a fresh file.
	m.lastAt = map[string]time.Time{}
	if m.Sync(false) {
		t.Fatal("Sync re-downloaded a fresh file")
	}
}
