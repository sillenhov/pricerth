package filelock

import (
	"os"

	"golang.org/x/sys/windows"
)

// All processes lock the first byte of the dedicated lock file.
// LockFileEx allows this range even when the file is empty.
func Exclusive(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &windows.Overlapped{})
}
func Unlock(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &windows.Overlapped{})
}
