package runner

import (
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// orphanQueryTimeout limits how long the process enumeration may take.
const orphanQueryTimeout = 15 * time.Second

// OrphanScan is the result of the startup scan for Xray processes left
// behind by a previous application instance (see KillOrphanXray).
type OrphanScan struct {
	// Configs are the "-c" configuration paths of the terminated orphans;
	// they let the caller resume the profiles the orphans served.
	Configs []string
	// Foreign lists xray.exe processes owned by other applications that
	// listen on our mixed port. They are never killed, only reported.
	Foreign []ForeignXray
}

// ForeignXray describes an xray.exe process started elsewhere (another
// installation or another application) that occupies our mixed port.
type ForeignXray struct {
	PID  int    `json:"pid"`
	Path string `json:"path,omitempty"`
	Port int    `json:"port"`
}

// orphanConfigRe matches the "-c <config.json>" argument of an Xray command
// line; the path may be quoted (when it contains spaces).
var orphanConfigRe = regexp.MustCompile(`(?i)(?:^|\s)-c\s+(?:"([^"]+)"|(\S+))`)

// configPathFromCommandLine extracts the configuration file from the "-c"
// argument of an Xray command line ("" when absent).
func configPathFromCommandLine(commandLine string) string {
	m := orphanConfigRe.FindStringSubmatch(commandLine)
	if m == nil {
		return ""
	}
	if m[1] != "" {
		return m[1]
	}
	return m[2]
}

// sameExecutablePath reports whether two paths point to the same file
// (Windows paths are case-insensitive and may differ in redundant elements,
// so both are cleaned before comparing; on Unix the comparison is
// case-sensitive).
func sameExecutablePath(a, b string) bool {
	a = strings.TrimSpace(a)
	if a == "" {
		return false
	}
	ca := filepath.Clean(a)
	cb := filepath.Clean(strings.TrimSpace(b))
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// isOwnConfig reports whether the "-c" configuration path of an Xray process
// lies inside this application's profiles folder (dataDir/profiles). Such a
// process belongs to this application even when its executable sits
// elsewhere (e.g. started manually from another Xray installation).
func isOwnConfig(cfgPath, dataDir string) bool {
	cfgPath = strings.TrimSpace(cfgPath)
	if cfgPath == "" || strings.TrimSpace(dataDir) == "" {
		return false
	}
	dir := filepath.Clean(filepath.Join(dataDir, "profiles"))
	rel, err := filepath.Rel(dir, filepath.Clean(cfgPath))
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// xrayProc is one xray.exe process seen by the startup scan.
type xrayProc struct {
	pid  int
	path string // executable path (may be empty when access is denied)
	cmd  string // command line (may be empty)
}

// parseXrayProcLine parses one "PID|ExecutablePath|CommandLine" line of the
// Win32_Process enumeration output; ok is false for malformed lines.
func parseXrayProcLine(line string) (xrayProc, bool) {
	line = strings.TrimSpace(strings.TrimRight(line, "\r"))
	if line == "" {
		return xrayProc{}, false
	}
	// The last two fields may be empty (access denied); the command line
	// itself may contain "|", so split into at most three parts.
	fields := strings.SplitN(line, "|", 3)
	pid, err := strconv.Atoi(strings.TrimSpace(fields[0]))
	if err != nil || pid <= 0 {
		return xrayProc{}, false
	}
	p := xrayProc{pid: pid}
	if len(fields) > 1 {
		p.path = strings.TrimSpace(fields[1])
	}
	if len(fields) > 2 {
		p.cmd = fields[2]
	}
	return p, true
}

// parseListenPortLine parses one "PID|LocalPort" line of the TCP listener
// enumeration output; ok is false for malformed lines.
func parseListenPortLine(line string) (pid, port int, ok bool) {
	line = strings.TrimSpace(strings.TrimRight(line, "\r"))
	if line == "" {
		return 0, 0, false
	}
	fields := strings.SplitN(line, "|", 2)
	if len(fields) != 2 {
		return 0, 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(fields[0]))
	if err != nil || pid <= 0 {
		return 0, 0, false
	}
	port, err = strconv.Atoi(strings.TrimSpace(fields[1]))
	if err != nil || port < 1 || port > 65535 {
		return 0, 0, false
	}
	return pid, port, true
}

// classifyXrayProcs splits the enumerated xray.exe processes into this
// application's orphans (to be terminated) and foreign processes listening
// on mixedPort (to be reported, never killed). A process is ours when its
// executable path matches exePath or its "-c" config lies inside
// dataDir/profiles — even an xray.exe started from another location with our
// config belongs to this application. Processes with an unknown path and no
// recognizable config are left alone.
func classifyXrayProcs(procs []xrayProc, exePath, dataDir string, mixedPort int, listeners map[int][]int) (ours []xrayProc, foreign []ForeignXray) {
	for _, p := range procs {
		cfg := configPathFromCommandLine(p.cmd)
		if sameExecutablePath(p.path, exePath) || isOwnConfig(cfg, dataDir) {
			ours = append(ours, p)
			continue
		}
		if p.path == "" {
			continue // nothing is known about the process — leave it alone
		}
		for _, port := range listeners[p.pid] {
			if port == mixedPort {
				foreign = append(foreign, ForeignXray{PID: p.pid, Path: p.path, Port: port})
			}
		}
	}
	return ours, foreign
}
