//go:build !windows

// Package clipboard copies the hovered item in game and reads the item text
// back: under Hyprland with ydotool and the Wayland clipboard (wl-clipboard),
// on GNOME and other X11/XWayland desktops with xdotool and xsel.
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

	"pricerth/internal/deskenv"
)

const pollTimeout = 600 * time.Millisecond

// ErrNoText is CopyAndRead's error when Ctrl+C went out but no item text
// arrived: no item was hovered, or the game was too slow.
var ErrNoText = errors.New("no item text on the clipboard after Ctrl+C (hover an item in game; make the hotkey fire on key release; is ydotoold running?)")

// CopyError is CopyAndRead's error when Ctrl+C could not be sent (ydotool
// missing or ydotoold not running; xdotool missing on X11 desktops) and no new
// text arrived.
type CopyError struct {
	Tool string // "ydotool" (default) or "xdotool"
	Err  error
}

func (e *CopyError) Error() string {
	if e.Tool == "xdotool" {
		return "sending Ctrl+C with xdotool failed (does the game window have focus?): " + e.Err.Error()
	}
	return "sending Ctrl+C with ydotool failed (is ydotoold running?): " + e.Err.Error()
}

func (e *CopyError) Unwrap() error { return e.Err }

// ReadError is CopyAndRead's error when wl-paste or Wayland is missing or
// fails, and no text came back.
type ReadError struct {
	Tool string // "wl-paste" or "Wayland"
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

// Read reads the current clipboard text: with xsel on X11 desktops (see
// package deskenv), otherwise with wl-paste. An empty clipboard (or one
// without text) is "" with no error.
func Read() (string, error) {
	if deskenv.X11() {
		return readX11()
	}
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

func copyOnce(send func() error, changed func() (bool, error), read func() (string, error)) (string, error) {
	if err := send(); err != nil {
		return "", &CopyError{Err: err}
	}
	ok, err := changed()
	if err != nil {
		return "", &ReadError{Tool: "Wayland", Err: err}
	}
	if !ok {
		return "", ErrNoText
	}
	text, err := read()
	if err != nil {
		return "", &ReadError{Tool: "wl-paste", Err: err}
	}
	if text == "" {
		return "", ErrNoText
	}
	return text, nil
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
