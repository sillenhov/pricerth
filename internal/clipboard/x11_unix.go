//go:build !windows

package clipboard

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// X11 clipboard and keyboard, used outside Hyprland (see package deskenv):
// the game runs on XWayland, so Ctrl+C is sent with xdotool (XTEST) and the
// item text is read from the X11 CLIPBOARD selection with xsel.

// x11Poll is how often the clipboard is read while waiting for the copy.
const x11Poll = 20 * time.Millisecond

// copyAndReadX11 clears the clipboard, sends Ctrl+C and waits up to
// pollTimeout for text to appear, so old clipboard text is never priced.
func copyAndReadX11() (string, error) {
	return copyX11(x11System{clear: clearX11, send: sendCtrlCX11, read: readX11, now: time.Now, sleep: time.Sleep})
}

// x11System is what copyX11 needs from the outside world (faked in tests).
type x11System struct {
	clear func() error
	send  func() error
	read  func() (string, error)
	now   func() time.Time
	sleep func(time.Duration)
}

func copyX11(s x11System) (string, error) {
	if err := s.clear(); err != nil {
		return "", &ReadError{Tool: "xsel", Err: err}
	}
	changed := func() (bool, error) {
		deadline := s.now().Add(pollTimeout)
		for {
			text, err := s.read()
			if err != nil {
				return false, err
			}
			if text != "" {
				return true, nil
			}
			if !s.now().Before(deadline) {
				return false, nil
			}
			s.sleep(x11Poll)
		}
	}
	text, err := copyOnce(s.send, changed, s.read)
	var re *ReadError
	if errors.As(err, &re) {
		re.Tool = "xsel"
	}
	var ce *CopyError
	if errors.As(err, &ce) {
		ce.Tool = "xdotool"
	}
	return text, err
}

// readX11 reads the X11 CLIPBOARD selection. xsel prints nothing (and exits
// 0) for an empty clipboard.
func readX11() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "xsel", "--clipboard", "--output").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// clearX11 empties the X11 CLIPBOARD selection.
func clearX11() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "xsel", "--clipboard", "--clear").Run()
}

// sendCtrlCX11 presses Ctrl+C in the focused X11 window with xdotool.
//
// It must not use xdotool's --clearmodifiers: that presses the held modifiers
// again on the XTEST keyboard afterwards, and under XWayland the physical
// release arrives from another device, so Ctrl stays down in every X11
// window (the game then sees only Ctrl+clicks) until something releases it.
// The trailing keyup makes sure no XTEST modifier is left pressed.
func sendCtrlCX11() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "xdotool", x11CopyArgs...).Run()
}

var x11CopyArgs = []string{
	"key", "ctrl+c",
	"keyup", "Control_L", "Control_R", "Shift_L", "Shift_R", "Alt_L", "Alt_R", "Super_L", "Super_R",
}
