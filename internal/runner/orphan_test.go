package runner

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestConfigPathFromCommandLine(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			"unquoted path",
			`G:\tools\Xray\xray.exe run -c G:\tools\data\profiles\IPv4\config.json`,
			`G:\tools\data\profiles\IPv4\config.json`,
		},
		{
			"quoted path with spaces",
			`"C:\Program Files\Xray\xray.exe" run -c "C:\My Data\profiles\a b\config.json"`,
			`C:\My Data\profiles\a b\config.json`,
		},
		{"no -c argument", `G:\xray.exe run`, ""},
		{"empty", "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := configPathFromCommandLine(tc.in); got != tc.want {
				t.Errorf("configPathFromCommandLine(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSameExecutablePath(t *testing.T) {
	// Windows paths are case-insensitive and use backslashes; on Unix the
	// comparison is case-sensitive with forward slashes. The path cleaning
	// works with native separators on any platform.
	tests := []struct {
		a, b string
		want bool
	}{
		{`G:\App\Xray\xray.exe`, `g:\app\Xray\xray.exe`, true},
		{`G:\App\Xray\xray.exe`, `g:\app\xray\..\Xray\xray.exe`, true},
		{`  G:\App\Xray\xray.exe  `, `G:\App\Xray\xray.exe`, true},
		{`G:\App\Xray\xray.exe`, `G:\Other\xray.exe`, false},
		{``, `G:\App\Xray\xray.exe`, false},
	}
	if runtime.GOOS != "windows" {
		// On Unix backslashes are not separators, so the Windows literals
		// above do not exercise the path cleaning; use native paths instead.
		tests = []struct {
			a, b string
			want bool
		}{
			{"/app/Xray/xray", "/app/Xray/xray", true},
			{"/app/Xray/xray", "/app/xray/../Xray/xray", true},
			{"  /app/Xray/xray  ", "/app/Xray/xray", true},
			{"/app/Xray/xray", "/app/xray/xray", false}, // case-sensitive on Unix
			{"/app/Xray/xray", "/other/xray", false},
			{"", "/app/Xray/xray", false},
		}
	}
	for _, tc := range tests {
		if got := sameExecutablePath(tc.a, tc.b); got != tc.want {
			t.Errorf("sameExecutablePath(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

// TestConfigPathFromCommandLineNativePath covers the "-c" parsing with the
// platform separator (the helper is used by the Linux orphan detection too).
func TestConfigPathFromCommandLineNativePath(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "profiles", "IPv4", "config.json")
	cmdline := filepath.Join(t.TempDir(), "xray") + " run -c " + cfg
	if got := configPathFromCommandLine(cmdline); got != cfg {
		t.Errorf("configPathFromCommandLine = %q, want %q", got, cfg)
	}
	quoted := "xray run -c \"" + cfg + "\""
	if !strings.Contains(quoted, cfg) || configPathFromCommandLine(quoted) != cfg {
		t.Errorf("quoted -c parsing failed: %q", configPathFromCommandLine(quoted))
	}
}
