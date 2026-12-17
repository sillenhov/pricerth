package main

import (
	"fmt"
	"strconv"
	"strings"

	"pricerth/config"
)

type shortcut struct {
	label    string
	mods, vk uintptr
}

func listenerShortcut(args []string) (shortcut, error) {
	if len(args) == 2 {
		return parseShortcut(args[1])
	}
	cfg, err := config.Load()
	if err != nil {
		return shortcut{}, fmt.Errorf("read %s: %w", config.Path(), err)
	}
	key, err := parseShortcut(cfg.UI.WindowsHotkey)
	if err != nil {
		return shortcut{}, fmt.Errorf("ui.windows_hotkey in %s: %w", config.Path(), err)
	}
	return key, nil
}

// RegisterHotKey captures the combination system-wide, including while
// typing elsewhere. Require Ctrl or Alt for letters and digits.
func parseShortcut(raw string) (shortcut, error) {
	const alt, ctrl, shift = 1, 2, 4
	if strings.TrimSpace(raw) == "" {
		raw = "Ctrl+Shift+F"
	}
	invalid := func() (shortcut, error) {
		return shortcut{}, fmt.Errorf("invalid shortcut %q. Try Ctrl+Shift+P or Alt+F8", raw)
	}
	parts := strings.Split(strings.ToUpper(raw), "+")
	var mods uintptr
	for _, s := range parts[:len(parts)-1] {
		var mod uintptr
		switch strings.TrimSpace(s) {
		case "ALT":
			mod = alt
		case "CTRL", "CONTROL":
			mod = ctrl
		case "SHIFT":
			mod = shift
		default:
			return invalid()
		}
		if mods&mod != 0 {
			return invalid()
		}
		mods |= mod
	}
	k := strings.TrimSpace(parts[len(parts)-1])
	var vk uintptr
	switch {
	case len(k) == 1 && (k[0] >= 'A' && k[0] <= 'Z' || k[0] >= '0' && k[0] <= '9'):
		if mods&(ctrl|alt) == 0 {
			return invalid()
		}
		vk = uintptr(k[0])
	case strings.HasPrefix(k, "F"):
		n, err := strconv.Atoi(k[1:])
		if err != nil || n < 1 || n > 11 || strconv.Itoa(n) != k[1:] {
			return invalid()
		}
		if mods == 0 && (n == 2 || n == 3) {
			return shortcut{}, fmt.Errorf("%s is an overlay control. Add a modifier such as Ctrl", k)
		}
		vk = 0x70 + uintptr(n-1) // VK_F1 through VK_F11
	default:
		return invalid()
	}
	// The listener sends the advanced copy shortcut after activation.
	if mods == ctrl|alt && vk == 'C' {
		return shortcut{}, fmt.Errorf("Ctrl+Alt+C is used to copy the hovered item. Choose another shortcut")
	}
	var label string
	for _, m := range []struct {
		bit  uintptr
		text string
	}{{ctrl, "Ctrl+"}, {alt, "Alt+"}, {shift, "Shift+"}} {
		if mods&m.bit != 0 {
			label += m.text
		}
	}
	return shortcut{label + k, mods, vk}, nil
}
