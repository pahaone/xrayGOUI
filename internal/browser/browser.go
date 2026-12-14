// Package browser opens URLs in the default web browser.
package browser

import (
	"os/exec"
	"runtime"
)

// Open opens the given URL in the default browser. The start error is
// ignored: the caller cannot do anything useful if the browser is missing.
func Open(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
