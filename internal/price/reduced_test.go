package price

import (
	"context"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

// ---- a "reduced" local line is part of the property ----

// templateMatcher matches every line as the game's stat index does: one stat per template
// (numbers as "#", "reduced" read as "increased" with the value negated). From the cases
// (zAnyMatcher).
type templateMatcher struct{}

var reducedWordRe = regexp.MustCompile(`\breduced\b`)

func (templateMatcher) Match(pm parser.Mod) (stats.Match, bool) {
	text := strings.TrimSpace(pm.Text)
	neg := reducedWordRe.MatchString(text)
	tpl := textNumberRe.ReplaceAllString(reducedWordRe.ReplaceAllString(text, "increased"), "#")
	h := fnv.New32a()
	h.Write([]byte(tpl))
	v := average(pm.Values)
	if len(pm.Values) == 0 {
		v = average(numbersIn(text))
	}
	if neg {
		v = -v
	}
	return stats.Match{ID: "explicit.stat_" + strconv.FormatUint(uint64(h.Sum32()), 10), Category: string(pm.Type), Text: tpl, Value: v, Negated: neg}, true
}

// handRevaluer is a Revaluer for item on a pool of one listing like it at 1
// divine (b = SlopeThin, no fit), with templateMatcher.
func handRevaluer(t *testing.T, item *parser.Item) *Revaluer {
	t.Helper()
	rules := modvalue.Default()
	mine := mineSummaryWith(item, templateMatcher{}, rules)
	theirs := mineSummaryWith(item, templateMatcher{}, rules)
	theirs.OpenSlotValue = 0
	c := compareIn(item.Class, mine, theirs)
	res := &Result{Item: item, League: testLeague, Mine: mine,
		Compared: []Listing{{ID: "a", Amount: 1, Currency: "divine", Divine: 1, Status: ListingUsed, Item: theirs, Cmp: &c}}}
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	deps.Stats, deps.Mods = templateMatcher{}, rules
	rv, err := NewRevaluer(context.Background(), res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	return rv
}

// sampleItem parses a sample item of testdata/reprop.
func sampleItem(t *testing.T, name string) *parser.Item {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "reprop", name))
	if err != nil {
		t.Fatal(err)
	}
	it, err := parser.Parse(string(b))
	if err != nil || it == nil {
		t.Fatalf("%s: %v", name, err)
	}
	return it
}

// withProps is it with the properties recomputeProps(from, it) gives.
func withProps(t *testing.T, from, it *parser.Item) *parser.Item {
	t.Helper()
	props, ok := recomputeProps(from, it)
	if !ok {
		t.Fatalf("recomputeProps(%s) failed", it.Name)
	}
	c := *it
	c.Properties = props
	return &c
}

// withoutHeader is it without the explicit-group lines of header h.
func withoutHeader(it *parser.Item, h int) *parser.Item {
	c := *it
	c.Mods = slices.DeleteFunc(slices.Clone(it.Mods), func(m parser.Mod) bool { return m.Header == h && explicitGroup(string(m.Type)) })
	return &c
}

// weaponDPS is a weapon's Total DPS from its printed properties, physical
// damage at 20 % quality (as the summaries compare it).
func weaponDPS(it *parser.Item) float64 {
	p := it.Properties
	phys := modvalue.QualityNorm(p["Physical Damage"], it.Quality)
	return (phys + p["Elemental Damage"] + p["Fire Damage"] + p["Cold Damage"] + p["Lightning Damage"] + p["Chaos Damage"]) * p["Attacks per Second"]
}

// The Kraken Breaker (Sacred Maul) has the desecrated hybrid "133%
// increased Physical Damage" / "15% reduced Attack Speed". The reduced line
// is the local attack-speed line with a negative value: in Total DPS, never
// a value key of its own. Removing the hybrid (DPS 416.364 → 285.579, ×
// 0.6859): Δu = DPS 16 × ln 0.6859 = −6.033 + the freed prefix +0.300 =
// −5.733. The reduced line already affects DPS and contributes no separate term.
func TestReducedLocalLineKrakenBreaker(t *testing.T) {
	it := sampleItem(t, "items2_twomace_2div__06_Kraken_Breaker.txt")
	rv := handRevaluer(t, it)
	for key, kv := range rv.pm {
		if strings.Contains(kv.Label, "Attack Speed") || strings.Contains(kv.Label, "Physical Damage") {
			t.Errorf("the item's profile has a key for a local line: %s %+v", key, kv)
		}
	}
	for _, m := range rv.mine.Mods {
		if m.Text == "15% reduced Attack Speed" && !m.InProps {
			t.Errorf("%q is not InProps", m.Text)
		}
	}
	hdr := 0
	for _, m := range it.Mods {
		if m.Text == "15% reduced Attack Speed" {
			hdr = m.Header
		}
	}
	h := withoutHeader(it, hdr)
	if v := rv.unpriced(h); v != UnpricedDPS {
		t.Errorf("the hybrid's removal is not a local change: %q", v)
	}
	ph := withProps(t, it, h)
	du := rv.unitsOver(ph)
	ddps := DPSUnits * math.Log(weaponDPS(ph)/weaponDPS(it))
	if math.Abs(ddps-(-6.033)) > 0.0005 || math.Abs(du-(ddps+0.3)) > 1e-9 || math.Abs(du-(-5.733)) > 0.0005 {
		t.Errorf("without the hybrid: Δu %.4f, want DPS %.4f + slot 0.300 = −5.733", du, ddps)
	}
	_, _, _, _, v0 := rv.Model()
	if v := rv.Value(h); v.Unpriced != "" || math.Abs(v.Divine-v0*math.Pow(10, SlopeThin*du)) > 1e-12 {
		t.Errorf("Value without the hybrid: %+v, want %v", v, v0*math.Pow(10, SlopeThin*du))
	}
}

// reducedHybridMaul is a synthetic item: a Sacred Maul with a 170 % physical line and the same
// hybrid at a lower roll (40 % physical, 15 % reduced attack speed) under header 3.
func reducedHybridMaul() *parser.Item {
	base, inc := 120.0, 170.0+40
	return &parser.Item{Advanced: true, Class: "Two Hand Maces", Rarity: parser.RarityRare, Name: "Hand Maul", BaseType: "Sacred Maul", ItemLevel: 82,
		Properties: map[string]float64{"Physical Damage": (base + 30) * (1 + inc/100), "Attacks per Second": math.Round(1.2*0.85*100) / 100},
		Mods: []parser.Mod{
			{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 2, Header: 1, Text: "Adds 20 to 40 Physical Damage", Values: []float64{20, 40}},
			{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 2, Header: 2, Text: "170% increased Physical Damage", Values: []float64{170}},
			{Type: parser.ModDesecrated, Affix: parser.AffixPrefix, Tier: 4, Header: 3, Text: "40% increased Physical Damage", Values: []float64{40}},
			{Type: parser.ModDesecrated, Affix: parser.AffixPrefix, Tier: 4, Header: 3, Text: "15% reduced Attack Speed", Values: []float64{15}},
			{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 1, Header: 4, Text: "+5 to Level of all Melee Skills", Values: []float64{5}},
		}}
}

// The lower-rolled hybrid beside a 170 % physical line: removing it raises DPS (the attack speed
// comes back: 569.16 → 583.20) and frees a prefix, Δu = 16 × ln 1.02467 + 0.300 = +0.690, so the
// item reads more than V0.
func TestReducedLocalLineDirection(t *testing.T) {
	it := reducedHybridMaul()
	rv := handRevaluer(t, it)
	h := withoutHeader(it, 3)
	du := rv.unitsOver(withProps(t, it, h))
	_, _, _, _, v0 := rv.Model()
	v := rv.Value(h)
	if math.Abs(du-0.690) > 0.0005 || v.Unpriced != "" || v.Divine <= v0 {
		t.Errorf("without the lower hybrid: Δu %.4f (want +0.690), %+v, V0 %v", du, v, v0)
	}
}

// An outcome that adds such a hybrid gains no unit for its reduced line: Δu is the DPS change
// (16 × ln of the ratio) and the prefix it takes, nothing more: −0.390 − 0.300 = −0.690
// (−0.372).
func TestReducedLocalLineAdded(t *testing.T) {
	full := reducedHybridMaul()
	it := withProps(t, full, withoutHeader(full, 3)) // the maul without the hybrid, as checked
	rv := handRevaluer(t, it)
	h := *it
	h.Mods = append(slices.Clone(it.Mods), full.Mods[2], full.Mods[3])
	ph := withProps(t, it, &h)
	du := rv.unitsOver(ph)
	ddps := DPSUnits * math.Log(weaponDPS(ph)/weaponDPS(it))
	if math.Abs(du-(ddps-0.3)) > 1e-9 || math.Abs(du-(-0.690)) > 0.0005 {
		t.Errorf("with the hybrid added: Δu %.4f, want DPS %.4f − slot 0.300 = %.4f (−0.690)", du, ddps, ddps-0.3)
	}
	for key, kv := range profileOf(mineSummaryWith(ph, templateMatcher{}, modvalue.Default()), ph.Class) {
		if strings.Contains(kv.Label, "reduced") {
			t.Errorf("the outcome's profile has a key for %q: %s", kv.Label, key)
		}
	}
}

// The locality test accepts every line trade's local stat texts accept, and
// the reduced forms; sumsOf reads every line it accepts.
func TestLocalLineTest(t *testing.T) {
	for _, c := range []struct {
		text           string
		armour, weapon bool
	}{
		{"+50 to Armour", true, false},
		{"50 to Evasion Rating", true, false},
		{"+83 to maximum Energy Shield", true, false},
		{"109% increased Energy Shield", true, false},
		{"10% reduced Armour", true, false},
		{"30% increased Armour and Evasion", true, false},
		{"12% reduced Evasion and Energy Shield (Local)", true, false},
		{"Adds 10 to 20 Physical Damage", false, true},
		{"Adds 4 to 127 Lightning Damage", false, true},
		{"133% increased Physical Damage", false, true},
		{"15% reduced Attack Speed", false, true},
		{"20% reduced Physical Damage", false, true},
		{"16% increased Attack Speed", false, true},
		{"Companions have 18% increased Attack Speed", false, false},
		{"Adds 3 to 66 Lightning damage to Attacks", false, false},
		{"35% reduced Attribute Requirements", false, false},
		{"+45 to Spirit", false, false},
	} {
		if got := localDefenceLine(c.text); got != c.armour {
			t.Errorf("localDefenceLine(%q) = %v", c.text, got)
		}
		if got := localDamageLine(c.text); got != c.weapon {
			t.Errorf("localDamageLine(%q) = %v", c.text, got)
		}
		s := sumsOf([]parser.Mod{{Type: parser.ModExplicit, Text: c.text}})
		read := len(s.flatDef)+len(s.incDef)+len(s.flat) > 0 || s.flatPhys != 0 || s.incPhys != 0 || s.incSpeed != 0
		if read != (c.armour || c.weapon) {
			t.Errorf("sumsOf(%q) read it: %v", c.text, read)
		}
	}
}
