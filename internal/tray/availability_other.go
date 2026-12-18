//go:build !linux

package tray

// trayAvailable reports whether the system tray can be started: the
// Windows (and macOS) implementations do not depend on DBus.
func trayAvailable() bool { return true }
