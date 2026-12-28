// Package runner manages the Xray process (start, stop, status).
package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	// ErrRunning means Xray is already running.
	ErrRunning = errors.New("xray уже запущен")
	// ErrNotRunning means Xray is not running.
	ErrNotRunning = errors.New("xray не запущен")
)

// Runner manages a single Xray process.
type Runner struct {
	mu         sync.Mutex
	exe        string
	assetDir   string
	cmd        *exec.Cmd
	profile    string
	configPath string
	startedAt  time.Time
	lastExit   string
	stopping   bool

	verMu       sync.Mutex
	xrayVersion string    // cached result of the "xray version" detection
	verAttempt  time.Time // last failed detection attempt (throttling)

	// cleanupDone is closed when the startup orphan cleanup finishes;
	// Start waits for it so a manual start cannot race the cleanup and
	// fail on the ports an orphaned Xray still holds.
	cleanupOnce sync.Once
	cleanupDone chan struct{}
}

// New creates a Runner for the given Xray executable.
func New(exe string) *Runner {
	return &Runner{exe: exe, cleanupDone: make(chan struct{})}
}

// CleanupDone releases Start calls waiting for the startup orphan cleanup.
// It must be called exactly once after KillOrphanXray returns (safe to call
// again — only the first call has an effect).
func (r *Runner) CleanupDone() { r.cleanupOnce.Do(func() { close(r.cleanupDone) }) }

// cleanupWaitTimeout bounds how long Start waits for the startup orphan
// cleanup: it is longer than the scan's own timeouts so a hung scan cannot
// block profile starts forever.
const cleanupWaitTimeout = 2*orphanQueryTimeout + 5*time.Second

// SetAssetDir sets the folder with the geo data files (geoip.dat /
// geosite.dat). Xray receives it via the xray.location.asset environment
// variable, so the files do not need to sit next to the executable.
func (r *Runner) SetAssetDir(dir string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.assetDir = dir
}

// ResetVersionCache forgets the cached "xray version" result so the next
// XrayVersion() call probes the (possibly updated) executable again.
func (r *Runner) ResetVersionCache() {
	r.verMu.Lock()
	defer r.verMu.Unlock()
	r.xrayVersion = ""
	r.verAttempt = time.Time{}
}

// Start launches Xray with the given configuration file.
func (r *Runner) Start(profile, configPath string) error {
	// Wait for the startup orphan cleanup before taking the lock: an
	// orphaned Xray from a previous instance may still hold the ports.
	select {
	case <-r.cleanupDone:
	case <-time.After(cleanupWaitTimeout):
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return ErrRunning
	}
	cmd := exec.Command(r.exe, "run", "-c", configPath)
	cmd.Dir = filepath.Dir(r.exe) // so that xray finds geoip.dat/geosite.dat next to itself
	if r.assetDir != "" {
		if _, err := os.Stat(r.assetDir); err == nil {
			cmd.Env = append(os.Environ(), "xray.location.asset="+r.assetDir)
		}
	}
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("не удалось запустить Xray: %w", err)
	}
	r.cmd = cmd
	r.profile = profile
	r.configPath = configPath
	r.startedAt = time.Now()
	r.lastExit = ""
	go func() {
		err := cmd.Wait()
		r.mu.Lock()
		defer r.mu.Unlock()
		r.cmd = nil
		// An intentional Stop() kills the process, which makes Wait()
		// return an error as well — do not treat it as a failure.
		if err != nil && !r.stopping {
			r.lastExit = err.Error()
		}
		r.stopping = false
	}()
	return nil
}

// Stop kills the Xray process.
func (r *Runner) Stop() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil {
		return ErrNotRunning
	}
	r.stopping = true
	if err := r.cmd.Process.Kill(); err != nil {
		r.stopping = false
		return err
	}
	return nil
}

// CurrentProfile returns the name of the currently running profile
// (or an empty string if Xray is stopped).
func (r *Runner) CurrentProfile() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd == nil {
		return ""
	}
	return r.profile
}

// Status is the state of the Xray process.
type Status struct {
	Running    bool      `json:"running"`
	PID        int       `json:"pid,omitempty"`
	Profile    string    `json:"profile,omitempty"`
	ConfigPath string    `json:"configPath,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitempty"`
	LastExit   string    `json:"lastExit,omitempty"`
}

// Status returns the current state.
func (r *Runner) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := Status{LastExit: r.lastExit}
	if r.cmd != nil {
		st.Running = true
		st.PID = r.cmd.Process.Pid
		st.Profile = r.profile
		st.ConfigPath = r.configPath
		st.StartedAt = r.startedAt
	}
	return st
}

// versionDetectTimeout limits how long the "xray version" call may take.
const versionDetectTimeout = 5 * time.Second

// versionRetryInterval is the pause between repeated detection attempts
// after a failure, so a broken executable is not probed on every request.
const versionRetryInterval = time.Minute

// XrayVersion returns the Xray core version, detected by running
// "xray version" once (the result is cached). An empty string means the
// version could not be determined.
func (r *Runner) XrayVersion() string {
	r.verMu.Lock()
	if r.xrayVersion != "" {
		v := r.xrayVersion
		r.verMu.Unlock()
		return v
	}
	if !r.verAttempt.IsZero() && time.Since(r.verAttempt) < versionRetryInterval {
		r.verMu.Unlock()
		return ""
	}
	r.verAttempt = time.Now()
	r.verMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), versionDetectTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.exe, "version")
	cmd.Dir = filepath.Dir(r.exe)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	v := parseXrayVersion(string(out))
	if v != "" {
		r.verMu.Lock()
		r.xrayVersion = v
		r.verMu.Unlock()
	}
	return v
}

// parseXrayVersion extracts the version number from the first line of the
// "xray version" output, e.g. "Xray 26.11.9 (Xray, Penetrates Everything.) ...".
func parseXrayVersion(out string) string {
	line, _, _ := strings.Cut(out, "\n")
	fields := strings.Fields(line)
	if len(fields) >= 2 && strings.EqualFold(fields[0], "Xray") {
		return fields[1]
	}
	return ""
}
