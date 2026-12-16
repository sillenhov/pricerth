package ui

import "testing"

// The hover tooltip opens beside the window, never over it: to the right
// when it fits on the monitor, else to the left; its top level with the
// hovered row's top, moved up (or down) only to stay on the monitor. DX and
// DY are what GTK adds to its anchoring (the row's right or left edge,
// centred on the row), worked out by hand: a 300 px tooltip centred on a
// 26 px row starts 137 px above the row's top, so DY 137 puts it level.
func TestPlaceTip(t *testing.T) {
	mon := rect{0, 0, 2560, 1440}
	tests := []struct {
		name       string
		win        rect
		row        rowBox // in window coordinates
		w, h       int
		mon        rect
		want       tipPlace
		overlapsOK bool
	}{
		{"room on the right", rect{1000, 500, 540, 706}, rowBox{1, 539, 400, 26}, 440, 300, mon,
			tipPlace{Side: tipRight, X: 1548, Y: 900, DX: 9, DY: 137}, false},
		{"no room on the right: left", rect{1900, 500, 540, 706}, rowBox{1, 539, 400, 26}, 440, 300, mon,
			tipPlace{Side: tipLeft, X: 1452, Y: 900, DX: -9, DY: 137}, false},
		{"exactly fits on the right", rect{2112 - 540 - 8, 500, 540, 706}, rowBox{1, 539, 0, 26}, 440, 300, rect{0, 0, 2112 + 440, 1440},
			tipPlace{Side: tipRight, X: 2112, Y: 500, DX: 9, DY: 137}, false},
		{"near the bottom: moved up onto the monitor", rect{1000, 700, 540, 706}, rowBox{1, 539, 650, 26}, 440, 400, mon,
			tipPlace{Side: tipRight, X: 1548, Y: 1040, DX: 9, DY: -123}, false},
		{"taller than the monitor: its top at the monitor's", rect{100, 100, 540, 600}, rowBox{1, 539, 300, 26}, 440, 900, rect{0, 0, 1920, 768},
			tipPlace{Side: tipRight, X: 648, Y: 0, DX: 9, DY: 37}, false},
		{"second monitor", rect{2600, 200, 540, 706}, rowBox{1, 539, 100, 26}, 440, 300, rect{2560, 0, 1920, 1080},
			tipPlace{Side: tipRight, X: 3148, Y: 300, DX: 9, DY: 137}, false},
		{"second monitor, at its right edge: left, not onto the first", rect{3900, 200, 540, 706}, rowBox{1, 539, 100, 26}, 440, 300, rect{2560, 0, 1920, 1080},
			tipPlace{Side: tipLeft, X: 3452, Y: 300, DX: -9, DY: 137}, false},
		// 1366 wide: 418 px on the right, 392 on the left, neither fits a
		// 440 px tooltip: the side with more room, kept on the monitor.
		{"no room on either side", rect{400, 100, 540, 600}, rowBox{1, 539, 300, 26}, 440, 300, rect{0, 0, 1366, 768},
			tipPlace{Side: tipRight, X: 926, Y: 400, DX: -13, DY: 137}, true},
		{"no room on either side, more on the left", rect{426, 100, 540, 600}, rowBox{1, 539, 300, 26}, 440, 300, rect{0, 0, 1366, 768},
			tipPlace{Side: tipLeft, X: 0, Y: 400, DX: 13, DY: 137}, true},
	}
	for _, tt := range tests {
		got := placeTip(tt.win, tt.row, tt.w, tt.h, tt.mon)
		if got != tt.want {
			t.Errorf("%s: %+v, want %+v", tt.name, got, tt.want)
		}
		// On the monitor, and beside the window unless there is no room.
		if got.X < tt.mon.X || got.X+tt.w > tt.mon.X+tt.mon.W || got.Y < tt.mon.Y ||
			(tt.h <= tt.mon.H && got.Y+tt.h > tt.mon.Y+tt.mon.H) {
			t.Errorf("%s: off the monitor: %+v", tt.name, got)
		}
		over := got.X < tt.win.X+tt.win.W && got.X+tt.w > tt.win.X
		if over != tt.overlapsOK {
			t.Errorf("%s: over the window %v", tt.name, over)
		}
		// Level with the row whenever that fits on the monitor.
		top := tt.win.Y + tt.row.Top
		if top+tt.h <= tt.mon.Y+tt.mon.H && got.Y != top {
			t.Errorf("%s: top %d, the row's is %d", tt.name, got.Y, top)
		}
	}
}

// Without the window's rectangle or the monitor (not Hyprland): to the
// right, top level with the row; the compositor keeps it on screen.
func TestPlaceTipUnknown(t *testing.T) {
	got := placeTipRow(rowBox{1, 539, 400, 26}, 300)
	if got.Side != tipRight || got.DX != tipGapPx || got.DY != 137 {
		t.Errorf("%+v", got)
	}
}
