//go:build !windows

package runner

// KillOrphanXray is a no-op outside Windows: the orphan detection relies on
// the Win32_Process query (see orphan_windows.go).
func KillOrphanXray(_, _ string, _ int) (OrphanScan, error) { return OrphanScan{}, nil }
