package appupdate

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.23.2", "1.23.2", 0},
		{"v1.23.2", "1.23.2", 0},
		{"1.23.3", "1.23.2", 1},
		{"1.23.2", "1.23.3", -1},
		{"1.24.0", "1.23.99", 1},
		{"1.9.0", "1.10.0", -1},
		{"2.0.0", "1.99.99", 1},
		{"1.8", "1.8.0", 0},
		{"", "1.0.0", -1},
		{"1.23.2-beta", "1.23.2", 0}, // non-numeric segments count as 0
	}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestAssetNameFor(t *testing.T) {
	cases := []struct{ ver, goos, goarch, want string }{
		{"1.23.2", "windows", "amd64", "xraygoui-1.23.2-windows-x64.zip"},
		{"1.0.0", "linux", "amd64", ""},
		{"1.0.0", "darwin", "arm64", ""},
		{"1.0.0", "windows", "arm64", ""},
	}
	for _, c := range cases {
		if got := assetNameFor(c.ver, c.goos, c.goarch); got != c.want {
			t.Errorf("assetNameFor(%q, %q, %q) = %q, want %q", c.ver, c.goos, c.goarch, got, c.want)
		}
	}
}

func TestParseDigest(t *testing.T) {
	h := strings.Repeat("a", 64)
	got, err := parseDigest("sha256:" + h)
	if err != nil || got != h {
		t.Errorf("parseDigest valid = %q, %v", got, err)
	}
	if _, err := parseDigest("md5:" + h); err == nil {
		t.Error("expected an error for an unknown digest algorithm")
	}
	if _, err := parseDigest("sha256:xyz"); err == nil {
		t.Error("expected an error for a malformed digest")
	}
}

func TestParseSha256Hex(t *testing.T) {
	h := strings.Repeat("b", 64)
	if got, err := parseSha256Hex(h + "  xraygoui-1.0.0-windows-x64.zip\n"); err != nil || got != h {
		t.Errorf("parseSha256Hex = %q, %v", got, err)
	}
	if got, err := parseSha256Hex("SHA256 (" + h + ") = " + h); err != nil || got != h {
		t.Errorf("parseSha256Hex (openssl style) = %q, %v", got, err)
	}
	if _, err := parseSha256Hex("no digest here"); err == nil {
		t.Error("expected an error when no digest is present")
	}
}

// makeZip builds a zip archive with the given entries in a temp folder.
func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "release.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractArchive(t *testing.T) {
	exeName := "xraygoui.exe"
	if runtime.GOOS != "windows" {
		exeName = "xraygoui"
	}
	zipPath := makeZip(t, map[string]string{
		"xraygoui/" + exeName:         "fake-exe",
		"xraygoui/web/index.html":     "<html>",
		"xraygoui/Xray/xray.exe":      "fake-xray",
		"xraygoui/data/settings.json": "{}",
	})
	dest := t.TempDir()
	root, err := extractArchive(zipPath, dest)
	if err != nil {
		t.Fatalf("extractArchive: %v", err)
	}
	if filepath.Base(root) != "xraygoui" {
		t.Errorf("dist root = %q, want .../xraygoui", root)
	}
	data, err := os.ReadFile(filepath.Join(root, exeName))
	if err != nil || string(data) != "fake-exe" {
		t.Errorf("extracted exe = %q, %v", data, err)
	}
}

func TestExtractArchiveRejectsZipSlip(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"../evil.txt": "bad",
	})
	if _, err := extractArchive(zipPath, t.TempDir()); err == nil {
		t.Error("expected an error for a path traversal entry")
	}
}

func TestExtractArchiveRequiresExe(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"xraygoui/web/index.html": "<html>",
	})
	if _, err := extractArchive(zipPath, t.TempDir()); err == nil {
		t.Error("expected an error when xraygoui.exe is missing")
	}
}

func TestStatusNoRelease(t *testing.T) {
	m := New(filepath.Join(t.TempDir(), "xraygoui.exe"))
	st := m.Status()
	if st.CurrentVersion == "" {
		t.Error("CurrentVersion must not be empty")
	}
	if st.LatestVersion != "" || st.UpdateAvailable {
		t.Error("no release checked yet — no update info expected")
	}
}

func TestFetchLatestRelease(t *testing.T) {
	if !supportedPlatform(runtime.GOOS, runtime.GOARCH) {
		t.Skipf("self-update is not supported on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	wantAsset := assetNameFor("1.23.2", runtime.GOOS, runtime.GOARCH)
	h := strings.Repeat("c", 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("Accept header = %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tag_name":"v1.23.2",
			"published_at":"2026-12-17T00:00:00Z",
			"assets":[
				{"name":"xraygoui-1.23.2-windows-x64.zip","browser_download_url":"https://example.invalid/a.zip","size":123,"digest":"sha256:` + h + `"},
				{"name":"xraygoui-1.23.2-windows-x64.zip.sha256","browser_download_url":"https://example.invalid/a.zip.sha256","size":65}
			]
		}`))
	}))
	defer srv.Close()

	m := New(filepath.Join(t.TempDir(), "xraygoui.exe"))
	m.latestURL = srv.URL
	if err := m.Check(true); err != nil {
		t.Fatalf("Check: %v", err)
	}
	st := m.Status()
	if st.LatestVersion != "1.23.2" {
		t.Errorf("LatestVersion = %q", st.LatestVersion)
	}
	if st.CheckError != "" {
		t.Errorf("CheckError = %q", st.CheckError)
	}
	m.mu.Lock()
	rel := m.release
	m.mu.Unlock()
	if rel == nil || rel.AssetName != wantAsset {
		t.Errorf("release = %+v, want asset %q", rel, wantAsset)
	}
	if rel != nil && rel.Digest != "sha256:"+h {
		t.Errorf("Digest = %q", rel.Digest)
	}
	// An older latest release must not trigger an update.
	if st.UpdateAvailable && CompareVersions(st.LatestVersion, st.CurrentVersion) <= 0 {
		t.Error("UpdateAvailable must be false when the latest version is not newer")
	}
}

func TestFetchLatestReleaseAPIFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusForbidden)
	}))
	defer srv.Close()
	m := New(filepath.Join(t.TempDir(), "xraygoui.exe"))
	m.latestURL = srv.URL
	if err := m.Check(true); err == nil {
		t.Fatal("expected an error from a 403 response")
	}
	st := m.Status()
	if st.CheckError == "" {
		t.Error("CheckError must be set after a failed check")
	}
	// The cached failure is reused without hitting the API again.
	if err := m.Check(false); err == nil {
		t.Error("expected the cached error to be returned")
	}
}

func TestSha256RoundTrip(t *testing.T) {
	// Sanity check: the digest helpers agree with crypto/sha256.
	body := "hello update"
	sum := sha256.Sum256([]byte(body))
	if got, err := parseDigest("sha256:" + hex.EncodeToString(sum[:])); err != nil || got != hex.EncodeToString(sum[:]) {
		t.Errorf("parseDigest round trip = %q, %v", got, err)
	}
}

// buildReleaseZip creates a release archive in memory.
func buildReleaseZip(t *testing.T) []byte {
	t.Helper()
	exeName := "xraygoui.exe"
	if runtime.GOOS != "windows" {
		exeName = "xraygoui"
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"xraygoui/" + exeName:     "fake-exe",
		"xraygoui/web/index.html": "<html>",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestStageRelease(t *testing.T) {
	data := buildReleaseZip(t)
	sum := sha256.Sum256(data)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release.zip":
			_, _ = w.Write(data)
		case "/release.zip.sha256":
			_, _ = w.Write([]byte(hex.EncodeToString(sum[:]) + "  release.zip\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	m := New(filepath.Join(t.TempDir(), "xraygoui.exe"))
	rel := &Release{
		Version:   "1.24.0",
		AssetName: "release.zip",
		AssetURL:  srv.URL + "/release.zip",
		Digest:    "sha256:" + hex.EncodeToString(sum[:]),
	}
	root, err := m.stageRelease(rel, t.TempDir())
	if err != nil {
		t.Fatalf("stageRelease: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Errorf("dist root %q: %v", root, err)
	}

	// Without a digest in the API response the .sha256 file is used.
	rel2 := &Release{Version: "1.24.0", AssetName: "release.zip", AssetURL: srv.URL + "/release.zip"}
	if _, err := m.stageRelease(rel2, t.TempDir()); err != nil {
		t.Fatalf("stageRelease with .sha256 fallback: %v", err)
	}

	// A mismatching digest must abort the update.
	rel3 := &Release{Version: "1.24.0", AssetName: "release.zip", AssetURL: srv.URL + "/release.zip",
		Digest: "sha256:" + strings.Repeat("0", 64)}
	if _, err := m.stageRelease(rel3, t.TempDir()); err == nil {
		t.Error("expected a checksum mismatch error")
	}
}
