//go:build !windows

package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// overlayPidDir is where the running overlay records its pid.
func overlayPidDir() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "pricerth")
	}
	return filepath.Join(os.TempDir(), "pricerth-"+strconv.Itoa(os.Getuid()))
}

// isPricerthProcess reports whether pid is a running pricerth process.
func isPricerthProcess(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	return err == nil && strings.TrimSpace(string(b)) == "pricerth"
}

func killTerm(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }

// claimOverlay makes this process the one open overlay: a previous overlay
// recorded in dir/overlay.pid is terminated (only if isPricerth confirms it is
// a pricerth process), then self is recorded. release removes the record while
// it still names self.
func claimOverlay(dir string, self int, isPricerth func(pid int) bool, kill func(pid int) error) (release func(), err error) {
	file := filepath.Join(dir, "overlay.pid")
	if b, rerr := os.ReadFile(file); rerr == nil {
		if pid, perr := strconv.Atoi(strings.TrimSpace(string(b))); perr == nil && pid > 1 && pid != self && isPricerth(pid) {
			_ = kill(pid)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return func() {}, err
	}
	if err := os.WriteFile(file, []byte(strconv.Itoa(self)), 0o600); err != nil {
		return func() {}, err
	}
	return func() {
		if b, err := os.ReadFile(file); err == nil && strings.TrimSpace(string(b)) == strconv.Itoa(self) {
			os.Remove(file)
		}
	}, nil
}

// claimDefault claims the overlay slot with the real process checks; errors are
// ignored (a missing runtime dir must not stop the overlay).
func claimDefault() (release func()) {
	release, _ = claimOverlay(overlayPidDir(), os.Getpid(), isPricerthProcess, killTerm)
	return release
}

const (
	textNoItemHint    = "If this keeps happening, the hotkey must fire on key release. See the README."
	textCopyFailedDo  = "Pressing Ctrl+C through ydotool failed."
	textCopyFailedFix = "Is ydotoold running? The cause is in Details."
)
