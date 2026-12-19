package ui

import (
	"image"
	"testing"

	"pricerth/internal/runeshape"
)

func TestRuneColumnClearsTextAndFitsClient(t *testing.T) {
	origin := image.Pt(-2560, 80)
	for _, h := range []int{760, 1385, 1525, 2287} {
		for _, w := range []int{h * 16 / 9, h * 21 / 9, runeshape.Scale(h, 790)} {
			p := runeshape.Panel{Origin: origin, Height: h, ClientWidth: w}
			column := runeColumn(p).Sub(origin)
			if column.Empty() || column.Min.X <= runeshape.Region(h).Max.X || column.Max.X > w || column.Min.Y != p.Scale(138) || column.Dy() != p.Scale(700) {
				t.Errorf("panel %+v, invalid column %v", p, column)
			}
		}
	}
	for _, p := range []runeshape.Panel{{}, {Height: 1385, ClientWidth: 700}} {
		if !runeColumn(p).Empty() {
			t.Errorf("column outside client %+v", p)
		}
	}
}
