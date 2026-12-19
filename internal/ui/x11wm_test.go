//go:build !windows

package ui

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseXrandr(t *testing.T) {
	out := `Screen 0: minimum 16 x 16, current 4480 x 1440, maximum 32767 x 32767
HDMI-1 connected 1920x1080+0+0 (normal left inverted right x axis y axis) 530mm x 300mm
   1920x1080     59.96*+
DP-3 connected primary 2560x1440+1920+0 (normal left inverted right x axis y axis) 600mm x 340mm
DP-4 disconnected (normal left inverted right x axis y axis)
DP-5 connected (normal left inverted right x axis y axis)
`
	got := parseXrandr(out)
	want := []monitor{
		{Name: "HDMI-1", X: 0, Y: 0, Width: 1920, Height: 1080, Scale: 1},
		{Name: "DP-3", X: 1920, Y: 0, Width: 2560, Height: 1440, Scale: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseXrandr = %+v, want %+v", got, want)
	}
	if a, ok := monitorFor(got, 2000, 500); !ok || a != (rect{1920, 0, 2560, 1440}) {
		t.Fatalf("monitorFor = %+v %v", a, ok)
	}
}

func TestParseShellVars(t *testing.T) {
	v := parseShellVars("X=2100\nY=-5\nSCREEN=0\nWINDOW=1234\njunk\n")
	if v["X"] != 2100 || v["Y"] != -5 || v["WINDOW"] != 1234 || len(v) != 4 {
		t.Fatalf("parseShellVars = %v", v)
	}
}

func TestX11WMClientSkipsLeaderWindow(t *testing.T) {
	x := &x11wm{debug: func(string, ...any) {}, run: func(name string, args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "search --onlyvisible --pid 42":
			return "111\n222\n", nil
		case "getwindowgeometry --shell 111":
			return "WINDOW=111\nX=0\nY=0\nWIDTH=1\nHEIGHT=1\n", nil
		case "getwindowgeometry --shell 222":
			return "WINDOW=222\nX=300\nY=400\nWIDTH=360\nHEIGHT=120\n", nil
		}
		t.Fatalf("unexpected %s %v", name, args)
		return "", nil
	}}
	c, ok := x.client(42)
	if !ok || c.Address != "222" || c.At != [2]int{300, 400} || c.Size != [2]int{360, 120} {
		t.Fatalf("client = %+v %v", c, ok)
	}
	if x.selector(c) != "222" {
		t.Fatalf("selector = %q", x.selector(c))
	}
}

func TestNewX11WMNeedsX11(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if newX11WM(env(map[string]string{}), false) != nil {
		t.Fatal("no DISPLAY: want nil")
	}
	if newX11WM(env(map[string]string{"DISPLAY": ":0", "GDK_BACKEND": "broadway"}), false) != nil {
		t.Fatal("broadway: want nil")
	}
}

func TestX11WMClientMatchesTitle(t *testing.T) {
	x := &x11wm{title: "Pricerth · 2", debug: func(string, ...any) {}, run: func(name string, args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "search --onlyvisible --pid 42":
			return "111\n222\n", nil
		case "getwindowgeometry --shell 111", "getwindowgeometry --shell 222":
			return "X=10\nY=20\nWIDTH=300\nHEIGHT=100\n", nil
		case "getwindowname 111":
			return "Pricerth · 1\n", nil
		case "getwindowname 222":
			return "Pricerth · 2\n", nil
		}
		t.Fatalf("unexpected %s %v", name, args)
		return "", nil
	}}
	c, ok := x.client(42)
	if !ok || c.Address != "222" || c.Title != "Pricerth · 2" {
		t.Fatalf("client = %+v %v, want window 222", c, ok)
	}
}

func TestActiveX11(t *testing.T) {
	answers := map[string]string{
		"getactivewindow":       "77",
		"getwindowpid 77":       "500",
		"getwindowclassname 77": "steam_app_2694490",
		"getwindowname 77":      "Path of Exile 2",
	}
	run := func(args ...string) (string, error) { return answers[strings.Join(args, " ")], nil }
	w, err := activeX11(run, 1)
	if err != nil || !gameFocused(w.Class, w.Title) {
		t.Fatalf("game window: %+v %v", w, err)
	}
	w, _ = activeX11(run, 500)
	if w.Class != appID {
		t.Fatalf("own window class = %q, want %q", w.Class, appID)
	}
	none := func(args ...string) (string, error) { return "", nil }
	if w, err := activeX11(none, 1); err != nil || w.Class != "" {
		t.Fatalf("no X11 focus: %+v %v", w, err)
	}
}
