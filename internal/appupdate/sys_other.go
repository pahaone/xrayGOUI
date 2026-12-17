//go:build !windows

package appupdate

import "os/exec"

// hideConsoleWindow is a no-op outside Windows: self-update is only
// implemented for Windows in this build.
func hideConsoleWindow(_ *exec.Cmd) {}
