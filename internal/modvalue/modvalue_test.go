package modvalue

import (
	"strings"
	"testing"
)

func TestRoleBuiltins(t *testing.T) {
	r := Default()
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Quivers", "+1 to Level of all Projectile Skills", Key},
		{"Wands", "+3 to Level of all Cold Spell Skills", Key},
		{"Staves", "+2 to Level of all Minion Skills", Key},
		{"Staves", "+1 to Level of all Skills", Key},
		{"Staves", "+1 to Level of allSkills", Normal},
		{"Boots", "30% increased Movement Speed", Key},
		{"boots", "30% increased Movement Speed", Key},
		{"Gloves", "30% increased Movement Speed", Normal},
		{"Rings", "+30 to Dexterity", Normal},
		{"Rings", "+30 to Level of all", Normal},
		{"Helmets", "25% increased Light Radius", Trash},
		{"Helmets", "+10% increased Light Radius", Trash},
		{"Helmets", "Gain 5 Life per enemy killed", Trash},
		{"Helmets", "Gain 3 Mana per enemy killed", Trash},
		{"Helmets", "+12 to Stun Threshold", Trash},
		{"Helmets", "15% increased Stun Threshold", Trash},
		{"Helmets", "15% reduced Attribute Requirements", Trash},
		{"Helmets", "15% increased Attribute Requirements", Trash},
		{"Gloves", "5 to 9 Physical Thorns damage", Trash},
		{"Helmets", "+120 to maximum Life", Normal},
		{"Helmets", "", Normal},
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}
	var nilRules *Rules
	if nilRules.Role("Boots", "30% increased Movement Speed") != Key {
		t.Error("nil rules do not behave as Default")
	}
	if Default().OpenSlotValue != DefaultOpenSlotValue {
		t.Errorf("open slot value = %v", Default().OpenSlotValue)
	}
}

func TestNewOverrides(t *testing.T) {
	r, warn := New(
		[]string{"#% increased Spirit", "Rings: +# to maximum Life"},
		[]string{"#% increased Elemental Ailment Threshold"},
		[]string{"Gain # Life per enemy killed", "#% increased Light Radius"},
		0.8)
	if len(warn) != 0 {
		t.Fatalf("warnings = %v", warn)
	}
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Helmets", "20% increased Spirit", Key},
		{"Rings", "+50 to maximum Life", Key},
		{"Helmets", "+50 to maximum Life", Normal},
		{"Helmets", "20% increased Elemental Ailment Threshold", Trash},
		{"Helmets", "Gain 5 Life per enemy killed", Normal}, // built-in trash overridden
		{"Helmets", "25% increased Light Radius", Normal},
		{"Helmets", "Gain 3 Mana per enemy killed", Trash}, // other built-ins stay
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}
	if r.OpenSlotValue != 0.8 {
		t.Errorf("open slot value = %v", r.OpenSlotValue)
	}

	r, warn = New([]string{"", "  ", "Boots: "}, []string{"*"}, nil, -1)
	if len(warn) != 5 {
		t.Errorf("warnings = %q, want 5", warn)
	}
	for _, w := range warn {
		if !strings.Contains(w, "mods") {
			t.Errorf("warning %q does not name the mods config", w)
		}
	}
	if r.OpenSlotValue != DefaultOpenSlotValue || r.Role("Boots", "30% increased Movement Speed") != Key {
		t.Errorf("invalid input changed the defaults: %+v", r)
	}
}

func TestMaxAffixes(t *testing.T) {
	for _, c := range []struct {
		class, rarity string
		p, s          int
		ok            bool
	}{
		{"Boots", "Rare", 3, 3, true},
		{"Rings", "Magic", 1, 1, true},
		{"Jewels", "Rare", 2, 2, true},
		{"Boots", "Unique", 0, 0, false},
		{"Boots", "Normal", 0, 0, false},
		{"Waystones", "Rare", 0, 0, false},
		{"", "Rare", 0, 0, false},
	} {
		p, s, ok := MaxAffixes(c.class, c.rarity)
		if p != c.p || s != c.s || ok != c.ok {
			t.Errorf("MaxAffixes(%q, %q) = %d, %d, %v", c.class, c.rarity, p, s, ok)
		}
	}
}
