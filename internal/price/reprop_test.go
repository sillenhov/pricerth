package price

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

// repropItem is an armour piece or a DPS-priced weapon of the reprop sample:
// testdata/reprop (converted live listings, the game captures of the parser
// and htc packages, the parser's third-party fixtures; one copy of each) and
// the items and listings of the recorded pools (testdata/pools, with their
// printed properties and quality).
type repropItem struct {
	name           string
	item           *parser.Item
	armour, weapon bool
	all            []string // its lines, "type: text"
}

// loadReprop reads the reprop sample; items that are neither armour nor a
// DPS-priced weapon are left out.
func loadReprop(t *testing.T) []repropItem {
	t.Helper()
	var out []repropItem
	add := func(name string, it *parser.Item) {
		armour, weapon := propsKind(it)
		if !armour && !weapon {
			return
		}
		r := repropItem{name: name, item: it, armour: armour, weapon: weapon}
		for _, m := range it.Mods {
			r.all = append(r.all, string(m.Type)+": "+m.Text)
		}
		out = append(out, r)
	}
	files, err := filepath.Glob(filepath.Join("testdata", "reprop", "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no reprop sample: %v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		it, err := parser.Parse(string(raw))
		if err != nil || it == nil {
			t.Fatalf("%s: %v", f, err)
		}
		add(filepath.Base(f), it)
	}
	pools, err := filepath.Glob(filepath.Join("testdata", "pools", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range pools {
		if filepath.Base(path) == "golden.json" {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var f poolFile
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		pool := strings.TrimSuffix(filepath.Base(path), ".json")
		summary := func(name string, s ItemSummary) {
			it, _ := poolItem(f.Class, &s) // the recorded properties as printed, at the recorded quality
			add(name, it)
		}
		summary("pool_"+pool+"_mine", f.Mine)
		seen := map[string]bool{}
		for i, l := range f.Listings {
			if !seen[l.ID] {
				seen[l.ID] = true
				summary(fmt.Sprintf("pool_%s_%02d", pool, i), l.Item)
			}
		}
	}
	return out
}

// repropTolerance is how close a recomputed property must be to the printed one: defences 1,
// physical and elemental averages 0.6, attacks per second 0.011.
func repropTolerance(name string) float64 {
	switch name {
	case "Armour", "Evasion Rating", "Energy Shield":
		return 1
	case "Attacks per Second":
		return 0.011
	}
	return 0.6
}

// repropProps are the properties recomputeProps rebuilds.
var repropProps = []string{"Armour", "Evasion Rating", "Energy Shield", "Physical Damage", "Elemental Damage",
	"Fire Damage", "Cold Damage", "Lightning Damage", "Chaos Damage", "Attacks per Second"}

// recomputeProps(it, it) gives every armour's and weapon's printed properties back.
func TestRepropIdentity(t *testing.T) {
	items := loadReprop(t)
	armours, weapons, pass := 0, 0, map[string]int{}
	for _, r := range items {
		kind := "armour"
		if r.weapon {
			kind = "weapon"
			weapons++
		} else {
			armours++
		}
		props, ok := recomputeProps(r.item, r.item)
		var bad []string
		if !ok {
			bad = append(bad, "not worked out")
		}
		for _, name := range repropProps {
			want, has := r.item.Properties[name]
			got, gotHas := props[name]
			switch {
			case !ok:
			case has != gotHas:
				bad = append(bad, fmt.Sprintf("%s printed %v (%v), recomputed %v (%v)", name, want, has, got, gotHas))
			case has && math.Abs(got-want) > repropTolerance(name):
				bad = append(bad, fmt.Sprintf("%s printed %v, recomputed %v", name, want, got))
			}
		}
		if len(bad) == 0 {
			pass[kind]++
			continue
		}
		t.Errorf("%s (%s, %s, quality %d): %s\n  properties %v\n  lines %q", r.name, r.item.Class, r.item.BaseType, r.item.Quality,
			strings.Join(bad, "; "), r.item.Properties, r.all)
	}
	t.Logf("identity: armour %d of %d, weapons %d of %d", pass["armour"], armours, pass["weapon"], weapons)
	if armours < 60 || weapons < 60 {
		t.Errorf("sample: %d armours, %d weapons; want 60 of each", armours, weapons)
	}
}

// thirdParty reports whether a reprop sample file comes from the test suites
// of Sidekick or Exiled Exchange 2 (internal/parser/testdata/clipboard/
// thirdparty). Those were captured on earlier game versions, some of whose
// bases have since changed: a Siege Crossbow there prints "Loads an
// additional bolt" where the live listings print "Rain Skills fire an
// additional Projectile", a Cinched Boots needs 86 Dexterity, not 55.
func thirdParty(name string) bool {
	return strings.HasPrefix(name, "parser_ee2_") || strings.HasPrefix(name, "parser_sidekick_")
}

// Items of one base type back out one set of base values (defences ±1.5, physical and elemental
// averages ±1, attacks per second ±0.011 of the base's median). One base is one base of one game
// version: the live listings and the game captures are checked together; the third-party
// fixtures, from earlier game versions, only by test 1, and their departures from today's bases
// are logged.
func TestRepropBaseAgreement(t *testing.T) {
	type sample struct {
		name string
		b    itemBases
	}
	byBase, older := map[string][]sample{}, map[string][]sample{}
	for _, r := range loadReprop(t) {
		b, ok := backOut(r.item)
		if !ok {
			continue // test 1 reports it
		}
		key := r.item.Class + " | " + r.item.BaseType
		if thirdParty(r.name) {
			older[key] = append(older[key], sample{r.name, b})
			continue
		}
		byBase[key] = append(byBase[key], sample{r.name, b})
	}
	type value struct {
		label string
		get   func(itemBases) (float64, bool)
		tol   float64
	}
	def := func(d string) func(itemBases) (float64, bool) {
		return func(b itemBases) (float64, bool) { v, ok := b.Def[d]; return v, ok }
	}
	values := []value{
		{"base Armour", def("Armour"), 1.5},
		{"base Evasion Rating", def("Evasion Rating"), 1.5},
		{"base Energy Shield", def("Energy Shield"), 1.5},
		{"base physical", func(b itemBases) (float64, bool) { return b.Phys, b.Weapon }, 1},
		{"base elemental", func(b itemBases) (float64, bool) {
			return b.Ele + b.Elem["Fire"] + b.Elem["Cold"] + b.Elem["Lightning"], b.Weapon
		}, 1},
		{"base chaos", func(b itemBases) (float64, bool) { return b.Elem["Chaos"], b.Weapon }, 1},
		{"base attacks per second", func(b itemBases) (float64, bool) { return b.APS, b.Weapon && b.APS > 0 }, 0.011},
	}
	groups, items := 0, 0
	for _, key := range slices.Sorted(maps.Keys(byBase)) {
		ss := byBase[key]
		if len(ss) >= 2 {
			groups++
			items += len(ss)
		}
		for _, val := range values {
			var vs []float64
			for _, s := range ss {
				if v, ok := val.get(s.b); ok {
					vs = append(vs, v)
				}
			}
			if len(vs) == 0 {
				continue
			}
			sorted := slices.Sorted(slices.Values(vs))
			median := sorted[len(sorted)/2]
			if len(vs) >= 2 {
				t.Logf("%-40s %-24s n %2d  %8.2f … %8.2f (spread %.2f)", key, val.label, len(vs), sorted[0], sorted[len(sorted)-1], sorted[len(sorted)-1]-sorted[0])
				for _, s := range ss {
					if v, ok := val.get(s.b); ok && math.Abs(v-median) > val.tol {
						t.Errorf("%s: %s %s %.2f, the base's median %.2f", key, s.name, val.label, v, median)
					}
				}
			}
			for _, s := range older[key] {
				if v, ok := val.get(s.b); ok && math.Abs(v-median) > val.tol {
					t.Logf("  earlier game version: %s | %s %s %.2f, today %.2f", key, s.name, val.label, v, median)
				}
			}
		}
	}
	t.Logf("%d bases with more than one item, %d items", groups, items)
	if groups < 20 {
		t.Errorf("%d bases with more than one item", groups)
	}
}

// The Dread Pelt backs out base Armour 273 and Energy Shield 76; without its "Ingrained" 38 %
// line it reads Armour 401 and Energy Shield 112; with a further +50 to Armour, Armour 602.
func TestRepropDreadPelt(t *testing.T) {
	pelt := parseFixture(t, "body_dread_pelt.txt")
	b, ok := backOut(pelt)
	if !ok || math.Abs(b.Def["Armour"]-273) > 1 || math.Abs(b.Def["Energy Shield"]-76) > 1 {
		t.Errorf("bases %+v (%v), want Armour 273, Energy Shield 76", b, ok)
	}
	without := withoutText(pelt, "38% increased Armour and Energy Shield")
	props, ok := recomputeProps(pelt, without)
	if !ok || math.Abs(props["Armour"]-401) > 1 || math.Abs(props["Energy Shield"]-112) > 1 {
		t.Errorf("without the 38%% line: %v (%v), want Armour 401, Energy Shield 112", props, ok)
	}
	more := withText(pelt, parser.ModExplicit, "+50 to Armour")
	props, ok = recomputeProps(pelt, more)
	if !ok || math.Abs(props["Armour"]-602) > 1 || math.Abs(props["Energy Shield"]-145) > 1 {
		t.Errorf("and +50 to Armour: %v (%v), want Armour 602", props, ok)
	}
	// Evasion is not created by a "% increased" line, only by a flat one.
	if props, _ := recomputeProps(pelt, withText(pelt, parser.ModExplicit, "40% increased Evasion Rating")); props["Evasion Rating"] != 0 {
		t.Errorf("evasion from an increase: %v", props)
	}
	if props, _ := recomputeProps(pelt, withText(pelt, parser.ModExplicit, "+40 to Evasion Rating")); props["Evasion Rating"] != 40 {
		t.Errorf("evasion from a flat line: %v, want 40", props)
	}
	// Lines that do not explain the printed defence: not worked out.
	bad := &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, BaseType: "Vile Robe", Properties: map[string]float64{"Armour": 100},
		Mods: []parser.Mod{{Type: parser.ModExplicit, Text: "+500 to Armour", Values: []float64{500}}}}
	if _, ok := recomputeProps(bad, withText(bad, parser.ModExplicit, "+10 to Armour")); ok {
		t.Error("Armour 100 with +500 to Armour was worked out")
	}
}

// Removing its "% increased Physical Damage" line and adding it back gives the printed range
// back; 10 % attack speed on a weapon without any raises its attacks per second and Total DPS by
// 10 %.
func TestRepropWeapon(t *testing.T) {
	var w *parser.Item
	var line string
	for _, r := range loadReprop(t) {
		if !r.weapon || r.item.Quality != 0 {
			continue
		}
		inc, speed := "", false
		for _, m := range r.item.Mods {
			if strings.HasSuffix(m.Text, "% increased Physical Damage") && m.Type == parser.ModExplicit {
				inc = m.Text
			}
			if strings.HasSuffix(m.Text, "% increased Attack Speed") && !strings.Contains(m.Text, " have ") {
				speed = true
			}
		}
		if inc != "" && !speed {
			w, line = r.item, inc
			break
		}
	}
	if w == nil {
		t.Fatal("no weapon with % increased Physical Damage and no attack speed in the sample")
	}
	without := withoutText(w, line)
	props, ok := recomputeProps(w, without)
	if !ok || props["Physical Damage"] >= w.Properties["Physical Damage"] {
		t.Fatalf("%s without %q: %v (%v), printed %v", w.Name, line, props, ok, w.Properties)
	}
	without.Properties = props
	back, ok := recomputeProps(without, w)
	if !ok || math.Abs(back["Physical Damage"]-w.Properties["Physical Damage"]) > 0.6 {
		t.Errorf("%s back: %v (%v), printed %v", w.Name, back, ok, w.Properties)
	}
	faster := withText(w, parser.ModExplicit, "10% increased Attack Speed")
	props, ok = recomputeProps(w, faster)
	aps := w.Properties["Attacks per Second"]
	if !ok || math.Abs(props["Attacks per Second"]-math.Round(aps*110)/100) > 1e-9 {
		t.Errorf("%s with 10%% attack speed: %v (%v), printed %v", w.Name, props, ok, w.Properties)
	}
	dps := func(props map[string]float64) float64 {
		s := &ItemSummary{}
		for name, v := range props {
			s.Props = append(s.Props, ItemProp{name, v})
		}
		s.Props = withDPS(s.Props)
		return propOf(s, PropTotalDPS)
	}
	if got, want := dps(props), dps(w.Properties)*props["Attacks per Second"]/aps; math.Abs(got-want) > 1e-9 ||
		math.Abs(props["Attacks per Second"]/aps-1.1) > 0.011/aps {
		t.Errorf("%s Total DPS %v, want %v (10 %% more)", w.Name, got, want)
	}
}

// withoutText is it without its line text.
func withoutText(it *parser.Item, text string) *parser.Item {
	c := *it
	c.Mods = slices.DeleteFunc(slices.Clone(it.Mods), func(m parser.Mod) bool { return m.Text == text })
	return &c
}

// withText is it with a line text of type typ added (an explicit one as a
// prefix of its own).
func withText(it *parser.Item, typ parser.ModType, text string) *parser.Item {
	c := *it
	m := parser.Mod{Type: typ, Text: text, Values: numbersIn(text)}
	if typ == parser.ModExplicit {
		m.Affix, m.Tier, m.Header = parser.AffixPrefix, 1, 99
	}
	c.Mods = append(slices.Clone(it.Mods), m)
	return &c
}

// On the recorded chest pool, removing its best local line reads less than now and adding one
// more, both valued; with a line without a trade stat changed as well it stays "no stat".
func TestRevaluerLocalDefences(t *testing.T) {
	pc := loadPoolCase(t, "chest_pandemonium_carapace")
	_, _, _, _, v0 := pc.rv.Model()
	if v := pc.rv.Value(withoutText(pc.item, "109% increased Energy Shield")); v.Unpriced != "" || v.Divine >= v0 || v.Divine <= 0 {
		t.Errorf("without 109%% increased Energy Shield: %+v, V0 %v", v, v0)
	}
	if v := pc.rv.Value(withText(pc.item, parser.ModExplicit, "+30 to maximum Energy Shield")); v.Unpriced != "" || v.Divine <= v0 {
		t.Errorf("with +30 to maximum Energy Shield: %+v, V0 %v", v, v0)
	}
	mixed := withText(withoutText(pc.item, "109% increased Energy Shield"), parser.ModExplicit, "Something new in 1.0")
	if v := pc.rv.Value(mixed); v.Unpriced != UnpricedNoStat {
		t.Errorf("a local line and a line without a stat: %+v", v)
	}
}

// With one listing like the bow, removing its physical increase reads less, adding
// flat physical damage more; with a line without a stat, "no stat".
func TestRevaluerLocalDamage(t *testing.T) {
	bow := parseFixture(t, "bow_plague_thunder.txt")
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	deps.Stats = keyedMatcher
	rv, err := NewRevaluer(context.Background(), handRes(t, bow), opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	v0 := rv.Value(bow).Divine
	if v := rv.Value(withoutText(bow, "125% increased Physical Damage")); v.Unpriced != "" || v.Divine >= v0 || v.Divine <= 0 {
		t.Errorf("without 125%% increased Physical Damage: %+v, V0 %v", v, v0)
	}
	if v := rv.Value(withText(bow, parser.ModExplicit, "Adds 10 to 20 Physical Damage")); v.Unpriced != "" || v.Divine <= v0 {
		t.Errorf("with Adds 10 to 20 Physical Damage: %+v, V0 %v", v, v0)
	}
	if v := rv.Value(withText(bow, parser.ModExplicit, "10% increased Attack Speed")); v.Unpriced != "" || v.Divine <= v0 {
		t.Errorf("with 10%% increased Attack Speed: %+v, V0 %v", v, v0)
	}
	mixed := withText(withoutText(bow, "125% increased Physical Damage"), parser.ModExplicit, "Something new in 1.0")
	if v := rv.Value(mixed); v.Unpriced != UnpricedNoStat {
		t.Errorf("a local line and a line without a stat: %+v", v)
	}
	// "no stat" wins also when the line without a stat is not the first changed line (an added
	// local line comes first).
	mixed = withText(withText(bow, parser.ModExplicit, "Adds 10 to 20 Physical Damage"), parser.ModExplicit, "Something new in 1.0")
	if v := rv.Value(mixed); v.Unpriced != UnpricedNoStat {
		t.Errorf("an added local line, then a line without a stat: %+v", v)
	}
}

// A changed armour piece that gains a defence the checked item does not print (flat Evasion on
// the Energy-Shield-only chest) is not valued by the ratio rule: its new value key would count
// whole, whatever the amount.
func TestRevaluerGainedProperty(t *testing.T) {
	pc := loadPoolCase(t, "chest_pandemonium_carapace")
	if v := pc.rv.Value(withText(pc.item, parser.ModExplicit, "+50 to Evasion Rating")); v.Unpriced != UnpricedDefences {
		t.Errorf("chest with flat Evasion: %+v", v)
	}
}

// The guard is for armour only. A weapon has one value key, Total DPS: a first elemental or
// chaos line is valued through it like any other DPS change, the same way whether the item
// prints "Elemental Damage" (the Kraken Breaker) or "Fire Damage" (the Agony Mark): Δu is
// DPSUnits × ln of the DPS ratio and the prefix the line takes, the same for each line on one
// item. Δu per line, linear and logarithmic DPS terms: the Agony Mark (no known slots) lightning
// 0.119 → 0.623, cold 0.357 → 1.800, chaos 0.056 → 0.294; the Kraken Breaker lightning 0.110 →
// 0.577, cold 0.331 → 1.673, chaos 0.051 → 0.272.
func TestRevaluerGainedDamageType(t *testing.T) {
	want := map[string][]float64{
		"items1_bow_dps__00_Agony_Mark.txt":          {0.623, 1.800, 0.294},
		"items2_twomace_2div__06_Kraken_Breaker.txt": {0.577, 1.673, 0.272},
	}
	for _, name := range []string{"items1_bow_dps__00_Agony_Mark.txt", "items2_twomace_2div__06_Kraken_Breaker.txt"} {
		it := sampleItem(t, name)
		rv := handRevaluer(t, it)
		_, _, _, _, v0 := rv.Model()
		slot := math.NaN()
		for i, line := range []string{"Adds 10 to 20 Lightning Damage", "Adds 30 to 60 Cold Damage", "Adds 5 to 9 Chaos Damage"} {
			h := withText(it, parser.ModExplicit, line)
			v := rv.Value(h)
			ph := withProps(t, it, h)
			du := rv.unitsOver(ph)
			rest := du - DPSUnits*math.Log(weaponDPS(ph)/weaponDPS(it))
			if math.IsNaN(slot) {
				slot = rest
			}
			if v.Unpriced != "" || v.Divine <= v0 || math.Abs(rest-slot) > 1e-9 || rest > 0 || math.Abs(du-want[name][i]) > 0.0005 {
				t.Errorf("%s + %q: %+v (V0 %v), Δu %.4f (want %.3f) = DPS + %.4f (first line: %.4f)", name, line, v, v0, du, want[name][i], rest, slot)
			}
		}
	}
}

// Removing the only source of Evasion drops a whole value key, so a change of
// this kind cannot be valued on the same scale.
func TestRevaluerLostProperty(t *testing.T) {
	pc := loadPoolCase(t, "chest_pandemonium_carapace")
	item := withText(pc.item, parser.ModExplicit, "+50 to Evasion Rating")
	props, ok := recomputeProps(pc.item, item)
	if !ok || props["Evasion Rating"] <= 0 {
		t.Fatalf("Evasion %v (%v)", props, ok)
	}
	item.Properties = props
	_, matcher := poolItem(pc.class, pc.rv.mine)
	summary := mineSummaryWith(item, matcher, pc.rules)
	compared := slices.Clone(pc.rv.pool)
	for i := range compared {
		c := compareIn(pc.class, summary, compared[i].Item)
		compared[i].Cmp = &c
	}
	deps := Deps{Stats: matcher, GameLookup: fakeLookup{}, Mods: pc.rules, CacheDir: t.TempDir(), Clock: &fakeClock{now: poolNow}}
	rv, err := NewRevaluer(context.Background(), &Result{Item: item, League: testLeague, Mine: summary, Compared: compared}, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, _, v0 := rv.Model()
	if v := rv.Value(withoutText(item, "+50 to Evasion Rating")); v.Unpriced != UnpricedDefences || v0 <= 0 {
		t.Errorf("without its only Evasion line: %+v, V0 %v", v, v0)
	}
	// Less of it is valued, as less of the property.
	if v := rv.Value(scaledLine(item, "+50 to Evasion Rating", "+25 to Evasion Rating")); v.Unpriced != "" || v.Divine >= v0 {
		t.Errorf("with half the Evasion line: %+v, V0 %v", v, v0)
	}
}

// scaledLine is it with its line from replaced by to.
func scaledLine(it *parser.Item, from, to string) *parser.Item {
	c := *it
	c.Mods = slices.Clone(it.Mods)
	for i := range c.Mods {
		if c.Mods[i].Text == from {
			c.Mods[i].Text, c.Mods[i].Values = to, numbersIn(to)
		}
	}
	return &c
}
