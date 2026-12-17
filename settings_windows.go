package main

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

const listenerClass = "Pricerth.Listener.v1"

type listenerWindowClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	SmallIcon                          uintptr
}

type settingsControls struct {
	key, move, auto, status, check, font uintptr
	instance                             windows.Handle
	ownIcon                              bool
}

func (l *listener) createWindow() error {
	c := &l.controls
	if err := windows.GetModuleHandleEx(2, nil, &c.instance); err != nil {
		return err
	}
	l.icon, c.ownIcon = listenerIcon()
	cursor, _, _ := winUser.NewProc("LoadCursorW").Call(0, 32512)
	cls := listenerWindowClass{Instance: uintptr(c.instance), Proc: trayProc, Cursor: cursor, Icon: l.icon, SmallIcon: l.icon, Name: ptrText(listenerClass), Background: 16}
	cls.Size = uint32(unsafe.Sizeof(cls))
	if ok, _, err := winUser.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cls))); ok == 0 {
		return err
	}
	h, _, err := winUser.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(cls.Name)), uintptr(unsafe.Pointer(ptrText("Pricerth settings"))), 0x00ca0000, 0x80000000, 0, 532, 424, 0, 0, uintptr(c.instance), 0)
	if h == 0 {
		return err
	}
	l.hwnd = h
	activeListener = l
	l.taskbar, _, _ = winUser.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(ptrText("TaskbarCreated"))))
	winUser.NewProc("SetTimer").Call(h, 1, 5000, 0)
	l.restoreIcon()
	if !l.present {
		fmt.Fprintln(os.Stderr, "Notification area unavailable. The console listener will retry.")
	}
	return nil
}

func (l *listener) cleanup() {
	if l.hwnd != 0 {
		d := l.notification()
		d.send(2)
		winUser.NewProc("DestroyWindow").Call(l.hwnd)
		activeListener = nil
	}
	if c := l.controls; c.instance != 0 {
		winUser.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(ptrText(listenerClass))), uintptr(c.instance))
		if c.font != 0 {
			windows.NewLazySystemDLL("gdi32.dll").NewProc("DeleteObject").Call(c.font)
		}
		if c.ownIcon {
			winUser.NewProc("DestroyIcon").Call(l.icon)
		}
	}
}

// A high-contrast P stays recognizable at small notification-area sizes.
func listenerIcon() (uintptr, bool) {
	var pixels [32 * 32]uint32
	var mask [128]byte
	for i := range pixels {
		x, y := i%32, i/32
		pixels[i] = 0xff171c22
		if x >= 8 && x < 13 && y >= 6 && y < 26 || x >= 13 && x < 22 && (y >= 6 && y < 10 || y >= 15 && y < 19) || x >= 20 && x < 24 && y >= 8 && y < 17 {
			pixels[i] = 0xffffcc65
		}
	}
	icon, _, _ := winUser.NewProc("CreateIcon").Call(0, 32, 32, 1, 32, uintptr(unsafe.Pointer(&mask[0])), uintptr(unsafe.Pointer(&pixels[0])))
	if icon != 0 {
		return icon, true
	}
	icon, _, _ = winUser.NewProc("LoadIconW").Call(0, 32512)
	return icon, false
}

func sendControl(h, msg, w, l uintptr) uintptr {
	ret, _, _ := winUser.NewProc("SendMessageW").Call(h, msg, w, l)
	return ret
}
func setControlText(h uintptr, text string) {
	winUser.NewProc("SetWindowTextW").Call(h, uintptr(unsafe.Pointer(ptrText(text))))
}

func (l *listener) createControls() error {
	c := &l.controls
	var err error
	size := -17
	c.font, _, _ = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateFontW").Call(uintptr(size), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(ptrText("Segoe UI"))))
	add := func(kind, text string, x, y, width, height, style, id uintptr) uintptr {
		if err != nil {
			return 0
		}
		var ex uintptr
		if kind == "EDIT" {
			ex = 0x200
		}
		h, _, e := winUser.NewProc("CreateWindowExW").Call(ex, uintptr(unsafe.Pointer(ptrText(kind))), uintptr(unsafe.Pointer(ptrText(text))), 0x50000000|style, x, y, width, height, l.hwnd, id, uintptr(c.instance), 0)
		if h == 0 {
			err = e
			return 0
		}
		if c.font != 0 {
			sendControl(h, 0x30, c.font, 1)
		}
		return h
	}
	const tab = 0x10000
	add("STATIC", "&Price check shortcut", 22, 21, 461, 23, 0, 0)
	c.key = add("EDIT", "", 22, 47, 470, 31, tab|0x80, 20)
	sendControl(c.key, 0xc5, 64, 0) // EM_SETLIMITTEXT
	add("STATIC", "Type a shortcut such as Ctrl+Shift+F or Alt+F8.", 22, 84, 470, 25, 0, 0)
	c.move = add("BUTTON", "Close the overlay when the mouse moves away", 22, 123, 470, 27, tab|3, 21)
	c.auto = add("BUTTON", "Check and install updates when Pricerth starts", 22, 155, 470, 27, tab|3, 22)
	c.check = add("BUTTON", "Check and install update", 22, 201, 245, 34, tab, actionUpdate)
	c.status = add("STATIC", "", 22, 247, 470, 66, 0x80, 0)
	add("BUTTON", "Save", 269, 325, 107, 35, tab|1, 1)
	add("BUTTON", "Cancel", 386, 325, 106, 35, tab, 2)
	return err
}
func (l *listener) setStatus(msg string) {
	setControlText(l.controls.status, msg)
	enabled := uintptr(1)
	if l.pending != nil {
		enabled = 0
	}
	winUser.NewProc("EnableWindow").Call(l.controls.check, enabled)
}

func (l *listener) showSettings() {
	if l.controls.key == 0 {
		if err := l.createControls(); err != nil {
			l.note("Could not open settings: "+err.Error(), true)
			return
		}
	}
	c := l.controls
	if !l.visible {
		setControlText(c.key, l.key.label)
		for h, enabled := range map[uintptr]bool{c.move: l.closeOnMove, c.auto: l.autoUpdate} {
			var value uintptr
			if enabled {
				value = 1
			}
			sendControl(h, 0xf1, value, 0)
		}
		status := l.status()
		if l.override {
			status += " · Command-line shortcut for this session."
		}
		if l.pending != nil {
			status = "Checking for updates…"
		}
		l.setStatus(status)
	}
	l.visible = true
	winUser.NewProc("ShowWindow").Call(l.hwnd, 9)
	winUser.NewProc("SetForegroundWindow").Call(l.hwnd)
	winUser.NewProc("SetFocus").Call(c.key)
	sendControl(c.key, 0xb1, 0, ^uintptr(0))
}

func (l *listener) hideSettings() {
	l.visible = false
	winUser.NewProc("ShowWindow").Call(l.hwnd, 0)
}

func (l *listener) settingsCommand(id uintptr) {
	switch id {
	case 1:
		var raw [65]uint16
		c := l.controls
		winUser.NewProc("GetWindowTextW").Call(c.key, uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)))
		if err := l.apply(windows.UTF16ToString(raw[:]), sendControl(c.move, 0xf0, 0, 0) == 1, sendControl(c.auto, 0xf0, 0, 0) == 1); err != nil {
			l.note(err.Error(), false)
			return
		}
		l.restoreIcon()
		l.note("Settings saved. "+l.status(), false)
		l.hideSettings()
	case 2:
		l.hideSettings()
	case actionUpdate:
		l.beginUpdate()
	}
}
