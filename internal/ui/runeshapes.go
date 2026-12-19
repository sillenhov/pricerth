package ui

import (
	"context"
	"image"
	"strconv"

	"pricerth/internal/price"
	"pricerth/internal/runeshape"
)

// Five tiles and a long name can fill the entire row. Keep the column
// alongside the parchment, outside both the rewards and the OCR capture.
func runeColumn(panel runeshape.Panel) image.Rectangle {
	if panel.Height == 0 {
		return image.Rectangle{}
	}
	s := panel.Scale
	w := s(144)
	x := max(s(660), min(s(706), panel.ClientWidth-w))
	end := min(x+w, panel.ClientWidth)
	if end-x < s(86) {
		return image.Rectangle{}
	}
	return image.Rect(x, s(138), end, s(138)+s(700)).Add(panel.Origin)
}

func runeColors(best bool) (fill, ink, line string) {
	if best {
		return "#10372E", "#BDFFDE", colVerdigris
	}
	return colSoot, colBone, colBrass
}

// Both platforms keep the overlay click-through. Only the normal price
// shortcut over a gem badge bypasses the game's clipboard copy.
type runeTargets struct {
	panel    runeshape.Panel
	labels   []runeshape.Label
	requests chan runeshape.Request
	key      string
}

func (r runeTargets) title() string {
	for _, l := range r.labels {
		if l.Gem.Name != "" {
			return "Hover badge"
		}
	}
	return "Reward value"
}

func (r runeTargets) text(l runeshape.Label) string {
	if l.Gem.Name != "" && l.Text == runeshape.CheckGem && r.key != "" {
		return r.key
	}
	return l.Text
}

type runeLookup func(context.Context, string, func(Check))

func (r runeTargets) checkAt(x, y int, check runeLookup) bool {
	column := runeColumn(r.panel)
	if !image.Pt(x, y).In(column) || check == nil {
		return false
	}
	dy := y - r.panel.Origin.Y
	for _, l := range r.labels {
		if l.Gem.Name == "" || dy < l.Y-r.panel.Scale(16) || dy >= l.Y+r.panel.Scale(16) {
			continue
		}
		if l.Text == runeshape.Checking {
			return true
		}
		req := runeshape.Request{Target: l, Lookup: func(ctx context.Context, g runeshape.Gem) string {
			return checkGem(ctx, g, check)
		}}
		select {
		case r.requests <- req:
		default: // Suppress key repeat until the reader validates this frame.
		}
		return true
	}
	return false
}

func checkGem(ctx context.Context, g runeshape.Gem, check runeLookup) string {
	class := "Skill Gems"
	if g.Support {
		class = "Support Gems"
	}
	text := "Item Class: " + class + "\nRarity: Gem\n" + g.Name + "\n--------\n"
	if g.Level > 0 {
		text += "Level: " + strconv.Itoa(g.Level) + "\n"
	}
	// The resident price checker owns the normal query cache, trade rate
	// limits and user settings. Drain updates without opening a second window.
	var c Check
	check(ctx, text, func(ch Check) { c = ch })
	if c.Err != nil || c.Final == nil {
		return "Retry"
	}
	for {
		select {
		case <-ctx.Done():
			return ""
		case _, ok := <-c.Updates:
			if !ok {
				c.Updates = nil
			}
		case res := <-c.Final:
			if res == nil {
				return "Retry"
			}
			if res.Headline.IsZero() || res.Basis != price.BasisAsks || res.BoundKind != price.BoundNone {
				for _, src := range res.Sources {
					if src.Source == price.SourceTrade && src.Err != nil {
						return "Retry"
					}
				}
				return "No quote"
			}
			return "≈" + fmtNum(res.Headline.Value, 3) + " " + shortUnit(res.Headline.Unit)
		}
	}
}
