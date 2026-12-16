//go:build !windows

package main

const (
	platformName  = "Hyprland"
	platformGuide = "  Hover an item and press your hotkey (e.g. Super+F) to copy and price it."
	setupDoc      = "README.md"
)

func platformCommand([]string) (int, bool) { return 0, false }
