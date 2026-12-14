//go:build !windows

package runner

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}

// HideWindow is a no-op outside Windows (see the Windows implementation).
func HideWindow(cmd *exec.Cmd) {}
