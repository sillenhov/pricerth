package release

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func replace(exe, download, backup string) error {
	original, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	next, err := windows.UTF16PtrFromString(download)
	if err != nil {
		return err
	}
	previous, err := windows.UTF16PtrFromString(backup)
	if err != nil {
		return err
	}
	replaceFile := windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")
	ok, _, err := replaceFile.Call(uintptr(unsafe.Pointer(original)), uintptr(unsafe.Pointer(next)), uintptr(unsafe.Pointer(previous)), 0, 0, 0)
	if ok != 0 {
		return nil
	}
	// Windows can return an error after moving the original to the
	// backup path. Restore it if nothing replaced it.
	if _, e := os.Lstat(exe); os.IsNotExist(e) {
		if e = os.Rename(backup, exe); e != nil {
			return fmt.Errorf("%w. Restore %s manually", err, backup)
		}
	}
	return err
}
