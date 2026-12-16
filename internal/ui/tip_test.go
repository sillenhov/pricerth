//go:build !windows

package ui

import (
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"pricerth/internal/price"
)

// A hover's timer set before the overlay closes never opens a tooltip.
func TestCloseCancelsPendingTip(t *testing.T) {
	o := &overlay{}
	gen := o.armTip() // the pointer rests on a row: a timer is set
	if !o.tipDue(gen) {
		t.Fatal("a timer with nothing after it must open its tooltip")
	}
	later := o.armTip() // the pointer moves on to another row
	if o.tipDue(gen) || !o.tipDue(later) {
		t.Error("only the last hover's timer opens a tooltip")
	}
	o.close() // Esc
	if o.tipDue(later) {
		t.Error("a timer set before close opens a tooltip on the closed overlay")
	}
}

// A render keeps the tooltip of the row still under the pointer: the same listing or step, in
// place.
func TestTipKeys(t *testing.T) {
	a := tipEntry
	a.ID = "abc"
	b := a
	b.ID = "def"
	if listingTipKey(a) != listingTipKey(a) || listingTipKey(a) == listingTipKey(b) {
		t.Error("a listing is known by its trade id")
	}
	// Without an id: by seller, price and time.
	c, d := tipEntry, tipEntry
	c.ID, d.ID = "", ""
	d.Amount = 20
	if listingTipKey(c) == listingTipKey(d) || listingTipKey(c) != listingTipKey(c) || listingTipKey(c) == "" {
		t.Error("a listing without an id")
	}
	e := c
	e.Indexed = e.Indexed.Add(time.Hour)
	if listingTipKey(c) == listingTipKey(e) {
		t.Error("the same price listed at another time is another listing")
	}
	// Steps: by place and text, so a step that moves is another row.
	if stepTipKey(2, "Use a Regal Orb") != stepTipKey(2, "Use a Regal Orb") ||
		stepTipKey(2, "Use a Regal Orb") == stepTipKey(3, "Use a Regal Orb") ||
		stepTipKey(2, "Use a Regal Orb") == stepTipKey(2, "Use an Exalted Orb") {
		t.Error("step keys")
	}
	if listingTipKey(price.Listing{ID: "2"}) == stepTipKey(0, "2") {
		t.Error("a listing and a step never share a key")
	}
}

func TestKeepTip(t *testing.T) {
	row := rowBox{Left: 1, Right: 539, Top: 400, H: 26}
	tests := []struct {
		name      string
		want, key string
		x, y      int
		keep      bool
	}{
		{"same row, pointer on it", "l:abc", "l:abc", 200, 410, true},
		{"top edge", "l:abc", "l:abc", 200, 400, true},
		{"just below: the row moved away", "l:abc", "l:abc", 200, 426, false},
		{"another listing in its place", "l:abc", "l:def", 200, 410, false},
		{"nothing was hovered", "", "", 200, 410, false},
		{"left of the row", "l:abc", "l:abc", 0, 410, false},
	}
	for _, tt := range tests {
		if got := keepTip(tt.want, tt.key, row, tt.x, tt.y); got != tt.keep {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}

// A render remembers the hovered row; the new row with its key gets the tooltip at once when it
// was open, else after what was left of the delay; any other row starts afresh. Used once.
func TestTipAcrossRender(t *testing.T) {
	now := time.Unix(1000, 0) // a clock of its own: no timing on the machine's speed
	o := &overlay{clock: func() time.Time { return now }}
	o.tipKey, o.tipRow, o.tipSince = "l:a", &gtk.Box{}, now.Add(-200*time.Millisecond)
	o.forgetTip() // a render while the tooltip waits for its delay
	if o.tipRow != nil || o.tipKey != "" || o.tipWant != "l:a" || o.tipWasOpen {
		t.Fatalf("after the render: row %v key %q want %q open %v", o.tipRow, o.tipKey, o.tipWant, o.tipWasOpen)
	}
	if _, kept := o.keptDelay("l:b"); kept {
		t.Error("another listing kept the hover")
	}
	now = now.Add(50 * time.Millisecond) // the redraw's layout
	d, kept := o.keptDelay("l:a")
	if !kept || d != 250*time.Millisecond {
		t.Errorf("the rest of the delay: %v %v, want 250ms", d, kept)
	}
	if _, kept := o.keptDelay("l:a"); kept {
		t.Error("kept twice")
	}
	// A tooltip that was open reopens at once.
	o.tipWant, o.tipWasOpen = "s:2:Use a Regal Orb", true
	if d, kept := o.keptDelay("s:2:Use a Regal Orb"); !kept || d != 0 {
		t.Errorf("open: %v %v", d, kept)
	}
	// Nothing hovered: nothing to keep.
	o = &overlay{}
	o.forgetTip()
	if o.tipWant != "" {
		t.Errorf("want %q", o.tipWant)
	}
	// A pending open from before the render no longer opens.
	o = &overlay{}
	gen := o.armTip()
	o.forgetTip()
	if o.tipDue(gen) {
		t.Error("a render must cancel a pending open")
	}
}

// m1: the kept state of a render is used at most once and is forgotten when the pointer starts
// on another row, leaves a row or the window, and 1 s after the render at the latest; coming
// back to the row later waits the full 0.5 s.
func TestTipKeepForgotten(t *testing.T) {
	now := time.Unix(1000, 0)
	render := func() *overlay {
		o := &overlay{clock: func() time.Time { return now }}
		o.tipKey, o.tipRow, o.tipSince = "l:a", &gtk.Box{}, now.Add(-100*time.Millisecond)
		o.tipWasOpen = false
		o.forgetTip() // a redraw, l:a's tooltip open or due
		return o
	}
	// The case: before the first frame the pointer moves on to l:b, rests there and leaves it.
	o := render()
	if _, kept := o.keptDelay("l:b"); kept {
		t.Fatal("l:b kept")
	}
	o.beginHover("l:b", &gtk.Box{})
	o.tipSince = now.Add(-600 * time.Millisecond)
	o.leaveTip()
	if d, kept := o.keptDelay("l:a"); kept {
		t.Errorf("after hovering l:b and leaving: l:a kept (%v)", d)
	}
	// Another row's hover alone forgets it.
	o = render()
	o.beginHover("l:b", &gtk.Box{})
	if _, kept := o.keptDelay("l:a"); kept {
		t.Error("kept after another row's hover")
	}
	// A leave forgets it.
	o = render()
	o.leaveTip()
	if _, kept := o.keptDelay("l:a"); kept {
		t.Error("kept after a leave")
	}
	// The pointer leaving the window forgets it.
	o = render()
	o.pointerLeft()
	if _, kept := o.keptDelay("l:a"); kept {
		t.Error("kept after the pointer left the window")
	}
	// 1 s after the redraw at the latest.
	o = render()
	now = now.Add(time.Second + time.Millisecond)
	if _, kept := o.keptDelay("l:a"); kept {
		t.Error("kept 1 s after the redraw")
	}
	o = render()
	now = now.Add(999 * time.Millisecond)
	if _, kept := o.keptDelay("l:a"); !kept {
		t.Error("forgotten within 1 s")
	}
}
