// Package xrayupdate checks for fresh Xray-core releases on GitHub and
// installs/updates the Xray binary (Xray\xray.exe). The flow follows the
// official install script (XTLS/Xray-install/install-release.sh): the latest
// release is fetched from the GitHub API, the platform asset archive is
// downloaded, its SHA256 digest (published in the API response) is verified
// and the binary inside is extracted over the current one.
package xrayupdate

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"xraygoui/internal/version"
)

const (
	// latestReleaseURL is the GitHub API endpoint returning the newest
	// stable (non-prerelease) Xray-core release — the same source the
	// official install-release.sh script uses.
	latestReleaseURL = "https://api.github.com/repos/XTLS/Xray-core/releases/latest"

	// checkInterval is how often the background checker refreshes the
	// cached release info — once a day (plus one check at startup).
	checkInterval = 24 * time.Hour
	// checkThrottle is the minimum pause between repeated checks after a
	// failure, so the GitHub API is not spammed.
	checkThrottle = 5 * time.Minute

	// maxDownload limits the archive download (128 MB).
	maxDownload = 128 << 20
	// maxBinary limits the extracted executable (128 MB).
	maxBinary = 128 << 20
)

// Release describes the latest Xray-core release relevant for this platform.
type Release struct {
	Version     string    `json:"version"` // without the leading "v"
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"publishedAt"`
	AssetName   string    `json:"assetName"`
	AssetURL    string    `json:"assetUrl"`
	AssetSize   int64     `json:"assetSize"`
	Digest      string    `json:"digest"` // "sha256:<hex>" as published by GitHub
}

// InstallState is the result of the last install/update attempt.
type InstallState struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Version string    `json:"version,omitempty"` // version that was installed
	Error   string    `json:"error,omitempty"`
}

// Status is the API representation of the Xray core state.
type Status struct {
	Installed        bool          `json:"installed"`
	InstalledVersion string        `json:"installedVersion,omitempty"`
	LatestVersion    string        `json:"latestVersion,omitempty"`
	UpdateAvailable  bool          `json:"updateAvailable"`
	PublishedAt      time.Time     `json:"publishedAt,omitempty"`
	CheckedAt        time.Time     `json:"checkedAt,omitempty"`
	CheckError       string        `json:"checkError,omitempty"`
	Installing       bool          `json:"installing"`
	LastInstall      *InstallState `json:"lastInstall,omitempty"`
	Supported        bool          `json:"supported"` // a release asset exists for this platform
}

// ghRelease is the subset of the GitHub API release object we need.
type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
		Digest             string `json:"digest"`
	} `json:"assets"`
}

// Manager checks for new Xray releases and installs/updates the binary.
type Manager struct {
	exePath string
	client  *http.Client

	mu          sync.Mutex
	release     *Release
	checkedAt   time.Time
	checkErr    string
	lastInst    *InstallState
	installBusy bool

	versionFn func() string // returns the currently installed Xray version ("" if none)

	installMu sync.Mutex // serializes installs
}

// New creates a manager for the Xray executable at the given path.
func New(exePath string) *Manager {
	return &Manager{
		exePath:   exePath,
		client:    &http.Client{Timeout: 5 * time.Minute},
		versionFn: func() string { return "" },
	}
}

// SetVersionFn sets the function returning the installed Xray version
// (empty string when Xray is not installed or the version is unknown).
func (m *Manager) SetVersionFn(fn func() string) {
	if fn == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.versionFn = fn
}

// Start launches the background checker: an immediate check and then a
// refresh every checkInterval.
func (m *Manager) Start() {
	go func() {
		_ = m.Check(false)
		t := time.NewTicker(checkInterval)
		defer t.Stop()
		for range t.C {
			_ = m.Check(false)
		}
	}()
}

// Check fetches the latest release info. Without force the cached result
// (younger than checkInterval) is reused; repeated failures are throttled
// by checkThrottle. The error is cached for the status view.
func (m *Manager) Check(force bool) error {
	m.mu.Lock()
	fresh := m.release != nil && time.Since(m.checkedAt) < checkInterval
	failedRecently := m.checkErr != "" && time.Since(m.checkedAt) < checkThrottle
	prevErr := m.checkErr
	m.mu.Unlock()
	if !force && (fresh || failedRecently) {
		if prevErr == "" {
			return nil
		}
		return fmt.Errorf("%s", prevErr)
	}

	rel, err := fetchLatestRelease(m.client)
	m.mu.Lock()
	m.checkedAt = time.Now()
	if err != nil {
		m.checkErr = err.Error()
		m.mu.Unlock()
		return err
	}
	m.release = rel
	m.checkErr = ""
	m.mu.Unlock()
	return nil
}

// fetchLatestRelease queries the GitHub API and picks the asset matching
// the current platform.
func fetchLatestRelease(client *http.Client) (*Release, error) {
	req, err := http.NewRequest(http.MethodGet, latestReleaseURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "xrayGOUI/"+version.Current())
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("не удалось скачать информацию о релизах: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API вернул %s при проверке релизов", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать ответ GitHub API: %w", err)
	}
	var gh ghRelease
	if err := json.Unmarshal(data, &gh); err != nil {
		return nil, fmt.Errorf("некорректный ответ GitHub API: %w", err)
	}
	rel := &Release{
		Version:     strings.TrimPrefix(gh.TagName, "v"),
		Prerelease:  gh.Prerelease,
		PublishedAt: gh.PublishedAt,
	}
	assetName := AssetNameFor(runtime.GOOS, runtime.GOARCH)
	if assetName == "" {
		return rel, nil // no asset for this platform — install is unsupported
	}
	for _, a := range gh.Assets {
		if a.Name == assetName {
			rel.AssetName = a.Name
			rel.AssetURL = a.BrowserDownloadURL
			rel.AssetSize = a.Size
			rel.Digest = a.Digest
			break
		}
	}
	if rel.AssetURL == "" {
		return nil, fmt.Errorf("в релизе %s нет архива %s для этой платформы", rel.Version, assetName)
	}
	return rel, nil
}

// AssetNameFor returns the release archive name for the given platform
// (same naming scheme as the official install-release.sh script).
func AssetNameFor(goos, goarch string) string {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return "Xray-windows-64.zip"
	case "windows/386":
		return "Xray-windows-32.zip"
	case "windows/arm64":
		return "Xray-windows-arm64-v8a.zip"
	case "linux/amd64":
		return "Xray-linux-64.zip"
	case "linux/386":
		return "Xray-linux-32.zip"
	case "linux/arm64":
		return "Xray-linux-arm64-v8a.zip"
	case "linux/arm":
		return "Xray-linux-arm32-v7a.zip"
	case "darwin/amd64":
		return "Xray-macos-64.zip"
	case "darwin/arm64":
		return "Xray-macos-arm64-v8a.zip"
	}
	return ""
}

// BinaryName returns the name of the Xray executable inside the archive.
func BinaryName() string {
	if runtime.GOOS == "windows" {
		return "xray.exe"
	}
	return "xray"
}

// Status returns the current state: whether Xray is installed, its version,
// the latest release and whether an update (or a first install) is possible.
func (m *Manager) Status() *Status {
	_, statErr := os.Stat(m.exePath)
	m.mu.Lock()
	st := &Status{
		Installed:  statErr == nil,
		Supported:  AssetNameFor(runtime.GOOS, runtime.GOARCH) != "",
		Installing: m.installBusy,
		CheckedAt:  m.checkedAt,
		CheckError: m.checkErr,
	}
	if m.lastInst != nil {
		li := *m.lastInst
		st.LastInstall = &li
	}
	versionFn := m.versionFn
	if m.release != nil {
		st.LatestVersion = m.release.Version
		st.PublishedAt = m.release.PublishedAt
	}
	m.mu.Unlock()
	if versionFn != nil {
		st.InstalledVersion = versionFn()
	}
	if st.LatestVersion != "" && CompareVersions(st.LatestVersion, st.InstalledVersion) > 0 {
		st.UpdateAvailable = true
	}
	return st
}

// Install downloads the latest release archive, verifies its SHA256 digest,
// extracts the Xray binary and replaces the current executable. The caller
// is responsible for stopping the running Xray first (Windows cannot replace
// a running executable). Returns the installed version.
func (m *Manager) Install() (string, error) {
	if !m.installMu.TryLock() {
		return "", fmt.Errorf("установка уже выполняется")
	}
	m.mu.Lock()
	m.installBusy = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.installBusy = false
		m.mu.Unlock()
		m.installMu.Unlock()
	}()

	if err := m.Check(false); err != nil {
		return "", err
	}
	m.mu.Lock()
	rel := m.release
	m.mu.Unlock()
	if rel == nil || rel.AssetURL == "" {
		return "", fmt.Errorf("свежий релиз не определён")
	}

	// Download the archive into a temporary file.
	tmpZip, err := os.CreateTemp("", "xray-update-*.zip")
	if err != nil {
		return "", err
	}
	tmpZipName := tmpZip.Name()
	defer os.Remove(tmpZipName)

	hash := sha256.New()
	n, err := downloadTo(m.client, rel.AssetURL, io.MultiWriter(tmpZip, hash))
	if err != nil {
		_ = tmpZip.Close()
		return "", err
	}
	if err := tmpZip.Close(); err != nil {
		return "", err
	}
	if n == 0 {
		return "", fmt.Errorf("архив %s пустой", rel.AssetName)
	}

	// Verify the digest published by GitHub (the equivalent of the signature
	// check in the official install-release.sh script).
	if rel.Digest != "" {
		want, ok := strings.CutPrefix(rel.Digest, "sha256:")
		if !ok {
			return "", fmt.Errorf("неизвестный формат контрольной суммы %q", rel.Digest)
		}
		got := hex.EncodeToString(hash.Sum(nil))
		if !strings.EqualFold(got, want) {
			return "", fmt.Errorf("контрольная сумма архива не совпала (ожидалось %s)", want)
		}
	}

	// Extract the binary from the archive.
	binData, err := extractBinary(tmpZipName, BinaryName())
	if err != nil {
		return "", err
	}

	// Write next to the target and rename atomically; the directory may not
	// exist yet on a first install.
	if err := os.MkdirAll(filepath.Dir(m.exePath), 0o755); err != nil {
		return "", err
	}
	tmpBin := m.exePath + ".new"
	perm := os.FileMode(0o644)
	if runtime.GOOS != "windows" {
		perm = 0o755
	}
	if err := os.WriteFile(tmpBin, binData, perm); err != nil {
		return "", fmt.Errorf("не удалось записать %s: %w", tmpBin, err)
	}
	if err := os.Rename(tmpBin, m.exePath); err != nil {
		_ = os.Remove(tmpBin)
		return "", fmt.Errorf("не удалось заменить %s (Xray, возможно, запущен?): %w", filepath.Base(m.exePath), err)
	}

	m.mu.Lock()
	m.lastInst = &InstallState{At: time.Now(), OK: true, Version: rel.Version}
	m.mu.Unlock()
	return rel.Version, nil
}

// downloadTo fetches rawURL and streams the body into w, limiting the total
// size to maxDownload. Returns the number of bytes written.
func downloadTo(client *http.Client, rawURL string, w io.Writer) (int64, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "xrayGOUI/"+version.Current())
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("не удалось скачать %s: %w", filepath.Base(rawURL), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("сервер вернул %s при скачивании %s", resp.Status, filepath.Base(rawURL))
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, maxDownload+1))
	if err != nil {
		return n, fmt.Errorf("не удалось скачать %s: %w", filepath.Base(rawURL), err)
	}
	if n > maxDownload {
		return 0, fmt.Errorf("архив больше %d МБ", maxDownload>>20)
	}
	return n, nil
}

// extractBinary reads the named file out of a zip archive (matching by base
// name, since Xray zips keep the binary in the archive root).
func extractBinary(zipPath, name string) ([]byte, error) {
	f, err := os.Open(zipPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(f, fi.Size())
	if err != nil {
		return nil, fmt.Errorf("некорректный архив: %w", err)
	}
	for _, fh := range zr.File {
		if filepath.Base(fh.Name) != name || fh.FileInfo().IsDir() {
			continue
		}
		rc, err := fh.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, maxBinary+1))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("не удалось распаковать %s: %w", name, err)
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("файл %s в архиве пустой", name)
		}
		if int64(len(data)) > maxBinary {
			return nil, fmt.Errorf("%s в архиве больше %d МБ", name, maxBinary>>20)
		}
		return data, nil
	}
	return nil, fmt.Errorf("файл %s не найден в архиве", name)
}

// CompareVersions compares two dotted version numbers ("26.11.9", optionally
// with a leading "v"). It returns -1, 0 or 1. Segments are compared by their
// leading digits (so "9-beta" equals "9"); non-numeric segments count 0.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var na, nb int
		if i < len(pa) {
			na = leadingInt(strings.TrimSpace(pa[i]))
		}
		if i < len(pb) {
			nb = leadingInt(strings.TrimSpace(pb[i]))
		}
		if na != nb {
			if na < nb {
				return -1
			}
			return 1
		}
	}
	return 0
}

// leadingInt parses the leading digits of s ("9-beta" → 9); it returns 0
// when the segment does not start with a digit.
func leadingInt(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[:i])
	return n
}
