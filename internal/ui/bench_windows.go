package ui

import (
	"time"
	"unsafe"
)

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
		if t.active || gear && t.press == nil {
			border = colBrass
		}
		if t.gear && c.w.vm.renderPage() == "Sandbox" {
			c.w.dropItem = c.visibleSlot(r)
			if c.w.drag != nil && c.w.dropItem.contains(c.w.mouseX, c.w.mouseY) {
				border = colVerdigris
			}
		}
		if !gear && t.tip != "" {
			c.w.benchTips = append(c.w.benchTips, currencyHit{rect: c.visibleSlot(r), tile: t})
		}
		if t.drop != nil {
			c.w.currencyHits = append(c.w.currencyHits, currencyHit{rect: c.visibleSlot(r), tile: t})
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
		c.drawIcon(t, x, y)
		th := c.text(title, t.title, faceBold, color, flags)
		if t.caption != "" {
			title.Y += th + 4
			title.H -= th + 4
			c.text(title, t.caption, faceText, colBrass, flags)
		}
	}
	c.y += h + 7
}

type currencyHit struct {
	rect
	tile benchTile
	x, y int
}

func (c *canvas) visibleSlot(r rect) rect {
	top, bottom := max(r.Y, c.clip.Y), min(r.Y+r.H, c.clip.Y+c.clip.H)
	r.Y, r.H = top, max(0, bottom-top)
	return r
}
func (w *nativeWindow) grabCurrency() bool {
	for _, h := range w.currencyHits {
		if h.contains(w.mouseX, w.mouseY) {
			h.x, h.y = w.mouseX, w.mouseY
			w.drag = &h
			if w.handle != 0 {
				user.NewProc("SetCapture").Call(w.handle)
			}
			return true
		}
	}
	return false
}
func (w *nativeWindow) cancelCurrency() {
	w.drag = nil
	if w.handle != 0 {
		user.NewProc("ReleaseCapture").Call()
	}
	w.refresh()
}
func (w *nativeWindow) releaseCurrency(x, y int) {
	h := w.drag
	w.cancelCurrency()
	dx, dy := x-h.x, y-h.y
	if h.contains(x, y) && dx*dx+dy*dy < 36 {
		h.tile.press()
	} else if w.dropItem.contains(x, y) {
		h.tile.drop()
	}
}

func (c *canvas) drawIcon(t benchTile, x, y int) {
	n := t.size()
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
	if len(pixels) == 0 {
		c.text(rect{x, y + n/2 - 12, n, 26}, t.initials(), faceBold, colBrass, alignCenter|singleLine)
		return
	}
	header := [10]uint32{40, uint32(n), uint32(-n), 1 | 32<<16}
	stretchDIBits.Call(c.dc, uintptr(x), uintptr(y), uintptr(n), uintptr(n), 0, 0, uintptr(n), uintptr(n), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header[0])), 0, 0xcc0020)
}

func (w *nativeWindow) updateSlotTip(now time.Time, x, y int) bool {
	text := ""
	if w.drag == nil {
		for _, h := range w.benchTips {
			if h.contains(x, y) {
				text = h.tile.tip
				break
			}
		}
	}
	if text != w.tipHover {
		w.tipHover, w.tipSince = text, now
	}
	if now.Sub(w.tipSince) < 400*time.Millisecond {
		text = ""
	}
	if text == w.slotTip {
		return false
	}
	w.slotTip = text
	return true
}
func (c *canvas) drawSlotTip(width, height int) {
	w := c.w
	for _, h := range w.benchTips {
		if h.tile.tip != w.slotTip || !h.contains(w.mouseX, w.mouseY) {
			continue
		}
		tw := min(width-48, 360)
		th := c.text(rect{0, 0, tw, 10000}, w.slotTip, faceText, colBone, wordBreak|calculate)
		x := min(h.X, width-tw-32)
		y := h.Y + h.H + 6
		if y+th+26 > height {
			y = max(4, h.Y-th-26)
		}
		c.fill(rect{x, y, tw + 22, th + 20}, colBrass)
		c.fill(rect{x + 1, y + 1, tw + 20, th + 18}, colSoot)
		c.text(rect{x + 11, y + 10, tw, th}, w.slotTip, faceText, colBone, wordBreak)
		return
	}
}
