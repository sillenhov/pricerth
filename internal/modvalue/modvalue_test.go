package modvalue

import (
	"math"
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
		{"Rings", "+30 to Dexterity", Minor}, // built-in minor since spec 7.3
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
	// Calibrated on 345 re-fetched listings (estimator spec 8): 0.3.
	if DefaultOpenSlotValue != 0.3 || Default().OpenSlotValue != DefaultOpenSlotValue {
		t.Errorf("open slot value = %v (default %v)", Default().OpenSlotValue, DefaultOpenSlotValue)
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

func TestValuableRole(t *testing.T) {
	r := Default()
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Rings", "14% increased Rarity of Items found", Valuable},
		{"Amulets", "+30 to Spirit", Valuable},
		{"Rings", "+30 to maximum Life", Normal},
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}
	if Valuable.Weight() != 1.5 || ValuableWeight != 1.5 {
		t.Errorf("valuable weight = %v", Valuable.Weight())
	}
	if Valuable.String() != "valuable" {
		t.Errorf("valuable string = %q", Valuable.String())
	}
	if ValuableTierBonus != 2 {
		t.Errorf("tier bonus = %d", ValuableTierBonus)
	}
}

// Precedence among the user's lists: normal > key > trash > valuable >
// minor; any user pattern beats a built-in one.
func TestValuablePrecedence(t *testing.T) {
	r, warn := NewFromLists(Lists{
		Key:      []string{"# to maximum Mana", "# to Spirit"},
		Valuable: []string{"# to maximum Mana", "#% increased Light Radius", "# to Strength"},
		Normal:   []string{"#% increased Rarity of Items found", "# to Strength"},
	})
	if len(warn) != 0 {
		t.Fatalf("warnings = %v", warn)
	}
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Rings", "+50 to maximum Mana", Key},                    // key and valuable
		{"Amulets", "+30 to Spirit", Key},                        // user key beats built-in valuable
		{"Helmets", "20% increased Light Radius", Valuable},      // valuable and built-in trash
		{"Rings", "14% increased Rarity of Items found", Normal}, // normal beats built-in valuable
		{"Rings", "+20 to Strength", Normal},                     // user normal beats user valuable
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}
}

func TestNewFromLists(t *testing.T) {
	r, warn := NewFromLists(Lists{Valuable: []string{"# to maximum Life"}})
	if len(warn) != 0 {
		t.Fatalf("warnings = %v", warn)
	}
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Helmets", "+120 to maximum Life", Valuable},
		{"Rings", "14% increased Rarity of Items found", Valuable}, // built-ins kept
		{"Boots", "30% increased Movement Speed", Key},
		{"Helmets", "20% increased Light Radius", Trash},
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}
	if r.OpenSlotValue != DefaultOpenSlotValue {
		t.Errorf("open slot value = %v", r.OpenSlotValue)
	}

	_, warn = NewFromLists(Lists{Valuable: []string{"Rings:"}})
	if want := `config: mods.valuable: ignoring invalid pattern "Rings:"`; len(warn) != 1 || warn[0] != want {
		t.Errorf("warnings = %q, want %q", warn, want)
	}

	// New is NewFromLists without valuable patterns.
	r, _ = New([]string{"# to maximum Life"}, nil, nil, 0.7)
	if r.Role("Helmets", "+120 to maximum Life") != Key || r.OpenSlotValue != 0.7 || r.Role("Amulets", "+30 to Spirit") != Valuable {
		t.Errorf("New: %+v", r)
	}
}

// Spec 7.1: defences and physical damage at 20 % quality.
func TestQualityNorm(t *testing.T) {
	for _, c := range []struct {
		v    float64
		q    int
		want float64
	}{
		{612, 0, 734.4},
		{695, 17, 695 * 120.0 / 117},
		{1090, 5, 1090 * 120.0 / 105},
		{714, 20, 714},
		{700, 28, 700},
	} {
		if got := QualityNorm(c.v, c.q); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("QualityNorm(%v, %d) = %v, want %v", c.v, c.q, got, c.want)
		}
	}
	if got := QualityNorm(695, 17); math.Abs(got-712.82) > 0.01 {
		t.Errorf("QualityNorm(695, 17) = %v, want 712.82…", got)
	}
	if got := QualityNorm(1090, 5); math.Abs(got-1245.71) > 0.01 {
		t.Errorf("QualityNorm(1090, 5) = %v, want 1245.71…", got)
	}
}

// Spec 7.3: the minor role, its built-in patterns and its precedence.
func TestMinorRole(t *testing.T) {
	if Minor.String() != "minor" || Minor.Weight() != 0.5 || MinorWeight != 0.5 {
		t.Errorf("minor = %q weight %v", Minor.String(), Minor.Weight())
	}
	r := Default()
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		// One real line per built-in minor pattern.
		{"Rings", "+420 to Accuracy Rating", Minor},
		{"Bows", "+420 to Accuracy Rating", Minor},
		{"Amulets", "32.6 Life Regeneration per second", Minor},
		{"Two Hand Maces", "Leeches 9.37% of Physical Damage as Life", Minor},
		{"Gloves", "Leech 6.5% of Physical Attack Damage as Mana", Minor},
		{"Bows", "Grants 5 Life per Enemy Hit", Minor},
		{"Quivers", "Gain 4 Mana per Enemy Hit with Attacks", Minor},
		{"Body Armours", "58% reduced Duration of Bleeding on You", Minor},
		{"Body Armours", "47% reduced Poison Duration on you", Minor},
		{"Boots", "40% reduced Ignite Duration on you", Minor},
		{"Boots", "40% reduced Freeze Duration on you", Minor},
		{"Boots", "40% reduced Chill Duration on you", Minor},
		{"Boots", "40% reduced Shock duration on you", Minor},
		{"Rings", "+31 to Strength", Minor},
		{"Rings", "+25 to Dexterity", Minor},
		{"Helmets", "+28 to Intelligence", Minor},
		{"Sceptres", "Companions have 18% increased Attack Speed", Minor},
		{"Belts", "20% increased Flask Life Recovery rate", Minor},
		{"Belts", "Flasks gain 0.17 charges per Second", Minor},
		{"Belts", "20% reduced Flask Charges used", Minor},
		{"Belts", "27% increased Charm Charges gained", Minor},
		{"Belts", "15% reduced Charm Charges used", Minor},
		{"Body Armours", "16% of Damage taken Recouped as Life", Minor},
		{"Wands", "Recover 3% of maximum Mana on Kill", Minor},
		{"Two Hand Maces", "Causes 40% increased Stun Buildup", Minor},
		{"Rings", "+128 to Evasion Rating", Minor},
		{"Amulets", "+128 to Evasion Rating", Minor},
		{"Belts", "+150 to Armour", Minor},
		{"Belts", "+150 to Evasion Rating", Minor},
		{"Amulets", "23% increased Mana Regeneration Rate", Minor},
		// Class-limited: a body armour's evasion and armour are normal.
		{"Body Armours", "+128 to Evasion Rating", Normal},
		{"Body Armours", "+150 to Armour", Normal},
		// The new built-in valuable patterns.
		{"Wands", "Gain 28% of Damage as Extra Fire Damage", Valuable},
		{"Staves", "Gain 15% of Damage as Extra Chaos Damage", Valuable},
		{"Sceptres", "35% increased Spirit", Valuable},
		// Unchanged.
		{"Rings", "+80 to maximum Life", Normal},
		{"Helmets", "20% increased Light Radius", Trash},
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}

	// Precedence: the user's lists beat the built-in ones; within the user's
	// lists normal > key > trash > valuable > minor.
	r, warn := NewFromLists(Lists{
		Key:      []string{"# to Dexterity"},
		Valuable: []string{"# to maximum Mana", "# to Strength"},
		Minor:    []string{"# to maximum Mana", "#% increased Light Radius", "#% increased Rarity of Items found", "# to maximum Life", "# to Dexterity"},
		Normal:   []string{"# to Intelligence", "# to maximum Life"},
	})
	if len(warn) != 0 {
		t.Fatalf("warnings = %v", warn)
	}
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Rings", "+50 to maximum Mana", Valuable},              // valuable and minor
		{"Rings", "+31 to Strength", Valuable},                  // user valuable beats built-in minor
		{"Rings", "+25 to Dexterity", Key},                      // key beats minor
		{"Helmets", "+28 to Intelligence", Normal},              // normal beats built-in minor
		{"Rings", "+80 to maximum Life", Normal},                // user normal beats user minor
		{"Helmets", "20% increased Light Radius", Minor},        // minor beats built-in trash
		{"Rings", "14% increased Rarity of Items found", Minor}, // user minor beats built-in valuable
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}

	_, warn = NewFromLists(Lists{Minor: []string{"Rings:"}})
	if want := `config: mods.minor: ignoring invalid pattern "Rings:"`; len(warn) != 1 || warn[0] != want {
		t.Errorf("warnings = %q, want %q", warn, want)
	}
}

// A pattern from the user's lists beats a built-in one; within the user's
// lists normal > key > trash > valuable > minor, within the built-in ones key
// > trash > valuable > minor.
func TestUserListsBeatBuiltins(t *testing.T) {
	r, warn := NewFromLists(Lists{
		Key:      []string{"# to maximum Mana", "# to Accuracy Rating"},
		Trash:    []string{"# to Strength", "#% increased Rarity of Items found", "# to maximum Mana", "# to Intelligence"},
		Valuable: []string{"# to Intelligence", "# to Dexterity"},
		Minor:    []string{"# to Dexterity", "#% to Fire Resistance"},
		Normal:   []string{"Boots: #% increased Movement Speed", "#% to Fire Resistance", "# to Accuracy Rating"},
	})
	if len(warn) != 0 {
		t.Fatalf("warnings = %v", warn)
	}
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Rings", "+31 to Strength", Trash},                     // user trash beats built-in minor
		{"Rings", "14% increased Rarity of Items found", Trash}, // user trash beats built-in valuable
		{"Boots", "30% increased Movement Speed", Normal},       // user normal beats built-in key
		{"Rings", "+50 to maximum Mana", Key},                   // user key and trash
		{"Rings", "+28 to Intelligence", Trash},                 // user trash and valuable
		{"Rings", "+25 to Dexterity", Valuable},                 // user valuable and minor
		{"Rings", "+30% to Fire Resistance", Normal},            // user minor and normal
		{"Rings", "+100 to Accuracy Rating", Normal},            // user key and normal
		{"Helmets", "20% increased Light Radius", Trash},        // built-ins the user's lists do not name
		{"Amulets", "+30 to Spirit", Valuable},
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}

	// mods.normal carves an exception out of a wider key pattern.
	r, _ = NewFromLists(Lists{Key: []string{"#% to * Resistance"}, Normal: []string{"#% to Chaos Resistance"}})
	if got := r.Role("Rings", "+13% to Chaos Resistance"); got != Normal {
		t.Errorf("chaos resistance = %v, want normal", got)
	}
	if got := r.Role("Rings", "+30% to Cold Resistance"); got != Key {
		t.Errorf("cold resistance = %v, want key", got)
	}
}

// Without user lists every built-in pattern keeps the role of its own list:
// no built-in text matches a built-in pattern of another role, so their order
// does not matter.
func TestBuiltinsKeepTheirRole(t *testing.T) {
	for _, l := range []struct {
		role     Role
		patterns []string
	}{{Key, builtinKey}, {Valuable, builtinValuable}, {Minor, builtinMinor}, {Trash, builtinTrash}} {
		for _, s := range l.patterns {
			p, ok := parsePattern(s)
			if !ok {
				t.Fatalf("bad built-in pattern %q", s)
			}
			class := "Rings"
			if len(p.classes) > 0 && !p.not {
				class = p.classes[0]
			}
			text := strings.ReplaceAll(strings.ReplaceAll(p.text, "#", "12"), "*", "fire")
			for _, r := range []*Rules{Default(), mustRules(t, Lists{})} {
				if got := r.Role(class, text); got != l.role {
					t.Errorf("Role(%q, %q) = %v, want %v (pattern %q)", class, text, got, l.role, s)
				}
			}
		}
	}
}

func mustRules(t *testing.T, l Lists) *Rules {
	t.Helper()
	r, warn := NewFromLists(l)
	if len(warn) != 0 {
		t.Fatalf("warnings = %v", warn)
	}
	return r
}

// The built-in flask and charm patterns are minor on other items (belts): on
// a flask or charm they are the item's own mods, normal.
func TestFlaskAndCharmPatternsNotOnFlasks(t *testing.T) {
	r := Default()
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Life Flasks", "25% reduced Flask Charges used", Normal},
		{"Mana Flasks", "25% reduced Flask Charges used", Normal},
		{"Belts", "25% reduced Flask Charges used", Minor},
		{"Life Flasks", "20% increased Flask Effect Duration", Normal},
		{"Mana Flasks", "Flasks gain 0.17 charges per Second", Normal},
		{"Belts", "Flasks gain 0.17 charges per Second", Minor},
		{"Charms", "15% reduced Charm Charges used", Normal},
		{"Charms", "27% increased Charm Charges gained", Normal},
		{"Belts", "15% reduced Charm Charges used", Minor},
		{"Charms", "25% reduced Flask Charges used", Minor},      // a flask pattern on a charm
		{"Life Flasks", "15% reduced Charm Charges used", Minor}, // a charm pattern on a flask
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}
}

// A class prefix may name several classes ("Rings, Amulets: ") and, with
// "!", the classes a pattern does not apply to ("!Rings, Amulets: ").
func TestPatternClassLists(t *testing.T) {
	r, warn := NewFromLists(Lists{
		Trash: []string{"!Rings, Amulets: # to maximum Mana"},
		Key:   []string{"Rings, Amulets: # to Spirit"},
	})
	if len(warn) != 0 {
		t.Fatalf("warnings = %v", warn)
	}
	for _, c := range []struct {
		class, text string
		want        Role
	}{
		{"Rings", "+50 to maximum Mana", Normal},
		{"Amulets", "+50 to maximum Mana", Normal},
		{"Helmets", "+50 to maximum Mana", Trash},
		{"Rings", "+30 to Spirit", Key},
		{"Amulets", "+30 to Spirit", Key},
		{"Sceptres", "+30 to Spirit", Valuable},
	} {
		if got := r.Role(c.class, c.text); got != c.want {
			t.Errorf("Role(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}
	if _, warn = NewFromLists(Lists{Trash: []string{"!: # to maximum Mana", " , : # to Spirit"}}); len(warn) != 2 {
		t.Errorf("warnings = %q, want 2", warn)
	}
}

// The tier factors of estimator spec 8.2: T1 1.0 … T7 0.25, T8 and worse
// 0.15, an unknown tier (0) 0.4.
func TestTierFactor(t *testing.T) {
	want := map[int]float64{0: 0.4, -1: 0.4, 1: 1.0, 2: 0.85, 3: 0.7, 4: 0.55, 5: 0.45, 6: 0.35, 7: 0.25, 8: 0.15, 12: 0.15}
	for tier, f := range want {
		if got := TierFactor(tier); got != f {
			t.Errorf("TierFactor(%d) = %v, want %v", tier, got, f)
		}
	}
}
