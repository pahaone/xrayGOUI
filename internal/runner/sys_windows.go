//go:build windows

package runner

import (
	"os/exec"
	"syscall"
)

// createNoWindow is the CREATE_NO_WINDOW flag: do not show the Xray console.
const createNoWindow = 0x08000000

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
}
