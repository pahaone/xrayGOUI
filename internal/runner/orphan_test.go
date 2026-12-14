package runner

import "testing"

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
	for _, tc := range tests {
		if got := sameExecutablePath(tc.a, tc.b); got != tc.want {
			t.Errorf("sameExecutablePath(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
