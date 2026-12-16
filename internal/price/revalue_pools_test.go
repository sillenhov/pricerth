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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// poolMatcher matches a line as the recorded item's lines were matched: by
// its type and its text with every number as "#"; the value is the average
// of the line's numbers (matchedMod's rule).
type poolMatcher map[string]string // "type|template" → stat id

func (m poolMatcher) Match(pm parser.Mod) (stats.Match, bool) {
	id, ok := m[string(pm.Type)+"|"+textNumberRe.ReplaceAllString(pm.Text, "#")]
	if !ok {
		return stats.Match{}, false
	}
	return stats.Match{ID: id, Category: string(pm.Type), Value: average(pm.Values)}, true
}

// poolCase is a recorded pool (testdata/pools) as a check would leave it:
// the item as the parser gives it, the matcher, and a Revaluer on the
// pool's listings.
type poolCase struct {
	name, class string
	item        *parser.Item
	rules       *modvalue.Rules
	golden      poolGolden
	rv          *Revaluer
	compared    int // the listings the estimate compares (inPool)
}

// poolItem is the recorded item summary mine, its properties as printed
// (a pool file's; a loaded summary's through printedSummary), as the
// parser's item: each line with its type, tier, affix and numbers, an own
// header per explicit-group line, the properties but the summary's DPS
// ones (no item prints them); and a matcher that knows its lines.
func poolItem(class string, mine *ItemSummary) (*parser.Item, poolMatcher) {
	it := &parser.Item{Advanced: true, Class: class, Rarity: parser.Rarity(mine.Rarity), Name: mine.Name, BaseType: mine.BaseType,
		ItemLevel: mine.ItemLevel, Quality: mine.Quality, Corrupted: mine.Corrupted, Properties: map[string]float64{}}
	for _, p := range mine.Props {
		switch p.Name {
		case PropPhysicalDPS, PropElementalDPS, PropTotalDPS:
			continue
		}
		it.Properties[p.Name] = p.Value
	}
	m := poolMatcher{}
	header := 0
	for _, sm := range mine.Mods {
		pm := parser.Mod{Type: parser.ModType(sm.Domain), Text: sm.Text, Values: numbersIn(sm.Text)}
		switch sm.Affix {
		case "P":
			pm.Affix = parser.AffixPrefix
		case "S":
			pm.Affix = parser.AffixSuffix
		}
		if len(sm.Tier) >= 2 {
			pm.Tier, _ = strconv.Atoi(sm.Tier[1:])
		}
		if explicitGroup(sm.Domain) {
			header++
			pm.Header = header
		}
		it.Mods = append(it.Mods, pm)
		m[sm.Domain+"|"+textNumberRe.ReplaceAllString(sm.Text, "#")] = sm.StatID
	}
	return it, m
}

// loadedPoolItem is poolItem of a loaded summary (loadPoolWith's), whose properties are at 20 %
// quality: the item prints them at its own (a weapon below quality 20 was scaled twice).
func loadedPoolItem(class string, loaded *ItemSummary) (*parser.Item, poolMatcher) {
	printed := printedSummary(loaded)
	return poolItem(class, &printed)
}

// loadPoolCase builds the Revaluer of a recorded pool, its clock at poolNow,
// and checks that the parser's item makes the recorded summary's units and
// the golden estimate.
func loadPoolCase(t *testing.T, name string) poolCase {
	t.Helper()
	return loadPoolCaseAt(t, name, filepath.Join("testdata", "pools", name+".json"))
}

// loadPoolCaseAt is loadPoolCase of the pool file at path (golden: name's).
func loadPoolCaseAt(t *testing.T, name, path string) poolCase {
	t.Helper()
	rules := modvalue.Default()
	class, mine, ls := loadPoolWith(t, path, rules)
	item, matcher := loadedPoolItem(class, mine)
	summary := mineSummaryWith(item, matcher, rules)
	if got, want := profileOf(summary, class).units(), profileOf(mine, class).units(); math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s: the parser's item has %v units, the recorded one %v", name, got, want)
	}
	compared := 0
	for i := range ls {
		c := compareIn(class, summary, ls[i].Item)
		ls[i].Cmp = &c
		if inPool(ls[i]) {
			compared++
		}
	}
	// Phoenix Eye includes one freshly undercut ask. It is also
	// absent from the model's training set and effective sample count.
	if name == "ring_phoenix_eye" {
		compared--
	}
	var golden map[string]poolGolden
	raw, err := os.ReadFile(filepath.Join("testdata", "pools", "golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	res := &Result{Item: item, League: testLeague, Mine: summary, Compared: ls}
	deps := Deps{Stats: matcher, GameLookup: fakeLookup{}, Mods: rules, CacheDir: t.TempDir(), Clock: &fakeClock{now: poolNow}}
	rv, err := NewRevaluer(context.Background(), res, opts(), deps)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return poolCase{name: name, class: class, item: item, rules: rules, golden: golden[name], rv: rv, compared: compared}
}

// withoutMod is item without its i-th line.
func withoutMod(item *parser.Item, i int) *parser.Item {
	c := *item
	c.Mods = slices.Delete(slices.Clone(item.Mods), i, i+1)
	return &c
}

// scaledMod is item with every number of its i-th line times f.
func scaledMod(item *parser.Item, i int, f float64) *parser.Item {
	c := *item
	c.Mods = slices.Clone(item.Mods)
	m := c.Mods[i]
	m.Text = textNumberRe.ReplaceAllStringFunc(m.Text, func(n string) string {
		v, _ := strconv.ParseFloat(n, 64)
		s := strconv.FormatFloat(math.Round(v*f*100)/100, 'f', -1, 64)
		if strings.HasPrefix(n, "+") {
			s = "+" + s
		}
		return s
	})
	m.Values = numbersIn(m.Text)
	c.Mods[i] = m
	return &c
}

// lineUnits is the value units of one line on its own: its role's weight
// times its tier's factor (estimator spec 8.2).
func lineUnits(rules *modvalue.Rules, class string, m parser.Mod) float64 {
	tier := ""
	if m.Tier > 0 {
		tier = "P" + strconv.Itoa(m.Tier)
	}
	return rules.Role(class, m.Text).Weight() * tierFactor(tier)
}

// carriesUnits reports whether the i-th line of the pool's item adds to the
// item's value profile: the profile differs without it.
func carriesUnits(pc poolCase, i int) bool {
	summary := func(it *parser.Item) profile {
		return profileOf(mineSummaryWith(it, pc.rv.r.matcher, pc.rules), pc.class)
	}
	with, without := summary(pc.item), summary(withoutMod(pc.item, i))
	delete(with, openSlotsKey)
	delete(without, openSlotsKey)
	return !maps.EqualFunc(with, without, func(a, b keyValue) bool { return a.Amount == b.Amount && a.Units == b.Units })
}

// Craft spec revision 5: on every recorded pool, for its own item, the ratio
// rule is monotone — removing a modifier never raises the value unless the
// modifier is worth less than the open slot it frees, a higher roll is worth
// more and a lower one less — Low ≤ Divine ≤ High, and the item itself is V0
// exactly (the check's own estimate).
func TestRevaluerRatioMonotoneOnRecordedPools(t *testing.T) {
	for _, name := range poolNames {
		pc := loadPoolCase(t, name)
		b, n, fitted, hasFit, v0 := pc.rv.Model()
		if math.Abs(v0-pc.golden.Value) > 1e-6 || n != pc.compared {
			t.Errorf("%s: V0 %v over %d listings, golden %v over %d", name, v0, n, pc.golden.Value, pc.compared)
		}
		t.Logf("%s: V0 %.4f, b %.4f (%d listings, fitted %.4f %v)", name, v0, b, n, fitted, hasFit)
		self := pc.rv.Value(pc.item)
		if self.Divine != v0 || self.Low != v0 || self.High != v0 || self.Unpriced != "" {
			t.Errorf("%s: the item itself %+v, want V0 %v exactly", name, self, v0)
		}
		check := func(what string, v Valuation) bool {
			if v.Unpriced != "" {
				t.Logf("%s: %s not valued (%s)", name, what, v.Unpriced)
				return false
			}
			if !(v.Low <= v.Divine && v.Divine <= v.High) || v.Divine <= 0 {
				t.Errorf("%s: %s %+v: not Low ≤ Divine ≤ High", name, what, v)
			}
			return true
		}
		slot := pc.rules.OpenSlotValue
		for i, m := range pc.item.Mods {
			role := pc.rules.Role(pc.class, m.Text)
			if explicitGroup(string(m.Type)) {
				v := pc.rv.Value(withoutMod(pc.item, i))
				if check("without "+m.Text, v) && role != modvalue.Trash && v.Divine > v0 {
					if u := lineUnits(pc.rules, pc.class, m); u < slot {
						t.Logf("%s: without %q (%.2f units, below the slot's %.2f) reads %.4f > V0", name, m.Text, u, slot, v.Divine)
					} else {
						t.Errorf("%s: without %q (%.2f units) reads %.4f > V0 %.4f", name, m.Text, u, v.Divine, v0)
					}
				}
			}
			if role == modvalue.Trash || len(m.Values) == 0 {
				continue
			}
			if !carriesUnits(pc, i) { // e.g. an armour's local defence: priced by its defences
				t.Logf("%s: %q carries no value units of its own: its roll is not checked", name, m.Text)
				continue
			}
			up, down := pc.rv.Value(scaledMod(pc.item, i, 1.1)), pc.rv.Value(scaledMod(pc.item, i, 0.9))
			if check(m.Text+" +10 %", up) && up.Divine <= v0 {
				t.Errorf("%s: %q 10 %% higher reads %.4f, V0 %.4f", name, m.Text, up.Divine, v0)
			}
			if check(m.Text+" −10 %", down) && down.Divine >= v0 {
				t.Errorf("%s: %q 10 %% lower reads %.4f, V0 %.4f", name, m.Text, down.Divine, v0)
			}
		}
	}
}

// The live case of revision 5: the skull whorl without its 14 % rarity reads
// less than now, and less than without its mana (rarity carries more units
// than mana). The six annulment outcomes are logged.
func TestRevaluerRatioSkullWhorl(t *testing.T) {
	pc := loadPoolCase(t, "skull_whorl")
	_, _, _, _, v0 := pc.rv.Model()
	values := map[string]Valuation{}
	for i, m := range pc.item.Mods {
		if explicitGroup(string(m.Type)) {
			v := pc.rv.Value(withoutMod(pc.item, i))
			values[m.Text] = v
			t.Logf("without %-44q %.4f div [%.4f–%.4f] %s", m.Text, v.Divine, v.Low, v.High, v.Confidence)
		}
	}
	rarity, mana := values["14% increased Rarity of Items found"], values["+158 to maximum Mana"]
	if rarity.Divine <= 0 || rarity.Divine >= v0 || rarity.Divine >= mana.Divine || mana.Divine >= v0 {
		t.Errorf("without rarity %.4f, without mana %.4f, V0 %.4f", rarity.Divine, mana.Divine, v0)
	}
	if len(values) != 6 {
		t.Errorf("%d annulment outcomes", len(values))
	}
	// The values with b = 0.611 inside the clamp.
	for text, want := range map[string]float64{
		"Adds 3 to 66 Lightning damage to Attacks": 2.9188, "+158 to maximum Mana": 3.6051,
		"14% increased Rarity of Items found": 1.8544, "+24% to Lightning Resistance": 5.9711,
		"+36% to Cold Resistance": 4.2246, "13% increased Rarity of Items found": 2.1181,
	} {
		if got := values[text].Divine; math.Abs(got-want) > 5e-5 {
			t.Errorf("without %q: %.4f, want %.4f", text, got, want)
		}
	}
}

// The slope of the ratio rule: b = clamp((n × b_fit + 8 × SlopeThin) / (n + 8), 0.15, 0.75) on a
// pool that fits one (the golden's slope), SlopeThin on one that cannot (the belt's 0.926 is
// 0.75, the chest's 0.099 is 0.15, the others are inside).
func TestRevaluerRatioSlope(t *testing.T) {
	if SlopePriorWeight != 8 || HypSlopeSpread != 2 || HypSlopeMin != 0.15 || HypSlopeMax != 0.75 {
		t.Errorf("SlopePriorWeight %v, HypSlopeSpread %v, HypSlopeMin %v, HypSlopeMax %v", SlopePriorWeight, HypSlopeSpread, HypSlopeMin, HypSlopeMax)
	}
	clamped := map[string]float64{"belt_ghoul_harness": 0.75, "chest_pandemonium_carapace": 0.15}
	for _, name := range poolNames {
		pc := loadPoolCase(t, name)
		b, n, fitted, hasFit, _ := pc.rv.Model()
		want := (float64(n)*pc.golden.Slope + SlopePriorWeight*SlopeThin) / (float64(n) + SlopePriorWeight)
		if c, ok := clamped[name]; ok {
			want = c
		} else if want < HypSlopeMin || want > HypSlopeMax {
			t.Errorf("%s: shrunk slope %v outside the clamp", name, want)
		}
		if !hasFit || math.Abs(fitted-pc.golden.Slope) > 1e-6 || math.Abs(b-want) > 1e-6 {
			t.Errorf("%s: b %v (n %d, fitted %v %v), want %v from the golden slope %v", name, b, n, fitted, hasFit, want, pc.golden.Slope)
		}
		// Divine at b, Low and High at b/2 and 2b.
		_, _, _, _, v0 := pc.rv.Model()
		h := withoutMod(pc.item, slices.IndexFunc(pc.item.Mods, func(m parser.Mod) bool { return explicitGroup(string(m.Type)) }))
		v := pc.rv.Value(h)
		if v.Unpriced != "" {
			continue
		}
		du := math.Log10(v.Divine/v0) / b
		lo, hi := v0*math.Pow(10, b/2*du), v0*math.Pow(10, 2*b*du)
		if math.Abs(v.Low-min(lo, hi)) > 1e-6*v0 || math.Abs(v.High-max(lo, hi)) > 1e-6*v0 {
			t.Errorf("%s: range %v–%v, want %v–%v", name, v.Low, v.High, min(lo, hi), max(lo, hi))
		}
	}
}

// h's summary works on the listing side of the comparison (craft advisor spec, revision 5): for
// each modifier removed from a recorded pool's item, Δu equals Surplus − Deficit of that item
// without the line as the listing builder makes it (listedItemSummaryWith on the item as a fetch
// result: its lines by domain with their affix and tier, its properties as the trade site writes
// them).
func TestRevaluerUnitsAsListing(t *testing.T) {
	for _, name := range poolNames {
		pc := loadPoolCase(t, name)
		_, matcher := poolItem(pc.class, pc.rv.mine)
		for i, m := range pc.item.Mods {
			if !explicitGroup(string(m.Type)) {
				continue
			}
			h := withoutMod(pc.item, i)
			listed := listedItemSummaryWith(asFetched(h), matcher, pc.rules, pc.class)
			c := compareIn(pc.class, pc.rv.mine, listed)
			if got, want := pc.rv.unitsOver(h), c.Surplus-c.Deficit; math.Abs(got-want) > 1e-9 {
				t.Errorf("%s without %q: Δu %v, as a listing %v", name, m.Text, got, want)
			}
		}
	}
}

// asFetched is it as a trade fetch result describes it: its properties
// (quality as "+q%"), each line in its domain's "*Mods" array, an explicit
// one with its affix and tier ("P1") and the modifier it belongs to (one
// per header).
func asFetched(it *parser.Item) trade.ItemDetails {
	d := trade.ItemDetails{Name: it.Name, BaseType: it.BaseType, Rarity: string(it.Rarity), ItemLevel: it.ItemLevel,
		Corrupted: it.Corrupted, Mods: map[string][]trade.ItemMod{}}
	if it.Quality > 0 {
		d.Properties = append(d.Properties, trade.ItemProperty{Name: "Quality", Values: []trade.PropertyValue{{Text: fmt.Sprintf("+%d%%", it.Quality)}}})
	}
	for _, name := range slices.Sorted(maps.Keys(it.Properties)) {
		d.Properties = append(d.Properties, trade.ItemProperty{Name: name,
			Values: []trade.PropertyValue{{Text: strconv.FormatFloat(it.Properties[name], 'f', -1, 64)}}})
	}
	for _, m := range it.Mods {
		em := trade.ItemMod{Description: m.Text, Domain: string(m.Type)}
		if explicitGroup(string(m.Type)) {
			side := map[parser.Affix]string{parser.AffixPrefix: "P", parser.AffixSuffix: "S"}[m.Affix]
			em.Tier = side + strconv.Itoa(m.Tier)
			em.Affixes = []trade.ModAffix{{Name: fmt.Sprintf("header %d", m.Header), Tier: em.Tier}}
		}
		d.Mods[string(m.Type)+"Mods"] = append(d.Mods[string(m.Type)+"Mods"], em)
	}
	return d
}

// phoenixRevaluer is a Revaluer on the recorded phoenix ring pool, its
// clock at poolNow + after when it is made; at the check's time when the
// Result says so.
func phoenixRevaluer(t *testing.T, at time.Time, after time.Duration) (*Revaluer, *fakeClock, poolEstimate) {
	t.Helper()
	rules := modvalue.Default()
	class, mine, ls := loadPoolWith(t, filepath.Join("testdata", "pools", "ring_phoenix_eye.json"), rules)
	item, matcher := loadedPoolItem(class, mine)
	summary := mineSummaryWith(item, matcher, rules)
	for i := range ls {
		c := compareIn(class, summary, ls[i].Item)
		ls[i].Cmp = &c
	}
	check := estimatePoolWith(slices.Clone(ls), class, poolNow, defaultParams())
	clock := &fakeClock{now: poolNow.Add(after)}
	deps := Deps{Stats: matcher, GameLookup: fakeLookup{}, Mods: rules, CacheDir: t.TempDir(), Clock: clock}
	rv, err := NewRevaluer(context.Background(), &Result{Item: item, League: testLeague, Mine: summary, Compared: ls, EstimatedAt: at}, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	return rv, clock, check
}

// V0 is the check's estimate, whenever the first Value comes. On the phoenix ring a listing
// fresh at the check's time stops being fresh 36 min later, which moves the pool's estimate
// (0.163 → 0.065 div): a Revaluer made then, or valuing then, still reads the check's V0, from
// the Result's EstimatedAt, or without one from when it was made.
func TestRevaluerV0AtTheCheckTime(t *testing.T) {
	later := 40 * time.Minute
	rv, clock, check := phoenixRevaluer(t, poolNow, later) // made 40 min after the check
	moved := estimatePoolWith(slices.Clone(rv.pool), rv.class, clock.Now(), defaultParams())
	if moved.Value == check.Value {
		t.Fatalf("the estimate does not move 40 min later (%v): no test", check.Value)
	}
	if _, _, _, _, v0 := rv.Model(); v0 != check.Value || rv.Value(rv.item).Divine != check.Value {
		t.Errorf("made later: V0 %v, want the check's %v (not %v)", v0, check.Value, moved.Value)
	}

	rv, clock, check = phoenixRevaluer(t, time.Time{}, 0) // made at the check, no EstimatedAt
	clock.mu.Lock()
	clock.now = clock.now.Add(later)
	clock.mu.Unlock()
	without := rv.Value(withoutMod(rv.item, 1))
	if _, _, _, _, v0 := rv.Model(); v0 != check.Value || rv.Value(rv.item).Divine != check.Value {
		t.Errorf("first Value later: V0 %v, want %v", v0, check.Value)
	}
	if fresh := rv.value(withoutMod(rv.item, 1)); fresh != without {
		t.Errorf("memoised %+v, fresh %+v", without, fresh)
	}
}

// The model of a generation is made once, however many callers ask for it at once.
func TestRevaluerModelOncePerGeneration(t *testing.T) {
	ctx := context.Background()
	api, deps, res, _ := revalueRun(t, 5)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	api.prices = []trade.Price{div(1), div(2), div(3), div(4), div(5), div(4), div(6)}
	api.items = []map[string]any{likeMine(), likeMine(), likeMine(), likeMine(), likeMine(), likeMineWith("+80 to maximum Life"), likeMineWith("+80 to maximum Life")}
	api.mu.Unlock()
	if added, err := rv.Search(ctx, withFire(res.Item, 40), nil); added != 2 || err != nil {
		t.Fatalf("search: %d, %v", added, err)
	}
	// The first caller to make the model holds it until every caller has
	// started; without the once, each would make it.
	var made atomic.Int32
	release := make(chan struct{})
	rv.afterSnapshot = func() { made.Add(1); <-release }
	var wg, started sync.WaitGroup
	models := make([][2]float64, 8)
	for i := range models {
		wg.Add(1)
		started.Add(1)
		go func() {
			defer wg.Done()
			started.Done()
			b, n, _, _, v0 := rv.Model()
			models[i] = [2]float64{b * float64(n), v0}
		}()
	}
	started.Wait()
	close(release)
	wg.Wait()
	if made.Load() != 1 {
		t.Errorf("the model was made %d times", made.Load())
	}
	for _, m := range models[1:] {
		if m != models[0] {
			t.Errorf("models %v", models)
		}
	}
}

// A changed item whose slots are not known (a line without its affix side) while the checked
// item's are is not valued: no silent Δu without the open-slot term.
func TestRevaluerSlotsUnknown(t *testing.T) {
	pc := loadPoolCase(t, "skull_whorl")
	sideless := func(it *parser.Item, affix parser.Affix) *parser.Item {
		c := *it
		c.Mods = append(slices.Clone(it.Mods), parser.Mod{Type: parser.ModExplicit, Affix: affix, Tier: 9, Text: "+10% to Cold Resistance",
			Values: []float64{10}, Header: 99})
		return &c
	}
	if v := pc.rv.Value(sideless(pc.item, "")); v.Unpriced != UnpricedSlots || UnpricedSlots != "slots" {
		t.Errorf("a line without its side: %+v", v)
	}
	if v := pc.rv.Value(sideless(pc.item, parser.AffixSuffix)); v.Unpriced != "" {
		t.Errorf("with its side: %+v", v)
	}
}
