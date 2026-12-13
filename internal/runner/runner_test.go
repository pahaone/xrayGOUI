package runner

import "testing"

func TestParseXrayVersion(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			"real output",
			"Xray 26.11.9 (Xray, Penetrates Everything.) 676eaf6 (go1.27.3 windows/amd64)\nA unified platform for anti-censorship.\n",
			"26.11.9",
		},
		{
			"crlf line endings",
			"Xray 25.10.15 (Xray, Penetrates Everything.) abc1234 (go1.24.0 linux/amd64)\r\n",
			"25.10.15",
		},
		{
			"lowercase prefix",
			"xray 24.11.10 (Xray, Penetrates Everything.) Custom\n",
			"24.11.10",
		},
		{
			"empty output",
			"",
			"",
		},
		{
			"unexpected output",
			"some error happened\n",
			"",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseXrayVersion(tc.in); got != tc.want {
				t.Errorf("parseXrayVersion(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
