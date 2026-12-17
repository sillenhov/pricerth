// Windows reads an explicit clipboard copy for the CLI. The resident
// hotkey requests a fresh copy only while the game is in the foreground.
package clipboard

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	formatAvailable  = user32.NewProc("IsClipboardFormatAvailable")
	getClipboard     = user32.NewProc("GetClipboardData")
	sequenceNumber   = user32.NewProc("GetClipboardSequenceNumber")
	sendInput        = user32.NewProc("SendInput")
	getWindowText    = user32.NewProc("GetWindowTextW")
	getAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	globalSize       = kernel32.NewProc("GlobalSize")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	copyMemory       = kernel32.NewProc("RtlMoveMemory")
)

var ErrNoText = errors.New("no item text arrived on the clipboard")

type CopyError struct{ Err error }

func (e *CopyError) Error() string { return "Windows could not request an item copy: " + e.Err.Error() }
func (e *CopyError) Unwrap() error { return e.Err }

type ReadError struct {
	Tool string
	Err  error
}

func (e *ReadError) Error() string { return "Windows could not read the clipboard: " + e.Err.Error() }
func (e *ReadError) Unwrap() error { return e.Err }

func Read() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const unicodeText = 13
	if ok, _, _ := formatAvailable.Call(unicodeText); ok == 0 {
		return "", nil
	}
	if ok, _, err := openClipboard.Call(0); ok == 0 {
		return "", &ReadError{Err: err}
	}
	defer closeClipboard.Call()
	h, _, err := getClipboard.Call(unicodeText)
	if h == 0 {
		return "", &ReadError{Err: err}
	}
	n, _, _ := globalSize.Call(h)
	if n < 2 || n > 1<<20 {
		return "", &ReadError{Err: errors.New("clipboard text must fit in 1 MiB")}
	}
	p, _, err := globalLock.Call(h)
	if p == 0 {
		return "", &ReadError{Err: err}
	}
	defer globalUnlock.Call(h)
	buf := make([]uint16, n/2)
	copyMemory.Call(uintptr(unsafe.Pointer(&buf[0])), p, n&^1)
	return strings.TrimSpace(windows.UTF16ToString(buf)), nil
}

// A CLI check is explicit, so it never simulates input into a console.
func CopyAndRead() (string, error) {
	text, err := Read()
	if err == nil && text == "" {
		err = ErrNoText
	}
	return text, err
}

// GameWindow accepts the exact game title. A browser tab, terminal or
// overlay cannot receive an item copy by matching part of its title.
func GameWindow(h windows.HWND) bool {
	if h == 0 {
		return false
	}
	var title [128]uint16
	n, _, _ := getWindowText.Call(uintptr(h), uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	return n != 0 && gameTitle(windows.UTF16ToString(title[:]))
}

func gameTitle(title string) bool {
	return strings.EqualFold(strings.TrimSpace(title), "Path of Exile 2")
}

// KeyDown reports the physical key state including hotkey modifiers.
func KeyDown(key uintptr) bool {
	state, _, _ := getAsyncKeyState.Call(key)
	return state&0x8000 != 0
}

// INPUT with a KEYBDINPUT union member on 64-bit Windows. The union has
// space for MOUSEINPUT, whose last member is pointer-sized.
type keyInput struct {
	Type        uint32
	_           uint32
	Key, Scan   uint16
	Flags, Time uint32
	_           uint32
	Extra       uintptr
	_           uint64
}

// ShortcutDown lets key-up events reach the original foreground window
// before the listener returns keyboard focus to the game.
func ShortcutDown(trigger uintptr) bool {
	return KeyDown(0x10) || KeyDown(0x11) || KeyDown(0x12) || KeyDown(trigger)
}

// Hover requests the advanced copy. A sequence change is required, so a
// second check of the same item works without falling back to stale text.
func Hover(ctx context.Context, game windows.HWND, trigger uintptr) (string, error) {
	// After a previous overlay closes, activation can arrive asynchronously.
	deadline := time.Now().Add(400 * time.Millisecond)
	for windows.GetForegroundWindow() != game {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if time.Now().After(deadline) {
			return "", &CopyError{errors.New("bring Path of Exile 2 to the foreground")}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if ShortcutDown(trigger) || !GameWindow(game) || windows.GetForegroundWindow() != game {
		return "", &CopyError{errors.New("bring Path of Exile 2 to the foreground")}
	}
	keys := []keyInput{{Type: 1, Key: 0x11}, {Type: 1, Key: 0x12}, {Type: 1, Key: 'C'}, {Type: 1, Key: 'C', Flags: 2}, {Type: 1, Key: 0x12, Flags: 2}, {Type: 1, Key: 0x11, Flags: 2}}
	before, _, _ := sequenceNumber.Call()
	n, _, err := sendInput.Call(uintptr(len(keys)), uintptr(unsafe.Pointer(&keys[0])), unsafe.Sizeof(keys[0]))
	if n != uintptr(len(keys)) {
		return "", &CopyError{fmt.Errorf("sent %d of %d key events (%v)", n, len(keys), err)}
	}
	return waitForItem(ctx, func() (bool, bool) {
		now, _, _ := sequenceNumber.Call()
		return now != before, windows.GetForegroundWindow() == game
	}, Read)
}

// Poll the sequence number only. Each manual check may read the clipboard
// once, even if the new content is empty, malformed or unavailable.
func waitForItem(ctx context.Context, changed func() (bool, bool), read func() (string, error)) (string, error) {
	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
		fresh, focused := changed()
		if ctx.Err() != nil || !focused {
			return "", context.Canceled
		}
		if fresh {
			text, err := read()
			if err != nil {
				return "", err
			}
			if !strings.HasPrefix(text, "Item Class:") {
				return "", ErrNoText
			}
			return text, nil
		}
	}
	return "", ErrNoText
}
