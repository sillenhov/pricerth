//go:build !windows

package ui

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"pricerth/internal/price"
)

// chordMods are the modifiers that make a key press a shortcut, not an
// overlay command: the next check's Ctrl+C must not read as C (chaos).
// Shift and Caps Lock do not count (Q and q both close).
const chordMods = gdk.ControlMask | gdk.AltMask | gdk.SuperMask | gdk.MetaMask | gdk.HyperMask

// keyAction maps a key press, with the modifiers held, to a command; unit
// is set for keyUnit. A press with Ctrl, Alt or Super held is keyNone.
func keyAction(keyval uint, state gdk.ModifierType) (cmd keyCommand, unit price.Unit) {
	if state&chordMods != 0 {
		return keyNone, ""
	}
	if keyval == gdk.KEY_F2 {
		return keyPin, ""
	}
	if keyval == gdk.KEY_Escape {
		keyval = 27
	}
	return ordinaryKey(keyval)
}
