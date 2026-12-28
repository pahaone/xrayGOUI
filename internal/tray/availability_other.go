//go:build !linux

package tray

// trayAvailable reports whether the system tray can be started: the
// Windows implementation does not depend on DBus. On platforms without a
// tray implementation runTray falls back to the headless mode anyway.
func trayAvailable() bool { return true }
