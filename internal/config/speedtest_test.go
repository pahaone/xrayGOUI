package config

import "testing"

// TestNormalizeSpeedtestURL checks the speed test URL validation: an empty
// value means the default endpoint, only absolute http/https URLs are accepted.
func TestNormalizeSpeedtestURL(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"", DefaultSpeedtestURL, false},
		{"   ", DefaultSpeedtestURL, false},
		{"https://speed.cloudflare.com/__down?bytes=5000000", "https://speed.cloudflare.com/__down?bytes=5000000", false},
		{"http://example.com/file.bin", "http://example.com/file.bin", false},
		{" https://example.com/f ", "https://example.com/f", false},
		{"ftp://example.com/file", "", true},
		{"not a url", "", true},
		{"/relative/path", "", true},
		{"https://", "", true},
	}
	for _, c := range cases {
		got, err := NormalizeSpeedtestURL(c.in)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("NormalizeSpeedtestURL(%q) = %q, %v; want %q, err=%v", c.in, got, err, c.want, c.wantErr)
		}
	}
}

// TestSettingsSpeedtestURLFallback: an invalid stored URL is replaced by the
// default endpoint when the settings are loaded.
func TestSettingsSpeedtestURLFallback(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st := DefaultSettings()
	st.SpeedtestURL = "ftp://bad"
	if err := store.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if got.SpeedtestURL != DefaultSpeedtestURL {
		t.Errorf("SpeedtestURL = %q, want the default %q", got.SpeedtestURL, DefaultSpeedtestURL)
	}
}
