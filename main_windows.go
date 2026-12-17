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
	platformGuide = "  pricerth hotkey [KEYS]   listen for ui.windows_hotkey (default Ctrl+Shift+F) or KEYS, e.g. Ctrl+Shift+P\n  pricerth check           price the item already copied to the clipboard"
	setupDoc      = "docs/windows.md"
)

// Running the executable without arguments starts the same listener as
// the hotkey command. Each check has an independent overlay lifetime.
func platformCommand(args []string) (int, bool) {
	if len(args) != 0 && args[0] != "hotkey" {
		return 0, false
	}
	if len(args) > 2 || len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		printUsage(os.Stdout)
		if len(args) > 2 {
			return 2, true
		}
		return 0, true
	}
	key, err := listenerShortcut(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pricerth:", err)
		return 2, true
	}
	if err := listenHotkey(key); err != nil {
		fmt.Fprintln(os.Stderr, "pricerth:", err)
		return 1, true
	}
	return 0, true
}

func listenHotkey(key shortcut) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	user := windows.NewLazySystemDLL("user32.dll")
	const modNoRepeat = 0x4000
	ok, _, err := user.NewProc("RegisterHotKey").Call(0, 1, key.mods|modNoRepeat, key.vk)
	if ok == 0 {
		return fmt.Errorf("cannot register %s (%w). Try a different shortcut with pricerth hotkey Ctrl+Shift+P", key.label, err)
	}
	defer user.NewProc("UnregisterHotKey").Call(0, 1)
	messages := user.NewProc("GetMessageW")
	allowFocus := user.NewProc("AllowSetForegroundWindow")
	fmt.Printf("Pricerth is ready. Hover an item in Path of Exile 2 and press %s. Close this console to stop.\n", key.label)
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
		if err := clipboard.WaitShortcut(key.vk); err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		ui.EndPrevious()
		text, err := clipboard.Hover(key.vk)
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
