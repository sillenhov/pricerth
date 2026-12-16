package ui

import (
	"math"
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
	// Shrunk is the area the window covered before it shrank (a panel
	// closed under the pointer); it counts as inside until the pointer is in
	// the window again (spec §7), with no time limit.
	Shrunk     rect
	HaveShrunk bool
	Dist       int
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
	if in.HaveShrunk && !shouldClose(in.CX, in.CY, in.StartX, in.StartY, in.Shrunk, true, in.Dist) {
		return false
	}
	return true
}

// shrinkArea keeps the area the window covered before it shrank: when the
// window goes from before to after and gets narrower or shorter, before is
// added to the area so far.
func shrinkArea(area rect, have bool, before, after rect) (rect, bool) {
	if after.W >= before.W && after.H >= before.H {
		return area, have
	}
	if !have {
		return before, true
	}
	return unionRect(area, before), true
}

// unionRect is the smallest rectangle holding a and b.
func unionRect(a, b rect) rect {
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	x1, y1 := max(a.X+a.W, b.X+b.W), max(a.Y+a.H, b.Y+b.H)
	return rect{x0, y0, x1 - x0, y1 - y0}
}

// stickyState decides when the window's placement becomes sticky (keep the
// top-left, only clamp). Stickiness starts after the placement of a layout that
// includes the final result, or with the first panel opened (in any state);
// earlier placements follow the cursor.
type stickyState struct{ stuck bool }

// panelOpened makes the placement sticky from now on: the layout with the
// panel keeps the window's top-left (spec §7).
func (s *stickyState) panelOpened() { s.stuck = true }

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
