//go:build windows

package runner

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// KillOrphanXray terminates Xray processes left running by a previous
// application instance (e.g. the application was killed via the Task Manager,
// so the Xray child process survived and keeps holding the ports — a new Xray
// then fails to start). A process is considered ours when its executable path
// matches exePath or its "-c" configuration lies inside dataDir\profiles
// (an xray.exe started from another location with our config still belongs
// to this application). Foreign xray.exe processes are never killed; those
// listening on mixedPort are reported in the result so the UI can warn about
// the port conflict.
func KillOrphanXray(exePath, dataDir string, mixedPort int) (OrphanScan, error) {
	procs, listeners, err := enumerateXrayProcs()
	if err != nil {
		// PowerShell/WMI is unavailable or broken: fall back to the native
		// Toolhelp snapshot. It exposes only the executable path, so orphans
		// are recognized by path alone (no config-based matching, no foreign
		// port detection).
		log.Printf("xrayGOUI: process enumeration via PowerShell failed (%v) — using the native fallback", err)
		procs, err = nativeXrayProcs()
		if err != nil {
			return OrphanScan{}, err
		}
		listeners = nil
	}
	ours, foreign := classifyXrayProcs(procs, exePath, dataDir, mixedPort, listeners)
	scan := OrphanScan{Foreign: foreign}
	killed := false
	for _, p := range ours {
		if err := killProcess(p.pid); err != nil {
			log.Printf("xrayGOUI: failed to stop orphaned Xray process (PID %d): %v", p.pid, err)
			continue
		}
		killed = true
		log.Printf("xrayGOUI: stopped orphaned Xray process (PID %d, %s)", p.pid, p.path)
		if cfg := configPathFromCommandLine(p.cmd); cfg != "" {
			scan.Configs = append(scan.Configs, cfg)
		}
	}
	for _, f := range foreign {
		log.Printf("xrayGOUI: foreign xray.exe (PID %d, %s) listens on mixed port %d — it is left running", f.PID, f.Path, f.Port)
	}
	if killed {
		// Give the OS a moment to release the ports the processes held.
		time.Sleep(300 * time.Millisecond)
	}
	return scan, nil
}

// killProcess terminates the process with the given PID (used for orphaned
// Xray processes; os.Process.Kill alone would not work for a process this
// application did not spawn).
func killProcess(pid int) error {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return proc.Kill()
}

// enumerateXrayProcs lists all xray.exe processes (PID, executable path,
// command line) and the TCP ports they listen on via a single PowerShell
// call. Win32_Process carries the command line (needed to know which profile
// each process served), which the Toolhelp snapshots do not expose. The
// output encoding is forced to UTF-8 so non-ASCII paths survive.
func enumerateXrayProcs() ([]xrayProc, map[int][]int, error) {
	const script = `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`$x = @(Get-CimInstance Win32_Process -Filter "Name='xray.exe'"); ` +
		`$x | ForEach-Object { 'P|{0}|{1}|{2}' -f $_.ProcessId, $_.ExecutablePath, $_.CommandLine }; ` +
		`if ($x.Count -gt 0) { ` +
		`Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue | ` +
		`Where-Object { $x.ProcessId -contains $_.OwningProcess } | ` +
		`ForEach-Object { 'L|{0}|{1}' -f $_.OwningProcess, $_.LocalPort } }`
	ctx, cancel := context.WithTimeout(context.Background(), orphanQueryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, nil, err
	}
	var procs []xrayProc
	listeners := make(map[int][]int)
	for _, line := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(line, "P|"):
			if p, ok := parseXrayProcLine(line[2:]); ok {
				procs = append(procs, p)
			}
		case strings.HasPrefix(line, "L|"):
			if pid, port, ok := parseListenPortLine(line[2:]); ok {
				listeners[pid] = append(listeners[pid], port)
			}
		}
	}
	return procs, listeners, nil
}

// nativeXrayProcs is the PowerShell-free fallback: a Toolhelp32 snapshot
// plus QueryFullProcessImageName give the PID and executable path of every
// xray.exe process (the command line is not available this way).
func nativeXrayProcs() ([]xrayProc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, fmt.Errorf("process snapshot: %w", err)
	}
	defer windows.CloseHandle(snap)
	var procs []xrayProc
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err := windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		name := windows.UTF16ToString(entry.ExeFile[:])
		if !strings.EqualFold(name, "xray.exe") {
			continue
		}
		p := xrayProc{pid: int(entry.ProcessID)}
		// PROCESS_QUERY_LIMITED_INFORMATION is enough for the image path
		// and works even for processes of other users.
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
		if err == nil {
			buf := make([]uint16, windows.MAX_PATH)
			size := uint32(len(buf))
			if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err == nil {
				p.path = filepath.Clean(windows.UTF16ToString(buf[:size]))
			}
			windows.CloseHandle(h)
		}
		procs = append(procs, p)
	}
	return procs, nil
}
