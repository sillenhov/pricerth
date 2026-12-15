package ui

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"pricerth/internal/price"
)

// keyCommand is what an overlay key press asks for.
type keyCommand int

const (
	keyNone keyCommand = iota
	keyClose
	keyTradeSite
	keyUnit
	keyListings
)

// keyAction maps a key press to a command; unit is set for keyUnit.
func keyAction(keyval uint) (cmd keyCommand, unit price.Unit) {
	switch keyval {
	case gdk.KEY_Escape, gdk.KEY_q:
		return keyClose, ""
	case gdk.KEY_o, gdk.KEY_O: // not Enter: that is PoE2's chat key
		return keyTradeSite, ""
	case gdk.KEY_e, gdk.KEY_E:
		return keyUnit, price.UnitExalted
	case gdk.KEY_c, gdk.KEY_C:
		return keyUnit, price.UnitChaos
	case gdk.KEY_d, gdk.KEY_D:
		return keyUnit, price.UnitDivine
	case gdk.KEY_l, gdk.KEY_L:
		return keyListings, ""
	}
	return keyNone, ""
}
