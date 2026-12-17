//go:build windows

package appupdate

import (
	"os/exec"
	"syscall"
)

// hideConsoleWindow starts the helper process without a visible console
// window (the app runs in the system tray with a GUI subsystem binary).
func hideConsoleWindow(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
