// Package proxy manages the operating system's system proxy settings.
package proxy

// Controller is the interface for controlling the system proxy.
type Controller interface {
	// Enable turns the system proxy on for the given address (host:port).
	Enable(server string) error
	// Disable turns the system proxy off.
	Disable() error
	// State returns the current state (whether it is enabled and the address).
	State() (enabled bool, server string, err error)
}
