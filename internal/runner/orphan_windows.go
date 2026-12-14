//go:build windows

package runner

import (
	"context"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// orphanQueryTimeout limits how long the process enumeration may take.
const orphanQueryTimeout = 15 * time.Second

// KillOrphanXray terminates Xray processes left running by a previous
// application instance (e.g. the application was killed via the Task Manager,
// so the Xray child process survived and keeps holding the ports — a new Xray
// then fails to start). Only processes whose executable path matches exePath
// are touched; other Xray installations are left alone. The "-c"
// configuration paths of the terminated processes are returned so the caller
// can resume the profiles they served.
func KillOrphanXray(exePath string) ([]string, error) {
	// Win32_Process carries the command line (needed to know which profile
	// each process served), which the Toolhelp snapshots do not expose; one
	// PowerShell call collects everything at once. The output encoding is
	// forced to UTF-8 so non-ASCII paths survive.
	const script = `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`Get-CimInstance Win32_Process -Filter "Name='xray.exe'" | ` +
		`ForEach-Object { '{0}|{1}|{2}' -f $_.ProcessId, $_.ExecutablePath, $_.CommandLine }`
	ctx, cancel := context.WithTimeout(context.Background(), orphanQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var configs []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		// PID|ExecutablePath|CommandLine (the last two may be empty).
		fields := strings.SplitN(line, "|", 3)
		pid, err := strconv.Atoi(strings.TrimSpace(fields[0]))
		if err != nil || pid <= 0 {
			continue
		}
		if len(fields) < 2 || !sameExecutablePath(fields[1], exePath) {
			continue // not this application's Xray (or the path is unknown)
		}
		proc, err := os.FindProcess(pid)
		if err != nil {
			continue
		}
		if err := proc.Kill(); err != nil {
			continue // already gone
		}
		log.Printf("xrayGOUI: остановлен осиротевший процесс Xray (PID %d)", pid)
		if len(fields) == 3 {
			if cfg := configPathFromCommandLine(fields[2]); cfg != "" {
				configs = append(configs, cfg)
			}
		}
	}
	if len(configs) > 0 {
		// Give the OS a moment to release the ports the process held.
		time.Sleep(300 * time.Millisecond)
	}
	return configs, nil
}
