//go:build windows

package proxy

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

const settingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

type windowsController struct{}

// NewController returns Windows system proxy control (HKCU registry).
func NewController() Controller { return &windowsController{} }

func openKey(want uint32) (registry.Key, error) {
	return registry.OpenKey(registry.CURRENT_USER, settingsKey, want)
}

func (c *windowsController) Enable(server string) error {
	k, err := openKey(registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		return err
	}
	return k.SetStringValue("ProxyServer", server)
}

func (c *windowsController) Disable() error {
	k, err := openKey(registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetDWordValue("ProxyEnable", 0)
}

func (c *windowsController) State() (bool, string, error) {
	k, err := openKey(registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, "", nil
		}
		return false, "", err
	}
	defer k.Close()
	enabled := false
	if v, _, err := k.GetIntegerValue("ProxyEnable"); err == nil {
		enabled = v != 0
	}
	server, _, _ := k.GetStringValue("ProxyServer")
	return enabled, server, nil
}
