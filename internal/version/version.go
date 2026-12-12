// Package version provides the application version of xrayGOUI.
//
// The single source of truth is the VERSION file next to this file; it is
// embedded into the binary at compile time, so the version is always
// consistent between the source tree and any built executable or
// distribution package.
//
// The version follows semantic versioning: MAJOR.MINOR.PATCH. See
// VERSIONING.md in the project root for the bump rules and the
// bump_version.ps1 script.
package version

import (
	_ "embed"
	"strings"
)

// raw holds the content of the VERSION file (embedded at build time).
//
//go:embed VERSION
var raw string

// Current returns the current application version, e.g. "1.1.0".
// Falls back to "dev" if the file is empty (never happens in a proper build).
func Current() string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "dev"
	}
	return v
}
