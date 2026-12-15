package ui

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestMoveArgs(t *testing.T) {
	sel := addressSelector("0x55d0c0ffee")
	tests := []struct {
		mode dispatchMode
		want []string
	}{
		{modeLua, []string{"dispatch", `hl.dsp.window.move({ window = "address:0x55d0c0ffee", x = 5000, y = -20 })`}},
		{modeUnknown, []string{"dispatch", `hl.dsp.window.move({ window = "address:0x55d0c0ffee", x = 5000, y = -20 })`}},
		{modeLegacy, []string{"dispatch", "movewindowpixel", "exact 5000 -20,address:0x55d0c0ffee"}},
	}
	for _, tt := range tests {
		if got := moveArgs(tt.mode, sel, 5000, -20); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("moveArgs(%s) = %q, want %q", tt.mode, got, tt.want)
		}
	}
}

func TestFocusArgs(t *testing.T) {
	sel := addressSelector("55d0c0ffee") // prefix added
	if got, want := focusArgs(modeLua, sel), []string{"dispatch", `hl.dsp.focus({ window = "address:0x55d0c0ffee" })`}; !reflect.DeepEqual(got, want) {
		t.Errorf("lua focus = %q, want %q", got, want)
	}
	if got, want := focusArgs(modeLegacy, sel), []string{"dispatch", "focuswindow", "address:0x55d0c0ffee"}; !reflect.DeepEqual(got, want) {
		t.Errorf("legacy focus = %q, want %q", got, want)
	}
}

func TestLuaString(t *testing.T) {
	tests := map[string]string{
		`title:pricerth`:  `"title:pricerth"`,
		`class:^(a\.b)$`:  `"class:^(a\\.b)$"`,
		`say "hi"` + "\n": `"say \"hi\"\n"`,
	}
	for in, want := range tests {
		if got := luaString(in); got != want {
			t.Errorf("luaString(%q) = %s, want %s", in, got, want)
		}
	}
}

// fakeHyprctl records calls and answers from a table.
type fakeHyprctl struct {
	calls   [][]string
	answers func(args []string) (string, error)
}

func (f *fakeHyprctl) run(args ...string) (string, error) {
	f.calls = append(f.calls, args)
	return f.answers(args)
}

func newFake(answers func(args []string) (string, error)) (*hyprland, *fakeHyprctl) {
	f := &fakeHyprctl{answers: answers}
	return &hyprland{run: f.run, debug: func(string, ...any) {}}, f
}

func TestDispatchDetectsLua(t *testing.T) {
	h, f := newFake(func(args []string) (string, error) {
		if strings.HasPrefix(args[1], "hl.dsp.") {
			return "ok\n", nil
		}
		return "error", errors.New("exit status 7")
	})
	if err := h.moveWindow("address:0x1", 10, 20); err != nil {
		t.Fatal(err)
	}
	if h.mode != modeLua {
		t.Fatalf("mode = %s, want lua", h.mode)
	}
	if err := h.focusWindow("address:0x1"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 {
		t.Fatalf("calls = %q, want one move + one focus (no retries)", f.calls)
	}
}

func TestDispatchFallsBackToLegacy(t *testing.T) {
	// Hyprland < 0.57 (or a hyprlang config) rejects the Lua form.
	h, f := newFake(func(args []string) (string, error) {
		if strings.HasPrefix(args[1], "hl.dsp.") {
			return "Invalid dispatcher", nil
		}
		return "ok", nil
	})
	if err := h.moveWindow("address:0x1", 10, 20); err != nil {
		t.Fatal(err)
	}
	if h.mode != modeLegacy {
		t.Fatalf("mode = %s, want legacy", h.mode)
	}
	want := [][]string{
		{"dispatch", `hl.dsp.window.move({ window = "address:0x1", x = 10, y = 20 })`},
		{"dispatch", "movewindowpixel", "exact 10 20,address:0x1"},
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls = %q, want %q", f.calls, want)
	}
	f.calls = nil
	if err := h.focusWindow("address:0x1"); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"dispatch", "focuswindow", "address:0x1"}}; !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("focus calls = %q, want %q", f.calls, want)
	}
}

func TestDispatchBothFail(t *testing.T) {
	h, _ := newFake(func(args []string) (string, error) {
		return "error: 3 [string \"return hl.dispatch(movewindowpixel exact 100 ...\"]:1: ')' expected near 'exact'\n\n → Note: ...", errors.New("exit status 7")
	})
	err := h.moveWindow("address:0x1", 1, 2)
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), "Note") || !strings.Contains(err.Error(), "movewindowpixel") {
		t.Errorf("error should name the last command and keep only the first output line: %v", err)
	}
	if h.mode != modeUnknown {
		t.Errorf("mode = %s, want unknown after failures", h.mode)
	}
}

func TestNilHyprlandIsNoop(t *testing.T) {
	var h *hyprland
	if err := h.moveWindow("x", 1, 2); err == nil {
		t.Error("want error from nil hyprland")
	}
	if _, _, err := h.cursorPos(); err == nil {
		t.Error("want error from nil hyprland")
	}
	if _, ok := h.client(1); ok {
		t.Error("nil hyprland found a client")
	}
}

func TestParseCursorPos(t *testing.T) {
	tests := []struct {
		in         string
		x, y       int
		wantErrStr string
	}{
		{"{\n    \"x\": 5499,\n    \"y\": 508\n}\n", 5499, 508, ""},
		{`{"x": 12.7, "y": -3}`, 12, -3, ""},
		{"5499, 508\n", 5499, 508, ""},
		{"error", 0, 0, "unexpected"},
		{`{"foo": 1}`, 0, 0, "unexpected"},
	}
	for _, tt := range tests {
		x, y, err := parseCursorPos(tt.in)
		if tt.wantErrStr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErrStr) {
				t.Errorf("parseCursorPos(%q) err = %v, want %q", tt.in, err, tt.wantErrStr)
			}
			continue
		}
		if err != nil || x != tt.x || y != tt.y {
			t.Errorf("parseCursorPos(%q) = %d,%d,%v want %d,%d", tt.in, x, y, err, tt.x, tt.y)
		}
	}
}

// monitorsJSON mirrors `hyprctl -j monitors` on the user's setup (DP-1 left,
// DP-3 ultrawide right with a 43 px bar) plus a scaled, rotated third monitor.
const monitorsJSON = `[
 {"id":0,"name":"DP-1","x":0,"y":0,"width":2560,"height":1440,"scale":1.00,"transform":0,"reserved":[0,0,0,0],"disabled":false},
 {"id":1,"name":"DP-3","x":2560,"y":0,"width":3440,"height":1440,"scale":1.00,"transform":0,"reserved":[0,43,0,0],"disabled":false},
 {"id":2,"name":"HDMI-A-1","x":6000,"y":0,"width":3840,"height":2160,"scale":2.00,"transform":1,"reserved":[0,0,0,0],"disabled":false},
 {"id":3,"name":"OFF","x":0,"y":2000,"width":1920,"height":1080,"scale":1,"transform":0,"reserved":[0,0,0,0],"disabled":true}
]`

func TestParseMonitors(t *testing.T) {
	ms, err := parseMonitors(monitorsJSON)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 {
		t.Fatalf("got %d monitors, want 3 (disabled one dropped)", len(ms))
	}
	if got, want := ms[1].usable(), (rect{X: 2560, Y: 43, W: 3440, H: 1397}); got != want {
		t.Errorf("DP-3 usable = %+v, want %+v", got, want)
	}
	// 3840x2160 at scale 2 rotated 90°: 1080 wide, 1920 tall in layout coordinates.
	if got, want := ms[2].bounds(), (rect{X: 6000, Y: 0, W: 1080, H: 1920}); got != want {
		t.Errorf("HDMI bounds = %+v, want %+v", got, want)
	}
	if _, err := parseMonitors("nope"); err == nil {
		t.Error("want error for bad JSON")
	}
}

func TestMonitorFor(t *testing.T) {
	ms, _ := parseMonitors(monitorsJSON)
	tests := []struct {
		name string
		x, y int
		want string
	}{
		{"inside DP-1", 300, 300, "DP-1"},
		{"inside DP-3", 5499, 508, "DP-3"},
		{"left edge of DP-3", 2560, 0, "DP-3"},
		{"below DP-1 picks nearest", 100, 1600, "DP-1"},
		{"right of everything picks nearest", 9000, 100, "HDMI-A-1"},
	}
	byName := map[string]rect{}
	for _, m := range ms {
		byName[m.Name] = m.usable()
	}
	for _, tt := range tests {
		got, ok := monitorFor(ms, tt.x, tt.y)
		if !ok || got != byName[tt.want] {
			t.Errorf("%s: monitorFor(%d,%d) = %+v, want %s %+v", tt.name, tt.x, tt.y, got, tt.want, byName[tt.want])
		}
	}
	if _, ok := monitorFor(nil, 1, 1); ok {
		t.Error("monitorFor(nil) should report no monitor")
	}
}

func TestPlacement(t *testing.T) {
	dp3 := rect{X: 2560, Y: 43, W: 3440, H: 1397} // usable area, bottom = 1440, right = 6000
	const w, h = 360, 310
	tests := []struct {
		name         string
		p            placement
		wantX, wantY int
	}{
		{"cursor in the open", placement{anchorX: 4000, anchorY: 500, area: dp3, haveArea: true}, 4000, 500},
		{"cursor near right edge flips left", placement{anchorX: 5900, anchorY: 500, area: dp3, haveArea: true}, 5900 - w, 500},
		{"cursor near bottom flips up", placement{anchorX: 4000, anchorY: 1400, area: dp3, haveArea: true}, 4000, 1400 - h},
		{"cursor in bottom-right corner", placement{anchorX: 5990, anchorY: 1430, area: dp3, haveArea: true}, 5990 - w, 1430 - h},
		{"cursor under the bar is pushed below it", placement{anchorX: 4000, anchorY: 10, area: dp3, haveArea: true}, 4000, 43 + screenMargin},
		{"cursor at left edge", placement{anchorX: 2560, anchorY: 500, area: dp3, haveArea: true}, 2560 + screenMargin, 500},
		{"fixed is clamped, not flipped", placement{fixed: true, anchorX: 5900, anchorY: 1350, area: dp3, haveArea: true}, 6000 - screenMargin - w, 1440 - screenMargin - h},
		{"fixed inside stays", placement{fixed: true, anchorX: 300, anchorY: 300, area: rect{0, 0, 2560, 1440}, haveArea: true}, 300, 300},
		{"no monitor info: anchor as is", placement{anchorX: 7, anchorY: 9}, 7, 9},
	}
	for _, tt := range tests {
		x, y := tt.p.target(w, h)
		if x != tt.wantX || y != tt.wantY {
			t.Errorf("%s: target = %d,%d, want %d,%d", tt.name, x, y, tt.wantX, tt.wantY)
		}
	}
}

func TestClampIntoWindowLargerThanArea(t *testing.T) {
	area := rect{X: 0, Y: 0, W: 300, H: 200}
	x, y := clampInto(50, 50, 400, 300, area, 6)
	if x != 6 || y != 6 {
		t.Errorf("oversized window = %d,%d, want top-left 6,6", x, y)
	}
}

const clientsJSON = `[
 {"address":"0x5555aaaa","mapped":true,"hidden":false,"at":[2566,49],"size":[2328,1385],"class":"steam_app_2694490","title":"Path of Exile 2","pid":111},
 {"address":"0x5555bbbb","mapped":false,"hidden":false,"at":[0,0],"size":[0,0],"class":"com.pricerth.overlay","title":"pricerth","pid":222},
 {"address":"0x5555cccc","mapped":true,"hidden":false,"at":[5000,800],"size":[348,310],"class":"com.pricerth.overlay","title":"pricerth","pid":333}
]`

func TestFindClient(t *testing.T) {
	c, ok := findClient(clientsJSON, 333)
	if !ok || c.Address != "0x5555cccc" || c.At != [2]int{5000, 800} || c.Size != [2]int{348, 310} {
		t.Errorf("findClient(333) = %+v, %v", c, ok)
	}
	if _, ok := findClient(clientsJSON, 222); ok {
		t.Error("unmapped window must not be returned")
	}
	if _, ok := findClient(clientsJSON, 999); ok {
		t.Error("unknown pid found")
	}
	if _, ok := findClient("garbage", 333); ok {
		t.Error("bad JSON found a client")
	}
}

func TestSafeURL(t *testing.T) {
	tests := map[string]bool{
		"https://www.pathofexile.com/trade2/search/poe2/Conquerors%20of%20Wraeclast/abc": true,
		"http://example.com":     false,
		"file:///etc/passwd":     false,
		"--help":                 false,
		"":                       false,
		"https://x.y/a b":        false,
		"https://x.y/\n--option": false,
	}
	for u, want := range tests {
		if got := safeURL(u); got != want {
			t.Errorf("safeURL(%q) = %v, want %v", u, got, want)
		}
	}
}
