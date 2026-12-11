// Package runner manages the Xray process (start, stop, status).
package runner

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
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
	cmd        *exec.Cmd
	profile    string
	configPath string
	startedAt  time.Time
	lastExit   string
	stopping   bool
}

// New creates a Runner for the given Xray executable.
func New(exe string) *Runner { return &Runner{exe: exe} }

// Start launches Xray with the given configuration file.
func (r *Runner) Start(profile, configPath string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cmd != nil {
		return ErrRunning
	}
	cmd := exec.Command(r.exe, "run", "-c", configPath)
	cmd.Dir = filepath.Dir(r.exe) // so that xray finds geoip.dat/geosite.dat next to itself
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
