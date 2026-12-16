package ui

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"pricerth/internal/craft"
)

var (
	gdi          = windows.NewLazySystemDLL("gdi32.dll")
	createFont   = gdi.NewProc("CreateFontW")
	createDC     = gdi.NewProc("CreateCompatibleDC")
	createBitmap = gdi.NewProc("CreateCompatibleBitmap")
	selectObject = gdi.NewProc("SelectObject")
	deleteObject = gdi.NewProc("DeleteObject")
	deleteDC     = gdi.NewProc("DeleteDC")
	setTextColor = gdi.NewProc("SetTextColor")
	transparent  = gdi.NewProc("SetBkMode")
	getStock     = gdi.NewProc("GetStockObject")
	brushColor   = gdi.NewProc("SetDCBrushColor")
	bitBlt       = gdi.NewProc("BitBlt")
	saveDC       = gdi.NewProc("SaveDC")
	restoreDC    = gdi.NewProc("RestoreDC")
	clipDC       = gdi.NewProc("IntersectClipRect")
	beginPaint   = user.NewProc("BeginPaint")
	endPaint     = user.NewProc("EndPaint")
	drawText     = user.NewProc("DrawTextW")
	fillRect     = user.NewProc("FillRect")
)

const (
	faceText = iota
	faceBold
	faceTitle
	faceNumber
	faceSmall
)

type paintData struct {
	DC              uintptr
	Erase           int32
	Area            windows.Rect
	Restore, Update int32
	Extra           [32]byte
}

func (w *nativeWindow) openFonts() {
	for i, f := range []struct {
		name         string
		size, weight int
	}{
		{"Segoe UI", 16, 400}, {"Segoe UI", 16, 600}, {"Georgia", 21, 700}, {"Georgia", 30, 700}, {"Segoe UI", 14, 400},
	} {
		w.fonts[i], _, _ = createFont.Call(uintptr(-f.size), 0, 0, 0, uintptr(f.weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide(f.name))))
	}
}
func (w *nativeWindow) closeFonts() {
	for _, font := range w.fonts {
		if font != 0 {
			deleteObject.Call(font)
		}
	}
}

func colorRef(hex string) uintptr {
	r, g, b := hexRGB(hex)
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}

type canvas struct {
	w           *nativeWindow
	dc, brush   uintptr
	x, y, width int
	clip        rect
}

func (w *nativeWindow) paint() {
	var data paintData
	screen, _, _ := beginPaint.Call(w.handle, uintptr(unsafe.Pointer(&data)))
	defer endPaint.Call(w.handle, uintptr(unsafe.Pointer(&data)))
	width := 564
	if w.vm.Panel == panelTargets {
		width = 954
	}
	area := w.anchor.area
	width = min(width, area.W-2*screenMargin)
	height := min(824, area.H-2*screenMargin)
	if width < 1 || height < 1 {
		return
	}
	dc, _, _ := createDC.Call(screen)
	if dc == 0 {
		return
	}
	defer deleteDC.Call(dc)
	bmp, _, _ := createBitmap.Call(screen, uintptr(width), uintptr(height))
	if bmp == 0 {
		return
	}
	defer deleteObject.Call(bmp)
	old, _, _ := selectObject.Call(dc, bmp)
	defer selectObject.Call(dc, old)
	transparent.Call(dc, 1)
	brush, _, _ := getStock.Call(18) // DC_BRUSH
	w.hits = w.hits[:0]
	for i := range w.scroll {
		w.scroll[i].rect = rect{}
	}
	c := canvas{w: w, dc: dc, brush: brush, x: 18, width: width - 36, clip: rect{0, 0, width, height}}
	c.fill(c.clip, colSoot)
	c.header()
	vm := w.vm
	if vm.Panel == panelTargets {
		c.planner(height - 14)
		c.y = height - 14
	} else if vm.Panel != panelNone {
		if vm.Panel == panelCrafts {
			c.pages()
		}
		viewport := rect{c.x, c.y, c.width, max(1, height-c.y-16)}
		c.y += c.scrollArea(0, viewport, func(col *canvas) {
			switch vm.Panel {
			case panelDetails:
				col.details()
			case panelListings:
				col.listings()
			case panelCrafts:
				col.crafts()
			}
		})
	}
	height = min(height, c.y+14)
	c.fill(rect{0, 0, width, 1}, colSeam)
	c.fill(rect{0, height - 1, width, 1}, colSeam)
	if w.bounds.W != width || w.bounds.H != height {
		x, y := w.anchor.target(width, height)
		if w.bounds.W != 0 {
			x, y = w.anchor.stickyTarget(w.bounds.X, w.bounds.Y, width, height)
		}
		w.oldBounds = w.bounds
		w.bounds = rect{x, y, width, height}
		w.shrunk, w.haveShrunk = shrinkArea(w.shrunk, w.haveShrunk, w.oldBounds, w.bounds)
		w.lastSize = time.Now()
		if w.opts.Debug {
			fmt.Fprintf(os.Stderr, "overlay %dx%d at %d,%d\n", width, height, x, y)
		}
		moveWindow.Call(w.handle, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0x14) // keep z-order and activation
	}
	bitBlt.Call(screen, 0, 0, uintptr(width), uintptr(height), dc, 0, 0, 0xCC0020)
}

func (c *canvas) fill(r rect, color string) {
	if r.W < 1 || r.H < 1 {
		return
	}
	box := windows.Rect{Left: int32(r.X), Top: int32(r.Y), Right: int32(r.X + r.W), Bottom: int32(r.Y + r.H)}
	brushColor.Call(c.dc, colorRef(color))
	fillRect.Call(c.dc, uintptr(unsafe.Pointer(&box)), c.brush)
}
func (c *canvas) hit(r rect, fn func()) {
	if fn == nil {
		return
	}
	top, bottom := max(r.Y, c.clip.Y), min(r.Y+r.H, c.clip.Y+c.clip.H)
	if bottom <= top {
		return
	}
	r.Y, r.H = top, bottom-top
	c.w.hits = append(c.w.hits, hitRegion{r, fn})
}

const (
	alignCenter = 1
	alignRight  = 2
	singleLine  = 0x8024 // end ellipsis, single line, vertical centre
	wordBreak   = 0x10
	calculate   = 0x400
	noPrefix    = 0x800
)

func (c *canvas) text(r rect, s string, face int, color string, flags uintptr) int {
	if s == "" || r.W < 1 {
		return 0
	}
	box := windows.Rect{Left: int32(r.X), Top: int32(r.Y), Right: int32(r.X + r.W), Bottom: int32(r.Y + r.H)}
	selectObject.Call(c.dc, c.w.fonts[face])
	setTextColor.Call(c.dc, colorRef(color))
	n, _, _ := drawText.Call(c.dc, uintptr(unsafe.Pointer(wide(s))), ^uintptr(0), uintptr(unsafe.Pointer(&box)), flags|noPrefix)
	return int(n)
}

func (c *canvas) line(s string, face int, color string) {
	if s == "" {
		return
	}
	h := c.text(rect{c.x, c.y, c.width, 10000}, s, face, color, wordBreak|calculate)
	c.text(rect{c.x, c.y, c.width, h}, s, face, color, wordBreak)
	c.y += h + 5
}

func (c *canvas) pair(name, value string, face int, color string) {
	if value == "" {
		c.line(name, face, color)
		return
	}
	right := min(c.width/2, max(88, len(value)*9+14))
	left := rect{c.x, c.y, c.width - right - 10, 10000}
	h := max(21, c.text(left, name, face, colBone, wordBreak|calculate))
	left.H = h
	c.text(left, name, face, colBone, wordBreak)
	c.text(rect{c.x + c.width - right, c.y, right, h}, value, faceBold, color, alignRight|singleLine)
	c.y += h + 4
}

// Keep both numeric columns in the same position even when a long
// material or modifier wraps to a second line.
func (c *canvas) columns(values [3]string, heading bool) {
	size := c.width / 4
	cells := [3]rect{
		{c.x, c.y, c.width - 2*size - 12, 10000},
		{c.x + c.width - 2*size - 6, c.y, size, 10000},
		{c.x + c.width - size, c.y, size, 10000},
	}
	face, color := faceText, colBone
	if heading {
		face, color = faceBold, colAsh
	}
	h := 21
	for i, value := range values {
		h = max(h, c.text(cells[i], value, face, color, wordBreak|calculate))
	}
	for i, value := range values {
		cells[i].H = h
		flags := uintptr(wordBreak)
		if i > 0 {
			flags |= alignRight
		}
		c.text(cells[i], value, face, color, flags)
	}
	c.y += h + 4
}

func (c *canvas) button(r rect, text string, selected bool, action func()) {
	bg, fg := colSlate, colBone
	if selected {
		bg, fg = colSeam, colBrass
	}
	c.fill(r, bg)
	if selected {
		c.fill(rect{r.X, r.Y + r.H - 2, r.W, 2}, colBrass)
	}
	c.text(rect{r.X + 4, r.Y, r.W - 8, r.H}, text, faceBold, fg, alignCenter|singleLine)
	c.hit(r, action)
}
func (c *canvas) rule() {
	c.y += 4
	c.fill(rect{c.x, c.y, c.width, 1}, colSeam)
	c.y += 9
}

func (c *canvas) header() {
	w, vm := c.w, c.w.vm
	b := vm.band()
	color := colBone
	for _, r := range rarityColours {
		if r.class == b.Rarity {
			color = r.hex
		}
	}
	c.fill(rect{0, 0, c.width + 36, 66}, mixHex(colSlate, color, bandTint))
	c.text(rect{c.x, 5, c.width - 42, 31}, b.Title, faceTitle, color, singleLine)
	c.text(rect{c.x, 34, c.width - 42, 24}, b.text(), faceText, colAsh, singleLine)
	c.button(rect{c.x + c.width - 31, 15, 32, 32}, "×", false, func() { w.action(keyClose, "") })
	c.y = 77
	a := vm.answer()
	switch a.Kind {
	case answerPrice:
		c.text(rect{c.x, c.y, c.width - 164, 41}, strings.TrimSpace(a.Qualifier+" "+a.Numeral+" "+a.UnitWord), faceNumber, colBone, singleLine)
		for i, link := range a.Others {
			r := rect{c.x + c.width - 160, c.y + 21*i, 160, 20}
			c.text(r, link.Text, faceBold, colBrass, alignRight|singleLine)
			c.hit(r, func() { w.action(keyUnit, link.Unit) })
		}
		c.y += 48
		for _, s := range []string{a.Meaning, a.MeaningNext, a.Bound} {
			c.line(s, faceText, colAsh)
		}
		c.line(a.OwnListing, faceBold, colVerdigris)
		if vm.Panel != panelCrafts && vm.Panel != panelTargets {
			for _, s := range a.Evidence {
				c.line(s, faceText, colAsh)
			}
			for i, r := range a.Defences {
				c.columns(r, i == 0)
			}
			if len(a.Asks.Rows) > 0 {
				c.rule()
				c.pair(a.Asks.Heading, "Asking prices", faceText, colAsh)
				for _, r := range a.Asks.Rows {
					c.pair(r.Label+"  ·  "+count(r.Count), r.Prices, faceText, colBone)
				}
			}
			if vm.Panel == panelNone && vm.res != nil {
				if guide := vm.res.Suggestions; guide != nil && vm.estimateText(guide.Quick) != vm.estimateText(guide.Patient) {
					c.rule()
					c.pair("Quick sale", vm.estimateText(guide.Quick), faceText, colBone)
					c.pair("Fair market", vm.estimateText(guide.Fair), faceText, colBone)
					c.pair("Patient sale", vm.estimateText(guide.Patient), faceText, colBone)
				}
			}
		}
		if a.Trust.Show {
			c.rule()
			c.pair(a.Trust.Text, a.Trust.Reason, faceBold, colBrass)
		}
	default:
		c.line(a.Title, faceTitle, colBone)
		c.line(a.Sentence, faceText, colBone)
	}
	c.line(a.Hint, faceText, colAsh)
	for _, s := range a.Cautions {
		c.line(s, faceText, colRust)
	}
	acts := vm.actions()
	if len(acts) == 0 {
		return
	}
	c.rule()
	cell := (c.width + 4) / len(acts)
	for i, a := range acts {
		c.button(rect{c.x + i*cell, c.y, cell - 4, 33}, a.Key+"  "+a.Label, a.Open, func() { w.action(a.Cmd, "") })
	}
	c.y += 40
}

// Hit regions are clipped with the content. The title, search box and
// active tabs stay in place as rows scroll under them.
func (c *canvas) scrollArea(index int, r rect, paint func(*canvas)) int {
	s := &c.w.scroll[index]
	s.rect = r
	state, _, _ := saveDC.Call(c.dc)
	clipDC.Call(c.dc, uintptr(r.X), uintptr(r.Y), uintptr(r.X+r.W), uintptr(r.Y+r.H))
	col := *c
	col.x, col.y, col.width, col.clip = r.X, r.Y-s.pos, r.W-9, r
	paint(&col)
	restoreDC.Call(c.dc, state)
	full := col.y + s.pos - r.Y
	s.limit = max(0, full-r.H)
	if s.pos > s.limit {
		s.pos = s.limit
		c.w.refresh()
	}
	if s.limit > 0 {
		h := max(12, r.H*r.H/full)
		c.fill(rect{r.X + r.W - 4, r.Y, 4, r.H}, colSeam)
		c.fill(rect{r.X + r.W - 4, r.Y + (r.H-h)*s.pos/s.limit, 4, h}, colBrass)
	}
	return min(full, r.H)
}

func (c *canvas) details() {
	for _, s := range c.w.vm.details() {
		c.line(s.Heading, faceBold, colBrass)
		for _, l := range s.Lines {
			c.line(strings.Join(l.Cells, "   ·   "), faceText, colBone)
		}
		for _, d := range s.Drivers {
			title := d.Label
			if d.Key {
				title += "  ·  key"
			}
			if d.Ignored {
				title += "  ·  ignored"
			}
			c.pair(title, d.Amount, faceText, colBone)
			if d.BarPx > 0 {
				c.fill(rect{c.x, c.y - 4, int(d.BarPx), 2}, colBrass)
			}
		}
		c.line(s.Note, faceSmall, colAsh)
		c.y += 7
	}
}
func (c *canvas) expand(from int, id string) {
	w := c.w
	c.hit(rect{c.x, from, c.width, c.y - from}, func() {
		if w.detail == id {
			w.detail = ""
		} else {
			w.detail = id
		}
	})
}
func (c *canvas) listings() {
	vm := c.w.vm
	rows, bulk := vm.panelListings()
	if !bulk {
		c.line("Click a listing to compare its modifiers.", faceSmall, colAsh)
	}
	for _, l := range vm.listingLines(time.Now()) {
		if l.Heading != "" {
			c.line(l.Heading+"  ·  "+count(l.Count), faceBold, colBrass)
			continue
		}
		row := l.Row
		color := colBone
		if row.LeftOut {
			color = colAsh
		} else if row.Sets {
			color = colBrass
		}
		start := c.y
		id := "listing-" + strconv.Itoa(row.Entry)
		c.pair(row.Gap, row.Price+" "+row.Unit, faceBold, color)
		var info []string
		if row.Sets {
			info = append(info, "Sets the estimate")
		}
		if row.Match != "" {
			info = append(info, row.Match+" match")
		}
		if row.Age != "" {
			label := "Listed for " + row.Age
			if row.Age == "now" {
				label = "Just listed"
			} else if row.Stuck {
				label += " unsold"
			}
			info = append(info, label)
		}
		c.line(strings.Join(info, "   ·   "), faceSmall, colAsh)
		if row.HasItem && row.Entry < len(rows) {
			c.expand(start, id)
			if c.w.detail == id {
				v := tooltipFor(vm.cmp, rows[row.Entry], vm.mine(), vm.Unit, vm.rates(), time.Now())
				c.line(v.Title, faceBold, colBrass)
				c.line(v.Info, faceSmall, colAsh)
				c.line(v.Reason, faceText, colAsh)
				c.columns([3]string{"Modifier", "Yours", "Theirs"}, true)
				for _, r := range append(v.Rows, v.Slots...) {
					c.columns([3]string{r.Label, r.Yours, r.Theirs}, false)
				}
				c.line(v.Note, faceSmall, colAsh)
			}
		}
		c.rule()
	}
}
func (c *canvas) pages() {
	vm := c.w.vm
	tabs := vm.craftPages()
	if len(tabs) < 2 {
		return
	}
	cell := (c.width + 4) / len(tabs)
	for i, page := range tabs {
		title := page
		if title == "" {
			title = "Advice"
		}
		c.button(rect{c.x + i*cell, c.y, cell - 4, 32}, count(i+1)+"  "+title, page == vm.craft.page, func() { c.w.action(keyCraftFirst+keyCommand(i), "") })
	}
	c.y += 42
}
func (c *canvas) crafts() {
	for i, l := range c.w.vm.craftPageLines() {
		color := colBone
		if l.Gain > 0 {
			color = colVerdigris
		} else if l.Gain < 0 {
			color = colRust
		}
		switch l.Kind {
		case CraftVerdict:
			c.line(l.Text, faceBold, colBone)
		case CraftHeading:
			c.y += 7
			c.pair(l.Text, l.Cost, faceBold, colBrass)
		case CraftStep:
			id := "craft-" + count(i)
			title := l.Text
			if len(l.Details) > 0 {
				if c.w.detail == id {
					title = "−  " + title
				} else {
					title = "+  " + title
				}
			}
			start := c.y
			c.pair(title, l.Cost, faceBold, color)
			c.line(l.Hint, faceText, colAsh)
			if len(l.Details) > 0 {
				c.expand(start, id)
				if c.w.detail == id {
					for _, d := range craftTip(l.Details) {
						c.pair(d.Label, d.Value, faceText, colBrass)
					}
				}
			}
			c.rule()
		case CraftFact:
			c.pair(l.Text, l.Cost, faceText, color)
		case CraftNote:
			c.line(l.Text, faceSmall, colAsh)
		default:
			c.line(l.Text, faceText, colAsh)
		}
	}
}

func (c *canvas) planner(bottom int) {
	w := c.w
	s := &w.vm.target
	x, y := c.x, c.y+4
	left := (c.width - 28) / 2
	mid := x + left + 28
	height := max(140, bottom-y)
	c.fill(rect{x + left + 12, y, 1, height}, colSeam)
	c.text(rect{x, y, left, 30}, "Craft steps and cost", faceTitle, colBone, singleLine)
	if w.opts.TargetBudget > 0 {
		c.text(rect{x + 218, y, left - 218, 30}, "Budget "+w.vm.targetCost(w.opts.TargetBudget), faceSmall, colBrass, alignRight|singleLine)
	}
	c.scrollArea(0, rect{x, y + 40, left, height - 40}, func(col *canvas) { col.routes() })
	box := rect{mid, y, left - 76, 34}
	c.fill(box, colSlate)
	query := "Search mods · type fire res, es, dex…"
	if s.query != "" {
		query = s.query + "  |"
	}
	c.text(rect{box.X + 8, box.Y, box.W - 12, box.H}, query, faceText, colBone, singleLine)
	c.button(rect{mid + left - 70, y, 70, 34}, "Clear", false, func() { s.query = ""; w.resetChoices() })
	y += 44
	h := (height - 44) / 2
	for i, side := range []string{"prefix", "suffix"} {
		name := []string{"Prefixes", "Suffixes"}[i]
		used, limit := s.slots(side)
		c.text(rect{mid, y, left, 24}, fmt.Sprintf("%s   %d / %d target slots", name, used, limit), faceBold, colBrass, singleLine)
		c.scrollArea(i+1, rect{mid, y + 29, left, max(1, h-36)}, func(col *canvas) { col.choices(side) })
		y += h
	}
}
func (c *canvas) choices(side string) {
	s := &c.w.vm.target
	if s.backend == nil {
		return
	}
	used, limit := s.slots(side)
	for _, m := range s.mods {
		if m.Side == side && s.intent(m.ID) != "" {
			c.choice(m)
		}
	}
	existing, available := false, false
	for _, m := range s.matches(side) {
		if m.Current {
			if !existing {
				c.line("On this item", faceSmall, colAsh)
				existing = true
			}
		} else {
			if used >= limit {
				continue
			}
			if !available {
				c.line("Available modifiers", faceSmall, colAsh)
				available = true
			}
		}
		c.choice(m)
	}
	if used >= limit {
		c.line("All slots are assigned. Click a selection to remove it.", faceSmall, colAsh)
	} else if !available && !existing {
		c.line("No other matching modifiers", faceText, colAsh)
	}
}

func (c *canvas) choice(m craft.TargetMod) {
	w := c.w
	s := &w.vm.target
	action := s.intent(m.ID)
	start := c.y
	tier, added := s.chosen(m.ID)
	label := targetLabel(m, tier, added)
	if m.Current && !added && m.CurrentTier > 0 {
		label = fmt.Sprintf("T%d  %s", m.CurrentTier, label)
	}
	var tools int
	switch {
	case m.Fractured:
		tools = 86
	case added:
		tools = 178
	case m.Current:
		tools = 152
	default:
		tools = 68
	}
	upgrade := action == "" && !m.Fractured && m.Current && m.CurrentTier > 1 &&
		slices.ContainsFunc(m.Tiers, func(n int) bool { return n < m.CurrentTier })
	if upgrade {
		tools += 58
	}
	c.width -= tools
	if action == "Remove" {
		c.line(label, faceBold, colRust)
	} else if action != "" {
		c.line(label, faceBold, colVerdigris)
	} else {
		c.line(label, faceText, colBone)
	}
	c.width += tools
	c.y = max(c.y, start+32)
	x := c.x + c.width - tools + 8
	if m.Fractured {
		c.text(rect{x, start, tools - 8, 28}, "Locked", faceBold, colBrass, alignRight|singleLine)
		return
	}
	if added && len(m.Tiers) > 0 || upgrade {
		name, size := tierName(tier), 84
		if upgrade {
			name, size = "Tier", 52
		}
		c.button(rect{x, start, size, 28}, name, s.editing == m.ID, func() {
			if s.editing == m.ID {
				s.editing = ""
			} else {
				s.editing = m.ID
			}
		})
		x += size + 6
	}
	options := []string{"Add"}
	if m.Current && !added {
		options = []string{"Keep", "Remove"}
	}
	for _, intent := range options {
		name, size := intent, 62
		if intent == "Remove" {
			size = 76
		}
		if added {
			name, size = "Added ×", 80
		}
		c.button(rect{x, start, size, 28}, name, intent == action, func() {
			if s.setIntent(m.ID, intent) {
				if intent == "Add" {
					s.query = ""
				}
				w.resetChoices()
				w.solveGoals()
			}
		})
		x += size + 6
	}
	if s.editing == m.ID {
		tiers := append([]int{0}, m.Tiers...)
		per := max(1, c.width/52)
		for i, t := range tiers {
			title := tierName(t)
			if t == 0 {
				title = "Any"
			}
			c.button(rect{c.x + i%per*52, c.y + i/per*30, 49, 26}, title, t == tier, func() {
				if s.setTier(m.ID, t) {
					w.resetChoices()
					w.solveGoals()
				}
			})
		}
		c.y += (len(tiers)+per-1)/per*30 + 4
	}
	if action != "" {
		c.rule()
	}
}

func (c *canvas) routes() {
	w, vm := c.w, c.w.vm
	s := &vm.target
	if s.loading {
		c.line("Reading this item's modifier pool…", faceText, colAsh)
		return
	}
	if s.problem != "" {
		c.line(s.problem, faceText, colRust)
		return
	}
	if s.selectedCount() == 0 {
		c.line("Choose what should change.", faceBold, colBone)
		c.line("Keep locks an exact modifier. Remove asks to get rid of it. Fractured modifiers are locked automatically.", faceText, colAsh)
		c.line("Type to search, then choose Add. Click a tier to set a minimum. T2+ accepts T2 or T1.", faceText, colAsh)
		c.line("Unmarked modifiers can change. Recheck the item after a failed roll.", faceText, colBrass)
		c.line("Scroll each list with the wheel. Esc clears the search or closes the planner.", faceSmall, colAsh)
		return
	}
	c.button(rect{c.x, c.y, 94, 31}, "Reset", false, func() {
		s.reset()
		w.resetChoices()
		w.solveGoals()
	})
	c.text(rect{c.x + 102, c.y, c.width - 102, 31}, fmt.Sprintf("Keep %d    ·    Remove %d    ·    Add %d", len(s.keep), len(s.remove), len(s.goals)), faceBold, colBone, singleLine)
	c.y += 41
	if s.protectable() {
		c.switcher([2]string{"Protect matched tiers", "Allow tier loss"}, &s.allowLoss)
	}
	if s.solving {
		c.line("Comparing craft routes…", faceText, colAsh)
		return
	}
	if s.result.Complete {
		c.pair("No craft needed", vm.targetCost(0), faceBold, colVerdigris)
		c.line(s.result.Message, faceText, colAsh)
		return
	}
	routes := s.routes()
	if len(s.result.Marks) > 0 {
		if len(routes) == 0 {
			c.line("No ordinary route found", faceBold, colBrass)
		} else {
			c.switcher([2]string{"Ordinary crafts", "Forgemark · permanent"}, &w.showMarks)
		}
		if len(routes) == 0 || w.showMarks {
			c.permanentOptions()
			return
		}
	}
	if len(routes) == 0 {
		if len(s.result.Routes) > 0 {
			c.line("Every route could lose an existing tier. Choose Allow tier loss to see those routes. Keep locks always apply.", faceText, colRust)
		} else {
			c.line("No route found", faceBold, colBrass)
			c.line(s.result.Message, faceText, colAsh)
		}
		return
	}
	c.line(s.result.Message, faceText, colAsh)
	if routes[0].Known && routes[0].Chance < 1 {
		c.line("Average cost per success assumes identical starting items. Base and reset costs are excluded.", faceSmall, colAsh)
	}
	if bestOdds(s.availableRoutes()) != 0 && !s.result.Partial {
		c.switcher(priorities, &s.preferOdds)
	}
	for i, route := range routes {
		c.route(i, route, s.result.Partial)
	}
}

func (c *canvas) switcher(labels [2]string, useSecond *bool) {
	size := (c.width - 6) / 2
	for i, title := range labels {
		c.button(rect{c.x + i*(size+6), c.y, size, 31}, title, *useSecond == (i == 1), func() {
			*useSecond = i == 1
			c.w.vm.target.path = nil
			c.w.scroll[0].pos = 0
		})
	}
	c.y += 41
}

func (c *canvas) permanentOptions() {
	vm := c.w.vm
	s := &vm.target
	c.rule()
	c.line("Permanent replacement · Forgemark", faceBold, colBrass)
	c.line("1. Use one material below to mark "+s.result.MarkTarget+".", faceText, colBone)
	c.line("2. Reforge at the bench. Only the marked modifier changes.", faceText, colBone)
	c.line("The replacement is fractured even if you miss your target.", faceText, colRust)
	if len(s.goals) == 0 {
		c.line("Removal succeeds if the unwanted modifier stays off the item.", faceText, colAsh)
	}
	c.columns([3]string{"Material", "Cost per use", "Est. chance"}, true)
	for _, m := range s.result.Marks {
		cost := "Unknown"
		if m.Known {
			cost = vm.targetCost(m.Cost)
		}
		c.columns([3]string{m.Name, cost, targetChance(m.Chance)}, false)
	}
	c.line("Estimated from ordinary rolls on the same side. The bench weights are unknown.", faceSmall, colAsh)
}

func (c *canvas) route(i int, r craft.TargetRoute, partial bool) {
	vm := c.w.vm
	c.rule()
	title := "Route " + count(i+1)
	if i == 0 && r.Known {
		title = "Lowest estimated spend per success"
	}
	s := &vm.target
	if i == 0 && s.preferOdds && bestOdds(s.availableRoutes()) != 0 {
		title = "Highest chance on one item"
	}
	if partial {
		title = "Progress option " + count(i+1)
	}
	c.line(title, faceBold, colBrass)
	odds, basis := "All goals in one try", "Currency per success"
	if partial {
		odds, basis = "Chance of progress", "Mean cost per improvement"
	}
	c.pair(odds, targetOdds(r.Chance), faceBold, colVerdigris)
	if r.Loss > 0 {
		c.pair("Chance of losing a matched tier", targetChance(r.Loss), faceText, colRust)
	}
	if r.Known {
		c.pair("Average per try", vm.targetCost(r.Cost), faceText, colBone)
		if r.MaxCost > r.Cost {
			c.pair("Maximum per try", vm.targetCost(r.MaxCost), faceText, colBone)
		}
		if r.Chance > 0 && r.Chance < 1 {
			c.pair(basis, vm.targetCost(r.Cost/r.Chance), faceBold, colBrass)
		}
	} else {
		c.line("Cost unknown", faceText, colAsh)
	}
	if i > 0 && interactiveRoute(r) {
		first, _, _ := strings.Cut(r.Steps[0], "\n")
		c.line(first+" · up to "+count(r.Depth)+" steps", faceText, colBone)
		return
	}
	c.line(targetGuide(r), faceSmall, colAsh)
	if interactiveRoute(r) && len(s.path) > 0 {
		c.button(rect{c.x, c.y, c.width, 30}, "← Previous step", false, func() { s.back(); c.w.scroll[0].pos = 0 })
		c.y += 35
	}
	if r.Known && len(r.StepCosts) > 0 {
		c.pair("What to use", "Step cost", faceText, colAsh)
	}
	for _, step := range s.steps(r) {
		cost := ""
		if r.Known && step.index < len(r.StepCosts) {
			cost = vm.targetCost(r.StepCosts[step.index])
		}
		c.pair(count(step.number)+". "+step.text, cost, faceText, colBone)
		for _, choice := range step.choices {
			text := choiceText(choice)
			box := rect{c.x + 7, c.y + 5, c.width - 14, 10000}
			box.H = c.text(box, text, faceText, colBone, wordBreak|calculate)
			button := rect{c.x, c.y, c.width, box.H + 10}
			c.fill(button, colSlate)
			c.text(box, text, faceText, colBone, wordBreak)
			c.hit(button, func() { s.path = append(s.path, choice.Next-1); c.w.scroll[0].pos = 0 })
			c.y += button.H + 5
		}
	}
	for _, note := range r.Notes {
		c.line(note, faceSmall, colAsh)
	}
}
