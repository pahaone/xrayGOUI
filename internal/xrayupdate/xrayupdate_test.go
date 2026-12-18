package xrayupdate

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"26.11.9", "26.11.9", 0},
		{"v26.11.9", "26.11.9", 0},
		{"26.11.10", "26.11.9", 1},
		{"26.11.9", "26.11.10", -1},
		{"27.1.0", "26.99.99", 1},
		{"1.8.4", "1.8", 1},
		{"1.8", "1.8.0", 0},
		{"", "0.0.1", -1},
		{"26.11.9-beta", "26.11.9", 0}, // non-numeric segments count as 0
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestAssetNameFor(t *testing.T) {
	cases := []struct{ goos, goarch, want string }{
		{"windows", "amd64", "Xray-windows-64.zip"},
		{"windows", "386", "Xray-windows-32.zip"},
		{"windows", "arm64", "Xray-windows-arm64-v8a.zip"},
		{"linux", "amd64", "Xray-linux-64.zip"},
		{"darwin", "arm64", "Xray-macos-arm64-v8a.zip"},
		{"plan9", "amd64", ""},
	}
	for _, c := range cases {
		if got := AssetNameFor(c.goos, c.goarch); got != c.want {
			t.Errorf("AssetNameFor(%q, %q) = %q, want %q", c.goos, c.goarch, got, c.want)
		}
	}
}

func TestExtractBinary(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "x.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create(BinaryName())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("fake-binary")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := extractBinary(zipPath, BinaryName())
	if err != nil {
		t.Fatalf("extractBinary: %v", err)
	}
	if string(data) != "fake-binary" {
		t.Errorf("got %q, want %q", data, "fake-binary")
	}

	if _, err := extractBinary(zipPath, "missing.exe"); err == nil {
		t.Error("expected an error for a missing file")
	}
}

func TestStatusNoRelease(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "Xray", "xray.exe"))
	m.SetVersionFn(func() string { return "" })
	st := m.Status()
	if st.Installed {
		t.Error("installed must be false for a missing executable")
	}
	if st.LatestVersion != "" || st.UpdateAvailable {
		t.Error("no release checked yet — no update info expected")
	}
}
