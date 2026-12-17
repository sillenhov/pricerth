package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"pricerth/config"
	"pricerth/internal/clipboard"
	"pricerth/internal/release"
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
	if err := listenHotkey(key, len(args) == 2, len(args) == 0); err != nil {
		fmt.Fprintln(os.Stderr, "pricerth:", err)
		return 1, true
	}
	return 0, true
}

func listenHotkey(key shortcut, override, standalone bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	l := &listener{exe: exe, bind: registerKey, unbind: unregisterKey, save: config.SaveWindowsPreferences, update: release.Update}
	l.key, l.keyID, l.override = key, 1, override
	if err := l.bind(l.keyID, key); err != nil {
		return err
	}
	defer func() {
		if !l.paused {
			l.unbind(l.keyID)
		}
	}()
	l.closeOnMove = true
	if cfg, err := config.Load(); err == nil {
		l.closeOnMove = config.Enabled(cfg.UI.CloseOnMouseMove)
		l.autoUpdate = cfg.UI.AutoUpdate
		l.savedKey = cfg.UI.WindowsHotkey
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.ctx = ctx
	if standalone {
		l.console = ownedConsole()
	}
	if err := l.createWindow(); err != nil {
		fmt.Fprintln(os.Stderr, "Tray unavailable. Keeping the console listener active.", err)
	}
	defer func() {
		cancel()
		l.work.Wait()
		l.cleanup()
	}()
	fmt.Printf("Pricerth is ready. Hover an item in Path of Exile 2 and press %s. Close this console to stop.\n", key.label)
	if l.autoUpdate {
		l.beginUpdate()
	}
	var msg windowsMessage
	for {
		status, _, err := winUser.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(status) {
		case -1:
			return err
		case 0:
			return nil
		}
		if msg.ID == 0x0312 { // WM_HOTKEY
			if !l.paused && msg.WParam == l.keyID && msg.LParam>>16 == l.key.vk {
				checkHovered(exe, l.key)
			}
			continue
		}
		if l.visible {
			if ok, _, _ := winUser.NewProc("IsDialogMessageW").Call(l.hwnd, uintptr(unsafe.Pointer(&msg))); ok != 0 {
				continue
			}
		}
		winUser.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		winUser.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func registerKey(id uintptr, key shortcut) error {
	const modNoRepeat = 0x4000
	ok, _, err := winUser.NewProc("RegisterHotKey").Call(0, id, key.mods|modNoRepeat, key.vk)
	if ok == 0 {
		return fmt.Errorf("cannot register %s (%w). Try a different shortcut, such as Ctrl+Shift+P", key.label, err)
	}
	return nil
}
func unregisterKey(id uintptr) { winUser.NewProc("UnregisterHotKey").Call(0, id) }

func checkHovered(exe string, key shortcut) {
	if err := clipboard.WaitShortcut(key.vk); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	ui.EndPrevious()
	text, err := clipboard.Hover(key.vk)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	cmd := exec.Command(exe, "check", "--file", "-")
	cmd.Stdin = strings.NewReader(text)
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	winUser.NewProc("AllowSetForegroundWindow").Call(uintptr(cmd.Process.Pid))
	go func() { _ = cmd.Wait() }()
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
