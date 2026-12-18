package ui

func runeColors(best bool) (fill, ink, line string) {
	if best {
		return "#10372E", "#BDFFDE", colVerdigris
	}
	return colSoot, colBone, colBrass
}
