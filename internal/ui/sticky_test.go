package ui

import (
	"testing"
	"time"
)

// Live numbers: Doom Brand quiver in the inventory, DP-1 2560x1440, cursor
// 2383,869. The overlay opens flipped left at (1950,869) 433x373; expanding
// the listings makes it 437x671.
func TestStickyPlacementKeepsClickedToggleInside(t *testing.T) {
	area := rect{0, 0, 2560, 1440}
	p := placement{anchorX: 2383, anchorY: 869, area: area, haveArea: true}
	x, y := p.target(433, 373)
	if x != 1950 || y != 869 {
		t.Fatalf("collapsed target = %d,%d, want 1950,869", x, y)
	}
	// Old behaviour: flips above the cursor, away from the click.
	if _, fy := p.target(437, 671); fy != 198 {
		t.Fatalf("placeAtCursor expanded y = %d (documents the bug), want 198", fy)
	}
	// Sticky: keep the top-left, clamp into the monitor.
	sx, sy := p.stickyTarget(x, y, 437, 671)
	win := rect{sx, sy, 437, 671}
	if sy != 1440-screenMargin-671 || sx != 1950 {
		t.Errorf("sticky = %d,%d", sx, sy)
	}
	if !win.contains(2000, 1130) {
		t.Errorf("expanded window %+v does not contain the clicked toggle", win)
	}
	old := rect{x, y, 433, 373}
	if win.Y > old.Y || win.Y+win.H < old.Y+old.H {
		t.Errorf("old rect %+v not inside new %+v", old, win)
	}
	// A still cursor never closes, also while the window just moved.
	in := closeInput{
		CX: 2000, CY: 1130, PrevCX: 2000, PrevCY: 1130, HavePrevCursor: true,
		StartX: 2383, StartY: 869, Win: win, HaveWin: true, Dist: 50,
	}
	if closeDecision(in) {
		t.Error("closed with a still cursor inside the new window")
	}
	// Fixed placement stays clamped only.
	pf := placement{fixed: true, anchorX: 300, anchorY: 300, area: area, haveArea: true}
	if fx, fy := pf.stickyTarget(300, 300, 400, 300); fx != 300 || fy != 300 {
		t.Errorf("fixed sticky %d,%d", fx, fy)
	}
	// Without monitor info the current position is kept.
	if nx, ny := (placement{}).stickyTarget(11, 12, 400, 300); nx != 11 || ny != 12 {
		t.Errorf("no area: %d,%d", nx, ny)
	}
}

func TestCloseDecision(t *testing.T) {
	win := rect{1000, 500, 400, 300}
	prev := rect{1000, 100, 400, 300}
	base := closeInput{StartX: 1000, StartY: 100, Win: win, HaveWin: true, Dist: 50}
	tests := []struct {
		name string
		mod  func(in *closeInput)
		want bool
	}{
		{"cursor moved far outside", func(in *closeInput) { in.CX, in.CY = 100, 100 }, true},
		{"far outside but cursor still", func(in *closeInput) {
			in.CX, in.CY, in.PrevCX, in.PrevCY, in.HavePrevCursor = 100, 100, 100, 100, true
		}, false},
		{"moved, inside window", func(in *closeInput) { in.CX, in.CY = 1100, 600 }, false},
		{"outside new rect but inside previous, within 1.5 s", func(in *closeInput) {
			in.CX, in.CY = 1100, 250
			in.Prev, in.HavePrev, in.SinceChange = prev, true, time.Second
		}, false},
		{"inside previous but the grace is over", func(in *closeInput) {
			in.CX, in.CY = 1100, 250
			in.Prev, in.HavePrev, in.SinceChange = prev, true, 2*time.Second
		}, true},
		{"no window known: start radius only", func(in *closeInput) {
			in.HaveWin = false
			in.CX, in.CY = 1030, 100
		}, false},
	}
	// Spec §7: the cursor was low in an open panel (window 1000,500 540x700),
	// the panel closed (now 1000,500 400x300). 2 s later, a move towards the
	// window does not close; a move that leaves both the old area and the
	// window does.
	shrunk := rect{1000, 500, 540, 700}
	tests = append(tests, []struct {
		name string
		mod  func(in *closeInput)
		want bool
	}{
		{"after a shrink, 2 s later, moving towards the window", func(in *closeInput) {
			in.PrevCX, in.PrevCY, in.HavePrevCursor = 1200, 1150, true
			in.CX, in.CY = 1200, 1100
			in.Prev, in.HavePrev, in.SinceChange = shrunk, true, 2*time.Second
			in.Shrunk, in.HaveShrunk = shrunk, true
		}, false},
		{"after a shrink, leaving the old area and the window", func(in *closeInput) {
			in.PrevCX, in.PrevCY, in.HavePrevCursor = 1200, 1150, true
			in.CX, in.CY = 1700, 1150
			in.Prev, in.HavePrev, in.SinceChange = shrunk, true, 2*time.Second
			in.Shrunk, in.HaveShrunk = shrunk, true
		}, true},
	}...)
	for _, tt := range tests {
		in := base
		tt.mod(&in)
		if got := closeDecision(in); got != tt.want {
			t.Errorf("%s: closeDecision = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestStickyStateStalePreFinalEvent(t *testing.T) {
	var st stickyState
	// A pre-final size event: placed by the cursor, not sticky, not stuck yet.
	if st.step(false) || st.stuck {
		t.Fatal("pre-final event must not be sticky or make it stuck")
	}
	// The event for the final layout: still placed by placeAtCursor, then stuck.
	if st.step(true) {
		t.Fatal("the final placement itself follows placeAtCursor")
	}
	if !st.stuck {
		t.Fatal("not stuck after the final placement")
	}
	// The next size change (listings toggle) is sticky.
	if !st.step(false) {
		t.Error("toggle after the final placement must be sticky")
	}
}

func TestStickyStateFinalWithUnchangedSize(t *testing.T) {
	var st stickyState
	st.step(false) // placed before the result
	// The final result lays out at the same size: no size event. The idle
	// tick treats the current size as the final placement.
	if act, sticky := st.idle(false); act || sticky {
		t.Fatal("idle before the final result must do nothing")
	}
	act, sticky := st.idle(true)
	if !act || sticky {
		t.Fatalf("idle after the final result: act=%v sticky=%v, want act and a cursor placement", act, sticky)
	}
	if !st.step(false) {
		t.Error("the first toggle after that must be sticky")
	}
	if act, _ := st.idle(true); act {
		t.Error("idle must not act again once stuck")
	}
}

// Spec §7: opening a panel makes the placement sticky in every state, also
// before the final result.
func TestStickyStateToggleBeforeFinal(t *testing.T) {
	var st stickyState
	if st.step(false) {
		t.Fatal("the first placement follows the cursor")
	}
	st.panelOpened()
	if !st.step(false) {
		t.Error("the layout with the panel must keep the top-left")
	}
	if !st.step(true) {
		t.Error("the final result after a panel must stay sticky")
	}
	if act, _ := st.idle(true); act {
		t.Error("idle must not act once stuck")
	}
}

// The area before a shrink: kept over a burst of changes, grown by later
// shrinks, unchanged by growth or moves.
func TestShrinkArea(t *testing.T) {
	big := rect{1000, 500, 540, 700}
	small := rect{1000, 500, 440, 300}
	a, ok := shrinkArea(rect{}, false, big, small)
	if !ok || a != big {
		t.Fatalf("shrink: %+v %v", a, ok)
	}
	// Hyprland keeps the centre on a resize, then the placer moves it back:
	// a move of the same size changes nothing.
	if a2, ok2 := shrinkArea(a, ok, rect{1050, 700, 440, 300}, small); a2 != big || !ok2 {
		t.Errorf("move: %+v", a2)
	}
	// Growing changes nothing.
	if a2, _ := shrinkArea(rect{}, false, small, big); a2 != (rect{}) {
		t.Errorf("growth: %+v", a2)
	}
	// A second shrink from a window elsewhere adds to the area.
	a3, _ := shrinkArea(a, ok, rect{900, 400, 540, 400}, rect{900, 400, 440, 300})
	if a3 != (rect{900, 400, 640, 800}) {
		t.Errorf("union: %+v", a3)
	}
}
