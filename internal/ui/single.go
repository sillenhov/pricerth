package ui

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// shouldClose reports whether the cursor at (cx,cy) is far enough from both the
// spot where the overlay opened (startX,startY) and the overlay's window (grown
// by dist on every side) that the overlay should close. Without a known window
// only the start radius counts.
func shouldClose(cx, cy, startX, startY int, win rect, haveWin bool, dist int) bool {
	if math.Hypot(float64(cx-startX), float64(cy-startY)) <= float64(dist) {
		return false
	}
	if haveWin {
		grown := rect{win.X - dist, win.Y - dist, win.W + 2*dist, win.H + 2*dist}
		if cx >= grown.X && cy >= grown.Y && cx <= grown.X+grown.W && cy <= grown.Y+grown.H {
			return false
		}
	}
	return true
}

// graceAfterMove is how long after the window's rectangle changed the previous
// rectangle also counts as inside.
const graceAfterMove = 1500 * time.Millisecond

// closeInput is one watchMouse tick.
type closeInput struct {
	CX, CY         int  // cursor now
	PrevCX, PrevCY int  // cursor at the previous tick
	HavePrevCursor bool // PrevCX/PrevCY are valid
	StartX, StartY int  // where the overlay opened
	Win            rect // window now
	HaveWin        bool
	Prev           rect // window before its last change
	HavePrev       bool
	SinceChange    time.Duration // since the window rectangle last changed
	Dist           int
}

// closeDecision decides whether the overlay closes this tick: only when the
// cursor itself moved (a window moving away from a still cursor is not "moving
// away"), it is outside the usual zone, and, for graceAfterMove after the
// window moved, also outside the previous rectangle.
func closeDecision(in closeInput) bool {
	if in.HavePrevCursor && in.CX == in.PrevCX && in.CY == in.PrevCY {
		return false
	}
	if !shouldClose(in.CX, in.CY, in.StartX, in.StartY, in.Win, in.HaveWin, in.Dist) {
		return false
	}
	if in.HavePrev && in.SinceChange < graceAfterMove &&
		!shouldClose(in.CX, in.CY, in.StartX, in.StartY, in.Prev, true, in.Dist) {
		return false
	}
	return true
}

// stickyState decides when the window's placement becomes sticky (keep the
// top-left, only clamp). Stickiness starts after the placement of a layout that
// includes the final result; earlier placements follow the cursor.
type stickyState struct{ stuck bool }

// step handles a size event; final says the size was reported after the final
// result was applied. It returns whether to place sticky.
func (s *stickyState) step(final bool) (sticky bool) {
	sticky = s.stuck
	if final {
		s.stuck = true
	}
	return sticky
}

// idle handles a quiet tick: when the final result is in but no size event
// carried it (it laid out at the same size), the current size is the final
// placement. act says to reconcile now.
func (s *stickyState) idle(finalSeen bool) (act, sticky bool) {
	if !finalSeen || s.stuck {
		return false, s.stuck
	}
	return true, s.step(true)
}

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
