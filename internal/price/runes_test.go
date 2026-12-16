package price

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

// weaponPoolItem parses testdata/weapon_pools/<name>.txt, the item of a
// recorded weapon pool.
func weaponPoolItem(t *testing.T, name string) *parser.Item {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "weapon_pools", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	it, err := parser.Parse(string(b))
	if err != nil || it == nil {
		t.Fatalf("%s: %v", name, err)
	}
	return it
}

const weaverName = "warstaff_650__03_Maelstr_m_Weaver"

// weaverRuneEffects are the Maelström Weaver's socketed rune effects that
// feed no property and no pseudo total; its fourth rune line ("Adds 1 to 30
// Lightning Damage") feeds its DPS.
var weaverRuneEffects = []string{
	"50% increased Attack Damage against Rare or Unique Enemies",
	"Bonded: +1 to Level of all Attack Skills",
	"Bonded: 30% increased Magnitude of Shock you inflict",
}

// withoutRuneLines is it without its rune lines of the given texts.
func withoutRuneLines(it *parser.Item, texts []string) *parser.Item {
	c := *it
	c.Mods = slices.DeleteFunc(slices.Clone(it.Mods), func(m parser.Mod) bool {
		return m.Type == parser.ModRune && slices.Contains(texts, m.Text)
	})
	return &c
}

// A socketed rune effect outside the properties and the pseudo totals is ignored. The Weaver's
// three effects get the trash role in its summary and add no value unit; its rune line that adds
// damage stays a normal line inside the DPS.
func TestRuneEffectsIgnored(t *testing.T) {
	it := weaponPoolItem(t, weaverName)
	rules := modvalue.Default()
	s := mineSummaryWith(it, templateMatcher{}, rules)
	seen := 0
	for _, m := range s.Mods {
		if m.Domain != string(parser.ModRune) {
			continue
		}
		switch {
		case m.Text == "Adds 1 to 30 Lightning Damage":
			if m.Role != modvalue.Normal || !m.InProps {
				t.Errorf("%q: role %v, in props %v; want normal, in props", m.Text, m.Role, m.InProps)
			}
		case slices.Contains(weaverRuneEffects, m.Text):
			seen++
			if m.Role != modvalue.Trash {
				t.Errorf("%q: role %v, want trash (ignored)", m.Text, m.Role)
			}
		default:
			t.Errorf("unexpected rune line %q", m.Text)
		}
	}
	if seen != len(weaverRuneEffects) {
		t.Fatalf("%d rune effects in the summary, want %d", seen, len(weaverRuneEffects))
	}
	p := profileOf(s, it.Class)
	for key, kv := range p {
		if slices.Contains(weaverRuneEffects, kv.Label) {
			t.Errorf("value key %s (%q, %.2f units) from a rune effect", key, kv.Label, kv.Units)
		}
	}
	bare := mineSummaryWith(withoutRuneLines(it, weaverRuneEffects), templateMatcher{}, rules)
	if got, want := p.units(), profileOf(bare, it.Class).units(); math.Abs(got-want) > 1e-12 {
		t.Errorf("profile %.4f units, without the rune effects %.4f: they must add none", got, want)
	}
}

// A rule that makes a rune effect a key does not make it one: the line is
// ignored whatever its role would be.
func TestRuneEffectNeverAKey(t *testing.T) {
	it := weaponPoolItem(t, weaverName)
	text := "Bonded: +1 to Level of all Attack Skills"
	rules, warnings := modvalue.NewFromLists(modvalue.Lists{Key: []string{"Quarterstaves: Bonded: +# to Level of all Attack Skills"}, OpenSlotValue: modvalue.DefaultOpenSlotValue})
	if len(warnings) > 0 {
		t.Fatal(warnings)
	}
	if got := rules.Role(it.Class, text); got != modvalue.Key {
		t.Fatalf("the rules give %q role %v, want key (the test's premise)", text, got)
	}
	s := mineSummaryWith(it, templateMatcher{}, rules)
	for _, m := range s.Mods {
		if m.Text == text && m.Role != modvalue.Trash {
			t.Errorf("%q: role %v, want trash", m.Text, m.Role)
		}
	}
	bare := mineSummaryWith(withoutRuneLines(it, weaverRuneEffects), templateMatcher{}, rules)
	if got, want := profileOf(s, it.Class).units(), profileOf(bare, it.Class).units(); math.Abs(got-want) > 1e-12 {
		t.Errorf("profile %.4f units, without the rune effects %.4f", got, want)
	}
}

// On armour: rune lines in a property (the local defence) or in a pseudo
// total (a resistance, Strength) stay as they are; the others, "Bonded:"
// lines included, are ignored.
func TestRuneEffectsArmour(t *testing.T) {
	rune := func(text string) ItemMod {
		return ItemMod{Text: text, Domain: string(parser.ModRune), StatID: "rune." + text, Value: numbersIn(text)[0]}
	}
	s := armourWith([]ItemProp{{"Armour", 500}, {"Evasion Rating", 400}, {"Energy Shield", 100}}, "+80 to maximum Life")
	s.Mods = append(s.Mods,
		rune("36% increased Armour, Evasion and Energy Shield"),
		rune("+18% to Cold Resistance"),
		rune("+12 to Strength"),
		rune("15% of Damage is taken from Mana before Life"),
		rune("Bonded: +40 to maximum Life"),
	)
	markLines(s, "Body Armours")
	want := map[string]modvalue.Role{
		"36% increased Armour, Evasion and Energy Shield": modvalue.Normal,
		"+18% to Cold Resistance":                         modvalue.Normal,
		"+12 to Strength":                                 modvalue.Normal,
		"15% of Damage is taken from Mana before Life":    modvalue.Trash,
		"Bonded: +40 to maximum Life":                     modvalue.Trash,
	}
	for _, m := range s.Mods {
		if r, ok := want[m.Text]; ok && m.Role != r {
			t.Errorf("%q: role %v, want %v", m.Text, m.Role, r)
		}
	}
	p := profileOf(s, "Body Armours")
	for _, kv := range p {
		if kv.Label == "15% of Damage is taken from Mana before Life" || kv.Label == "Bonded: +40 to maximum Life" {
			t.Errorf("value key %q from an ignored rune effect", kv.Label)
		}
	}
	if kv, ok := p["eleres"]; !ok || kv.Amount != 18 {
		t.Errorf("elemental resistance key %+v, want the rune's 18 in it", kv)
	}
}

// A comparison does not count an ignored rune effect: a listing without the
// Weaver's three effects is the same item (no missing row, no deficit), and
// so is one with them against the item without.
func TestRuneEffectsNotCompared(t *testing.T) {
	it := weaponPoolItem(t, weaverName)
	rules := modvalue.Default()
	mine := mineSummaryWith(it, templateMatcher{}, rules)
	bare := mineSummaryWith(withoutRuneLines(it, weaverRuneEffects), templateMatcher{}, rules)
	bare.OpenSlotValue = 0
	c := compareIn(it.Class, mine, bare)
	if c.Missing != 0 || c.Extra != 0 || c.Worse != 0 || c.Better != 0 || c.Deficit != 0 || c.Surplus != 0 {
		t.Errorf("against the item without its rune effects: better %d worse %d missing %d extra %d, deficit %.3f surplus %.3f; want none",
			c.Better, c.Worse, c.Missing, c.Extra, c.Deficit, c.Surplus)
	}
	mineBare := mineSummaryWith(withoutRuneLines(it, weaverRuneEffects), templateMatcher{}, rules)
	theirs := mineSummaryWith(it, templateMatcher{}, rules)
	theirs.OpenSlotValue = 0
	c = compareIn(it.Class, mineBare, theirs)
	if c.Missing != 0 || c.Extra != 0 || c.Deficit != 0 || c.Surplus != 0 {
		t.Errorf("a listing with the rune effects: missing %d extra %d, deficit %.3f surplus %.3f; want none", c.Missing, c.Extra, c.Deficit, c.Surplus)
	}
	bareTheirs := mineSummaryWith(withoutRuneLines(it, weaverRuneEffects), templateMatcher{}, rules)
	bareTheirs.OpenSlotValue = 0
	if base := compareIn(it.Class, mineBare, bareTheirs).Trash; c.Trash != base+len(weaverRuneEffects) {
		t.Errorf("trash rows %d, want the item's %d and the %d rune effects", c.Trash, base, len(weaverRuneEffects))
	}
}

// Revaluer.Value: the item without one of its rune effects is worth what the
// item is.
func TestRuneEffectsRevalue(t *testing.T) {
	it := weaponPoolItem(t, weaverName)
	rv := handRevaluer(t, it)
	v0 := rv.Value(it)
	if v0.Unpriced != "" || v0.Divine <= 0 {
		t.Fatalf("V0 %+v", v0)
	}
	for _, text := range weaverRuneEffects {
		v := rv.Value(withoutRuneLines(it, []string{text}))
		if v.Unpriced != "" || math.Abs(v.Divine-v0.Divine) > 1e-9*v0.Divine {
			t.Errorf("without %q: %+v, want V0 %.6g", text, v, v0.Divine)
		}
	}
}

// snapshotStats is the stat index of the 1.0 stats snapshot.
func snapshotStats(t *testing.T) *stats.Index {
	t.Helper()
	ix, err := stats.LoadFile(filepath.Join("..", "gamedata", "testdata", "stats.json"))
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

// The user's item's lines are matched as the trade site files them on its item class. The
// Weaver's "+44 to Accuracy Rating" is the weapon's local accuracy (the stat every listing of
// its pool carries), not the global one: matched without the class, every listing lacked it
// (−0.5) and had another accuracy of its own.
func TestMineSummaryMatchesByItemClass(t *testing.T) {
	it := weaponPoolItem(t, weaverName)
	s := mineSummaryWith(it, snapshotStats(t), modvalue.Default())
	got := ""
	for _, m := range s.Mods {
		if m.Text == "+44 to Accuracy Rating" {
			got = m.StatID
		}
	}
	if want := "explicit.stat_691932474"; got != want {
		t.Errorf("accuracy matched to %q, want the local %q", got, want)
	}
	// No listing of the pool lacks a key of the item while it has a line of
	// the same text (numbers aside).
	class, _, ls := loadPool(t, filepath.Join("testdata", "weapon_pools", weaverName+".pool.json"))
	mine := profileOf(s, class)
	for _, l := range ls {
		for _, vp := range valueParts(mine, profileOf(l.Item, class)) {
			if !vp.inMine || vp.inTheirs || vp.key == dpsKey || vp.key == openSlotsKey {
				continue
			}
			same := func(m ItemMod) bool { return amountTemplate(m.Text) == amountTemplate(vp.mine.Label) }
			if slices.ContainsFunc(l.Item.Mods, same) {
				t.Errorf("listing %s lacks the item's %s (%q) though it has a line of that text", l.ID, vp.key, vp.mine.Label)
			}
		}
	}
}
