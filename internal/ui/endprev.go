//go:build !windows

package ui

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/deskenv"
)

// EndPrevious ends the overlay a previous check left open, before this check
// sends Ctrl+C: while that overlay has the keyboard, the game never sees the
// copy (and the overlay reads the C as "show chaos"). The overlay recorded in
// overlay.pid is terminated exactly as a new overlay would replace it (only
// a pricerth process), then EndPrevious waits until the process is gone and,
// under Hyprland, the active window is no longer an overlay: polling every
// 20 ms, for at most 400 ms in all. With no previous overlay it returns at
// once.
func EndPrevious() {
	d := endDeps{isPricerth: isPricerthProcess, kill: killTerm, alive: processAlive, sleep: time.Sleep, now: time.Now}
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		if _, err := exec.LookPath("hyprctl"); err == nil {
			d.activeClass = activeWindowClass
		}
	}
	endPrevious(overlayPidDir(), os.Getpid(), d)
}

const (
	endPoll    = 20 * time.Millisecond  // between checks
	endTimeout = 400 * time.Millisecond // in all
)

// endDeps is what endPrevious needs from the outside world (faked in tests).
type endDeps struct {
	isPricerth func(pid int) bool
	kill       func(pid int) error
	alive      func(pid int) bool
	// activeClass is the class of the focused window; nil without Hyprland.
	activeClass func(time.Duration) (string, error)
	sleep       func(time.Duration)
	now         func() time.Time
}

// endPrevious ends the overlay recorded in dir/overlay.pid (not self, and
// only a pricerth process) and waits for it as EndPrevious says. It reports
// whether there was one to end. The record stays: the next overlay's claim
// replaces it.
func endPrevious(dir string, self int, d endDeps) bool {
	b, err := os.ReadFile(filepath.Join(dir, "overlay.pid"))
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 1 || pid == self || !d.isPricerth(pid) {
		return false
	}
	_ = d.kill(pid)
	deadline := d.now().Add(endTimeout)
	for {
		if !d.alive(pid) && !waitingForFocus(d.activeClass, deadline.Sub(d.now())) {
			return true
		}
		left := deadline.Sub(d.now())
		if left <= 0 {
			return true
		}
		d.sleep(min(endPoll, left))
	}
}

// Hyprland may briefly have no focused window while the overlay closes.
// Count this transition and the query itself against the same deadline.
func waitingForFocus(activeClass func(time.Duration) (string, error), left time.Duration) bool {
	if activeClass == nil || left <= 0 {
		return false
	}
	class, err := activeClass(min(left, 150*time.Millisecond))
	return err == nil && (class == appID || class == "")
}

// processAlive reports whether pid is a running process (a zombie has
// already closed its windows).
func processAlive(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return err == nil && statAlive(string(b))
}

// statAlive reads the state from a /proc/<pid>/stat line: running unless it
// is a zombie (Z) or dead (X). The state follows the command name, which is
// in parentheses and may itself hold them.
func statAlive(stat string) bool {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return false
	}
	f := strings.Fields(stat[i+1:])
	return len(f) > 0 && f[0] != "Z" && f[0] != "X"
}

// activeWindowClass is the focused window's class from `hyprctl -j
// activewindow`, with a short timeout: it is polled within EndPrevious's
// 400 ms.
func activeWindowClass(timeout time.Duration) (string, error) {
	w, err := activeWindow(timeout)
	return w.Class, err
}

func activeWindow(timeout time.Duration) (clientWindow, error) {
	if deskenv.X11() {
		return activeWindowX11(timeout)
	}
	var w clientWindow
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "hyprctl", "-j", "activewindow").Output()
	if err != nil {
		return w, err
	}
	err = json.Unmarshal(out, &w)
	return w, err
}

// parseActiveClass is the class in `hyprctl -j activewindow` output ("" when
// no window is focused: hyprctl prints {}).
func parseActiveClass(out []byte) (string, error) {
	var w struct {
		Class string `json:"class"`
	}
	if err := json.Unmarshal(out, &w); err != nil {
		return "", err
	}
	return w.Class, nil
}
