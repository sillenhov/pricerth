//go:build !windows

package ui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/deskenv"
)

// X11 integration for desktops other than Hyprland (GNOME, KDE, ...).
//
// A Wayland client cannot place its own window, and GNOME offers no protocol
// for it, so outside Hyprland the overlay runs on GTK's X11 backend (through
// XWayland, like the game) and is positioned with xdotool, the way an X11
// tooltip would be. Monitors come from xrandr.

// windowManager is what the overlay needs from the compositor: the cursor,
// the monitors, and finding, moving and focusing its own window. *hyprland
// and *x11wm implement it. setTitle names the one window to look for when a
// resident process has several open.
type windowManager interface {
	setTitle(title string)
	cursorPos() (x, y int, err error)
	monitors() ([]monitor, error)
	client(pid int) (clientWindow, bool)
	waitForWindow(pid int, timeout time.Duration) (clientWindow, bool)
	selector(c clientWindow) string
	moveWindow(sel string, x, y int) error
	focusWindow(sel string) error
}

// selector selects c by its Hyprland address.
func (h *hyprland) selector(c clientWindow) string { return addressSelector(c.Address) }

func (h *hyprland) setTitle(title string) { h.title = title }

// newWindowManager returns the window manager integration for this session,
// or nil when the overlay cannot be positioned. Outside Hyprland it switches
// GTK to its X11 backend (unless GDK_BACKEND is set), so it must run before
// GTK opens the display.
func newWindowManager(debug bool) windowManager {
	if h := newHyprland(debug); h != nil {
		return h
	}
	if !deskenv.X11() {
		return nil
	}
	deskenv.PrepareGTK()
	if x := newX11WM(os.Getenv, debug); x != nil {
		return x
	}
	return nil
}

// xdotoolTimeout bounds one xdotool or xrandr call.
const xdotoolTimeout = 2 * time.Second

// execTool runs name with args and returns its stdout.
func execTool(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), xdotoolTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).Output()
	return string(out), err
}

// x11wm talks to the X server (XWayland under GNOME) through xdotool and
// xrandr. A nil *x11wm does nothing and reports errors.
type x11wm struct {
	title string // identifies one window in a resident process ("" = any)
	run   func(name string, args ...string) (string, error)
	debug func(format string, args ...any)
}

// newX11WM returns the X11 integration, or nil without an X display, when
// GDK_BACKEND asks for something other than X11, or without xdotool.
func newX11WM(getenv func(string) string, debug bool) *x11wm {
	if getenv("DISPLAY") == "" {
		return nil
	}
	if b := getenv("GDK_BACKEND"); b != "" && b != "x11" {
		return nil
	}
	if _, err := exec.LookPath("xdotool"); err != nil {
		return nil
	}
	x := &x11wm{run: execTool, debug: func(string, ...any) {}}
	if debug {
		x.debug = func(format string, args ...any) {
			fmt.Fprintf(os.Stderr, "pricerth/ui: "+format+"\n", args...)
		}
	}
	return x
}

// parseShellVars parses xdotool's --shell output (KEY=value lines).
func parseShellVars(out string) map[string]int {
	vars := map[string]int{}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(v); err == nil {
			vars[k] = n
		}
	}
	return vars
}

func (x *x11wm) cursorPos() (int, int, error) {
	if x == nil {
		return 0, 0, errors.New("no X11 display")
	}
	out, err := x.run("xdotool", "getmouselocation", "--shell")
	if err != nil {
		return 0, 0, err
	}
	v := parseShellVars(out)
	cx, okX := v["X"]
	cy, okY := v["Y"]
	if !okX || !okY {
		return 0, 0, fmt.Errorf("unexpected getmouselocation output %q", firstLine(out))
	}
	return cx, cy, nil
}

// xrandrMonitor matches a connected, active output in `xrandr --query`:
// "DP-3 connected primary 2560x1440+1920+0 (normal ...". The size is already
// rotated, so Transform stays 0.
var xrandrMonitor = regexp.MustCompile(`^(\S+) connected (?:primary )?(\d+)x(\d+)\+(-?\d+)\+(-?\d+)`)

// parseXrandr parses `xrandr --query` into monitors (scale 1: X11 coordinates
// are the global layout).
func parseXrandr(out string) []monitor {
	var ms []monitor
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		m := xrandrMonitor.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		w, _ := strconv.Atoi(m[2])
		h, _ := strconv.Atoi(m[3])
		px, _ := strconv.Atoi(m[4])
		py, _ := strconv.Atoi(m[5])
		if w > 0 && h > 0 {
			ms = append(ms, monitor{Name: m[1], X: px, Y: py, Width: w, Height: h, Scale: 1})
		}
	}
	return ms
}

func (x *x11wm) monitors() ([]monitor, error) {
	if x == nil {
		return nil, errors.New("no X11 display")
	}
	out, err := x.run("xrandr", "--query")
	if err != nil {
		return nil, err
	}
	ms := parseXrandr(out)
	if len(ms) == 0 {
		return nil, fmt.Errorf("no connected monitors in xrandr output")
	}
	return ms, nil
}

func (x *x11wm) setTitle(title string) {
	if x != nil {
		x.title = title
	}
}

// client returns the visible window owned by pid (with the title set by
// setTitle, when there is one). Address holds the X11 window id.
func (x *x11wm) client(pid int) (clientWindow, bool) {
	if x == nil {
		return clientWindow{}, false
	}
	out, err := x.run("xdotool", "search", "--onlyvisible", "--pid", strconv.Itoa(pid))
	if err != nil {
		return clientWindow{}, false
	}
	for _, id := range strings.Fields(out) {
		if _, err := strconv.ParseUint(id, 10, 64); err != nil {
			continue
		}
		g, err := x.run("xdotool", "getwindowgeometry", "--shell", id)
		if err != nil {
			continue
		}
		v := parseShellVars(g)
		w, h := v["WIDTH"], v["HEIGHT"]
		if w <= 1 || h <= 1 {
			continue // GTK's hidden leader window
		}
		var name string
		if x.title != "" {
			if name, err = x.run("xdotool", "getwindowname", id); err != nil || strings.TrimSpace(name) != x.title {
				continue
			}
		}
		return clientWindow{
			Address: id, Mapped: true, PID: pid, Title: strings.TrimSpace(name),
			At: [2]int{v["X"], v["Y"]}, Size: [2]int{w, h},
		}, true
	}
	return clientWindow{}, false
}

func (x *x11wm) waitForWindow(pid int, timeout time.Duration) (clientWindow, bool) {
	if x == nil {
		return clientWindow{}, false
	}
	deadline := time.Now().Add(timeout)
	for {
		if c, ok := x.client(pid); ok {
			return c, true
		}
		if time.Now().After(deadline) {
			return clientWindow{}, false
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// selector is the X11 window id.
func (x *x11wm) selector(c clientWindow) string { return c.Address }

func (x *x11wm) moveWindow(sel string, px, py int) error {
	if x == nil {
		return errors.New("no X11 display")
	}
	_, err := x.run("xdotool", "windowmove", sel, strconv.Itoa(px), strconv.Itoa(py))
	x.debug("xdotool windowmove %s %d %d (err %v)", sel, px, py, err)
	return err
}

// focusWindow raises the window above the (fullscreen) game, keeps it there
// and gives it keyboard focus, so Esc reaches it.
func (x *x11wm) focusWindow(sel string) error {
	if x == nil {
		return errors.New("no X11 display")
	}
	if _, err := x.run("xdotool", "windowstate", "--add", "ABOVE", sel); err != nil {
		x.debug("xdotool windowstate ABOVE: %v", err)
	}
	_, err := x.run("xdotool", "windowactivate", sel)
	x.debug("xdotool windowactivate %s (err %v)", sel, err)
	if err != nil {
		_, err = x.run("xdotool", "windowfocus", sel)
	}
	return err
}

// activeWindowX11 is the focused X11 window's class and title. A window of
// this process reports appID as its class, like the overlay does under
// Hyprland, so callers can tell their own windows from other applications.
func activeWindowX11(timeout time.Duration) (clientWindow, error) {
	run := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		out, err := exec.CommandContext(ctx, "xdotool", args...).Output()
		return strings.TrimSpace(string(out)), err
	}
	return activeX11(run, os.Getpid())
}

func activeX11(run func(args ...string) (string, error), self int) (clientWindow, error) {
	var w clientWindow
	id, err := run("getactivewindow")
	if err != nil || id == "" {
		// No focused X11 window: a Wayland application has focus.
		return w, nil
	}
	if pid, err := run("getwindowpid", id); err == nil {
		w.PID, _ = strconv.Atoi(pid)
	}
	if w.PID == self {
		w.Class = appID
	} else {
		w.Class, _ = run("getwindowclassname", id)
	}
	w.Title, _ = run("getwindowname", id)
	w.Address = id
	return w, nil
}
