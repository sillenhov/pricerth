package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"pricerth/config"
	"pricerth/internal/launcher"
	"pricerth/internal/release"
	"pricerth/internal/ui"
	"pricerth/internal/watch"
)

const (
	platformName  = "Windows"
	platformGuide = "  pricerth install | uninstall   manage this user’s Start Menu installation\n  pricerth hotkey [KEYS]   listen for ui.windows_hotkey (default Ctrl+Shift+F) or KEYS, e.g. Ctrl+Shift+P\n  pricerth check           price the item already copied to the clipboard"
	setupDoc      = "docs/windows.md"
)

// Running the executable without arguments starts the same listener as
// the hotkey command. Each check has an independent overlay lifetime.
func platformCommand(args []string) (int, bool) {
	if len(args) == 1 && (args[0] == "install" || args[0] == "uninstall") {
		var err error
		if args[0] == "install" {
			var path string
			path, err = launcher.Install()
			if err == nil {
				fmt.Println("Installed", path)
			}
		} else {
			err = launcher.Uninstall()
			if err == nil {
				fmt.Println("Uninstalled. Settings and saved projects are unchanged.")
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "pricerth:", err)
			return 1, true
		}
		return 0, true
	}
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
	l.windows, err = ui.NewResidentWindows()
	if err != nil {
		cancel()
		return err
	}
	r := newCheckRuntime()
	l.runCheck, l.windows.Reopen = r.check, r.reopen
	l.windows.PriceShortcut = func() (string, bool) { return l.key.label, l.paused }
	if standalone {
		l.console = ownedConsole()
	}
	if err := l.createWindow(); err != nil {
		fmt.Fprintln(os.Stderr, "Tray unavailable. Keeping the console listener active.", err)
	}
	defer func() {
		cancel()
		l.abortCheck()
		l.windows.Close()
		l.work.Wait()
		l.cleanup()
	}()
	l.alerts = make(chan watch.Notice, 8)
	hwnd := l.hwnd
	l.work.Add(1)
	go func() {
		defer l.work.Done()
		watch.Run(ctx, func(msg watch.Notice) {
			if hwnd == 0 {
				fmt.Fprintln(os.Stderr, msg.Message)
				return
			}
			select {
			case l.alerts <- msg:
				winUser.NewProc("PostMessageW").Call(hwnd, watchEvent, 0, 0)
			case <-ctx.Done():
			}
		})
	}()
	fmt.Printf("Pricerth is ready. Hover an item in Path of Exile 2 and press %s. Close this console to stop.\n", key.label)
	if l.autoUpdate {
		l.beginUpdate()
	}
	// Observe Ctrl+F without reserving the system-wide Find shortcut.
	runeTimer, _, _ := winUser.NewProc("SetTimer").Call(0, 0, 35, 0)
	if runeTimer != 0 {
		defer winUser.NewProc("KillTimer").Call(0, runeTimer)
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
			if !l.paused && msg.WParam == l.keyID && msg.LParam>>16 == l.key.vk && !l.windows.TestShortcut() {
				l.beginCheck()
			}
			continue
		}
		if msg.ID == 0x113 && msg.Window == 0 && runeTimer != 0 && msg.WParam == runeTimer {
			l.windows.PollRuneshapes(ctx, !l.paused && !(l.key.mods == 2 && l.key.vk == 'F'))
			continue
		}
		if msg.ID == 0x113 && msg.Window == 0 && l.request != nil && msg.WParam == l.request.timer {
			l.pollCheck()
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

// MSG uses pointer-sized WPARAM and LPARAM on Win64.
type windowsMessage struct {
	Window         uintptr
	ID             uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}
