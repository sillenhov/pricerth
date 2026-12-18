package ui

import "unsafe"

var stretchDIBits = gdi.NewProc("StretchDIBits")

func (c *canvas) tileRow(tiles []benchTile) {
	cell := (c.width + 6) / 3
	gear := tiles[0].gear
	if gear {
		cell = c.width + 6
	}
	width := cell - 6
	h := 0
	for _, t := range tiles {
		textWidth := width - 12
		if gear {
			textWidth -= t.size() + 12
		}
		content := 12 + c.text(rect{0, 0, textWidth, 10000}, t.title, faceBold, colBone, wordBreak|calculate)
		if t.caption != "" {
			content += 4 + c.text(rect{0, 0, textWidth, 10000}, t.caption, faceText, colBrass, wordBreak|calculate)
		}
		if gear {
			h = max(h, content, t.size()+12)
		} else {
			h = max(h, content+t.size()+4)
		}
	}
	for i, t := range tiles {
		r := rect{c.x + i*cell, c.y, width, h}
		border := colSeam
		if t.active || gear {
			border = colBrass
		}
		c.fill(r, border)
		c.fill(rect{r.X + 2, r.Y + 2, r.W - 4, r.H - 4}, colSlate)
		c.hit(r, t.press)
		n := t.size()
		x, y := r.X+(r.W-n)/2, r.Y+6
		title := rect{r.X + 6, r.Y + n + 10, r.W - 12, h - n - 16}
		flags := uintptr(wordBreak | alignCenter)
		color := colBone
		if gear {
			x, y = r.X+6, r.Y+(h-n)/2
			title = rect{x + n + 12, r.Y + 6, r.W - n - 24, h - 12}
			flags = wordBreak
			for _, p := range rarityColours {
				if p.class == t.rarity {
					color = p.hex
				}
			}
		}
		var pixels []byte
		w := c.w
		pending := true
		w.vm.icon(t, func(b []byte) {
			if pending {
				pixels = b
			} else {
				w.redraw()
			}
		})
		pending = false
		if len(pixels) > 0 {
			header := [10]uint32{40, uint32(n), uint32(-n), 1 | 32<<16}
			stretchDIBits.Call(c.dc, uintptr(x), uintptr(y), uintptr(n), uintptr(n), 0, 0, uintptr(n), uintptr(n), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header[0])), 0, 0xcc0020)
		}
		th := c.text(title, t.title, faceBold, color, flags)
		if t.caption != "" {
			title.Y += th + 4
			title.H -= th + 4
			c.text(title, t.caption, faceText, colBrass, flags)
		}
	}
	c.y += h + 7
}
