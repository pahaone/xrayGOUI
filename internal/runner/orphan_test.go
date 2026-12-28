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

// TestIsOwnConfig covers the ownership check by the "-c" config path: an
// xray.exe started from another location with our config is still ours.
func TestIsOwnConfig(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	inside := filepath.Join(dataDir, "profiles", "IPv4", "config.json")
	tests := []struct {
		name string
		cfg  string
		want bool
	}{
		{"our profile config", inside, true},
		{"redundant elements", filepath.Join(dataDir, "profiles", "x", "..", "IPv4", "config.json"), true},
		{"profiles dir itself", filepath.Join(dataDir, "profiles"), true},
		{"other data dir", filepath.Join(t.TempDir(), "profiles", "IPv4", "config.json"), false},
		{"sibling folder", filepath.Join(dataDir, "profiles-extra", "IPv4", "config.json"), false},
		{"outside config", filepath.Join(dataDir, "settings.json"), false},
		{"empty config", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isOwnConfig(tc.cfg, dataDir); got != tc.want {
				t.Errorf("isOwnConfig(%q, %q) = %v, want %v", tc.cfg, dataDir, got, tc.want)
			}
		})
	}
	if isOwnConfig(inside, "") {
		t.Error("isOwnConfig with an empty dataDir must be false")
	}
}

// TestParseXrayProcLine covers the Win32_Process enumeration output parsing.
func TestParseXrayProcLine(t *testing.T) {
	p, ok := parseXrayProcLine("1234|G:\\App\\Xray\\xray.exe|G:\\App\\Xray\\xray.exe run -c cfg.json\r")
	if !ok || p.pid != 1234 || p.path != `G:\App\Xray\xray.exe` || p.cmd != `G:\App\Xray\xray.exe run -c cfg.json` {
		t.Errorf("parseXrayProcLine full line: %+v, ok=%v", p, ok)
	}
	// Access denied: path and command line are empty.
	p, ok = parseXrayProcLine("42||")
	if !ok || p.pid != 42 || p.path != "" || p.cmd != "" {
		t.Errorf("parseXrayProcLine empty fields: %+v, ok=%v", p, ok)
	}
	// A "|" inside the command line must not break the split.
	p, ok = parseXrayProcLine(`7|C:\xray.exe|xray.exe run -c "a|b.json"`)
	if !ok || p.cmd != `xray.exe run -c "a|b.json"` {
		t.Errorf("parseXrayProcLine pipe in cmdline: %+v, ok=%v", p, ok)
	}
	for _, bad := range []string{"", "  ", "abc|path|cmd", "0|path|cmd", "-3|path|cmd"} {
		if _, ok := parseXrayProcLine(bad); ok {
			t.Errorf("parseXrayProcLine(%q) must fail", bad)
		}
	}
}

// TestParseListenPortLine covers the TCP listener enumeration output parsing.
func TestParseListenPortLine(t *testing.T) {
	pid, port, ok := parseListenPortLine("1234|1080\r")
	if !ok || pid != 1234 || port != 1080 {
		t.Errorf("parseListenPortLine valid: pid=%d port=%d ok=%v", pid, port, ok)
	}
	for _, bad := range []string{"", "1234", "abc|1080", "1234|0", "1234|70000", "0|1080"} {
		if _, _, ok := parseListenPortLine(bad); ok {
			t.Errorf("parseListenPortLine(%q) must fail", bad)
		}
	}
}

// TestClassifyXrayProcs covers the split into our orphans (killed) and
// foreign processes on the mixed port (reported, never killed).
func TestClassifyXrayProcs(t *testing.T) {
	exe := filepath.Join("app", "Xray", "xray.exe")
	dataDir := filepath.Join("app", "data")
	ourCfg := filepath.Join(dataDir, "profiles", "IPv4", "config.json")
	otherExe := filepath.Join("other", "xray.exe")
	procs := []xrayProc{
		{pid: 1, path: exe, cmd: exe + " run -c " + ourCfg},              // ours by path
		{pid: 2, path: otherExe, cmd: otherExe + " run -c " + ourCfg},    // ours by config
		{pid: 3, path: otherExe, cmd: otherExe + " run -c foreign.json"}, // foreign on our port
		{pid: 4, path: otherExe, cmd: otherExe + " run"},                 // foreign elsewhere
		{pid: 5, path: "", cmd: ""},                                      // unknown — left alone
	}
	listeners := map[int][]int{3: {1080, 2000}, 4: {2080}, 5: {1080}}
	ours, foreign := classifyXrayProcs(procs, exe, dataDir, 1080, listeners)
	if len(ours) != 2 || ours[0].pid != 1 || ours[1].pid != 2 {
		t.Errorf("ours = %+v, want PIDs 1 and 2", ours)
	}
	if len(foreign) != 1 || foreign[0].PID != 3 || foreign[0].Port != 1080 || foreign[0].Path != otherExe {
		t.Errorf("foreign = %+v, want PID 3 on port 1080", foreign)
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
