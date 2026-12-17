package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Hyprland integration: cursor position, monitor geometry and window placement.
//
// Hyprland 0.57 with a Lua config takes dispatches as Lua expressions
// (`hyprctl dispatch 'hl.dsp.window.move({ ... })'`); older Hyprland (or 0.57
// still running a hyprlang .conf) takes the legacy `dispatcher args` form.
// hyprland tries the Lua form first and remembers which one worked.

// dispatchMode is the dispatch syntax the running compositor accepts.
type dispatchMode int

const (
	modeUnknown dispatchMode = iota
	modeLua                  // Hyprland >= 0.57 with a Lua config
	modeLegacy               // hyprlang config: `hyprctl dispatch movewindowpixel ...`
)

func (m dispatchMode) String() string {
	switch m {
	case modeLua:
		return "lua"
	case modeLegacy:
		return "legacy"
	default:
		return "unknown"
	}
}

// runner runs hyprctl with args and returns its stdout.
type runner func(args ...string) (string, error)

// hyprctlTimeout bounds one hyprctl call, so a stuck compositor socket cannot
// keep the overlay from opening.
const hyprctlTimeout = 2 * time.Second

// execHyprctl is the real runner.
func execHyprctl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), hyprctlTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "hyprctl", args...).Output()
	return string(out), err
}

// hyprland talks to the compositor through hyprctl. The zero value is not
// usable; use newHyprland. A nil *hyprland means "not running under Hyprland";
// its methods then do nothing and report an error or "not found".
type hyprland struct {
	title string // identifies one window in a resident process
	run   runner
	debug func(format string, args ...any)

	mu   sync.Mutex
	mode dispatchMode
}

// newHyprland returns a client, or nil when not running under Hyprland.
func newHyprland(debug bool) *hyprland {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return nil
	}
	if _, err := exec.LookPath("hyprctl"); err != nil {
		return nil
	}
	h := &hyprland{run: execHyprctl, debug: func(string, ...any) {}}
	if debug {
		h.debug = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "pricerth/ui: "+format+"\n", args...)
		}
	}
	return h
}

// addressSelector selects a window by its hyprctl address ("0x55d..."). It is
// exact, unlike "title:pricerth" (a regex that would also match e.g. a terminal
// whose title contains the project path) or the class (shared by every open
// overlay).
func addressSelector(addr string) string {
	if !strings.HasPrefix(addr, "0x") {
		addr = "0x" + addr
	}
	return "address:" + addr
}

// luaString quotes s as a Lua string literal.
func luaString(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`)
	return `"` + r.Replace(s) + `"`
}

// moveArgs builds the hyprctl arguments that move the window selected by sel to
// the global layout position x,y.
func moveArgs(mode dispatchMode, sel string, x, y int) []string {
	if mode == modeLegacy {
		return []string{"dispatch", "movewindowpixel", fmt.Sprintf("exact %d %d,%s", x, y, sel)}
	}
	return []string{"dispatch", fmt.Sprintf("hl.dsp.window.move({ window = %s, x = %d, y = %d })", luaString(sel), x, y)}
}

// focusArgs builds the hyprctl arguments that focus the window selected by sel.
func focusArgs(mode dispatchMode, sel string) []string {
	if mode == modeLegacy {
		return []string{"dispatch", "focuswindow", sel}
	}
	return []string{"dispatch", fmt.Sprintf("hl.dsp.focus({ window = %s })", luaString(sel))}
}

// dispatchOK reports whether hyprctl accepted a dispatch.
func dispatchOK(out string) bool { return strings.TrimSpace(out) == "ok" }

// dispatch runs the command built for the known mode, or, while the mode is
// unknown, tries the Lua form and then the legacy form and remembers the first
// one hyprctl accepts.
func (h *hyprland) dispatch(build func(dispatchMode) []string) error {
	if h == nil {
		return errors.New("not running under Hyprland")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	modes := []dispatchMode{h.mode}
	if h.mode == modeUnknown {
		modes = []dispatchMode{modeLua, modeLegacy}
	}
	var last error
	for _, m := range modes {
		args := build(m)
		out, err := h.run(args...)
		h.debug("hyprctl %q -> %q (err %v)", args, strings.TrimSpace(out), err)
		if err == nil && dispatchOK(out) {
			if h.mode != m {
				h.debug("dispatch mode: %s", m)
			}
			h.mode = m
			return nil
		}
		msg := strings.TrimSpace(out)
		if msg == "" && err != nil {
			msg = err.Error()
		}
		last = fmt.Errorf("hyprctl %s: %s", strings.Join(args, " "), firstLine(msg))
	}
	return last
}

// moveWindow moves the window selected by sel to the global position x,y.
func (h *hyprland) moveWindow(sel string, x, y int) error {
	return h.dispatch(func(m dispatchMode) []string { return moveArgs(m, sel, x, y) })
}

// focusWindow focuses the window selected by sel.
func (h *hyprland) focusWindow(sel string) error {
	return h.dispatch(func(m dispatchMode) []string { return focusArgs(m, sel) })
}

// cursorPos returns the cursor position in global layout coordinates.
func (h *hyprland) cursorPos() (x, y int, err error) {
	if h == nil {
		return 0, 0, errors.New("not running under Hyprland")
	}
	out, err := h.run("-j", "cursorpos")
	if err != nil {
		return 0, 0, err
	}
	return parseCursorPos(out)
}

// parseCursorPos parses `hyprctl -j cursorpos` ({"x":1,"y":2}) or the plain
// `hyprctl cursorpos` form ("1, 2").
func parseCursorPos(out string) (int, int, error) {
	var p struct {
		X *float64 `json:"x"`
		Y *float64 `json:"y"`
	}
	if err := json.Unmarshal([]byte(out), &p); err == nil && p.X != nil && p.Y != nil {
		return int(*p.X), int(*p.Y), nil
	}
	parts := strings.Split(strings.TrimSpace(out), ",")
	if len(parts) == 2 {
		x, errX := strconv.Atoi(strings.TrimSpace(parts[0]))
		y, errY := strconv.Atoi(strings.TrimSpace(parts[1]))
		if errX == nil && errY == nil {
			return x, y, nil
		}
	}
	return 0, 0, fmt.Errorf("unexpected cursorpos output %q", firstLine(out))
}

// monitors returns the active monitors.
func (h *hyprland) monitors() ([]monitor, error) {
	if h == nil {
		return nil, errors.New("not running under Hyprland")
	}
	out, err := h.run("-j", "monitors")
	if err != nil {
		return nil, err
	}
	return parseMonitors(out)
}

// clientWindow is the part of `hyprctl -j clients` the overlay needs.
type clientWindow struct {
	Address string `json:"address"`
	Mapped  bool   `json:"mapped"`
	Hidden  bool   `json:"hidden"`
	At      [2]int `json:"at"`
	Size    [2]int `json:"size"`
	PID     int    `json:"pid"`
	Class   string `json:"class"`
	Title   string `json:"title"`
}

// findClient returns the mapped window owned by pid in `hyprctl -j clients` output.
func findClient(out string, pid int) (clientWindow, bool) {
	return findWindow(out, pid, "")
}

func findWindow(out string, pid int, title string) (clientWindow, bool) {
	var cs []clientWindow
	if err := json.Unmarshal([]byte(out), &cs); err != nil {
		return clientWindow{}, false
	}
	for _, c := range cs {
		if c.PID == pid && (title == "" || title == c.Title) && c.Mapped && !c.Hidden {
			return c, true
		}
	}
	return clientWindow{}, false
}

// client returns the mapped window owned by pid.
func (h *hyprland) client(pid int) (clientWindow, bool) {
	if h == nil {
		return clientWindow{}, false
	}
	out, err := h.run("-j", "clients")
	if err != nil {
		return clientWindow{}, false
	}
	return findWindow(out, pid, h.title)
}

// waitForWindow polls the client list until the window owned by pid is mapped.
func (h *hyprland) waitForWindow(pid int, timeout time.Duration) (clientWindow, bool) {
	if h == nil {
		return clientWindow{}, false
	}
	deadline := time.Now().Add(timeout)
	for {
		if c, ok := h.client(pid); ok {
			return c, true
		}
		if time.Now().After(deadline) {
			return clientWindow{}, false
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// ---- geometry ----

// rect is an axis-aligned rectangle in global layout coordinates.
type rect struct{ X, Y, W, H int }

func (r rect) contains(x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

// distance2 is the squared distance from (x,y) to the nearest point of r.
func (r rect) distance2(x, y int) int {
	dx, dy := 0, 0
	switch {
	case x < r.X:
		dx = r.X - x
	case x >= r.X+r.W:
		dx = x - (r.X + r.W - 1)
	}
	switch {
	case y < r.Y:
		dy = r.Y - y
	case y >= r.Y+r.H:
		dy = y - (r.Y + r.H - 1)
	}
	return dx*dx + dy*dy
}

// monitor is the part of `hyprctl -j monitors` the overlay needs.
type monitor struct {
	Name      string  `json:"name"`
	X         int     `json:"x"`
	Y         int     `json:"y"`
	Width     int     `json:"width"`  // physical pixels
	Height    int     `json:"height"` // physical pixels
	Scale     float64 `json:"scale"`
	Transform int     `json:"transform"`
	Reserved  []int   `json:"reserved"` // left, top, right, bottom (logical px)
	Disabled  bool    `json:"disabled"`
}

// parseMonitors parses `hyprctl -j monitors`.
func parseMonitors(out string) ([]monitor, error) {
	var ms []monitor
	if err := json.Unmarshal([]byte(out), &ms); err != nil {
		return nil, fmt.Errorf("parse monitors: %w", err)
	}
	var active []monitor
	for _, m := range ms {
		if !m.Disabled && m.Width > 0 && m.Height > 0 {
			active = append(active, m)
		}
	}
	return active, nil
}

// bounds is the monitor's area in global layout (logical) coordinates.
func (m monitor) bounds() rect {
	scale := m.Scale
	if scale <= 0 {
		scale = 1
	}
	w := int(float64(m.Width)/scale + 0.5)
	h := int(float64(m.Height)/scale + 0.5)
	if m.Transform%2 == 1 { // 90° / 270° (also flipped): width and height swap
		w, h = h, w
	}
	return rect{X: m.X, Y: m.Y, W: w, H: h}
}

// usable is bounds minus the space reserved by bars.
func (m monitor) usable() rect {
	r := m.bounds()
	if len(m.Reserved) == 4 {
		l, t, rr, b := m.Reserved[0], m.Reserved[1], m.Reserved[2], m.Reserved[3]
		if l+rr < r.W && t+b < r.H {
			r = rect{X: r.X + l, Y: r.Y + t, W: r.W - l - rr, H: r.H - t - b}
		}
	}
	return r
}

// monitorFor returns the usable area of the monitor containing (x,y), or of the
// nearest monitor when none contains it.
func monitorFor(ms []monitor, x, y int) (rect, bool) {
	best, bestD := -1, 0
	for i, m := range ms {
		b := m.bounds()
		if b.contains(x, y) {
			return m.usable(), true
		}
		if d := b.distance2(x, y); best < 0 || d < bestD {
			best, bestD = i, d
		}
	}
	if best < 0 {
		return rect{}, false
	}
	return ms[best].usable(), true
}

// screenMargin keeps the overlay off the very edge of the monitor.
const screenMargin = 6

// clampInto moves a w×h window at (x,y) so that it lies inside area (with
// margin), preferring the top-left edge when the window is larger than area.
func clampInto(x, y, w, h int, area rect, margin int) (int, int) {
	minX, minY := area.X+margin, area.Y+margin
	maxX, maxY := area.X+area.W-margin-w, area.Y+area.H-margin-h
	if x > maxX {
		x = maxX
	}
	if y > maxY {
		y = maxY
	}
	if x < minX {
		x = minX
	}
	if y < minY {
		y = minY
	}
	return x, y
}

// placeAtCursor positions a w×h window with its top-left corner at the cursor;
// when that would leave the monitor it flips to the other side of the cursor
// (like a tooltip) and then clamps to the monitor.
func placeAtCursor(cx, cy, w, h int, area rect, margin int) (int, int) {
	x, y := cx, cy
	if x+w > area.X+area.W-margin {
		x = cx - w
	}
	if y+h > area.Y+area.H-margin {
		y = cy - h
	}
	return clampInto(x, y, w, h, area, margin)
}

// placement computes where the overlay goes.
type placement struct {
	fixed    bool // Options.Position == "fixed"
	anchorX  int  // cursor or fixed position
	anchorY  int
	area     rect // usable monitor area around the anchor
	haveArea bool
}

// target returns the window position for a w×h window.
func (p placement) target(w, h int) (int, int) {
	if !p.haveArea {
		return p.anchorX, p.anchorY
	}
	if p.fixed {
		return clampInto(p.anchorX, p.anchorY, w, h, p.area, screenMargin)
	}
	return placeAtCursor(p.anchorX, p.anchorY, w, h, p.area, screenMargin)
}

// stickyTarget is where a w×h window goes once it has been placed: it keeps
// its current top-left (curX,curY) and is only clamped into the monitor, so
// growing never re-flips it around the cursor.
func (p placement) stickyTarget(curX, curY, w, h int) (int, int) {
	if !p.haveArea {
		return curX, curY
	}
	return clampInto(curX, curY, w, h, p.area, screenMargin)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}
