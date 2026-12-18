package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAssetName(t *testing.T) {
	cases := []struct {
		ver, goos, goarch string
		want              string
		wantErr           bool
	}{
		{"1.25.0", "windows", "amd64", "xraygoui-1.25.0-windows-x64.zip", false},
		{"1.25.0", "linux", "amd64", "xraygoui-1.25.0-linux-x64.zip", false},
		{"1.25.0", "linux", "arm64", "xraygoui-1.25.0-linux-arm64.zip", false},
		{"1.25.0", "darwin", "amd64", "", true},
		{"1.25.0", "windows", "mips", "", true},
	}
	for _, c := range cases {
		got, err := assetName(c.ver, c.goos, c.goarch)
		if c.wantErr {
			if err == nil {
				t.Errorf("assetName(%q, %q, %q) = %q, want error", c.ver, c.goos, c.goarch, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("assetName(%q, %q, %q) = %q, %v, want %q", c.ver, c.goos, c.goarch, got, err, c.want)
		}
	}
}

func TestXrayReleaseHint(t *testing.T) {
	if got := xrayReleaseHint("windows", "amd64"); got != "windows-64" {
		t.Errorf("xrayReleaseHint(windows/amd64) = %q", got)
	}
	if got := xrayReleaseHint("linux", "amd64"); got != "linux-64" {
		t.Errorf("xrayReleaseHint(linux/amd64) = %q", got)
	}
}

// TestZipDirPreservesExecModes verifies that the executable files are stored
// in the archive as 0755 even when the build host has no exec bits (Windows)
// or the source file is not executable.
func TestZipDirPreservesExecModes(t *testing.T) {
	base := t.TempDir()
	appDir := filepath.Join(base, "xraygoui")
	files := map[string]struct {
		body string
		mode os.FileMode
	}{
		"xraygoui":           {"app", 0o644},
		"Xray/xray":          {"core", 0o644},
		"web/index.html":     {"<html>", 0o644},
		"data/settings.json": {"{}", 0o600},
		"Xray/wintun.dll":    {"dll", 0o644},
	}
	for rel, f := range files {
		p := filepath.Join(appDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f.body), f.mode); err != nil {
			t.Fatal(err)
		}
	}

	zipPath := filepath.Join(base, "xraygoui-test.zip")
	if err := zipDir(appDir, zipPath); err != nil {
		t.Fatalf("zipDir: %v", err)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()

	modes := make(map[string]os.FileMode, len(zr.File))
	for _, f := range zr.File {
		modes[strings.TrimSuffix(f.Name, "/")] = f.Mode()
		if !strings.HasPrefix(f.Name, "xraygoui/") {
			t.Errorf("entry %q has no top-level folder prefix", f.Name)
		}
	}
	for _, execName := range []string{"xraygoui/xraygoui", "xraygoui/Xray/xray"} {
		m, ok := modes[execName]
		if !ok {
			t.Errorf("archive has no %s entry", execName)
			continue
		}
		if runtime.GOOS != "windows" && m.Perm() != 0o755 {
			t.Errorf("%s mode = %o, want 755", execName, m.Perm())
		}
	}
	if m := modes["xraygoui/web/index.html"]; m != 0 && m.Perm() != 0o644 {
		t.Errorf("web/index.html mode = %o, want 644", m.Perm())
	}
}

func TestWriteSha256(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "xraygoui-1.25.0-linux-x64.zip")
	body := []byte("archive-bytes")
	if err := os.WriteFile(zipPath, body, 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := writeSha256(zipPath)
	if err != nil {
		t.Fatalf("writeSha256: %v", err)
	}
	want := sha256.Sum256(body)
	wantHex := hex.EncodeToString(want[:])
	if sum != wantHex {
		t.Errorf("writeSha256 = %q, want %q", sum, wantHex)
	}
	data, err := os.ReadFile(zipPath + ".sha256")
	if err != nil {
		t.Fatal(err)
	}
	lineWant := wantHex + "  " + filepath.Base(zipPath) + "\n"
	if string(data) != lineWant {
		t.Errorf("sha256 file = %q, want %q", data, lineWant)
	}
}
