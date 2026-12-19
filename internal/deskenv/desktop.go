//go:build !windows

// Package deskenv decides how pricerth talks to the Linux desktop.
//
// Under Hyprland pricerth uses Hyprland's own interfaces (hyprctl, its global
// shortcuts protocol) and Wayland data control for the clipboard. GNOME, KDE
// and most other desktops offer neither, but they run an X server
// (XWayland) and the game runs on it under Proton. There pricerth uses X11
// tools instead: xdotool to send Ctrl+C and to place its windows, and xsel
// for the clipboard. That needs no root daemon and no compositor protocol.
package deskenv

import (
	"os"
	"os/exec"
	"strings"
)

// Override is the environment variable that forces a backend: "x11" or
// "wayland" (the Hyprland/Wayland path).
const Override = "PRICERTH_DESKTOP"

// X11 reports whether to use the X11 tools for the clipboard, the keyboard and
// window placement.
func X11() bool { return x11(os.Getenv, found) }

func found(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// x11 is X11 with the environment and PATH lookups injected (faked in tests):
// not under Hyprland, an X display is available and xdotool and xsel are
// installed. Override wins when set to x11 or wayland.
func x11(getenv func(string) string, found func(string) bool) bool {
	switch strings.ToLower(strings.TrimSpace(getenv(Override))) {
	case "x11":
		return true
	case "wayland":
		return false
	}
	if getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" || getenv("DISPLAY") == "" {
		return false
	}
	return found("xdotool") && found("xsel")
}

// PrepareGTK switches GTK to its X11 backend when X11 is in use and
// GDK_BACKEND is not already set. A Wayland client cannot place its own
// windows outside Hyprland, an X11 client can. Call it before GTK opens the
// display.
func PrepareGTK() {
	if X11() && os.Getenv("GDK_BACKEND") == "" {
		os.Setenv("GDK_BACKEND", "x11")
	}
}
