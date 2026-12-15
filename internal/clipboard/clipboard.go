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

// Read reads the current clipboard text using wl-paste.
func Read() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	output, err := exec.CommandContext(ctx, "wl-paste", "--no-newline").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

// CopyAndRead clears the clipboard, sends Ctrl+C with ydotool and waits up to
// 600 ms for the game to put the hovered item's text on the clipboard, so an
// old clipboard content is never priced by mistake.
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
	if err := s.clear(); err == nil {
		cur, _ := s.read()
		cleared = cur == ""
	}

	copyErr := s.sendCopy()

	deadline := s.now().Add(pollTimeout)
	last := ""
	for {
		text, _ := s.read()
		last = text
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
		return "", fmt.Errorf("sending Ctrl+C with ydotool failed (is ydotoold running?): %w", copyErr)
	}
	if last != "" {
		// The clipboard could not be cleared and did not change: most likely
		// the same item was copied again.
		return last, nil
	}
	return "", errors.New("no item text on the clipboard after Ctrl+C (hover an item in game; make the hotkey fire on key release; is ydotoold running?)")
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
