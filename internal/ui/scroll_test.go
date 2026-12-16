//go:build !windows

package ui

import "testing"

// While the stored position is restored into content that is still growing, GTK clamps it; the
// clamped value is not stored, so a render that comes before the content reached full height
// keeps the reader's position.
func TestScrollRestoreKeepsPosition(t *testing.T) {
	stored := 300.0
	r := newScrollRestore(stored)
	limit := 120.0 // the content is still short: GTK clamps to this
	set := func(v float64) float64 {
		got := min(v, limit)
		if r.valueChanged() { // GTK emits value-changed inside SetValue
			stored = got
		}
		return got
	}
	r.changed(set)
	if stored != 300 {
		t.Fatalf("the clamped value was stored: %v", stored)
	}
	limit = 400 // the content reached full height
	r.changed(set)
	if stored != 300 || r.restoring {
		t.Fatalf("after reaching the position: stored %v, restoring %v", stored, r.restoring)
	}
	// The reader scrolls: stored.
	if !r.valueChanged() {
		t.Error("the reader's scrolling is not stored")
	}
	// Later size changes do not scroll back.
	called := false
	r.changed(func(v float64) float64 { called = true; return v })
	if called {
		t.Error("scrolled again after the restore ended")
	}
}

// The reader scrolling while the restore runs ends it: from then on every
// position is stored.
func TestScrollRestoreReaderWins(t *testing.T) {
	r := newScrollRestore(300)
	if !r.valueChanged() || r.restoring {
		t.Error("a reader's scroll during the restore is not stored")
	}
	if newScrollRestore(0).restoring {
		t.Error("restoring position 0")
	}
}

// Spec §7.3 fold: lines whose middle lies past the fold are hidden below it.
func TestHiddenBelow(t *testing.T) {
	spans := []lineSpan{{0, 24}, {26, 24}, {52, 48}, {102, 24}, {128, 24}}
	tests := []struct {
		fold float64
		want int
	}{
		{1000, 0}, // all visible
		{152, 0},  // exactly the end
		{140, 0},  // the last line's middle (140) is not past it
		{139, 1},
		{100, 2},
		{70, 3}, // the tall line's middle (76) is past it
		{80, 2},
		{0, 5},
	}
	for _, tt := range tests {
		if got := hiddenBelow(spans, tt.fold); got != tt.want {
			t.Errorf("fold %v: %d, want %d", tt.fold, got, tt.want)
		}
	}
	if moreBelowText(3) != "3 more below" || moreBelowText(0) != "" {
		t.Error("fold text")
	}
}

// The dedicated hint line counts only what falls outside the viewport.
func TestTextFold(t *testing.T) {
	tests := []struct {
		name               string
		value, page, upper float64
		spans              []lineSpan
		details, crafts    string
	}{
		{"fits", 0, 400, 400, nil, "", ""},
		{"top of a long panel", 0, 494, 900, []lineSpan{{0, 26}, {470, 26}, {500, 26}, {800, 26}}, "More below", "2 more below"},
		{"half way", 200, 494, 900, []lineSpan{{0, 26}, {470, 26}, {500, 26}, {800, 26}}, "More below", "1 more below"},
		{"at the bottom", 406, 494, 900, []lineSpan{{0, 26}, {800, 26}}, "", ""},
		{"within half a pixel of the bottom", 405.6, 494, 900, []lineSpan{{0, 26}, {800, 26}}, "", ""},
		{"nothing under the fold", 0, 494, 600, []lineSpan{{0, 26}, {200, 26}}, "More below", ""},
	}
	for _, tt := range tests {
		if got := detailsFoldText(tt.value, tt.page, tt.upper); got != tt.details {
			t.Errorf("%s: details %q, want %q", tt.name, got, tt.details)
		}
		if got := craftsFoldText(tt.spans, tt.value, tt.page, tt.upper); got != tt.crafts {
			t.Errorf("%s: crafts %q, want %q", tt.name, got, tt.crafts)
		}
	}
	if foldPx != listingLinePx {
		t.Error("the fold line is one listing line high")
	}
}

func TestPanelHeight(t *testing.T) {
	if got := panelHeight(placement{}, 408); got != textPanelMaxPx {
		t.Fatal(got)
	}
	p := placement{haveArea: true, area: rect{W: 1366, H: 768}}
	if got := panelHeight(p, 408); got != 328 {
		t.Fatalf("height %d leaves insufficient room for the panel", got)
	}
	p.area.H = 1400
	if got := panelHeight(p, 408); got != textPanelMaxPx {
		t.Fatal(got)
	}
}
