// Package appupdate checks for fresh xrayGOUI releases on GitHub and
// updates the application on explicit user request. The background checker
// only reads the latest release metadata (once a day and at startup) and
// never downloads or installs anything on its own.
//
// The install flow mirrors the one-command installer (install.ps1): the
// latest release archive is downloaded, verified against its SHA256 digest
// and unpacked into a temporary folder. A helper PowerShell script then
// waits for the running application to exit, replaces the distribution
// files (xraygoui.exe, web\, Xray\, ...), keeps user data (data\) and geo
// data (geodata\) untouched and starts the updated application.
package appupdate

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"xraygoui/internal/version"
)

const (
	// repo is the GitHub repository publishing xrayGOUI releases
	// (the same one used by install.ps1).
	repo = "pahaone/xrayGOUI"

	// latestReleaseURL is the GitHub API endpoint returning the newest
	// stable xrayGOUI release.
	latestReleaseURL = "https://api.github.com/repos/" + repo + "/releases/latest"

	// checkInterval is how often the background checker refreshes the
	// cached release info — once a day (plus one check at startup).
	checkInterval = 24 * time.Hour
	// checkThrottle is the minimum pause between repeated checks after a
	// failure, so the GitHub API is not spammed.
	checkThrottle = 5 * time.Minute

	// maxDownload limits the release archive download (512 MB).
	maxDownload = 512 << 20
	// maxExtractTotal limits the total size of the extracted archive (1 GB).
	maxExtractTotal = 1 << 30
	// maxExtractedFile limits a single extracted file (256 MB).
	maxExtractedFile = 256 << 20
)

// Release describes the latest xrayGOUI release relevant for this platform.
type Release struct {
	Version     string    `json:"version"` // without the leading "v"
	PublishedAt time.Time `json:"publishedAt"`
	AssetName   string    `json:"assetName"`
	AssetURL    string    `json:"assetUrl"`
	AssetSize   int64     `json:"assetSize"`
	Digest      string    `json:"digest"` // "sha256:<hex>" as published by GitHub
}

// InstallState is the result of the last update attempt.
type InstallState struct {
	At      time.Time `json:"at"`
	OK      bool      `json:"ok"`
	Version string    `json:"version,omitempty"` // version that was installed
	Error   string    `json:"error,omitempty"`
}

// Status is the API representation of the xrayGOUI update state.
type Status struct {
	CurrentVersion  string        `json:"currentVersion"`
	LatestVersion   string        `json:"latestVersion,omitempty"`
	UpdateAvailable bool          `json:"updateAvailable"`
	PublishedAt     time.Time     `json:"publishedAt,omitempty"`
	CheckedAt       time.Time     `json:"checkedAt,omitempty"`
	CheckError      string        `json:"checkError,omitempty"`
	Installing      bool          `json:"installing"`
	LastInstall     *InstallState `json:"lastInstall,omitempty"`
	Supported       bool          `json:"supported"` // self-update is available for this platform
}

// ghRelease is the subset of the GitHub API release object we need.
type ghRelease struct {
	TagName     string    `json:"tag_name"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
		Digest             string `json:"digest"`
	} `json:"assets"`
}

// Manager checks for new xrayGOUI releases and installs them on demand.
type Manager struct {
	exePath string
	root    string
	client  *http.Client

	latestURL string // overridable in tests

	mu          sync.Mutex
	release     *Release
	checkedAt   time.Time
	checkErr    string
	lastInst    *InstallState
	installBusy bool

	installMu sync.Mutex // serializes updates
}

// New creates a manager for the xrayGOUI executable at the given path.
func New(exePath string) *Manager {
	return &Manager{
		exePath:   exePath,
		root:      filepath.Dir(exePath),
		client:    &http.Client{Timeout: 10 * time.Minute},
		latestURL: latestReleaseURL,
	}
}

// Start launches the background checker: an immediate check and then a
// refresh every checkInterval. It only fetches the latest release metadata;
// downloading and installing require an explicit Install call.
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

	rel, err := fetchLatestRelease(m.client, m.latestURL)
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
func fetchLatestRelease(client *http.Client, rawURL string) (*Release, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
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
	if gh.TagName == "" {
		return nil, fmt.Errorf("в ответе GitHub API нет версии релиза")
	}
	rel := &Release{
		Version:     strings.TrimPrefix(gh.TagName, "v"),
		PublishedAt: gh.PublishedAt,
	}
	assetName := assetNameFor(rel.Version, runtime.GOOS, runtime.GOARCH)
	if assetName == "" {
		return rel, nil // no asset for this platform — self-update is unsupported
	}
	for _, a := range gh.Assets {
		if strings.EqualFold(a.Name, assetName) {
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

// platformAssetSuffix returns the release archive suffix for the platform
// (same naming scheme as install.ps1 and the published releases).
func platformAssetSuffix(goos, goarch string) string {
	if goos == "windows" && goarch == "amd64" {
		return "-windows-x64.zip"
	}
	return ""
}

// assetNameFor returns the release archive name for the given version and
// platform, e.g. "xraygoui-1.23.2-windows-x64.zip".
func assetNameFor(ver, goos, goarch string) string {
	suffix := platformAssetSuffix(goos, goarch)
	if suffix == "" {
		return ""
	}
	return "xraygoui-" + ver + suffix
}

// supportedPlatform reports whether a self-update asset exists for the
// given platform.
func supportedPlatform(goos, goarch string) bool {
	return platformAssetSuffix(goos, goarch) != ""
}

// Status returns the current state: the running version, the latest release
// and whether an update is available. It never triggers a download.
func (m *Manager) Status() *Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur := version.Current()
	st := &Status{
		CurrentVersion: cur,
		Supported:      supportedPlatform(runtime.GOOS, runtime.GOARCH),
		Installing:     m.installBusy,
		CheckedAt:      m.checkedAt,
		CheckError:     m.checkErr,
	}
	if m.lastInst != nil {
		li := *m.lastInst
		st.LastInstall = &li
	}
	if m.release != nil {
		st.LatestVersion = m.release.Version
		st.PublishedAt = m.release.PublishedAt
		if CompareVersions(m.release.Version, cur) > 0 {
			st.UpdateAvailable = true
		}
	}
	return st
}

// Install downloads the latest release archive, verifies its SHA256 digest,
// extracts it into a temporary folder and starts a helper script that
// replaces the application files once this process exits, then restarts the
// application. It is only called on an explicit user request. Returns the
// version that will be installed.
func (m *Manager) Install() (string, error) {
	if !m.installMu.TryLock() {
		return "", fmt.Errorf("обновление уже выполняется")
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

	if runtime.GOOS != "windows" || !supportedPlatform(runtime.GOOS, runtime.GOARCH) {
		return "", fmt.Errorf("обновление xrayGOUI поддерживается только в Windows (x64)")
	}
	if err := m.Check(false); err != nil {
		return "", err
	}
	m.mu.Lock()
	rel := m.release
	m.mu.Unlock()
	if rel == nil || rel.AssetURL == "" {
		return "", fmt.Errorf("свежий релиз не определён")
	}

	tmpDir, err := os.MkdirTemp("", "xraygoui-update-")
	if err != nil {
		return "", err
	}
	// tmpDir is cleaned up here on failure; on success the helper script
	// removes it after the update.
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tmpDir)
		}
	}()

	distRoot, err := m.stageRelease(rel, tmpDir)
	if err != nil {
		return "", err
	}

	// Start the helper: it waits for this process to exit, replaces the
	// distribution files and restarts the updated application.
	if err := launchApplyHelper(tmpDir, distRoot, m.root); err != nil {
		return "", err
	}

	cleanup = false // the helper owns tmpDir from now on
	m.mu.Lock()
	m.lastInst = &InstallState{At: time.Now(), OK: true, Version: rel.Version}
	m.mu.Unlock()
	return rel.Version, nil
}

// stageRelease downloads the release archive into tmpDir, verifies its
// SHA256 digest and extracts it into a staging folder. It returns the
// distribution root (the folder containing xraygoui.exe).
func (m *Manager) stageRelease(rel *Release, tmpDir string) (string, error) {
	zipPath := filepath.Join(tmpDir, rel.AssetName)
	hash := sha256.New()
	f, err := os.Create(zipPath)
	if err != nil {
		return "", err
	}
	n, err := downloadTo(m.client, rel.AssetURL, io.MultiWriter(f, hash))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", fmt.Errorf("архив %s пустой", rel.AssetName)
	}

	// Verify the SHA256 digest: first from the GitHub API response, then
	// from the published .sha256 file next to the archive.
	var want string
	if rel.Digest != "" {
		want, err = parseDigest(rel.Digest)
		if err != nil {
			return "", err
		}
	} else {
		want, err = fetchSha256(m.client, rel.AssetURL+".sha256")
		if err != nil {
			return "", fmt.Errorf("не удалось проверить контрольную сумму обновления: %w", err)
		}
	}
	got := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(got, want) {
		return "", fmt.Errorf("контрольная сумма архива не совпала (ожидалось %s)", want)
	}

	// Extract the archive into a staging folder and find the distribution
	// root (the folder containing xraygoui.exe).
	stageDir := filepath.Join(tmpDir, "stage")
	return extractArchive(zipPath, stageDir)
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

// fetchSha256 downloads a .sha256 file and extracts the hex digest from it.
func fetchSha256(client *http.Client, rawURL string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "xrayGOUI/"+version.Current())
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("сервер вернул %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", err
	}
	return parseSha256Hex(string(data))
}

// parseDigest validates a GitHub "sha256:<hex>" digest and returns the hex.
func parseDigest(digest string) (string, error) {
	hexPart, ok := strings.CutPrefix(strings.TrimSpace(digest), "sha256:")
	if !ok {
		return "", fmt.Errorf("неизвестный формат контрольной суммы %q", digest)
	}
	h := strings.ToLower(strings.TrimSpace(hexPart))
	if len(h) != 64 || !isHex(h) {
		return "", fmt.Errorf("некорректная контрольная сумма %q", digest)
	}
	return h, nil
}

// parseSha256Hex finds a 64-character hex digest in a .sha256 file.
func parseSha256Hex(text string) (string, error) {
	for i := 0; i+64 <= len(text); i++ {
		cand := text[i : i+64]
		if !isHex(cand) {
			continue
		}
		if i > 0 && isHexChar(text[i-1]) {
			continue
		}
		if i+64 < len(text) && isHexChar(text[i+64]) {
			continue
		}
		return strings.ToLower(cand), nil
	}
	return "", fmt.Errorf("в файле .sha256 не найдена контрольная сумма SHA256")
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isHexChar(s[i]) {
			return false
		}
	}
	return len(s) > 0
}

func isHexChar(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// extractArchive unpacks a zip archive into dest, rejecting path traversal
// (zip-slip) entries and oversized files, and returns the distribution root
// (the folder containing xraygoui.exe).
func extractArchive(zipPath, dest string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("некорректный архив: %w", err)
	}
	defer zr.Close()

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	var total int64
	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if f.FileInfo().Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("символические ссылки в архиве не допускаются (%s)", f.Name)
		}
		clean := filepath.Clean(name)
		if clean == "." || filepath.IsAbs(clean) || clean == ".." ||
			strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("некорректный путь в архиве: %s", f.Name)
		}
		target := filepath.Join(dest, clean)
		rel, err := filepath.Rel(dest, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("некорректный путь в архиве: %s", f.Name)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if f.UncompressedSize64 > maxExtractedFile {
			return "", fmt.Errorf("файл %s в архиве слишком большой", f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return "", err
		}
		written, copyErr := io.Copy(out, io.LimitReader(rc, maxExtractedFile+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return "", fmt.Errorf("не удалось распаковать %s: %w", f.Name, copyErr)
		}
		if closeErr != nil {
			return "", closeErr
		}
		if written > maxExtractedFile {
			return "", fmt.Errorf("файл %s в архиве слишком большой", f.Name)
		}
		total += written
		if total > maxExtractTotal {
			return "", fmt.Errorf("распакованный архив слишком большой")
		}
	}
	return findDistRoot(dest)
}

// findDistRoot locates the folder containing xraygoui.exe inside dir.
func findDistRoot(dir string) (string, error) {
	var root string
	exeName := "xraygoui.exe"
	if runtime.GOOS != "windows" {
		exeName = "xraygoui"
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), exeName) {
			root = filepath.Dir(path)
			return fs.SkipAll
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.SkipAll) {
		return "", err
	}
	if root == "" {
		return "", fmt.Errorf("в архиве не найден %s", exeName)
	}
	return root, nil
}

// launchApplyHelper writes the PowerShell helper script and starts it
// detached from this process. The script waits for this process to exit,
// replaces the distribution files (keeping data\ and geodata\) and starts
// the updated application.
func launchApplyHelper(tmpDir, srcRoot, destRoot string) error {
	scriptPath := filepath.Join(tmpDir, "apply-update.ps1")
	if err := os.WriteFile(scriptPath, []byte(helperScript), 0o644); err != nil {
		return err
	}
	args := []string{
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-WindowStyle", "Hidden",
		"-File", scriptPath,
		"-WaitPid", strconv.Itoa(os.Getpid()),
		"-Source", srcRoot,
		"-Dest", destRoot,
		"-TempDir", tmpDir,
	}
	cmd := exec.Command("powershell.exe", args...)
	hideConsoleWindow(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не удалось запустить помощник обновления: %w", err)
	}
	_ = cmd.Process.Release()
	return nil
}

// helperScript waits for the current application process to exit, copies
// the staged distribution over the installation folder (skipping data\ and
// geodata\) and starts xraygoui.exe again.
const helperScript = `param(
    [Parameter(Mandatory = $true)][int]$WaitPid,
    [Parameter(Mandatory = $true)][string]$Source,
    [Parameter(Mandatory = $true)][string]$Dest,
    [Parameter(Mandatory = $true)][string]$TempDir
)

$ErrorActionPreference = 'Stop'

$exe = Join-Path $Dest 'xraygoui.exe'

try {
    # Wait for the running application to exit (its exit hook stops Xray).
    $deadline = (Get-Date).AddSeconds(90)
    while ((Get-Process -Id $WaitPid -ErrorAction SilentlyContinue) -and ((Get-Date) -lt $deadline)) {
        Start-Sleep -Milliseconds 250
    }
    Start-Sleep -Milliseconds 400

    # Replace the distribution files, keeping user data and geo data intact.
    $skip = @('data', 'geodata')
    $items = @(Get-ChildItem -LiteralPath $Source -Force)
    foreach ($item in $items) {
        $name = $item.Name
        if ($item.PSIsContainer -and ($skip -contains $name.ToLowerInvariant())) { continue }
        $target = Join-Path $Dest $name
        $copied = $false
        for ($try = 0; $try -lt 40; $try++) {
            try {
                if ($item.PSIsContainer) {
                    if (Test-Path -LiteralPath $target) {
                        Remove-Item -LiteralPath $target -Recurse -Force -ErrorAction Stop
                    }
                    Copy-Item -LiteralPath $item.FullName -Destination $target -Recurse -Force -ErrorAction Stop
                } else {
                    Copy-Item -LiteralPath $item.FullName -Destination $target -Force -ErrorAction Stop
                }
                $copied = $true
                break
            } catch {
                Start-Sleep -Milliseconds 500
            }
        }
        if (-not $copied) {
            throw "Failed to replace $name in $Dest"
        }
    }
} catch {
    # Keep the failure visible for diagnostics.
    try {
        $log = Join-Path $env:TEMP 'xraygoui-update-error.log'
        Set-Content -LiteralPath $log -Value ($_ | Out-String) -Encoding UTF8
    } catch {}
} finally {
    # Start the application again and clean up the temporary files.
    if (Test-Path -LiteralPath $exe) {
        Start-Process -FilePath $exe -WorkingDirectory $Dest
    }
    try {
        if ($TempDir -and (Test-Path -LiteralPath $TempDir)) {
            Remove-Item -LiteralPath $TempDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    } catch {}
}
`

// CompareVersions compares two dotted version numbers ("1.23.2", optionally
// with a leading "v"). It returns -1, 0 or 1. Segments are compared by their
// leading digits (so "2-beta" equals "2"); non-numeric segments count 0.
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

// leadingInt parses the leading digits of s ("2-beta" → 2); it returns 0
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
