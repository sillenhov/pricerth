package ui

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/windows"

	"pricerth/internal/clipboard"
)

// Keep the raw draft separate from the model's formatted value. In
// particular, "1." must survive a repaint while entering "1.25".
type nativeInput struct {
	submit                       func()
	label, initial, raw, problem string
	edit                         func(string)
	caret                        int // UTF-8 byte boundary
	selected                     bool
	column                       int
	high                         uint16
}

func (w *nativeWindow) focusInput(row formRow) {
	w.input = nativeInput{submit: row.submit, label: row.label, initial: row.value, raw: row.value, edit: row.edit,
		caret: len(row.value), selected: row.value != ""}
}

func (e *nativeInput) replace(start, end int, text string) {
	if e.selected {
		start, end = 0, len(e.raw)
	}
	if len(e.raw)-(end-start)+len(text) > 1<<20 {
		e.problem = "Text must fit in 1 MiB."
		return
	}
	e.raw = e.raw[:start] + text + e.raw[end:]
	e.caret, e.selected, e.problem = start+len(text), false, ""
	e.edit(e.raw)
}

func (w *nativeWindow) inputKey(key uintptr) {
	e := &w.input
	_, left := utf8.DecodeLastRuneInString(e.raw[:e.caret])
	_, right := utf8.DecodeRuneInString(e.raw[e.caret:])
	switch key {
	case 8: // Backspace
		if e.selected || left > 0 {
			e.replace(e.caret-left, e.caret, "")
		}
	case 46: // Delete
		if e.selected || right > 0 {
			e.replace(e.caret, e.caret+right, "")
		}
	case 35, 36, 37, 39: // End, Home, Left, Right
		switch {
		case key == 35 || key == 39 && e.selected:
			e.caret = len(e.raw)
		case key == 36 || key == 37 && e.selected:
			e.caret = 0
		case key == 37:
			e.caret -= left
		default:
			e.caret += right
		}
		e.selected = false
	case 27, 13:
		prev := *e
		w.input = nativeInput{}
		if key == 13 && prev.submit != nil {
			prev.submit()
		}
		if key == 13 && prev.label == "Search settings" {
			w.vm.openMatchedSetting()
		}
		if key == 27 && prev.initial != prev.raw {
			prev.edit(prev.initial)
		}
	default:
		return
	}
	w.refresh()
}

// TranslateMessage delivers Ctrl+A and Ctrl+V as WM_CHAR. Read text
// only after an explicit paste in a focused field. Never copy a hover.
func (w *nativeWindow) inputChar(code uintptr) {
	e := &w.input
	high := e.high
	e.high = 0
	switch {
	case code == 1:
		e.selected = e.raw != ""
	case code == 22:
		text, err := clipboard.Read()
		if err != nil || text == "" {
			e.problem = "Could not paste. Copy text and try again."
		} else {
			e.replace(e.caret, e.caret, text)
		}
	case code >= 0xd800 && code <= 0xdbff:
		e.high = uint16(code)
		return
	case code >= 0xdc00 && code <= 0xdfff:
		if high != 0 {
			e.replace(e.caret, e.caret, windows.UTF16ToString([]uint16{high, uint16(code)}))
		}
	case code >= 32 && code != 127:
		e.replace(e.caret, e.caret, string(rune(code)))
	default:
		return
	}
	w.refresh()
}

func inputPreview(raw string, caret int) string {
	if i := strings.IndexAny(raw, "\r\n"); i >= 0 {
		return fmt.Sprintf("%d lines · %s", 1+strings.Count(raw, "\n"), raw[:i])
	}
	if caret < 0 {
		return raw
	}
	// Keep the insertion point visible on long single-line values.
	start := caret
	for n := 0; n < 20 && start > 0; n++ {
		_, size := utf8.DecodeLastRuneInString(raw[:start])
		start -= size
	}
	return raw[start:caret] + "|" + raw[caret:]
}

func (c *canvas) field(row formRow) {
	e := &c.w.input
	focused := e.edit != nil && e.column == c.column && e.label == row.label
	raw, caret := row.value, -1
	bg, fg := colSlate, colBone
	if focused {
		e.edit = row.edit
		e.submit = row.submit
		raw = e.raw
		if e.selected {
			bg, fg = colSeam, colBrass
		} else {
			caret = e.caret
		}
	}
	text := inputPreview(raw, caret)
	if raw == "" {
		text, fg = row.hint, colAsh
	}
	// Keep the next field and its buttons stationary when focus changes.
	y := c.y
	c.line(row.label, faceBold, colBone)
	if focused && c.width >= 410 && len(row.label) <= 24 {
		c.text(rect{c.x + c.width - 205, y, 205, 20}, "Ctrl+V Paste   Esc Undo", faceSmall, colAsh, singleLine|alignRight)
	}
	box := rect{c.x, c.y, c.width, 33}
	c.fill(box, bg)
	c.text(rect{box.X + 8, box.Y, box.W - 16, box.H}, text, faceText, fg, singleLine)
	c.hit(box, func() {
		c.w.focusInput(row)
		c.w.input.column = c.column
		if c.w.pages != nil {
			p := c.w.pages[c.w.deskPage]
			p.label, p.col = row.label, c.column
			c.w.pages[c.w.deskPage] = p
		}
	})
	c.y += 39
	if focused {
		c.fill(rect{box.X, box.Y + box.H - 2, box.W, 2}, colBrass)
		if e.problem != "" {
			c.line(e.problem, faceText, colRust)
		}
	}
}

func (c *canvas) form(rows []formRow) {
	found := false
	for _, row := range rows {
		switch {
		case len(row.table) > 0:
			c.totalTable(row.table)
			continue
		case len(row.tiles) > 0:
			c.tileRow(row.tiles)
			continue
		case row.kind == "chart":
			b := row.buttons[0]
			box := rect{c.x, c.y, c.width, 34}
			ink := colVerdigris
			c.fill(box, colSlate)
			if b.active {
				ink = colBrass
				c.fill(box, colSeam)
			}
			side := min(136, box.W/3)
			rail := rect{box.X + side, box.Y + 12, box.W - 2*side, 10}
			c.fill(rail, colSoot)
			rail.W = int(float64(rail.W)*row.fraction + .5)
			if rail.W > 0 {
				c.fill(rail, ink)
			}
			c.text(rect{box.X + 6, box.Y, side - 10, box.H}, row.label, faceText, colBone, singleLine)
			c.text(rect{box.X + box.W - side + 4, box.Y, side - 10, box.H}, row.value, faceBold, colBone, singleLine|alignRight)
			c.hit(box, b.action)
			c.y += 40
			continue
		case len(row.buttons) > 0:
		// The button strip below owns the entire row.
		case row.edit != nil:
			if row.label == "Search settings" && c.w.vm.desk.settings.focusSearch {
				c.w.vm.desk.settings.focusSearch = false
				c.w.focusInput(row)
				c.w.input.column = c.column
			}
			if w := c.w; w.resume.label == row.label && w.resume.col == c.column && w.input.edit == nil {
				w.focusInput(row)
				w.input.column = c.column
				w.input.selected = false
				w.resume.label = ""
			}
			c.field(row)
			found = found || c.w.input.label == row.label
		case row.kind == "callout":
			c.line(row.label, faceBold, colVerdigris)
		case row.kind == "title":
			c.pair(row.label, row.value, faceBold, colBrass)
		case row.kind == "warning":
			c.line(row.label, faceText, colRust)
		case row.kind == "note":
			c.line(row.label, faceText, colAsh)
		default:
			c.pair(row.label, row.value, faceText, colBrass)
		}
		for buttons := row.buttons; len(buttons) > 0; {
			n := min(3, len(buttons))
			cell := (c.width + 6) / n
			h := 32
			for _, b := range buttons[:n] {
				h = max(h, 10+c.text(rect{0, 0, cell - 14, 10000}, b.label, faceBold, colBone, wordBreak|calculate))
			}
			for i, b := range buttons[:n] {
				box := rect{c.x + i*cell, c.y, cell - 6, h}
				if row.kind == "primary" && i == 0 {
					c.fill(box, colBrass)
					c.text(rect{box.X + 4, box.Y + 5, box.W - 8, box.H - 10}, b.label, faceBold, colSoot, wordBreak|alignCenter)
					c.hit(box, b.action)
				} else {
					c.filterButton(box, b.label, b.active, b.action != nil, b.action)
				}
			}
			c.y += h + 7
			buttons = buttons[n:]
		}
	}
	if !found && c.w.input.column == c.column {
		c.w.input = nativeInput{}
	}
	if len(rows) > 0 {
		c.rule()
	}
}
