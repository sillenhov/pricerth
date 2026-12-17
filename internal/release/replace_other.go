//go:build !windows

package release

import "os"

// Exercise the same download and rollback invariants in offline tests.
func replace(exe, download, backup string) error {
	if err := os.Link(exe, backup); err != nil {
		return err
	}
	if err := os.Rename(download, exe); err != nil {
		os.Remove(backup)
		return err
	}
	return nil
}
