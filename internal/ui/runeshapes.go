package ui

// Four glyphs on a single row reach x=257. Keep the badges between
// the last glyph and the reward text, relative to the layer origin at x=60.
const (
	runePriceX     = 206
	runeLayerWidth = runePriceX + 104 + 4
)

func runeColors(best bool) (fill, ink, line string) {
	if best {
		return "#10372E", "#BDFFDE", colVerdigris
	}
	return colSoot, colBone, colBrass
}
