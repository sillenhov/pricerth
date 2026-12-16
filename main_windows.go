package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"pricerth/internal/clipboard"
	"pricerth/internal/ui"
)

const (
	platformName  = "Windows"
	platformGuide = "  pricerth hotkey   run Ctrl+Shift+F checks while playing Path of Exile 2\n  pricerth check    price the item already copied to the clipboard"
	setupDoc      = "docs/windows.md"
)

// Running the executable without arguments starts the same listener as
// the hotkey command. Each check has an independent overlay lifetime.
func platformCommand(args []string) (int, bool) {
	if len(args) != 0 && (len(args) != 1 || args[0] != "hotkey") {
		return 0, false
	}
	if err := listenHotkey(); err != nil {
		fmt.Fprintln(os.Stderr, "pricerth:", err)
		return 1, true
	}
	return 0, true
}

func listenHotkey() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	user := windows.NewLazySystemDLL("user32.dll")
	const ctrlShiftNoRepeat = 0x4006
	ok, _, err := user.NewProc("RegisterHotKey").Call(0, 1, ctrlShiftNoRepeat, 'F')
	if ok == 0 {
		return fmt.Errorf("cannot register Ctrl+Shift+F: %w", err)
	}
	defer user.NewProc("UnregisterHotKey").Call(0, 1)
	messages := user.NewProc("GetMessageW")
	allowFocus := user.NewProc("AllowSetForegroundWindow")
	fmt.Println("Pricerth is ready. Hover an item in Path of Exile 2 and press Ctrl+Shift+F. Close this console to stop.")
	var msg windowsMessage
	for {
		status, _, err := messages.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(status) {
		case -1:
			return err
		case 0:
			return nil
		}
		if msg.ID != 0x0312 || msg.WParam != 1 {
			continue
		}
		ui.EndPrevious()
		text, err := clipboard.Hover()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		cmd := exec.Command(exe, "check", "--file", "-")
		cmd.Stdin = strings.NewReader(text)
		cmd.Stderr = os.Stderr
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		allowFocus.Call(uintptr(cmd.Process.Pid))
		go func() { _ = cmd.Wait() }()
	}
}

// MSG uses pointer-sized WPARAM and LPARAM on Win64.
type windowsMessage struct {
	Window         uintptr
	ID             uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}
