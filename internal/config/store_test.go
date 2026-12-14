package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestProfileNameOfConfig covers the profile-name extraction from a generated
// config.json path (used to resume the profile of an orphan Xray process).
func TestProfileNameOfConfig(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{`G:\data\profiles\my-vless_1\config.json`, "my-vless_1"},
		{`g:\Data\Profiles\Test\config.json`, "Test"},
		{`config.json`, ""},
		{`G:\config.json`, ""},
		{"", ""},
		{`G:\data\profiles\bad name\config.json`, ""},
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
