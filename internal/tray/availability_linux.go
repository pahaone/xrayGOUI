//go:build linux

package tray

import "github.com/godbus/dbus/v5"

// trayAvailable reports whether the StatusNotifier tray can be registered:
// it requires a reachable session DBus. A private probe connection is used
// (without autolaunch), so no DBus daemon is spawned behind the user's
// back; only the already running session bus is accepted.
func trayAvailable() bool {
	conn, err := dbus.SessionBusPrivateNoAutoStartup()
	if err != nil {
		return false
	}
	if err := conn.Auth(nil); err != nil {
		_ = conn.Close()
		return false
	}
	if err := conn.Hello(); err != nil {
		_ = conn.Close()
		return false
	}
	_ = conn.Close()
	return true
}
