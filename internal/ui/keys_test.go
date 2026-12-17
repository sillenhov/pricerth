//go:build !windows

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
		{gdk.KEY_i, keyDetails, ""}, {gdk.KEY_I, keyDetails, ""},
		{gdk.KEY_F2, keyPin, ""}, {gdk.KEY_f, keyFilters, ""}, {gdk.KEY_F, keyFilters, ""},
		{gdk.KEY_s, keyCrafts, ""}, {gdk.KEY_S, keyCrafts, ""},
		{gdk.KEY_Escape, keyClose, ""}, {gdk.KEY_q, keyClose, ""}, {gdk.KEY_Q, keyClose, ""},
		{gdk.KEY_o, keyTradeSite, ""}, {gdk.KEY_O, keyTradeSite, ""},
		{gdk.KEY_Return, keyNone, ""}, {gdk.KEY_KP_Enter, keyNone, ""}, {gdk.KEY_space, keyNone, ""}, {gdk.KEY_x, keyNone, ""},
	}
	for _, tt := range tests {
		if cmd, unit := keyAction(tt.key, 0); cmd != tt.cmd || unit != tt.unit {
			t.Errorf("keyAction(%#x) = %v,%q want %v,%q", tt.key, cmd, unit, tt.cmd, tt.unit)
		}
	}
}

func TestPanelForKey(t *testing.T) {
	tests := map[keyCommand]panelKind{keyListings: panelListings, keyDetails: panelDetails, keyCrafts: panelCrafts, keyFilters: panelFilters, keyPin: panelNone, keyClose: panelNone}
	for cmd, want := range tests {
		if got := panelFor(cmd); got != want {
			t.Errorf("panelFor(%v) = %v, want %v", cmd, got, want)
		}
	}
}

// A key pressed with Ctrl, Alt or Super held is not a command (the next check's Ctrl+C is not
// "c"); Shift and Caps Lock are.
func TestKeyModifiers(t *testing.T) {
	tests := []struct {
		key   uint
		state gdk.ModifierType
		cmd   keyCommand
	}{
		{gdk.KEY_c, gdk.ControlMask, keyNone},
		{gdk.KEY_C, gdk.ControlMask | gdk.ShiftMask, keyNone},
		{gdk.KEY_q, gdk.AltMask, keyNone},
		{gdk.KEY_Escape, gdk.SuperMask, keyNone},
		{gdk.KEY_e, gdk.MetaMask, keyNone},
		{gdk.KEY_F2, gdk.ControlMask, keyNone},
		{gdk.KEY_f, gdk.SuperMask, keyNone},
		{gdk.KEY_d, gdk.HyperMask, keyNone},
		{gdk.KEY_Q, gdk.ShiftMask, keyClose},
		{gdk.KEY_c, gdk.LockMask, keyUnit},
		{gdk.KEY_l, 0, keyListings},
	}
	for _, tt := range tests {
		if cmd, _ := keyAction(tt.key, tt.state); cmd != tt.cmd {
			t.Errorf("keyAction(%#x, %#x) = %v, want %v", tt.key, tt.state, cmd, tt.cmd)
		}
	}
}
