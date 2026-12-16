package ui

// Placement of the hover tooltips (the comparison tooltip and a craft
// step's details): beside the overlay window, never over the list. Pure;
// view_tip.go shows them.

// tipGapPx is the space between the window and the tooltip.
const tipGapPx = 8

// tipSide is the side of the window the tooltip opens on.
type tipSide int

const (
	tipRight tipSide = iota
	tipLeft
)

// rowBox is the hovered row in window coordinates: its left and right
// edges, top and height.
type rowBox struct{ Left, Right, Top, H int }

// tipPlace is where the tooltip goes: its side, its top-left on the screen,
// and the offsets GTK adds to its own anchoring of a popover beside the row
// (to the right: its left edge at the row's right edge; to the left: its
// right edge at the row's left edge; centred on the row).
type tipPlace struct {
	Side   tipSide
	X, Y   int
	DX, DY int
}

// placeTip places a w x h tooltip for row, in the window at win on the
// monitor area mon: to the right of the window when it fits on the monitor,
// else to the left; when neither fits, on the side with more room, kept on
// the monitor (it then overlaps the window's edge). Its top is level with
// the row's, moved only to stay on the monitor.
func placeTip(win rect, row rowBox, w, h int, mon rect) tipPlace {
	right := win.X + win.W + tipGapPx
	left := win.X - tipGapPx - w
	p := tipPlace{Side: tipRight, X: right}
	switch {
	case right+w <= mon.X+mon.W:
	case left >= mon.X:
		p.Side, p.X = tipLeft, left
	case win.X-mon.X > mon.X+mon.W-(win.X+win.W):
		p.Side, p.X = tipLeft, mon.X
	default:
		p.X = mon.X + mon.W - w
	}
	p.Y = max(min(win.Y+row.Top, mon.Y+mon.H-h), mon.Y)
	if p.Side == tipRight {
		p.DX = p.X - (win.X + row.Right)
	} else {
		p.DX = p.X + w - (win.X + row.Left)
	}
	p.DY = p.Y - (win.Y + centredTop(row, h))
	return p
}

// placeTipRow is the placement without the window's rectangle or the
// monitor: to the right, top level with the row.
func placeTipRow(row rowBox, h int) tipPlace {
	return tipPlace{Side: tipRight, DX: tipGapPx, DY: row.Top - centredTop(row, h)}
}

// centredTop is where GTK puts the top of an h px popover centred on row.
func centredTop(row rowBox, h int) int { return row.Top + row.H/2 - h/2 }
