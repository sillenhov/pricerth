package ui

import (
	"image"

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
