package runner

import (
	"path/filepath"
	"regexp"
	"strings"
)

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
// so both are cleaned before comparing).
func sameExecutablePath(a, b string) bool {
	a = strings.TrimSpace(a)
	if a == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
