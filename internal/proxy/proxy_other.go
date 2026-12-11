//go:build !windows

package proxy

import "errors"

type noopController struct{}

// NewController returns a stub for OSes without system proxy support.
func NewController() Controller { return &noopController{} }

func (c *noopController) Enable(server string) error {
	return errors.New("системный прокси не поддерживается на этой ОС")
}

func (c *noopController) Disable() error {
	return errors.New("системный прокси не поддерживается на этой ОС")
}

func (c *noopController) State() (bool, string, error) { return false, "", nil }
