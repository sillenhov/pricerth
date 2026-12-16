//go:build !windows

// Package clipboard copies the hovered item in game (Ctrl+C via ydotool) and
// reads the item text back from the Wayland clipboard (wl-clipboard).
package clipboard

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// pollTimeout is how long CopyAndRead waits for the game to put the item
	// text on the clipboard after Ctrl+C.
	pollTimeout = 600 * time.Millisecond
	// pollInterval is the delay between clipboard reads while waiting.
	pollInterval = 20 * time.Millisecond
)

// ErrNoText is CopyAndRead's error when Ctrl+C went out but no item text
// arrived: no item was hovered, or the game was too slow.
var ErrNoText = errors.New("no item text on the clipboard after Ctrl+C (hover an item in game; make the hotkey fire on key release; is ydotoold running?)")

// CopyError is CopyAndRead's error when Ctrl+C could not be sent with
// ydotool (ydotool missing, ydotoold not running) and no new text arrived.
type CopyError struct{ Err error }

func (e *CopyError) Error() string {
	return "sending Ctrl+C with ydotool failed (is ydotoold running?): " + e.Err.Error()
}

func (e *CopyError) Unwrap() error { return e.Err }

// ReadError is CopyAndRead's error when wl-paste or wl-copy is missing or
// fails, and no text came back.
type ReadError struct {
	Tool string // "wl-paste" or "wl-copy"
	Err  error
}

func (e *ReadError) Error() string {
	tool := e.Tool
	if tool == "" {
		tool = "wl-paste"
	}
	return "reading the clipboard with " + tool + " failed: " + e.Err.Error()
}

func (e *ReadError) Unwrap() error { return e.Err }

// Read reads the current clipboard text using wl-paste. An empty clipboard
// (or one without text) is "" with no error.
func Read() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	return readOutput(exec.CommandContext(ctx, "wl-paste", "--no-newline").Output())
}

// readOutput is Read's result from wl-paste's stdout and error: wl-paste
// exits 1 saying "Nothing is copied" for an empty clipboard, which is no text,
// not a failure.
func readOutput(output []byte, err error) (string, error) {
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			msg := string(exit.Stderr)
			if strings.Contains(msg, "Nothing is copied") || strings.Contains(msg, "No selection") ||
				strings.Contains(msg, "No suitable type of content copied") {
				return "", nil
			}
			if s := strings.TrimSpace(msg); s != "" {
				return "", fmt.Errorf("%w: %s", err, s)
			}
		}
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

// CopyAndRead clears the clipboard, sends Ctrl+C with ydotool and waits up to
// 600 ms for the game to put the hovered item's text on the clipboard.
//
// Text that arrives after the clipboard was cleared, or that differs from
// what was there before, is the copy. When the clipboard could not be cleared
// (wl-copy failed, or a clipboard manager put the old text back) and no
// different text arrived, the unchanged text is returned: most often the same
// item copied again, but it may be the previously copied item, priced again;
// only the item name in the overlay's band shows which. When nothing came
// back, the error says why: *CopyError (Ctrl+C was not sent), *ReadError
// (wl-paste or wl-copy is missing or failed) or ErrNoText.
func CopyAndRead() (string, error) {
	return copyAndRead(realSystem())
}

// system is what copyAndRead needs from the outside world (faked in tests).
type system struct {
	read     func() (string, error)
	clear    func() error
	sendCopy func() error
	now      func() time.Time
	sleep    func(time.Duration)
}

func realSystem() system {
	return system{
		read:     Read,
		clear:    clearClipboard,
		sendCopy: sendCtrlC,
		now:      time.Now,
		sleep:    time.Sleep,
	}
}

func copyAndRead(s system) (string, error) {
	prev, _ := s.read()

	// Clear first, so that any text that appears afterwards is the new copy.
	// Some setups restore the clipboard right away (clipboard persistence
	// daemons); then fall back to waiting for text that differs from before.
	cleared := false
	clearErr := s.clear()
	if clearErr == nil {
		cur, _ := s.read()
		cleared = cur == ""
	}

	copyErr := s.sendCopy()

	deadline := s.now().Add(pollTimeout)
	last := ""
	var readErr error
	for {
		text, err := s.read()
		last, readErr = text, err
		if text != "" && (cleared || text != prev) {
			return text, nil
		}
		if !s.now().Before(deadline) {
			break
		}
		s.sleep(pollInterval)
	}
	if copyErr != nil {
		// Nothing new was copied and Ctrl+C never went out: whatever is on
		// the clipboard is old text, never the hovered item.
		return "", &CopyError{Err: copyErr}
	}
	if readErr != nil {
		return "", &ReadError{Tool: "wl-paste", Err: readErr}
	}
	if last != "" {
		// The clipboard could not be cleared and did not change: the same
		// item copied again, or the previous one (see CopyAndRead).
		return last, nil
	}
	if clearErr != nil {
		return "", &ReadError{Tool: "wl-copy", Err: clearErr}
	}
	return "", ErrNoText
}

// clearClipboard empties the clipboard with wl-copy --clear.
func clearClipboard() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "wl-copy", "--clear").Run()
}

// sendCtrlC presses Ctrl+C with ydotool (keycodes: 29 = Left Ctrl, 46 = C;
// ":1" = press, ":0" = release).
func sendCtrlC() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ydotool", "key", "29:1", "46:1", "46:0", "29:0")
	cmd.Env = ydotoolEnv(os.Environ(), os.Getenv("XDG_RUNTIME_DIR"), isSocket)
	return cmd.Run()
}

// ydotoolSocketName is where a per-user ydotoold usually listens
// (`ydotoold --socket-path=$XDG_RUNTIME_DIR/.ydotool_socket`).
const ydotoolSocketName = ".ydotool_socket"

// ydotoolEnv returns environ with YDOTOOL_SOCKET pointing at
// $XDG_RUNTIME_DIR/.ydotool_socket when it is unset (or empty) and that socket
// exists. ydotool's own default is /tmp/.ydotool_socket.
func ydotoolEnv(environ []string, runtimeDir string, socketExists func(string) bool) []string {
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, "YDOTOOL_SOCKET="); ok && v != "" {
			return environ
		}
	}
	if runtimeDir == "" {
		return environ
	}
	sock := filepath.Join(runtimeDir, ydotoolSocketName)
	if !socketExists(sock) {
		return environ
	}
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		if !strings.HasPrefix(kv, "YDOTOOL_SOCKET=") {
			out = append(out, kv)
		}
	}
	return append(out, "YDOTOOL_SOCKET="+sock)
}

// isSocket reports whether path exists and is a Unix socket.
func isSocket(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode()&os.ModeSocket != 0
}
