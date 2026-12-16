//go:build !windows

// Package filelock serializes updates to shared on-disk state.
package filelock

import (
	"os"
	"syscall"
)

func Exclusive(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }
func Unlock(f *os.File) error    { return syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
