//go:build !(windows || linux || freebsd || openbsd || netbsd)

package tray

// runTray falls back to the headless mode on platforms where
// fyne.io/systray provides no usable tray API without cgo (e.g. macOS
// with CGO_ENABLED=0). The application still serves the web UI and exits
// gracefully on Quit.
func runTray(opts Options, _ func()) {
	runHeadless(opts)
}
