package ui

import (
	"fmt"
	"os"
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
		{"Segoe UI", 16, 400}, {"Segoe UI", 16, 600}, {"Georgia", 21, 700}, {"Segoe UI", 30, 700}, {"Segoe UI", 14, 400},
	} {
		if w.large {
			f.size += 2
		}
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
	column      int
	clip        rect
}

func (w *nativeWindow) paint() {
	var data paintData
	screen, _, _ := beginPaint.Call(w.handle, uintptr(unsafe.Pointer(&data)))
	defer endPaint.Call(w.handle, uintptr(unsafe.Pointer(&data)))
	w.updateAppearance()
	width, height := w.paintSize()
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
	w.dropItem = rect{}
	w.currencyHits = w.currencyHits[:0]
	w.benchTips = w.benchTips[:0]
	for i := range w.scroll {
		w.scroll[i].rect = rect{}
	}
	c := canvas{w: w, dc: dc, brush: brush, x: 18, width: width - 36, clip: rect{0, 0, width, height}}
	c.fill(c.clip, colSoot)
	c.header()
	vm := w.vm
	if vm.desk.open {
		c.workspace(height - 14)
		c.y = height - 14
	} else if vm.Panel == panelTargets {
		c.planner(height - 14)
		c.y = height - 14
	} else if vm.Panel == panelFilters {
		c.filters(height - 16)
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
	dock := vm.windowDock()
	if w.dock != dock || w.bounds.W != width || w.bounds.H != height {
		w.dock = dock
		x, y := w.anchor.target(width, height)
		if w.bounds.W != 0 {
			x, y = w.anchor.stickyTarget(w.bounds.X, w.bounds.Y, width, height)
		}
		if dock > 0 && w.anchor.haveArea {
			x, y = dockPosition(w.anchor.area, dock, width, height)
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
	if drag := w.drag; drag != nil {
		c.drawIcon(drag.tile, w.mouseX-26, w.mouseY-26)
	} else if w.slotTip != "" {
		c.drawSlotTip(width, height)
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
	wordBreak   = 0x2010 // DT_WORDBREAK | DT_EDITCONTROL wraps long paths and names.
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
	amount := rect{c.x + c.width - right, c.y, right, 10000}
	h := max(21, c.text(left, name, face, colBone, wordBreak|calculate), c.text(amount, value, faceBold, color, wordBreak|calculate))
	left.H, amount.H = h, h
	c.text(left, name, face, colBone, wordBreak)
	c.text(amount, value, faceBold, color, alignRight|wordBreak)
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
	if r.H > 40 {
		h := c.text(rect{r.X, r.Y, r.W - 8, 10000}, text, faceBold, fg, wordBreak|calculate)
		c.text(rect{r.X + 4, r.Y + (r.H-h)/2, r.W - 8, h}, text, faceBold, fg, wordBreak|alignCenter)
	} else {
		c.text(rect{r.X + 4, r.Y, r.W - 8, r.H}, text, faceBold, fg, alignCenter|singleLine)
	}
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
	if vm.home {
		b.Title = "Pricerth · Workbench home"
	}
	color := colBone
	for _, r := range rarityColours {
		if r.class == b.Rarity {
			color = r.hex
		}
	}
	// Keep the full title width on a narrow price card by placing
	// Workspace below the pin and close controls.
	const controls = 104 + 8 + 34
	stack := vm.res != nil && c.width < 688
	reserved := controls
	if vm.res != nil && !stack {
		reserved += controls + 8
	}
	showHide := vm.pinned && !vm.desk.open && vm.live == nil && w.owner != nil && w.owner.tray
	if showHide {
		reserved += 84
	}
	t := vm.headerTile()
	offset := 0
	if t.icon != "" {
		offset = t.size() + 8
	}
	title := rect{c.x + offset, 9, c.width - reserved - 12 - offset, 10000}
	title.H = c.text(title, b.Title, faceTitle, color, wordBreak|calculate)
	sub := rect{title.X, title.Y + title.H + 4, title.W, 10000}
	sub.H = c.text(sub, b.text(), faceText, colAsh, wordBreak|calculate)
	h := max(66, sub.Y+sub.H+10)
	if stack {
		h = max(h, 90)
	}
	c.fill(rect{0, 0, c.width + 36, h}, mixHex(colSlate, color, bandTint))
	if offset > 0 {
		c.drawIcon(t, c.x, (h-t.size())/2)
	}
	c.text(title, b.Title, faceTitle, color, wordBreak)
	c.text(sub, b.text(), faceText, colAsh, wordBreak)
	pin := "F2  Pin"
	if vm.live != nil {
		pin = "F2  Pin copy"
	} else if vm.pinned {
		pin = "F2  Pinned"
	}
	top := (h - 34) / 2
	x := c.x + c.width - reserved
	w.titleArea = rect{0, 0, x, h}
	if showHide {
		offset := 0
		if stack {
			offset = 20
		}
		c.button(rect{x, top - offset, 76, 34}, "Hide", false, w.hide)
		x += 84
	}
	if vm.res != nil {
		label := "F3  Workspace"
		if vm.desk.open {
			label = "F3  Compact"
		}
		y := top
		if stack {
			top -= 20
			y += 20
		}
		c.button(rect{x, y, controls, 34}, label, vm.desk.open, vm.toggleWorkspace)
	}
	control := rect{c.x + c.width - controls, top, 104, 34}
	if vm.live != nil && vm.res == nil {
		c.text(control, "Live checks", faceBold, colVerdigris, singleLine)
	} else if vm.desk.open && w.owner != nil && w.owner.tray {
		c.button(control, "Hide", false, w.hide)
	} else if !vm.home {
		c.button(control, pin, vm.pinned, func() { w.action(keyPin, "") })
	}
	c.button(rect{c.x + c.width - 34, top, 34, 34}, "×", false, func() { w.action(keyClose, "") })
	c.y = h + 11
	if vm.desk.open {
		return
	}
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
		if vm.Panel == panelListings {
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

		}
		if a.Trust.Show {
			c.rule()
			c.pair(a.Trust.Text, a.Trust.Reason, faceBold, colBrass)
		}
	default:
		c.line(a.Title, faceTitle, colBone)
		c.line(a.Sentence, faceText, colBone)
		c.line(a.OwnListing, faceBold, colVerdigris)
	}
	c.line(a.Hint, faceText, colAsh)
	for _, s := range a.Cautions {
		c.line(s, faceText, colRust)
	}
	if vm.Panel != panelFilters {
		switch {
		case vm.filters.problem != "":
			c.line("Could not apply the changes. Open Filters for details.", faceText, colRust)
		case vm.filters.pending:
			c.line("Checking new filters… The previous price stays visible.", faceText, colBrass)
		case vm.filters.active():
			c.line(vm.filters.summary(), faceBold, colBrass)
		}
	}
	if vm.priceCard() {
		if title, verdict := vm.priceAdvice(); title != "" {
			if verdict != "" {
				c.line(verdict, faceText, colBone)
			}
			c.button(rect{c.x, c.y + 4, c.width, 33}, "S   "+title, false, func() { w.action(keyCrafts, "") })
			c.y += 41
		}
	}
	acts := vm.quickActions()
	if len(acts) == 0 {
		return
	}
	c.rule()
	// Six actions fit in the wide panels. Keep labels readable on a
	// smaller price card by distributing the actions over two rows.
	cols := len(acts)
	if (c.width+4)/cols < 104 {
		cols = (cols + 1) / 2
	}
	for len(acts) > 0 {
		n := min(cols, len(acts))
		cell := (c.width + 4) / n
		for i, a := range acts[:n] {
			label := a.Label
			if a.Cmd == keyListings && cell < 124 {
				label, _, _ = strings.Cut(label, " ")
			}
			c.button(rect{c.x + i*cell, c.y, cell - 4, 33}, a.Key+"  "+label, a.Open, func() { w.action(a.Cmd, "") })
		}
		acts = acts[n:]
		c.y += 39
	}
}

// Hit regions are clipped with the content. The title, search box and
// active tabs stay in place as rows scroll under them.
func (c *canvas) scrollArea(index int, r rect, paint func(*canvas)) int {
	s := &c.w.scroll[index]
	s.rect = r
	state, _, _ := saveDC.Call(c.dc)
	clipDC.Call(c.dc, uintptr(r.X), uintptr(r.Y), uintptr(r.X+r.W), uintptr(r.Y+r.H))
	col := *c
	col.column = index
	initial := s.pos
	col.x, col.y, col.width, col.clip = r.X, r.Y-initial, r.W-9, r
	paint(&col)
	restoreDC.Call(c.dc, state)
	full := col.y + initial - r.Y
	s.limit = max(0, full-r.H)
	s.pos = max(0, min(s.pos, s.limit))
	if s.pos != initial {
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
			e := rows[row.Entry]
			c.hit(rect{c.x, start, c.width, c.y - start}, func() { vm.inspectListing(e) })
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
	narrow := w.vm.desk.open && w.vm.narrowCraft(c.width+36)
	routeY := y
	if narrow {
		mid, left = x, c.width
		height = max(100, (height-8)/2)
		routeY += height + 8
		c.fill(rect{x, routeY - 5, left, 1}, colSeam)
	} else {
		c.fill(rect{x + left + 12, y, 1, height}, colSeam)
	}
	c.text(rect{x, routeY, left, 30}, "Craft steps and cost", faceTitle, colBone, singleLine)
	if w.opts.TargetBudget > 0 && w.vm.sessions.current == nil {
		c.text(rect{x + 218, routeY, left - 218, 30}, "Budget "+w.vm.targetCost(w.opts.TargetBudget), faceSmall, colBrass, alignRight|singleLine)
	}
	c.scrollArea(0, rect{x, routeY + 40, left, max(1, height-40)}, func(col *canvas) { col.routes() })
	if w.vm.desk.open {
		tabs := w.vm.planTabs().buttons
		size := (left + 6) / len(tabs)
		for i, t := range tabs {
			c.filterButton(rect{mid + i*size, y, size - 6, 34}, t.label, t.active, true, t.action)
		}
		y += 42
		height -= 42
		if s.previewTab != "" {
			c.scrollArea(1, rect{mid, y, left, max(1, height)}, func(col *canvas) { col.form(w.vm.previewRows()) })
			return
		}
	}
	box := rect{mid, y, left - 76, 34}
	c.fill(box, colSlate)
	query := "Search mods · type fire res, es, dex…"
	if s.searchSide != "" {
		query = "Search " + s.searchSide + " · type to filter"
	}
	if s.query != "" {
		query = s.query
		if w.input.edit == nil {
			query += "  |"
		}
	}
	c.text(rect{box.X + 8, box.Y, box.W - 12, box.H}, query, faceText, colBone, singleLine)
	c.hit(box, func() { w.input = nativeInput{} })
	clear := "Clear"
	if s.searchSide != "" {
		clear = "Both"
	}
	c.button(rect{mid + left - 70, y, 70, 34}, clear, false, func() {
		if s.searchSide != "" {
			s.searchSide = ""
			w.resetChoices()
		} else {
			w.setPlanQuery("")
		}
	})
	y += 44
	h := (height - 44) / 2
	if narrow {
		left = (left - 12) / 2
		h = height - 44
	}
	for i, side := range []string{"prefix", "suffix"} {
		name := []string{"Prefixes", "Suffixes"}[i]
		used, limit := s.slots(side)
		c.text(rect{mid, y, left, 24}, fmt.Sprintf("%s   %d / %d target slots", name, used, limit), faceBold, colBrass, singleLine)
		c.scrollArea(i+1, rect{mid, y + 29, left, max(1, h-36)}, func(col *canvas) { col.choices(side) })
		if narrow {
			mid += left + 12
		} else {
			y += h
		}
	}
}
func (c *canvas) choices(side string) {
	s := &c.w.vm.target
	if s.backend == nil {
		return
	}
	used, limit := s.slots(side)
	if editing := s.mod(s.editing); editing.Side == side {
		c.choice(editing)
	}
	for _, m := range s.mods {
		if m.Side == side && m.ID != s.editing && s.intent(m.ID) != "" {
			c.choice(m)
		}
	}
	if s.searchSide != "" && s.searchSide != side {
		c.line("Select Both to search here.", faceSmall, colAsh)
		return
	}
	existing, available := false, false
	for _, m := range s.matches(side) {
		if m.ID == s.editing {
			continue
		}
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
	if added && len(m.Tiers) == 0 {
		label += "  ·  No tier data"
	}
	// Leave room for complete roll text. Long hybrid modifiers get a
	// full-width label with actions below it instead of a narrow column.
	tools := 70
	removeWidth := 76
	if w.large {
		removeWidth = 102
	}
	switch {
	case m.Fractured:
		tools = 86
	case added:
		tools = 88
	case m.Current:
		tools = 76 + removeWidth
	}
	omitKeep := false
	if m.Current && !m.Fractured && !added && action != "Keep" {
		if used, limit := s.slots(m.Side); used >= limit {
			omitKeep = true
			tools -= 68
		}
	}
	showTier := s.canTier(m)
	const tierWidth = 100
	if showTier {
		tools += tierWidth + 6
	}
	face, color := faceText, colBone
	if action == "Remove" {
		face, color = faceBold, colRust
	} else if action != "" {
		face, color = faceBold, colVerdigris
	}
	space := c.width - tools
	if space < 150 || strings.Contains(label, " · ") || c.text(rect{c.x, start, space, 10000}, label, face, color, wordBreak|calculate) > 44 {
		c.line(label, face, color)
		start = c.y
	} else {
		c.width -= tools
		c.line(label, face, color)
		c.width += tools
	}
	c.y = max(c.y, start+32)
	x := c.x + c.width - tools + 8
	if m.Fractured {
		c.text(rect{x, start, tools - 8, 28}, "Locked", faceBold, colBrass, alignRight|singleLine)
		return
	}
	if showTier {
		box := rect{x, start, tierWidth, 28}
		if tools > c.width {
			box.X = c.x
			start = c.y
			c.y += 32
		}
		name := tierButtonName(tier)
		if added && tier == 0 {
			name = tierName(0)
		}
		c.button(box, name, s.editing == m.ID || tier > 0, func() {
			s.toggleTier(m)
			w.resetChoices()
		})
		x += tierWidth + 6
	}
	options := []string{"Add"}
	if m.Current && !added {
		options = []string{"Keep", "Remove"}
		if omitKeep {
			options = options[1:]
		}
	}
	for _, intent := range options {
		name, size := intent, 62
		if intent == "Remove" {
			size = removeWidth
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
		c.tiers(m, tier, added)
	}
	if action != "" || s.editing == m.ID {
		c.rule()
	}
}

func (c *canvas) tiers(m craft.TargetMod, selected int, added bool) {
	w := c.w
	c.line(tierHelp, faceSmall, colAsh)
	if m.Current {
		c.line("A tier goal can reroll this modifier. Keep protects the exact roll.", faceSmall, colBrass)
	}
	for _, tier := range tierOptions(m) {
		text := tierRange(m, tier)
		box := rect{c.x + 90, c.y + 4, c.width - 90, 10000}
		box.H = c.text(box, text, faceText, colBone, wordBreak|calculate)
		h := max(28, box.H+8)
		c.button(rect{c.x, c.y, 82, h}, tierName(tier), added && tier == selected, nil)
		c.text(box, text, faceText, colBone, wordBreak)
		c.hit(rect{c.x, c.y, c.width, h}, func() {
			if w.vm.target.setTier(m.ID, tier) {
				w.setPlanQuery("")
				w.solveGoals()
			}
		})
		c.y += h + 4
	}
}

func (c *canvas) routes() {
	w, vm := c.w, c.w.vm
	c.form(vm.sessionRows())
	if !vm.canSpend() || vm.guideActive() || vm.sessions.editing && vm.sessions.current != nil {
		return
	}
	s := &vm.target
	if s.loading {
		c.line("Reading this item's modifier pool…", faceText, colAsh)
		return
	}
	if s.problem != "" {
		if !vm.planHeaderVisible() {
			c.line(s.problem, faceText, colRust)
		}
		return
	}
	if s.selectedCount() == 0 {
		c.form(vm.planStartRows())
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
	if s.hasEstimates() {
		c.switcher([2]string{"Verified rolls", "Include estimates"}, &s.compareEstimates)
	}
	for _, seq := range s.result.Recovery {
		c.line(seq.Title+" · "+seq.Evidence, faceBold, colBrass)
		for _, line := range seq.Steps {
			c.line(line, faceText, colBone)
		}
		c.line(seq.Detail, faceSmall, colAsh)
		if seq.Known {
			c.pair("Spending limit", vm.targetCost(seq.Cost), faceBold, colBone)
		}
		if seq.OddsKnown {
			c.pair("Chance before limit", targetOdds(seq.Chance), faceBold, colBone)
		}
	}
	routes := s.routes()
	if len(s.result.Marks) > 0 || len(s.result.Strategies) > 0 {
		if len(routes) > 0 {
			c.switcher([2]string{"Ordinary crafts", "League options"}, &w.showLeague)
		}
		if len(routes) == 0 || w.showLeague {
			if len(routes) == 0 {
				c.line("League options", faceBold, colBrass)
				c.line("No ordinary route meets these constraints.", faceText, colAsh)
			}
			if len(s.result.Marks) > 0 {
				c.permanentOptions()
			}
			for _, strategy := range s.result.Strategies {
				c.leagueStrategy(strategy)
			}
			return
		}
	}
	if len(routes) == 0 {
		if !vm.planHeaderVisible() {
			if len(s.result.Routes) > 0 {
				c.line(s.noSafeMessage(), faceText, colRust)
			} else {
				c.line(vm.blockedReason(), faceText, colAsh)
			}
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
		if i > 0 && w.vm.desk.open && !s.result.Partial {
			c.form([]formRow{buttons(button("Compare routes", func() { w.vm.changePage("Compare") }))})
			break
		}
		c.route(i, route, s.result.Partial)
	}
}

func (c *canvas) switcher(labels [2]string, useSecond *bool) {
	size := (c.width - 6) / 2
	for i, title := range labels {
		c.button(rect{c.x + i*(size+6), c.y, size, 31}, title, *useSecond == (i == 1), func() {
			*useSecond = i == 1
			s := &c.w.vm.target
			if useSecond == &s.preferOdds || useSecond == &s.allowLoss || useSecond == &s.compareEstimates {
				s.startOver()
			}
			c.w.scroll[0].pos = 0
		})
	}
	c.y += 41
}

// League methods are separate from ranked routes. A material quote
// does not imply known odds or a guarantee of protecting the item.
func (vm *viewModel) strategyFacts(strategy craft.Strategy) (cost, chance string) {
	cost = "Unknown"
	if strategy.Known {
		cost = vm.targetCost(strategy.Cost)
	}
	if strategy.OddsKnown {
		chance = targetChance(strategy.Chance)
		if strategy.Evidence == "Estimated" && chance != "Unknown" {
			chance = "Approx. " + chance
		}
	}
	return
}

func (c *canvas) leagueStrategy(strategy craft.Strategy) {
	c.rule()
	color := colBrass
	if strategy.Evidence == "Reported" || strategy.Evidence == "Unsupported" {
		color = colRust
	}
	c.line(strategy.Evidence+"  ·  "+strategy.Title, faceBold, color)
	c.line(strategy.Detail, faceText, colAsh)
	for i, step := range strategy.Steps {
		c.line(count(i+1)+". "+step, faceText, colBone)
	}
	cost, chance := c.w.vm.strategyFacts(strategy)
	c.pair("Material cost", cost, faceText, colBone)
	if chance != "" {
		c.pair("Chance of success", chance, faceText, colBone)
	}
}

func (c *canvas) permanentOptions() {
	vm := c.w.vm
	s := &vm.target
	c.rule()
	c.line("Permanent replacement · Forgemark", faceBold, colBrass)
	c.line("1. Use one material below to mark "+s.result.MarkTarget+".", faceText, colBone)
	c.line("2. Use the Reforging Bench. Only the marked modifier changes.", faceText, colBone)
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
	if i == 0 && s.chosenRoute != nil {
		title = "Selected in Compare"
		if r.Estimated {
			title += " · Estimated rolls"
		}
	} else if r.Estimated {
		title = "Estimated rolls · comparison only"
	}
	if partial {
		title = "Progress option " + count(i+1)
	}
	c.line(title, faceBold, colBrass)
	odds, basis := "All goals in one try", "Average across identical copies"
	if partial {
		odds, basis = "Chance of progress", "Mean cost per improvement"
	}
	if !vm.desk.open || i > 0 {
		c.pair(odds, targetOdds(r.Chance), faceBold, colVerdigris)
	}
	if r.Loss > 0 {
		c.pair("Chance of losing a matched tier", targetChance(r.Loss), faceText, colRust)
	}
	showCosts := func() {
		if r.Known {
			c.pair("Average per try", vm.targetCost(r.Cost), faceText, colBone)
			if (!vm.desk.open || i > 0) && r.MaxCost > r.Cost {
				c.pair("Maximum per try", vm.targetCost(r.MaxCost), faceText, colBone)
			}
			if r.Chance > 0 && r.Chance < 1 {
				c.pair(basis, vm.targetCost(r.Cost/r.Chance), faceBold, colBrass)
			}
		} else {
			c.line("Cost unknown", faceText, colAsh)
		}
		if rows := vm.riskFacts(r); i == 0 && len(rows) > 0 && !partial {
			c.switcher([2]string{"Steps", "Retry budgets"}, &s.showRisk)
			if s.showRisk {
				for _, row := range rows {
					c.pair(row[0], row[1], faceText, colBone)
				}
				c.line(riskNote, faceSmall, colAsh)
			}
		}
	}
	if !vm.desk.open || i > 0 {
		showCosts()
	}
	if i > 0 && interactiveRoute(r) {
		first, _, _ := strings.Cut(r.Steps[0], "\n")
		c.line(first+" · up to "+count(r.Depth)+" steps", faceText, colBone)
		return
	}
	c.line(targetGuide(r), faceSmall, colAsh)
	steps := s.steps(r)
	if r.Known && len(r.StepCosts) > 0 {
		c.pair("Next step", "Step cost", faceText, colAsh)
	}
	focus := 0
	for _, step := range steps {
		if i == 0 && step.number == c.w.focusStep {
			focus = c.y
		}
		cost := ""
		if r.Known && step.index < len(r.StepCosts) {
			cost = vm.targetCost(r.StepCosts[step.index])
		}
		c.pair(count(step.number)+". "+step.text, cost, faceText, colBone)
		if step.condition != "" {
			color := colBrass
			if step.selected {
				color = colVerdigris
			}
			c.line(step.condition, faceText, color)
		}
	}
	if sum, ok := stepsCost(r, steps); ok && len(steps) > 1 {
		c.pair("Cost of steps shown", vm.targetCost(sum), faceBold, colBrass)
	}
	if i == 0 && interactiveRoute(r) && len(steps) > 0 {
		c.routeChoices(r, steps[len(steps)-1])
		// Scroll only when the newly revealed actions would be clipped.
		// Keep the roll that led to this branch visible near the top.
		if c.w.focusStep > 0 {
			if focus < c.clip.Y || c.y > c.clip.Y+c.clip.H {
				c.w.scroll[0].pos += focus - c.clip.Y - c.clip.H/6
			}
			c.w.focusStep = 0
		}
	}
	if vm.desk.open && i == 0 {
		showCosts()
	}
	for _, note := range r.Notes {
		c.line(note, faceSmall, colAsh)
	}
}

func (c *canvas) routeChoices(r craft.TargetRoute, step shownStep) {
	w := c.w
	s := &w.vm.target
	if len(s.path) > 0 {
		cell := (c.width - 6) / 2
		c.button(rect{c.x, c.y, cell, 30}, "← Back", false, func() { s.back(); w.focusStep = len(s.steps(r)) })
		c.button(rect{c.x + cell + 6, c.y, cell, 30}, "Start over", false, func() { s.startOver(); w.scroll[0].pos = 0 })
		c.y += 37
	}
	if len(step.choices) == 0 {
		return
	}
	c.line("Choose the outcome you rolled", faceBold, colBrass)
	if step.choiceTotal > len(step.choices) {
		c.outcomePages(step)
	}
	for pick, choice := range step.choices {
		text := choiceText(choice)
		box := rect{c.x + 7, c.y + 5, c.width - 14, 10000}
		box.H = c.text(box, text, faceText, colBone, wordBreak|calculate)
		button := rect{c.x, c.y, c.width, box.H + 10}
		c.fill(button, colSlate)
		c.text(box, text, faceText, colBone, wordBreak)
		c.hit(button, func() { s.choose(pick); w.focusStep = step.number })
		c.y += button.H + 5
	}
}

func (c *canvas) outcomePages(step shownStep) {
	s := &c.w.vm.target
	start, end := step.choiceStart, step.choiceStart+len(step.choices)
	width := min(98, c.width/3)
	if start > 0 {
		c.button(rect{c.x, c.y, width, 29}, "Previous", false, func() { s.pageChoices(-1); c.w.focusStep = step.number })
	}
	c.text(rect{c.x + width, c.y, c.width - 2*width, 29}, fmt.Sprintf("%d–%d of %d", start+1, end, step.choiceTotal), faceText, colAsh, alignCenter|singleLine)
	if end < step.choiceTotal {
		c.button(rect{c.x + c.width - width, c.y, width, 29}, "Next", false, func() { s.pageChoices(1); c.w.focusStep = step.number })
	}
	c.y += 35
}

func (c *canvas) totalTable(rows []totalLine) {
	size := c.width / 5
	for i, r := range rows {
		face, ink := faceText, colBone
		if i == 0 {
			face, ink = faceBold, colBrass
		}
		h := 22
		for j, v := range r.cells {
			width := size - 5
			if j == 0 {
				width = c.width - 3*size - 5
			}
			h = max(h, c.text(rect{0, 0, width, 10000}, v, face, ink, wordBreak|calculate))
		}
		for j, v := range r.cells {
			color, x, width, flags := ink, c.x, c.width-3*size-5, uintptr(wordBreak)
			if j > 0 {
				x = c.x + c.width - (4-j)*size
				width = size - 5
				flags |= alignRight
			}
			if j == 3 {
				if r.tint == tipHigher {
					color = colVerdigris
				} else if r.tint == tipLower {
					color = colRust
				}
			}
			c.text(rect{x, c.y, width, h}, v, face, color, flags)
		}
		c.y += h + 4
	}
}
