//go:build !windows

package ui

import (
	"testing"
	"time"
)

// cw is a hyprctl client rectangle.
func cw(x, y, w, h int) clientWindow { return clientWindow{At: [2]int{x, y}, Size: [2]int{w, h}} }

// shrinkRun drives the overlay's window bookkeeping as the placer and
// watchMouse would, tick by tick (100 ms), without GTK or Hyprland.
type shrinkRun struct {
	t    *testing.T
	o    *overlay
	now  time.Time
	prev cursorAt
}

func newShrinkRun(t *testing.T) *shrinkRun {
	o := &overlay{startX: 1000, startY: 500, haveStart: true, opts: Options{CloseDistance: 50}}
	return &shrinkRun{t: t, o: o, now: time.Unix(1000, 0)}
}

// window is the compositor reporting the window's rectangle.
func (r *shrinkRun) window(c clientWindow) { r.o.setWinRectAt(c, r.now) }

// tick is one watchMouse tick with the cursor at (x, y) after d; it reports
// whether the overlay closes.
func (r *shrinkRun) tick(d time.Duration, x, y int) bool {
	r.now = r.now.Add(d)
	in := r.o.mouseInput(x, y, r.prev, r.now)
	r.prev = cursorAt{x, y, true}
	return closeDecision(in)
}

// Hyprland keeps a shrunk floating window's centre, then the placer moves it back. A still
// cursor inside that passing rectangle has not entered the window, so the area before the shrink
// is kept.
func TestShrinkKeptUnderStillCursor(t *testing.T) {
	r := newShrinkRun(t)
	r.o.setPlacedSticky(true)         // Listings open: placement is sticky
	r.window(cw(1000, 500, 540, 706)) // rare-listings.png size
	cx, cy := 1200, 920               // hovering the 2nd row
	if r.tick(100*time.Millisecond, cx, cy) {
		t.Fatal("closed while hovering a row")
	}
	// L closes the panel: Hyprland re-centres the 440x348 window first.
	r.window(cw(1050, 679, 440, 348))
	if r.tick(100*time.Millisecond, cx, cy) {
		t.Fatal("closed on the re-centred tick")
	}
	// The placer moves it back to the kept top-left.
	r.window(cw(1000, 500, 440, 348))
	for i := 0; i < 20; i++ { // 2 s still
		if r.tick(100*time.Millisecond, cx, cy) {
			t.Fatal("closed while the cursor was still")
		}
	}
	if _, have := r.o.shrunkArea(cx, cy, 0); !have {
		t.Fatal("the area before the shrink was forgotten under a still cursor")
	}
	if r.tick(100*time.Millisecond, cx, cy-5) {
		t.Error("2 s after L closed the panel, a 5 px move up towards the window closes the overlay")
	}
}

// The area is forgotten once the cursor itself moves into the window; leaving
// the window afterwards closes as usual.
func TestShrinkForgottenWhenCursorEnters(t *testing.T) {
	r := newShrinkRun(t)
	r.o.setPlacedSticky(true)
	r.window(cw(1000, 500, 540, 706))
	r.tick(100*time.Millisecond, 1200, 920)
	r.window(cw(1000, 500, 440, 348))
	r.tick(2*time.Second, 1200, 920)
	if r.tick(100*time.Millisecond, 1100, 700) { // into the window
		t.Fatal("closed inside the window")
	}
	if _, have := r.o.shrunkArea(1100, 700, 0); have {
		t.Fatal("the area was kept after the cursor moved into the window")
	}
	// Below the window's margin (500+348+50) but inside the old area.
	if !r.tick(100*time.Millisecond, 1200, 960) {
		t.Error("leaving the window after entering it does not close the overlay")
	}
}

// Before placement is sticky the window follows the cursor; a shrink then (the partial answer
// replaced by a shorter final one) is not recorded.
func TestShrinkRecordedOnlyOnceSticky(t *testing.T) {
	r := newShrinkRun(t)
	r.window(cw(1000, 500, 440, 500))
	r.window(cw(1000, 500, 440, 348))
	if _, have := r.o.shrunkArea(0, 0, 0); have {
		t.Error("a shrink before placement was sticky was recorded")
	}
	r.o.setPlacedSticky(true)
	r.window(cw(1000, 500, 440, 300))
	area, have := r.o.shrunkArea(0, 0, 0)
	if !have || area != (rect{1000, 500, 440, 348}) {
		t.Errorf("a sticky shrink: area %+v, %v; want the 440x348 rectangle", area, have)
	}
}

// have reports whether the area before the shrink is still kept (read
// without forgetting it).
func (r *shrinkRun) have() bool {
	_, have := r.o.shrunkArea(-1, -1, 0)
	return have
}

// closePanel is L closing Listings under the pointer: the 540x706 window at
// (1000,500) shrinks to 440x348; Hyprland re-centres it first (1050,679),
// the placer moves it back about 40 ms later. tick is called on the
// re-centred rectangle with the cursor at (rx, ry).
func (r *shrinkRun) closePanel(rx, ry int) bool {
	r.window(cw(1050, 679, 440, 348))
	closed := r.tick(100*time.Millisecond, rx, ry)
	r.window(cw(1000, 500, 440, 348))
	return closed
}

// F1: a 1 px jitter on the tick that sees the re-centred rectangle (which
// contains the cursor) does not forget the area: the window had not been
// still for 300 ms. A 5 px move toward the window 2 s later stays open.
func TestShrinkJitterOnRecentredTick(t *testing.T) {
	r := newShrinkRun(t)
	r.o.setPlacedSticky(true)
	r.window(cw(1000, 500, 540, 706))
	r.tick(100*time.Millisecond, 1200, 920)
	if r.closePanel(1201, 920) {
		t.Fatal("closed on the re-centred tick")
	}
	for i := 0; i < 20; i++ {
		if r.tick(100*time.Millisecond, 1201, 920) {
			t.Fatal("closed while the cursor was still")
		}
	}
	if !r.have() {
		t.Fatal("the area was forgotten: the cursor never was in the settled window")
	}
	if r.tick(100*time.Millisecond, 1201, 915) {
		t.Error("a 5 px move toward the window closed the overlay")
	}
	// Jitter on every tick while outside the window: still kept.
	for i := 0; i < 10; i++ {
		if r.tick(100*time.Millisecond, 1201+i%2, 915) {
			t.Fatal("closed on jitter below the window")
		}
	}
	if !r.have() {
		t.Error("jitter outside the window forgot the area")
	}
}

// The area is forgotten once the window has been still for 300 ms with the
// cursor inside it, moving or not; leaving the margin then closes.
func TestShrinkForgottenInsideStableWindow(t *testing.T) {
	r := newShrinkRun(t)
	r.o.setPlacedSticky(true)
	r.window(cw(1000, 500, 540, 706))
	r.tick(100*time.Millisecond, 1100, 700)
	r.closePanel(1100, 700) // the cursor is inside both rectangles
	// Still, inside the settled window: kept until it has been still 300 ms.
	r.tick(100*time.Millisecond, 1100, 700)
	r.tick(100*time.Millisecond, 1100, 700)
	if !r.have() {
		t.Fatal("forgotten 200 ms after the window settled")
	}
	r.tick(100*time.Millisecond, 1100, 700)
	if r.have() {
		t.Fatal("kept after 300 ms with the cursor still inside the settled window")
	}
	// Past the grace for the rectangle before the move (graceAfterMove),
	// below the margin (500+348+50): closes.
	r.tick(graceAfterMove, 1100, 700)
	if !r.tick(100*time.Millisecond, 1200, 960) {
		t.Error("leaving the margin after the area was forgotten does not close")
	}
}

// A grow forgets the area only once the cursor is inside the grown window, settled as any window
// (its first rectangle may be Hyprland's re-centred one). A move of the same size is not a grow.
func TestShrinkForgottenOnGrow(t *testing.T) {
	r := newShrinkRun(t)
	r.o.setPlacedSticky(true)
	r.window(cw(1000, 500, 540, 706))
	r.tick(100*time.Millisecond, 1200, 920)
	r.closePanel(1200, 920)
	if !r.have() {
		t.Fatal("no area after the shrink")
	}
	// Within 300 ms, L opens Listings again: the window grows around the
	// cursor.
	r.now = r.now.Add(50 * time.Millisecond)
	r.window(cw(1000, 500, 540, 706))
	for i := 0; i < 5; i++ {
		if r.tick(100*time.Millisecond, 1205, 920) {
			t.Fatal("closed inside the grown window")
		}
	}
	if r.have() {
		t.Error("the cursor rests in the grown window: the area must be forgotten")
	}
	// A move of the same size is not a grow.
	r.window(cw(1000, 500, 440, 348))
	r.window(cw(1010, 500, 440, 348))
	if !r.have() {
		t.Error("a move forgot the area")
	}
}

// A grow that leaves the cursor outside the grown window (a result update a few px taller, the
// cursor in the old rows' area below) keeps the area: a 1 px jitter there, once the move grace
// is over, stays open.
func TestShrinkKeptOnGrowOutside(t *testing.T) {
	r := newShrinkRun(t)
	r.o.setPlacedSticky(true)
	r.window(cw(1000, 500, 540, 706))
	cx, cy := 1200, 1150 // a row near the bottom of Listings
	r.tick(100*time.Millisecond, cx, cy)
	r.closePanel(cx, cy)
	if !r.have() {
		t.Fatal("no area after the shrink")
	}
	r.tick(100*time.Millisecond, cx, cy)
	// A result update: the small window grows by 20 px; the cursor stays
	// 300 px below it.
	r.window(cw(1000, 500, 440, 368))
	if !r.have() {
		t.Error("a grow with the cursor outside forgot the area")
	}
	for i := 0; i < 30; i++ { // 3 s, past the move grace, jittering 1 px
		if r.tick(100*time.Millisecond, cx+i%2, cy) {
			t.Fatalf("closed after %d ms with the cursor in the area before the shrink", (i+1)*100)
		}
	}
	if !r.have() {
		t.Error("the area was forgotten with the cursor outside the window")
	}
}

// Two shrinks in a row (Details, then Listings, then no panel) keep the
// union of the larger rectangles; the cursor below the last one stays.
func TestShrinkTwice(t *testing.T) {
	r := newShrinkRun(t)
	r.o.setPlacedSticky(true)
	r.window(cw(1000, 500, 540, 888)) // Details
	r.tick(100*time.Millisecond, 1200, 1350)
	r.window(cw(1000, 591, 540, 706)) // Listings, re-centred
	r.tick(100*time.Millisecond, 1201, 1350)
	r.window(cw(1000, 500, 540, 706))
	r.tick(100*time.Millisecond, 1201, 1350)
	r.closePanel(1200, 1350)
	for i := 0; i < 5; i++ {
		if r.tick(100*time.Millisecond, 1200, 1350-i) {
			t.Fatal("closed moving toward the window inside the Details area")
		}
	}
	area, have := r.o.shrunkArea(-1, -1, 0)
	if !have || area != (rect{1000, 500, 540, 888}) {
		t.Errorf("area %+v %v, want the Details rectangle", area, have)
	}
}

// A re-centred rectangle that does not contain the cursor changes nothing.
func TestShrinkRecentredAwayFromCursor(t *testing.T) {
	r := newShrinkRun(t)
	r.o.setPlacedSticky(true)
	r.window(cw(1000, 500, 540, 706))
	r.tick(100*time.Millisecond, 1500, 1150) // right of the small window, low
	if r.closePanel(1499, 1150) {
		t.Fatal("closed on the re-centred tick")
	}
	r.tick(time.Second, 1499, 1150)
	if !r.have() {
		t.Fatal("forgotten with the cursor outside every rectangle")
	}
	if r.tick(100*time.Millisecond, 1495, 1145) {
		t.Error("a move toward the window closed the overlay")
	}
}
