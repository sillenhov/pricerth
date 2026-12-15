package ui

import (
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"pricerth/internal/price"
)

func TestKeyAction(t *testing.T) {
	tests := []struct {
		key  uint
		cmd  keyCommand
		unit price.Unit
	}{
		{gdk.KEY_e, keyUnit, price.UnitExalted}, {gdk.KEY_E, keyUnit, price.UnitExalted},
		{gdk.KEY_c, keyUnit, price.UnitChaos}, {gdk.KEY_C, keyUnit, price.UnitChaos},
		{gdk.KEY_d, keyUnit, price.UnitDivine}, {gdk.KEY_D, keyUnit, price.UnitDivine},
		{gdk.KEY_l, keyListings, ""}, {gdk.KEY_L, keyListings, ""},
		{gdk.KEY_Escape, keyClose, ""}, {gdk.KEY_q, keyClose, ""},
		{gdk.KEY_o, keyTradeSite, ""}, {gdk.KEY_O, keyTradeSite, ""},
		{gdk.KEY_Return, keyNone, ""}, {gdk.KEY_x, keyNone, ""},
	}
	for _, tt := range tests {
		if cmd, unit := keyAction(tt.key); cmd != tt.cmd || unit != tt.unit {
			t.Errorf("keyAction(%#x) = %v,%q want %v,%q", tt.key, cmd, unit, tt.cmd, tt.unit)
		}
	}
}
