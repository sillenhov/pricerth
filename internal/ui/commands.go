package ui

import (
	"strings"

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
	keyDetails
	keyCrafts // the craft advisor; does nothing unless Crafts is offered
	keyTargets
	keyFilters
	keyPin
	keyCraftFirst
	keyCraftLast = keyCraftFirst + 4
)

func ordinaryKey(keyval uint) (keyCommand, price.Unit) {
	if keyval >= '1' && keyval <= '5' {
		return keyCraftFirst + keyCommand(keyval-'1'), ""
	}
	switch keyval {
	case 27, 'q', 'Q':
		return keyClose, ""
	case 'o', 'O': // not Enter: that is PoE2's chat key
		return keyTradeSite, ""
	case 'e', 'E':
		return keyUnit, price.UnitExalted
	case 'c', 'C':
		return keyUnit, price.UnitChaos
	case 'd', 'D':
		return keyUnit, price.UnitDivine
	case 'l', 'L':
		return keyListings, ""
	case 'i', 'I':
		return keyDetails, ""
	case 'p', 'P':
		return keyTargets, ""
	case 'f', 'F':
		return keyFilters, ""
	case 's', 'S':
		return keyCrafts, ""
	}
	return keyNone, ""
}

// safeURL reports whether the system browser can open the trade link.
func safeURL(u string) bool {
	return strings.HasPrefix(u, "https://") && !strings.ContainsAny(u, " \n\r\t")
}
