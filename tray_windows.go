package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"pricerth/internal/ui"
	"pricerth/internal/watch"
)

const (
	trayEvent       = 0x8001
	updateEvent     = 0x8002
	watchEvent      = 0x8003
	actionPause     = 10
	actionSettings  = 11
	actionUpdate    = 12
	actionQuit      = 13
	actionHome      = 14
	actionHide      = 15
	actionPrices    = 16
	actionWorkspace = 100
)

var (
	winUser    = windows.NewLazySystemDLL("user32.dll")
	notifyIcon = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	trayProc   = windows.NewCallback(listenerProc)
	// The listener has one top-level window, also used to receive the
	// TaskbarCreated broadcast when Explorer restarts.
	activeListener *listener
)

type listener struct {
	windows                                   *ui.WindowSet
	runCheck                                  func(context.Context, string, func(ui.Check))
	request                                   *residentCheck
	console                                   uintptr
	exe                                       string
	key                                       shortcut
	keyID                                     uintptr
	paused, override, closeOnMove, autoUpdate bool
	savedKey                                  string
	bind                                      func(uintptr, shortcut) error
	unbind                                    func(uintptr)
	save                                      func(string, bool, bool) error
	update                                    func(context.Context, string) (string, bool, error)
	ctx                                       context.Context
	work                                      sync.WaitGroup
	pending                                   chan string
	alerts                                    chan watch.Notice
	alertID                                   uint64
	hwnd, icon, taskbar                       uintptr
	present, modern, visible                  bool
	controls                                  settingsControls
}

func (l *listener) togglePause() error {
	if l.paused {
		if err := l.bind(l.keyID, l.key); err != nil {
			return err
		}
	} else {
		l.unbind(l.keyID)
		l.abortCheck()
	}
	l.paused = !l.paused
	return nil
}

// Reserve the replacement before changing anything on disk. A failed
// write or shortcut conflict leaves the previous binding active.
func (l *listener) apply(raw string, closeOnMove, autoUpdate bool) error {
	key, err := parseShortcut(raw)
	if err != nil {
		return err
	}
	changed := key != l.key
	next := 3 - l.keyID
	if changed {
		if err := l.bind(next, key); err != nil {
			return err
		}
	}
	saved := key.label
	if l.override && !changed {
		saved = l.savedKey
	}
	err = l.save(saved, closeOnMove, autoUpdate)
	if changed {
		if err != nil || l.paused {
			l.unbind(next)
		}
		if err == nil {
			if !l.paused {
				l.unbind(l.keyID)
			}
			l.key, l.keyID, l.override = key, next, false
		}
	}
	if err != nil {
		return fmt.Errorf("Could not save settings: %w", err)
	}
	l.savedKey, l.closeOnMove, l.autoUpdate = saved, closeOnMove, autoUpdate
	return nil
}

func (l *listener) status() string {
	if l.paused {
		return "Paused · " + l.key.label
	}
	return "Listening · " + l.key.label
}

// Only the worker touches the network. All control updates run on the
// listener thread, even when the Settings window has been closed.
func (l *listener) beginUpdate() {
	if l.pending != nil {
		return
	}
	l.pending = make(chan string, 1)
	l.note("Checking for updates…", false)
	done, hwnd := l.pending, l.hwnd
	l.work.Add(1)
	go func() {
		defer l.work.Done()
		ctx, cancel := context.WithTimeout(l.ctx, 3*time.Minute)
		defer cancel()
		msg, installed, err := l.update(ctx, l.exe)
		switch {
		case err != nil:
			msg = "Update failed: " + err.Error()
		case installed:
			msg += " Quit and reopen Pricerth to use the update."
		}
		done <- msg
		if hwnd == 0 {
			fmt.Fprintln(os.Stderr, msg)
			return
		}
		winUser.NewProc("PostMessageW").Call(hwnd, updateEvent, 0, 0)
	}()
}

func (l *listener) completeUpdate() {
	select {
	case msg := <-l.pending:
		l.pending = nil
		l.note(msg, true)
	default:
	}
}

type notificationData struct {
	Size               uint32
	Window             uintptr
	ID, Flags, Message uint32
	Icon               uintptr
	Tip                [128]uint16
	State, StateMask   uint32
	Info               [256]uint16
	Version            uint32
	Title              [64]uint16
	InfoFlags          uint32
	GUID               windows.GUID
	BalloonIcon        uintptr
}

func ptrText(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}
func fillText(buf []uint16, s string) {
	enc, _ := windows.UTF16FromString(strings.ReplaceAll(s, "\x00", ""))
	copy(buf[:len(buf)-1], enc)
}
func (l *listener) notification() notificationData {
	d := notificationData{Window: l.hwnd, ID: 1, Flags: 1 | 2 | 4 | 128, Message: trayEvent, Icon: l.icon}
	d.Size = uint32(unsafe.Sizeof(d))
	fillText(d.Tip[:], "Pricerth · "+l.status())
	return d
}
func (d *notificationData) send(action uintptr) bool {
	ok, _, _ := notifyIcon.Call(action, uintptr(unsafe.Pointer(d)))
	return ok != 0
}
func (l *listener) restoreIcon() {
	if l.hwnd == 0 || l.icon == 0 {
		return
	}
	d := l.notification()
	if l.present && d.send(1) {
		return
	}
	l.present = d.send(0) || d.send(1)
	l.windows.SetTrayAvailable(l.present)
	if l.console != 0 {
		mode := uintptr(0)
		if !l.present {
			mode = 8
		} // SW_SHOWNA keeps focus with the game.
		winUser.NewProc("ShowWindow").Call(l.console, mode)
	}
	if l.present {
		d.Version = 4
		l.modern = d.send(4)
	}
}

func (l *listener) note(msg string, balloon bool) {
	fmt.Fprintln(os.Stderr, msg)
	if l.controls.status != 0 {
		l.setStatus(msg)
	}
	if balloon && l.present {
		l.alertID = 0
		d := l.notification()
		d.Flags = 16
		d.InfoFlags = 1
		fillText(d.Title[:], "Pricerth")
		fillText(d.Info[:], msg)
		if !d.send(1) {
			l.present = false
			l.windows.SetTrayAvailable(false)
		}
	}
}

func (l *listener) menu() {
	menu, _, _ := winUser.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer winUser.NewProc("DestroyMenu").Call(menu)
	appendMenu := winUser.NewProc("AppendMenuW")
	add := func(id uintptr, label string, flags uintptr) {
		appendMenu.Call(menu, flags, id, uintptr(unsafe.Pointer(ptrText(label))))
	}
	add(0, "Pricerth · "+l.status(), 1)
	add(0, "", 0x800)
	add(actionPrices, "Price check &window", 0)
	add(actionHome, "Workbench &home and watches", 0)
	add(actionHide, "Hide &all windows", 0)
	workspaces := l.windows.Workspaces()
	if len(workspaces) > 0 {
		add(0, "Workspaces and pinned checks", 1)
		for i, desk := range workspaces {
			add(actionWorkspace+uintptr(i), fmt.Sprintf("%d. %s", i+1, strings.ReplaceAll(desk.Label, "&", "&&")), 0)
		}
		add(0, "", 0x800)
	}
	pause := "&Pause"
	if l.paused {
		pause = "&Resume"
	}
	add(actionPause, pause, 0)
	add(actionSettings, "&Settings…", 0)
	if l.pending != nil {
		add(0, "Checking for updates…", 1)
	} else {
		add(actionUpdate, "Check and &install update", 0)
	}
	add(0, "", 0x800)
	add(actionQuit, "&Quit", 0)
	var p struct{ X, Y int32 }
	winUser.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
	winUser.NewProc("SetForegroundWindow").Call(l.hwnd)
	id, _, _ := winUser.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(p.X), uintptr(p.Y), 0, l.hwnd, 0)
	winUser.NewProc("PostMessageW").Call(l.hwnd, 0, 0, 0)
	if id >= actionWorkspace && id-actionWorkspace < uintptr(len(workspaces)) {
		workspaces[id-actionWorkspace].Recall()
		return
	}
	switch id {
	case actionPrices:
		if err := l.windows.ShowPrices(l.ctx); err != nil {
			l.note(err.Error(), true)
		}
	case actionHome:
		if err := l.windows.ShowHome(l.ctx); err != nil {
			l.note(err.Error(), true)
		}
	case actionHide:
		l.abortCheck()
		l.windows.HideAll()
		if l.visible {
			l.hideSettings()
		}
	case actionPause:
		if err := l.togglePause(); err != nil {
			l.note(err.Error(), true)
			return
		}
		l.restoreIcon()
		l.note(l.status(), false)
	case actionSettings:
		l.showSettings()
	case actionUpdate:
		l.beginUpdate()
	case actionQuit:
		winUser.NewProc("PostQuitMessage").Call(0)
	}
}

func listenerProc(h, msg, wp, lp uintptr) uintptr {
	l := activeListener
	if l != nil && h == l.hwnd {
		switch {
		case msg == l.taskbar && msg != 0:
			l.present = false
			l.restoreIcon()
			return 0
		case msg == trayEvent:
			switch lp & 0xffff {
			case 0x405: // NIN_BALLOONUSERCLICK
				if l.alertID != 0 {
					_ = l.windows.ShowAlert(l.ctx, l.alertID)
					l.alertID = 0
				}
			case 0x7b, 0x205: // WM_CONTEXTMENU, WM_RBUTTONUP
				if !l.modern || lp&0xffff == 0x7b {
					l.menu()
				}
			case 0x400, 0x401, 0x202: // NIN_SELECT, NIN_KEYSELECT, WM_LBUTTONUP
				if !l.modern || lp&0xffff != 0x202 {
					l.showSettings()
				}
			}
			return 0
		case msg == 0x113: // WM_TIMER
			if !l.present {
				l.restoreIcon()
			}
			l.completeUpdate()
			return 0
		case msg == watchEvent:
			select {
			case text := <-l.alerts:
				l.note(text.Message, true)
				l.alertID = text.ID
			default:
			}
			return 0
		case msg == updateEvent:
			l.completeUpdate()
			return 0
		case msg == 0x111 && l.visible: // WM_COMMAND
			l.settingsCommand(wp & 0xffff)
			return 0
		case msg == 0x10: // WM_CLOSE
			l.hideSettings()
			return 0
		case msg == 0x16 && wp != 0: // WM_ENDSESSION
			winUser.NewProc("PostQuitMessage").Call(0)
			return 0
		}
	}
	ret, _, _ := winUser.NewProc("DefWindowProcW").Call(h, msg, wp, lp)
	return ret
}

// A listener launched from an existing terminal must never hide that
// terminal. A separate console may be hidden once its tray icon exists.
func ownedConsole() uintptr {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	var processes [2]uint32
	n, _, _ := kernel.NewProc("GetConsoleProcessList").Call(uintptr(unsafe.Pointer(&processes[0])), uintptr(len(processes)))
	if n != 1 || processes[0] != uint32(os.Getpid()) {
		return 0
	}
	h, _, _ := kernel.NewProc("GetConsoleWindow").Call()
	return h
}
