package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestProfileNameOfConfig covers the profile-name extraction from a generated
// config.json path (used to resume the profile of an orphan Xray process).
func TestProfileNameOfConfig(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{filepath.Join("data", "profiles", "my-vless_1", "config.json"), "my-vless_1"},
		{filepath.Join("data", "profiles", "Test", "config.json"), "Test"},
		{`config.json`, ""},
		{filepath.Join("config.json"), ""},
		{"", ""},
		{filepath.Join("data", "profiles", "bad name", "config.json"), ""},
	}
	// Windows-style paths are parsed by the filepath package only on Windows:
	// on other platforms backslashes are ordinary filename characters.
	if runtime.GOOS == "windows" {
		tests = append(tests,
			struct{ path, want string }{`G:\data\profiles\my-vless_1\config.json`, "my-vless_1"},
			struct{ path, want string }{`g:\Data\Profiles\Test\config.json`, "Test"},
			struct{ path, want string }{`G:\config.json`, ""},
			struct{ path, want string }{`G:\data\profiles\bad name\config.json`, ""},
		)
	}
	for _, tc := range tests {
		if got := ProfileNameOfConfig(tc.path); got != tc.want {
			t.Errorf("ProfileNameOfConfig(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// TestLastProfileRoundtrip covers the data/last-profile marker that remembers
// the profile running at the previous shutdown (auto-start on the next one).
func TestLastProfileRoundtrip(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Nothing is remembered on a fresh data folder.
	if got := store.LoadLastProfile(); got != "" {
		t.Errorf("LoadLastProfile() = %q, want \"\"", got)
	}
	if err := store.SaveLastProfile("test-profile"); err != nil {
		t.Fatal(err)
	}
	if got := store.LoadLastProfile(); got != "test-profile" {
		t.Errorf("LoadLastProfile() = %q, want %q", got, "test-profile")
	}
	// An invalid name is rejected and leaves the marker untouched.
	if err := store.SaveLastProfile("bad name!"); err == nil {
		t.Error("SaveLastProfile(invalid name) = nil, want error")
	}
	if got := store.LoadLastProfile(); got != "test-profile" {
		t.Errorf("LoadLastProfile() = %q after an invalid save, want %q", got, "test-profile")
	}
	if err := store.ClearLastProfile(); err != nil {
		t.Fatal(err)
	}
	if got := store.LoadLastProfile(); got != "" {
		t.Errorf("LoadLastProfile() = %q after clear, want \"\"", got)
	}
	// Clearing an already-cleared marker is not an error.
	if err := store.ClearLastProfile(); err != nil {
		t.Errorf("second ClearLastProfile() = %v, want nil", err)
	}
	// A corrupted marker (an invalid name) is ignored.
	if err := os.WriteFile(filepath.Join(store.DataDir(), "last-profile"), []byte("../etc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := store.LoadLastProfile(); got != "" {
		t.Errorf("LoadLastProfile() = %q for a corrupted marker, want \"\"", got)
	}
}
