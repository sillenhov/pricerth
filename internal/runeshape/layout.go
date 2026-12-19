package runeshape

// headingScale finds the left and right ink edges in the body of the
// heading. In the 1385px reference layout these lie at x=249 and x=454.
// The two edges together give finer resolution than the vertical position
// alone. A few pixels of horizontal error can clip the end of every reward.
func headingScale(client int, green func(x, y int) uint32) int {
	best, score := client, Scale(client, 12)
	// Search +/-20% without extra screenshots or OCR calls. Only the
	// verified text of the heading can authorize reading the rewards.
	for y := Scale(client, 127); y <= Scale(client, 189); y++ {
		h := (y*1385 + 79) / 158
		s := func(i int) int { return Scale(h, i) }
		top, bottom := s(154), s(167)
		minInk := max(1, s(2))
		// Check only the narrow bands that can improve the score.
		// Most frames have no heading, so skip the interior entirely.
		edge := func(x, end, step int) int {
			for ; x != end; x += step {
				ink := 0
				for row := top; row < bottom; row++ {
					if green(x, row) < 90 {
						ink++
						if ink >= minInk {
							return x
						}
					}
				}
			}
			return 0
		}
		left := edge(s(235), s(249)+score, 1)
		if left == 0 {
			continue
		}
		right := edge(s(470)-1, s(454)-score, -1)
		dx, dx2 := left-s(249), right-s(454)
		err := max(dx, -dx) + max(dx2, -dx2)
		candidate := ((left+right)*1385 + 351) / 703
		if err < score && candidate >= 540 {
			score = err
			best = candidate
			if score == 0 {
				break
			}
		}
	}
	// Avoid a one-pixel shift from antialiasing at the default scale.
	if max(best-client, client-best) <= 3 {
		return client
	}
	return best
}
