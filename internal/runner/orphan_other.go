//go:build !windows

package runner

// KillOrphanXray is a no-op outside Windows: the orphan detection relies on
// the Win32_Process query (see orphan_windows.go).
func KillOrphanXray(_ string) ([]string, error) { return nil, nil }
