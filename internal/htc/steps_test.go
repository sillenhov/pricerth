package htc

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// walks skips a test that evaluates every step of a rare item under -short: under the race detector
// one such evaluation takes several seconds. The full run keeps them.
func walks(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("evaluates every step of a rare item (full run only)")
	}
}

var (
	sharedMu    sync.Mutex
	sharedItems = map[string]*Item{}
)

// shared reads a test item once for the test binary, so the tables an Item keeps are evaluated once
// for every test that asks. "magic ring" and "magic ring, full" are the rings magicRing derives.
func shared(t *testing.T, name string) *Item {
	t.Helper()
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if it := sharedItems[name]; it != nil {
		return it
	}
	var text string
	switch name {
	case "magic ring":
		text = magicRing(t, false)
	case "magic ring, full":
		text = magicRing(t, true)
	default:
		text = itemText(t, name)
	}
	it, err := engine(t).ReadText(text)
	if err != nil {
		t.Fatal(err)
	}
	sharedItems[name] = it
	return it
}

// craftableItems is every test item Craftable accepts, plus the derived Magic rings; under -short only
// the Normal and Magic rings.
func craftableItems(t *testing.T) map[string]*Item {
	t.Helper()
	names := []string{"magic ring", "magic ring, full", "ring_normal_sapphire.txt"}
	if !testing.Short() {
		files, err := filepath.Glob(filepath.Join("testdata", "items", "*.txt"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if !strings.HasPrefix(filepath.Base(f), "currency_") {
				names = append(names, filepath.Base(f))
			}
		}
	}
	out := map[string]*Item{}
	for _, name := range names {
		if it := shared(t, name); it.Craftable() == nil {
			out[name] = it
		}
	}
	for _, must := range []string{"magic ring", "ring_normal_sapphire.txt"} {
		if out[must] == nil {
			t.Fatalf("%s is not craftable", must)
		}
	}
	if !testing.Short() && (out["ring_skull_whorl.txt"] == nil || out["ring_dire_nail.txt"] == nil || out["bow_plague_strike.txt"] == nil) {
		t.Fatal("a rare test item is not craftable")
	}
	return out
}

// catalogueOf is every step the glue evaluates on the item, with names, without evaluating any.
func catalogueOf(t *testing.T, it *Item) []Step {
	t.Helper()
	out, err := engine(t).call("htcCatalogue", string(it.state))
	if err != nil {
		t.Fatal(err)
	}
	var cat struct {
		Steps []stepJSON `json:"steps"`
	}
	if err := json.Unmarshal([]byte(out), &cat); err != nil {
		t.Fatal(err)
	}
	steps := make([]Step, len(cat.Steps))
	for i, s := range cat.Steps {
		steps[i] = (&tableJSON{Step: s}).step()
	}
	return steps
}

func stepsOf(t *testing.T, it *Item) []Step {
	t.Helper()
	steps, err := engine(t).Steps(it)
	if err != nil {
		t.Fatal(err)
	}
	return steps
}

func find(steps []Step, currency, strength, omen string) (Step, bool) {
	i := slices.IndexFunc(steps, func(s Step) bool {
		return s.Currency == currency && s.Strength == strength && s.Omen == omen
	})
	if i < 0 {
		return Step{}, false
	}
	return steps[i], true
}

func outcomesOf(t *testing.T, it *Item, s Step) *Distribution {
	t.Helper()
	d, err := engine(t).Outcomes(it, s)
	if err != nil {
		t.Fatalf("Outcomes(%s): %v", s, err)
	}
	return d
}

func addedMods(d *Distribution) map[string]bool {
	mods := map[string]bool{}
	for _, o := range d.Outcomes {
		if o.Added != nil {
			mods[o.Added.ModID] = true
		}
	}
	return mods
}

// TestListedTablesAreWellFormed holds what Steps and Outcomes hand out to what check does not test:
// listed and withheld do not overlap, every withheld step says why, outcomes come most likely first,
// and every roll carries the game's tier as Roll documents it.
func TestListedTablesAreWellFormed(t *testing.T) {
	e := engine(t)
	for name, it := range craftableItems(t) {
		t.Run(name, func(t *testing.T) {
			steps := stepsOf(t, it)
			withheld, err := e.Withheld(it)
			if err != nil {
				t.Fatal(err)
			}
			if len(steps)+len(withheld) != len(catalogueOf(t, it)) {
				t.Errorf("%d listed and %d withheld of %d steps", len(steps), len(withheld), len(catalogueOf(t, it)))
			}
			for _, w := range withheld {
				if !errors.Is(w, ErrNoEffect) && !errors.Is(w, ErrInconsistent) && !errors.Is(w, ErrTimeout) {
					t.Errorf("withheld %s: %v is not ErrNoEffect, ErrInconsistent or ErrTimeout", w.Step, w)
				}
				if slices.ContainsFunc(steps, func(s Step) bool { return s.key() == w.Step.key() }) {
					t.Errorf("%s is both listed and withheld", w.Step)
				}
			}
			for _, s := range steps {
				d := outcomesOf(t, it, s)
				if len(d.Outcomes) == 0 {
					t.Errorf("%s: listed with no outcome", s)
				}
				for i, o := range d.Outcomes {
					if i > 0 && o.P > d.Outcomes[i-1].P {
						t.Errorf("%s: outcomes not most likely first", s)
					}
					if o.Removed < -1 || o.Removed >= len(it.Mods) {
						t.Errorf("%s: Removed = %d of %d", s, o.Removed, len(it.Mods))
					}
					if a := o.Added; a != nil {
						checkRoll(t, s, a)
					}
				}
			}
		})
	}
}

// checkRoll: an ordinary roll has the game's tier and no essence; a crafted roll names its essence
// and has the game's tier or, together, no tier and no name.
func checkRoll(t *testing.T, s Step, a *Roll) {
	t.Helper()
	crafted := a.Source == "essence" || a.Source == "perfect_essence"
	switch {
	case !crafted && (a.Tier < 1 || a.TierName == "" || a.Essence != ""):
		t.Errorf("%s: ordinary roll %s tier %d %q essence %q", s, a.ModID, a.Tier, a.TierName, a.Essence)
	case crafted && (a.Essence == "" || a.Tier < 0 || (a.Tier == 0) != (a.TierName == "")):
		t.Errorf("%s: crafted roll %s tier %d %q essence %q", s, a.ModID, a.Tier, a.TierName, a.Essence)
	case len(a.Ranges) == 0 && strings.Contains(a.Text, "#"):
		t.Errorf("%s: roll %s has no ranges for %q", s, a.ModID, a.Text)
	}
}

// ---- check, on hand-made tables ----------------------------------------------------------------

// handItem is a level-60 Rare with two prefixes (the second fractured) and three suffixes.
func handItem() *Item {
	mods := []Placed{
		{ModID: "Life", Side: "prefix", Groups: []string{"IncreasedLife"}},
		{ModID: "Mana", Side: "prefix", Groups: []string{"IncreasedMana"}, Fractured: true},
		{ModID: "Cold", Side: "suffix", Groups: []string{"ColdResistance"}},
		{ModID: "Fire", Side: "suffix", Groups: []string{"FireResistance"}},
		{ModID: "Rarity", Side: "suffix", Groups: []string{"ItemFoundRarityIncrease"}},
	}
	it := &Item{Mods: slices.Clone(mods), Level: 60, Rarity: "rare", MaxPrefixes: 3, MaxSuffixes: 3}
	it.r = reading{mods: mods, rarity: "rare", level: 60, maxPrefixes: 3, maxSuffixes: 3}
	return it
}

func roll(id, side string, level int, groups ...string) *Roll {
	return &Roll{ModID: id, Side: side, ItemLevel: level, Groups: groups, Tier: 1, TierName: id}
}

// TestCheckRejectsEachBrokenRule feeds check tables that are right but for one thing, and expects
// each to be rejected with the name of the rule it breaks.
func TestCheckRejectsEachBrokenRule(t *testing.T) {
	armour := roll("Armour", "prefix", 50, "Armour")
	evasion := roll("Evasion", "prefix", 40, "Evasion")
	exalt := func(name, omen string, outcomes ...Outcome) *Distribution {
		return &Distribution{Step: Step{Currency: "exalt", Omen: omen, Name: name, OmenName: omen}, Exclusive: true, Outcomes: outcomes}
	}
	add := func(p float64, r *Roll) Outcome { return Outcome{P: p, Removed: -1, Added: r} }
	remove := func(p float64, i int) Outcome { return Outcome{P: p, Removed: i} }
	swap := func(p float64, i int, r *Roll) Outcome { return Outcome{P: p, Removed: i, Added: r} }
	step := func(currency, omen string, exclusive bool, offers int, outcomes ...Outcome) *Distribution {
		return &Distribution{Step: Step{Currency: currency, Omen: omen, OmenName: omen}, Exclusive: exclusive, Offers: offers, Outcomes: outcomes}
	}

	// Tables that keep every rule.
	for _, d := range []*Distribution{
		exalt("Exalted Orb", "", add(0.6, armour), add(0.4, evasion)),
		exalt("Exalted Orb", "OmenofSinistralExaltation", add(1, armour)),
		step("annul", "OmenofDextralAnnulment", true, 0, remove(0.5, 2), remove(0.25, 3), remove(0.25, 4)),
		step("chaos", "OmenofSinistralErasure", true, 0, swap(0.5, 0, armour), swap(0.5, 0, evasion)),
		step("desecrate", "", false, 3, add(0.7, armour), add(0.3, evasion)),
	} {
		if err := handItem().check(d); err != nil {
			t.Errorf("%s %s: %v", d.Step.Currency, d.Step.Omen, err)
		}
	}

	for _, tc := range []struct {
		what string
		d    *Distribution
		rule string
	}{
		{"P sum off by 1e-6", exalt("Exalted Orb", "", add(0.6, armour), add(0.4-1e-6, evasion)), ruleSum},
		{"an unsided chaos table sums to 0.5", step("chaos", "", true, 0, swap(0.5, 0, armour)), ruleSum},
		{"a P of 0", exalt("Exalted Orb", "", add(1, armour), add(0, evasion)), ruleProbability},
		{"a P above 1", exalt("Exalted Orb", "", add(1.5, armour)), ruleProbability},
		{"a P of NaN", exalt("Exalted Orb", "", add(math.NaN(), armour)), ruleProbability},
		{"a fractured modifier removed", step("annul", "", true, 0, remove(0.5, 0), remove(0.5, 1)), ruleFractured},
		{"a tier above the item level", exalt("Exalted Orb", "", add(1, roll("Armour", "prefix", 61, "Armour"))), ruleItemLevel},
		{"an excluded group added", exalt("Exalted Orb", "", add(1, roll("Life2", "prefix", 10, "IncreasedLife"))), ruleGroup},
		{"a full side added to", exalt("Exalted Orb", "", add(1, roll("Lightning", "suffix", 10, "LightningResistance"))), ruleFullSide},
		{"Sinistral Exaltation adds a suffix", exalt("Exalted Orb", "OmenofSinistralExaltation", add(0.5, armour), add(0.5, roll("X", "suffix", 1, "X"))), ruleOmenSide},
		{"Dextral Necromancy adds a prefix", step("desecrate", "OmenofDextralNecromancy", false, 3, add(1, armour)), ruleOmenSide},
		{"Dextral Erasure removes a prefix", step("chaos", "OmenofDextralErasure", true, 0, swap(1, 0, armour)), ruleOmenSide},
		{"Sinistral Annulment removes a suffix", step("annul", "OmenofSinistralAnnulment", true, 0, remove(1, 2)), ruleOmenSide},
		{"Dextral Crystallisation removes a prefix", step("perfect-essence", "OmenofDextralCrystallisation", true, 0, swap(1, 0, armour)), ruleOmenSide},
		{"a desecration marked exclusive", step("desecrate", "", true, 3, add(1, armour)), ruleShape},
		{"a desecration offering 2", step("desecrate", "", false, 2, add(1, armour)), ruleShape},
		{"an exalt that is not exclusive", step("exalt", "", false, 0, add(1, armour)), ruleShape},
		{"an annulment with offers", step("annul", "", true, 3, remove(1, 0)), ruleShape},
	} {
		err := handItem().check(tc.d)
		if err == nil {
			t.Errorf("%s: accepted", tc.what)
			continue
		}
		if !strings.Contains(err.Error(), `"`+tc.rule+`"`) {
			t.Errorf("%s: %v; want the rule %q named", tc.what, err, tc.rule)
		}
	}

	// The rules hold against the item as read, whatever the caller does to Item.Mods.
	it := handItem()
	it.Mods[1].Fractured = false
	it.Mods = it.Mods[:1]
	if err := it.check(step("annul", "", true, 0, remove(1, 1))); err == nil || !strings.Contains(err.Error(), ruleFractured) {
		t.Errorf("after the caller edits Item.Mods: %v", err)
	}
}

// TestBuildRejectsRowsItCannotPlace: a row naming a modifier the item does not have, or one the
// dictionary does not describe, withholds the step.
func TestBuildRejectsRowsItCannotPlace(t *testing.T) {
	it := handItem()
	table := func(rows ...rowJSON) *tableJSON {
		return &tableJSON{Step: stepJSON{Currency: "annul"}, Exclusive: true, Outcomes: rows}
	}
	for _, tc := range []struct {
		what string
		r    *tableJSON
	}{
		{"removes index 5 of 5", table(rowJSON{P: 1, Removed: 5, Tier: -1})},
		{"removes index -2", table(rowJSON{P: 1, Removed: -2, Tier: -1})},
		{"adds an undescribed modifier", table(rowJSON{P: 1, Removed: -1, Added: "Nowhere", Tier: 0})},
		{"adds nothing at a tier", table(rowJSON{P: 1, Removed: 0, Tier: 2})},
	} {
		if _, err := it.build(tc.r, map[string]*modJSON{}); !errors.Is(err, ErrInconsistent) {
			t.Errorf("%s: err = %v, want ErrInconsistent", tc.what, err)
		}
	}
	if _, err := it.build(&tableJSON{Step: stepJSON{Currency: "annul"}, Error: "boom"}, nil); !errors.Is(err, ErrInconsistent) || !strings.Contains(err.Error(), "boom") {
		t.Errorf("a table that threw: %v", err)
	}
}

// ---- Steps and Outcomes on the test items ------------------------------------------------------

// TestOutcomesRefusesUnknownSteps: Outcomes answers only for the steps of the item's catalogue.
func TestOutcomesRefusesUnknownSteps(t *testing.T) {
	e := engine(t)
	head, _, _ := strings.Cut(itemText(t, "ring_skull_whorl.txt"), "{ Prefix Modifier")
	bare, err := e.ReadText(head)
	if err != nil || bare.Craftable() != nil || len(bare.Mods) != 0 || bare.Rarity != "rare" {
		t.Fatalf("a Rare ring with no modifier: %v %v", err, bare.Craftable())
	}
	magic := shared(t, "magic ring")
	unknown := func(what string, it *Item, s Step, reason string) {
		t.Helper()
		_, err := e.Outcomes(it, s)
		var se *StepError
		if !errors.Is(err, ErrUnknownStep) || !errors.As(err, &se) || !strings.Contains(se.Reason, reason) {
			t.Errorf("%s: err = %v, want a *StepError wrapping ErrUnknownStep saying %q", what, err, reason)
		}
	}
	unknown("a Transmutation on a Rare", bare, Step{Currency: "transmute"}, "not a step")
	unknown("Whittling on an Exalted Orb", bare, Step{Currency: "exalt", Omen: "OmenofWhittling"}, `takes no omen "OmenofWhittling"`)
	unknown("a Chaos Orb on a Magic ring", magic, Step{Currency: "chaos"}, "not a step")
	unknown("a bow's essence on a ring", magic, Step{Currency: "essence", Strength: "greater", Variant: "Bows/Essence_PhysicalDamage"}, "not a step")
	unknown("a made-up currency", magic, Step{Currency: "mirror"}, "not a step")
	stepsOf(t, magic) // the same answers once the item's tables are kept
	unknown("a Chaos Orb on a Magic ring, kept tables", magic, Step{Currency: "chaos"}, "not a step")
	unknown("an Exaltation omen on an augment, kept tables", magic, Step{Currency: "augment", Omen: "OmenofSinistralExaltation"}, "not a step")
}

// TestCraftedRollsAreNamedAsTheGame: an essence's roll carries the game's tier, that of the one
// ordinary tier with the same side, template and ranges (the game prints a crafted modifier under it:
// the three real crafted copies show this), or no tier when there is none.
func TestCraftedRollsAreNamedAsTheGame(t *testing.T) {
	e := engine(t)
	try := func(it *Item, name string) *Distribution {
		t.Helper()
		for _, s := range catalogueOf(t, it) {
			if s.Name != name {
				continue
			}
			if d, err := e.Outcomes(it, s); err == nil {
				return d
			}
		}
		t.Fatalf("no %s step gives a table", name)
		return nil
	}
	// Essence of Hysteria on the Rift Eye adds mana regeneration at [50, 59]: the ranges of the ordinary
	// suffix "of Euphoria", tier 2.
	d := try(shared(t, "ring_rift_eye.txt"), "Essence of Hysteria")
	for _, o := range d.Outcomes {
		a := o.Added
		if a == nil || a.Essence != "Essence of Hysteria" || a.TierName != "of Euphoria" || a.Tier != 2 ||
			!slices.Equal(a.Ranges, [][2]float64{{50, 59}}) || a.Side != "suffix" {
			t.Fatalf("Essence of Hysteria adds %+v; want the game's \"of Euphoria\" (Tier: 2) at [50 59]", a)
		}
	}
	// The Swift Alloy's cast speed at [7, 9] has no ordinary twin on a ring: its game tier is not known.
	d = try(shared(t, "ring_skull_whorl.txt"), "Swift Alloy")
	for _, o := range d.Outcomes {
		a := o.Added
		if a == nil || a.Essence != "Swift Alloy" || a.Tier != 0 || a.TierName != "" || !slices.Equal(a.Ranges, [][2]float64{{7, 9}}) {
			t.Fatalf("Swift Alloy adds %+v; want no game tier", a)
		}
	}
	// An ordinary roll keeps its own tier and names no essence.
	s := Step{Currency: "exalt"}
	for _, o := range outcomesOf(t, shared(t, "ring_dire_nail.txt"), s).Outcomes {
		checkRoll(t, s, o.Added)
	}
}

func TestDireNailExaltedOrbs(t *testing.T) {
	e := engine(t)
	it := shared(t, "ring_dire_nail.txt")
	for _, tc := range []struct {
		strength       string
		outcomes, mods int
		listed         bool
	}{
		{strength: "", outcomes: 121, mods: 27, listed: true},
		{strength: "greater", outcomes: 30, mods: 25, listed: true},
		{strength: "perfect", listed: false}, // nothing in the ring pool at item level 50 and up fits a level-51 ring
	} {
		s := Step{Currency: "exalt", Strength: tc.strength}
		d, err := e.Outcomes(it, s)
		if !tc.listed {
			if !errors.Is(err, ErrNoEffect) {
				t.Errorf("exalt %q: err = %v, want ErrNoEffect", tc.strength, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("exalt %q: %v", tc.strength, err)
		}
		if len(d.Outcomes) != tc.outcomes || len(addedMods(d)) != tc.mods {
			t.Errorf("%s: %d outcomes over %d modifiers; want %d over %d", d.Step.Name, len(d.Outcomes), len(addedMods(d)), tc.outcomes, tc.mods)
		}
		if d.Assumed {
			t.Errorf("%s: Assumed on a ring, whose weights are all published", d.Step.Name)
		}
		for _, o := range d.Outcomes {
			if o.Removed != -1 {
				t.Errorf("%s removes %d", d.Step.Name, o.Removed)
			}
		}
	}
}

func TestSkullWhorlFullItem(t *testing.T) {
	walks(t)
	e := engine(t)
	it := shared(t, "ring_skull_whorl.txt")
	steps := stepsOf(t, it)
	for _, s := range steps {
		if s.Currency == "exalt" || s.Currency == "desecrate" {
			t.Errorf("%s %s listed on a full item", s.Name, s.OmenName)
		}
	}
	for _, c := range []string{"annul", "chaos"} {
		if _, ok := find(steps, c, "", ""); !ok {
			t.Errorf("no %s step", c)
		}
	}
	chaos, _ := find(steps, "chaos", "", "")
	d := outcomesOf(t, it, chaos)
	removed := map[int]bool{}
	for _, o := range d.Outcomes {
		removed[o.Removed] = true
		if o.Removed < 0 || o.Added == nil {
			t.Errorf("chaos outcome %+v", o)
		}
	}
	if len(removed) != 6 {
		t.Errorf("chaos removes %d distinct modifiers, want all 6", len(removed))
	}
	// The engine's Omen of Light removes only a desecrated-pool modifier; "of Raiding" is an ordinary
	// one the game shows as desecrated, so the engine gives nothing (design D2: the advisor's rule).
	if _, ok := find(steps, "annul", "", "OmenofLight"); ok {
		t.Error("Omen of Light listed on the Skull Whorl")
	}
	withheld, err := e.Withheld(it)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(withheld, func(w *StepError) bool { return w.Step.Omen == "OmenofLight" && errors.Is(w, ErrNoEffect) }) {
		t.Error("Omen of Light not withheld with ErrNoEffect")
	}
}

func TestWhittlingRemovesTheLowestLevelModifier(t *testing.T) {
	for _, name := range []string{"ring_skull_whorl.txt", "ring_dire_nail.txt"} {
		it := shared(t, name)
		lowest, ties := -1, 0
		for i, p := range it.Mods {
			switch {
			case lowest < 0 || p.ItemLevel < it.Mods[lowest].ItemLevel:
				lowest, ties = i, 1
			case p.ItemLevel == it.Mods[lowest].ItemLevel:
				ties++
			}
		}
		if ties != 1 {
			t.Fatalf("%s: %d modifiers share the lowest level", name, ties)
		}
		for _, o := range outcomesOf(t, it, Step{Currency: "chaos", Omen: "OmenofWhittling"}).Outcomes {
			if o.Removed != lowest {
				t.Errorf("%s: Whittling removes %s (level %d), not %s (level %d)", name,
					it.Mods[o.Removed].TierName, it.Mods[o.Removed].ItemLevel, it.Mods[lowest].TierName, it.Mods[lowest].ItemLevel)
				break
			}
		}
	}
}

// TestDesecrationIsOneDrawOfThree: N10 — a Gnawed and a Preserved bone are the same draw (the glue
// gives both no floor; this pins that), and an Ancient bone draws only from tiers of level 40 and up.
func TestDesecrationIsOneDrawOfThree(t *testing.T) {
	it := shared(t, "ring_dire_nail.txt")
	tables := map[string]*Distribution{}
	name := regexp.MustCompile(`^(Gnawed|Preserved|Ancient) (Jawbone|Rib|Collarbone)$`)
	for _, s := range catalogueOf(t, it) {
		if s.Currency == "desecrate" && s.Omen == "" {
			if !name.MatchString(s.Name) {
				t.Errorf("bone name %q", s.Name)
			}
			tables[s.Strength] = outcomesOf(t, it, s)
		}
	}
	gnawed, preserved, ancient := tables["gnawed"], tables["preserved"], tables["ancient"]
	if gnawed == nil || preserved == nil || ancient == nil {
		t.Fatalf("bones %v; want Gnawed, Preserved and Ancient", tables)
	}
	if len(gnawed.Outcomes) != len(preserved.Outcomes) {
		t.Fatalf("Gnawed %d outcomes, Preserved %d", len(gnawed.Outcomes), len(preserved.Outcomes))
	}
	for i := range gnawed.Outcomes {
		g, p := gnawed.Outcomes[i], preserved.Outcomes[i]
		if g.P != p.P || g.Added.ModID != p.Added.ModID || g.Added.Tier != p.Added.Tier {
			t.Errorf("Gnawed and Preserved differ at %d: %+v %+v", i, g.Added, p.Added)
			break
		}
	}
	if len(ancient.Outcomes) >= len(gnawed.Outcomes) {
		t.Errorf("Ancient %d outcomes, Gnawed %d: the floor removes nothing", len(ancient.Outcomes), len(gnawed.Outcomes))
	}
	for _, o := range ancient.Outcomes {
		if o.Added.ItemLevel < 40 {
			t.Errorf("Ancient bone draws %s %s of level %d", o.Added.ModID, o.Added.TierName, o.Added.ItemLevel)
		}
	}
	// Desecrated modifiers need item level 65: none on the level-51 Dire Nail, some on the Rift Eye.
	for _, tc := range []struct {
		name       string
		desecrated bool
	}{{"ring_dire_nail.txt", false}, {"ring_rift_eye.txt", true}} {
		it := shared(t, tc.name)
		var desecrated bool
		for _, s := range catalogueOf(t, it) {
			if s.Currency == "desecrate" && s.Strength == "preserved" && s.Omen == "" {
				for _, o := range outcomesOf(t, it, s).Outcomes {
					desecrated = desecrated || o.Added.Source == "desecrated"
				}
			}
		}
		if desecrated != tc.desecrated {
			t.Errorf("%s: a bone draws a desecrated modifier = %v, want %v", tc.name, desecrated, tc.desecrated)
		}
	}
}

func TestStepNamesAreTheGames(t *testing.T) {
	upstreamOnly := regexp.MustCompile(`^Perfect Essence of (Hysteria|Delirium|Horror|Insanity|the Abyss|the Breach)$|Runebinders|Runefathers`)
	omen := regexp.MustCompile(`^Omen of (the )?[A-Z]`)
	seen := map[string]bool{}
	files, err := filepath.Glob(filepath.Join("testdata", "items", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"magic ring"}
	for _, f := range files {
		if !strings.HasPrefix(filepath.Base(f), "currency_") {
			names = append(names, filepath.Base(f))
		}
	}
	for _, name := range names {
		it := shared(t, name)
		if it.Craftable() != nil {
			continue
		}
		for _, s := range catalogueOf(t, it) {
			seen[s.Name], seen[s.OmenName] = true, true
			if s.Name == "" || upstreamOnly.MatchString(s.Name) {
				t.Errorf("%s: name %q", s, s.Name)
			}
			if (s.Omen == "") != (s.OmenName == "") || s.Omen != "" && !omen.MatchString(s.OmenName) {
				t.Errorf("%s: omen name %q", s, s.OmenName)
			}
		}
	}
	for _, n := range []string{"Exalted Orb", "Greater Chaos Orb", "Perfect Exalted Orb", "Orb of Annulment", "Essence of Hysteria",
		"Perfect Essence of the Body", "Orb of Transmutation", "Gnawed Collarbone", "Omen of the Liege"} {
		if !seen[n] {
			t.Errorf("no step named %q", n)
		}
	}
}

// TestAssumedIsPerStep checks the narrow rule: a step is Assumed only when an inferred weight is in
// one of its draws. Amulets carry three placeholder suffix tiers (+# to Level of all Trap Skills), in
// the family of the Sorrow Rosary's "+3 to Level of all Projectile Skills": with that suffix on the
// item they are excluded, and without it they are drawn.
func TestAssumedIsPerStep(t *testing.T) {
	rosary := shared(t, "amulet_sorrow_rosary.txt")
	if outcomesOf(t, rosary, Step{Currency: "exalt"}).Assumed {
		t.Errorf("Sorrow Rosary exalt: Assumed though its placeholder family is taken")
	}
	text := itemText(t, "amulet_sorrow_rosary.txt")
	cut := "{ Suffix Modifier \"of the Sharpshooter\" (Tier: 1) }\n+3 to Level of all Projectile Skills\n"
	if !strings.Contains(text, cut) {
		t.Fatal("no Sharpshooter suffix to cut")
	}
	it, err := engine(t).ReadText(strings.Replace(text, cut, "", 1))
	if err != nil || it.Craftable() != nil {
		t.Fatalf("rosary without its gem-level suffix: %v %v", err, it.Craftable())
	}
	for _, tc := range []struct {
		s       Step
		assumed bool
	}{
		{Step{Currency: "exalt"}, true},
		{Step{Currency: "exalt", Omen: "OmenofSinistralExaltation"}, false},
		{Step{Currency: "exalt", Omen: "OmenofDextralExaltation"}, true},
		{Step{Currency: "annul"}, false},
	} {
		d := outcomesOf(t, it, tc.s)
		if d.Assumed != tc.assumed {
			t.Errorf("%s: Assumed = %v, want %v", tc.s, d.Assumed, tc.assumed)
		}
		inferred := false
		for _, o := range d.Outcomes {
			inferred = inferred || o.Added != nil && o.Added.Assumed
		}
		if inferred != tc.assumed {
			t.Errorf("%s: an outcome's roll is assumed = %v", tc.s, inferred)
		}
	}
	if !it.WeightsAssumed {
		t.Error("Amulets: the base-wide WeightsAssumed is false")
	}
}

func TestMagicAndNormalSteps(t *testing.T) {
	e := engine(t)
	one := shared(t, "magic ring")
	steps := stepsOf(t, one)
	aug, ok := find(steps, "augment", "", "")
	if !ok {
		t.Fatalf("no augment on a one-prefix Magic ring: %v", steps)
	}
	for _, o := range outcomesOf(t, one, aug).Outcomes {
		if o.Added.Side != "suffix" {
			t.Errorf("augment adds a %s to a Magic item whose prefix is taken", o.Added.Side)
			break
		}
	}
	for _, c := range []string{"regal", "annul"} {
		if _, ok := find(steps, c, "", ""); !ok {
			t.Errorf("no %s on a Magic ring", c)
		}
	}
	if !slices.ContainsFunc(steps, func(s Step) bool { return s.Currency == "essence" }) {
		t.Error("no essence on a Magic ring")
	}
	if _, ok := find(stepsOf(t, shared(t, "magic ring, full")), "augment", "", ""); ok {
		t.Error("augment listed on a full Magic ring")
	}

	// A level-12 ring: the Greater and Perfect floors (55, 70) leave nothing to roll.
	white := shared(t, "ring_normal_sapphire.txt")
	ws := stepsOf(t, white)
	if len(ws) != 1 || ws[0].Name != "Orb of Transmutation" {
		t.Errorf("white ring steps %v; want the Orb of Transmutation only", ws)
	}
	for _, strength := range []string{"greater", "perfect"} {
		if _, err := e.Outcomes(white, Step{Currency: "transmute", Strength: strength}); !errors.Is(err, ErrNoEffect) {
			t.Errorf("%s transmute on a level-12 ring: err = %v, want ErrNoEffect", strength, err)
		}
	}
}

// ---- one step's failure is that step's alone ----------------------------------------------------

// faultyEngine is a fresh Engine whose glue evaluates one step with `body` instead (JavaScript run
// in place of the step's evaluation: a throw, an endless loop).
func faultyEngine(t *testing.T, currency, strength, body string) *Engine {
	t.Helper()
	return engineWith(t, `(function () {
		var evaluateAsBuilt = evaluate;
		evaluate = function (item, at, step, dict) {
			if (step.currency === '`+currency+`' && step.strength === '`+strength+`') { `+body+` }
			return evaluateAsBuilt(item, at, step, dict);
		};
	})();`)
}

func withheldFor(t *testing.T, e *Engine, it *Item) map[string]*StepError {
	t.Helper()
	withheld, err := e.Withheld(it)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*StepError{}
	for _, w := range withheld {
		out[w.Step.String()] = w
	}
	return out
}

// TestOneBadTableIsWithheldAlone: a table the glue throws on is withheld as inconsistent, and every
// other step is listed as it would be.
func TestOneBadTableIsWithheldAlone(t *testing.T) {
	want := stepsOf(t, shared(t, "magic ring"))
	if _, ok := find(want, "regal", "", ""); !ok {
		t.Fatal("no Regal Orb on the Magic ring")
	}
	e := faultyEngine(t, "regal", "", `throw new Error('an injected fault');`)
	it, err := e.ReadText(magicRing(t, false))
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.Steps(it)
	if err != nil {
		t.Fatalf("Steps with one faulty table: %v", err)
	}
	var wantKeys, gotKeys []string
	for _, s := range want {
		if s.Currency != "regal" || s.Strength != "" {
			wantKeys = append(wantKeys, s.String())
		}
	}
	for _, s := range got {
		gotKeys = append(gotKeys, s.String())
	}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Errorf("listed %q; want every step but the Regal Orb: %q", gotKeys, wantKeys)
	}
	w := withheldFor(t, e, it)["regal"]
	if w == nil || !errors.Is(w, ErrInconsistent) || !strings.Contains(w.Reason, "an injected fault") {
		t.Errorf("the Regal Orb is withheld as %v; want ErrInconsistent with the fault", w)
	}
}

// TestStepsFallBackWhenTheBatchRunsOut: when evaluating every step at once runs out of time, each step
// is evaluated on its own: the fast ones are listed, the slow one and those the time left does not
// reach are withheld with ErrTimeout.
func TestStepsFallBackWhenTheBatchRunsOut(t *testing.T) {
	e := faultyEngine(t, "transmute", "greater", `for (;;) {}`)
	it, err := e.ReadText(itemText(t, "ring_normal_sapphire.txt"))
	if err != nil {
		t.Fatal(err)
	}
	e.setBudgetsForTest(200*time.Millisecond, 2*time.Second, time.Minute)
	steps, err := e.Steps(it)
	if err != nil {
		t.Fatalf("Steps: %v", err)
	}
	if len(steps) != 1 || steps[0].Name != "Orb of Transmutation" {
		t.Errorf("listed %v; want the Orb of Transmutation", steps)
	}
	w := withheldFor(t, e, it)
	if g := w["transmute/greater"]; g == nil || !errors.Is(g, ErrTimeout) || !strings.Contains(g.Reason, "took longer than") {
		t.Errorf("the Greater Orb of Transmutation is withheld as %v; want ErrTimeout", g)
	}
	if p := w["transmute/perfect"]; p == nil || !errors.Is(p, ErrNoEffect) {
		t.Errorf("the Perfect Orb of Transmutation is withheld as %v; want ErrNoEffect, as without the fault", p)
	}
	if _, err := e.Outcomes(it, Step{Currency: "transmute", Strength: "greater"}); !errors.Is(err, ErrTimeout) {
		t.Errorf("Outcomes of the step that ran out: %v; want ErrTimeout", err)
	}

	// When the step that hangs is the first, the total runs out on it and the others are not reached.
	e = faultyEngine(t, "transmute", "", `for (;;) {}`)
	it, err = e.ReadText(itemText(t, "ring_normal_sapphire.txt"))
	if err != nil {
		t.Fatal(err)
	}
	e.setBudgetsForTest(200*time.Millisecond, 300*time.Millisecond, 500*time.Millisecond)
	if steps, err := e.Steps(it); err != nil || len(steps) != 0 {
		t.Errorf("Steps: %v, %v; want none listed", steps, err)
	}
	w = withheldFor(t, e, it)
	for key, reason := range map[string]string{"transmute": "took longer than", "transmute/greater": "not reached", "transmute/perfect": "not reached"} {
		if g := w[key]; g == nil || !errors.Is(g, ErrTimeout) || !strings.Contains(g.Reason, reason) {
			t.Errorf("%s is withheld as %v; want ErrTimeout, %q", key, g, reason)
		}
	}
}

// engineWith is a fresh engine, budgets as engine(t)'s, with src run in its interpreter: how a test
// replaces one of the glue's global functions to inject a fault.
func engineWith(t *testing.T, src string) *Engine {
	t.Helper()
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	e.SetBudget(5 * time.Minute)
	if err := e.runForTest(src); err != nil {
		t.Fatal(err)
	}
	return e
}

// verdicts is every step of the item as Steps and Withheld report it: nil for a listed step, else its
// *StepError; order is the catalogue's, which both lists must keep.
func verdicts(t *testing.T, e *Engine, it *Item) (order []string, v map[string]error) {
	t.Helper()
	pos := map[string]int{}
	for i, s := range catalogueOf(t, it) {
		order = append(order, s.String())
		pos[s.String()] = i
	}
	steps, err := e.Steps(it)
	if err != nil {
		t.Fatalf("Steps: %v", err)
	}
	withheld, err := e.Withheld(it)
	if err != nil {
		t.Fatalf("Withheld: %v", err)
	}
	v = map[string]error{}
	var listedKeys, withheldKeys []string
	for _, s := range steps {
		v[s.String()] = nil
		listedKeys = append(listedKeys, s.String())
	}
	for _, w := range withheld {
		v[w.Step.String()] = w
		withheldKeys = append(withheldKeys, w.Step.String())
	}
	byCatalogue := func(a, b string) int { return pos[a] - pos[b] }
	if !slices.IsSortedFunc(listedKeys, byCatalogue) || !slices.IsSortedFunc(withheldKeys, byCatalogue) {
		t.Errorf("not in catalogue order: listed %q, withheld %q", listedKeys, withheldKeys)
	}
	if len(v) != len(order) {
		t.Errorf("%d steps listed or withheld; the catalogue has %d", len(v), len(order))
	}
	return order, v
}

// sameVerdictsBut: the steps come in the same order, and every step not in odd has got's verdict
// equal to want's (listed, or withheld for the same sentinel).
func sameVerdictsBut(t *testing.T, wantOrder, gotOrder []string, want, got map[string]error, odd map[string]bool) {
	t.Helper()
	if !slices.Equal(wantOrder, gotOrder) {
		t.Errorf("steps in order %q; want %q", gotOrder, wantOrder)
	}
	for _, k := range wantOrder {
		if odd[k] {
			continue
		}
		if w, g := want[k], got[k]; (w == nil) != (g == nil) || !sameSentinel(w, g) {
			t.Errorf("%s: %v; want %v, as without the fault", k, g, w)
		}
	}
}

// TestOneStepsFailureIsWithheldAlone: when the batch fails as a whole (not for time), Steps falls back
// to one step at a time, and there a step whose call fails — an engine error, an answer that is not
// JSON, an answer for another step — is withheld as inconsistent while every other step stands.
func TestOneStepsFailureIsWithheldAlone(t *testing.T) {
	wantOrder, want := verdicts(t, engine(t), shared(t, "magic ring"))
	for _, k := range []string{"augment", "regal", "annul"} {
		if want[k] != nil {
			t.Fatalf("%s is not listed on the magic ring: %v", k, want[k])
		}
	}
	e := engineWith(t, `(function () {
		var tableOfAsBuilt = tableOf, responseAsBuilt = response;
		tableOf = function (item, at, step, dict) {
			if (step.currency === 'augment' && step.strength === '') throw new Error('an injected engine failure');
			return tableOfAsBuilt(item, at, step, dict);
		};
		response = function (item, tables, dict) {
			if (tables.length === 1) {
				var s = tables[0].step;
				if (s.currency === 'regal' && s.strength === '') return '{"steps": [';
				if (s.currency === 'annul' && s.omen === '') {
					return responseAsBuilt(item, [Object.assign({}, tables[0], { step: Object.assign({}, s, { omen: 'OmenofLight' }) })], dict);
				}
			}
			return responseAsBuilt(item, tables, dict);
		};
	})();`)
	it, err := e.ReadText(magicRing(t, false))
	if err != nil {
		t.Fatal(err)
	}
	gotOrder, got := verdicts(t, e, it)
	sameVerdictsBut(t, wantOrder, gotOrder, want, got, map[string]bool{"augment": true, "regal": true, "annul": true})
	for k, reason := range map[string]string{"augment": "an injected engine failure", "regal": "htcOutcomes", "annul": "htcOutcomes answered for annul/OmenofLight"} {
		if g := got[k]; !errors.Is(g, ErrInconsistent) || !strings.Contains(g.Error(), reason) {
			t.Errorf("%s is withheld as %v; want ErrInconsistent naming %q", k, g, reason)
		}
	}
}

// TestAModifierTheGlueCannotDescribeWithholdsItsTables: a modifier whose description (modInfo) throws
// withholds the tables that name it, as inconsistent, and no other — in Steps and in Outcomes alike.
func TestAModifierTheGlueCannotDescribeWithholdsItsTables(t *testing.T) {
	base := shared(t, "magic ring")
	wantOrder, want := verdicts(t, engine(t), base)
	listed := stepsOf(t, base)
	naming := map[string][]Step{} // modifier → the listed steps whose outcomes add it
	for _, s := range listed {
		for id := range addedMods(outcomesOf(t, base, s)) {
			naming[id] = append(naming[id], s)
		}
	}
	var ids []string
	for id, ss := range naming {
		if len(ss) < len(listed) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		t.Fatal("every listed step names every modifier")
	}
	slices.Sort(ids)
	x := ids[0]
	e := engineWith(t, `(function () {
		var modInfoAsBuilt = modInfo;
		modInfo = function (base, id) {
			if (id === '`+x+`') throw new Error('an injected fault');
			return modInfoAsBuilt(base, id);
		};
	})();`)
	it, err := e.ReadText(magicRing(t, false))
	if err != nil {
		t.Fatal(err)
	}
	gotOrder, got := verdicts(t, e, it)
	odd := map[string]bool{}
	for _, s := range naming[x] {
		odd[s.String()] = true
	}
	sameVerdictsBut(t, wantOrder, gotOrder, want, got, odd)
	for k := range odd {
		if g := got[k]; !errors.Is(g, ErrInconsistent) || !strings.Contains(g.Error(), x) || !strings.Contains(g.Error(), "an injected fault") {
			t.Errorf("%s is withheld as %v; want ErrInconsistent naming %s and the fault", k, g, x)
		}
	}
	fresh, err := e.ReadText(magicRing(t, false)) // Outcomes before Steps: one htcOutcomes call
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Outcomes(fresh, naming[x][0]); !errors.Is(err, ErrInconsistent) {
		t.Errorf("Outcomes(%s) before Steps: %v; want ErrInconsistent", naming[x][0], err)
	}
}

// TestFallbackRunsCheapStepsFirst: when the item's total runs out during the fallback, the annulments,
// which it runs first, are evaluated as without the budget; the steps it does not reach are withheld
// with ErrTimeout; and both lists keep catalogue order.
func TestFallbackRunsCheapStepsFirst(t *testing.T) {
	wantOrder, want := verdicts(t, engine(t), shared(t, "magic ring"))
	e := engineWith(t, `(function () {
		var evaluateAsBuilt = evaluate;
		evaluate = function (item, at, step, dict) {
			if (step.currency !== 'annul') for (;;) {}
			return evaluateAsBuilt(item, at, step, dict);
		};
	})();`)
	it, err := e.ReadText(magicRing(t, false))
	if err != nil {
		t.Fatal(err)
	}
	e.setBudgetsForTest(100*time.Millisecond, time.Second, 1500*time.Millisecond)
	gotOrder, got := verdicts(t, e, it)
	if !slices.Equal(gotOrder, wantOrder) {
		t.Errorf("steps in order %q; want %q", gotOrder, wantOrder)
	}
	notReached := 0
	for _, k := range wantOrder {
		g := got[k]
		if strings.HasPrefix(k, "annul") {
			if (g == nil) != (want[k] == nil) || !sameSentinel(g, want[k]) {
				t.Errorf("%s: %v; want %v, as without the budget", k, g, want[k])
			}
			continue
		}
		if !errors.Is(g, ErrTimeout) {
			t.Errorf("%s: %v; want ErrTimeout", k, g)
		}
		if g != nil && strings.Contains(g.Error(), "not reached") {
			notReached++
		}
	}
	if notReached == 0 {
		t.Error("no step was left unreached: the budget let the whole fallback finish")
	}
	if g := got["essence/lesser/Rings/Essence_IncreasedLife"]; g == nil || !strings.Contains(g.Error(), "took longer than 1s") {
		t.Errorf("the first essence: %v; want the first step after the annulments to use its whole step budget", g)
	}
}

// TestFallbackChargesOnlyTheItemsOwnCalls: time this item spends waiting for another call to the
// engine is not taken from its total.
func TestFallbackChargesOnlyTheItemsOwnCalls(t *testing.T) {
	e := faultyEngine(t, "transmute", "greater", `for (;;) {}`)
	it, err := e.ReadText(itemText(t, "ring_normal_sapphire.txt"))
	if err != nil {
		t.Fatal(err)
	}
	e.setBudgetsForTest(100*time.Millisecond, 300*time.Millisecond, time.Second)
	start := time.Now()
	done := make(chan error)
	go func() {
		_, err := e.Steps(it)
		done <- err
	}()
	// While the batch runs (100 ms), another call queues for the interpreter; it gets it before the
	// fallback ends and holds it for 1.2 s, more than the item's whole total.
	time.Sleep(30 * time.Millisecond)
	if _, err := e.callForTest(5*time.Second, `(function () { var t = Date.now(); while (Date.now() - t < 1200) {} return ''; })`); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Steps: %v", err)
	}
	if d := time.Since(start); d < 1200*time.Millisecond {
		t.Fatalf("Steps took %v: the other call did not run in the middle of it", d)
	}
	w := withheldFor(t, e, it)
	if g := w["transmute/greater"]; g == nil || !errors.Is(g, ErrTimeout) || !strings.Contains(g.Reason, "took longer than") {
		t.Errorf("transmute/greater: %v; want ErrTimeout", g)
	}
	if p := w["transmute/perfect"]; p == nil || !errors.Is(p, ErrNoEffect) {
		t.Errorf("transmute/perfect: %v; want ErrNoEffect: the other call's 1.2 s is not this item's", p)
	}
}

// TestADuplicatedTableIsWithheldAlone: a batch that answers twice for one step withholds that step as
// inconsistent (which of the two answers is right is not known) and lists every other step as it would.
func TestADuplicatedTableIsWithheldAlone(t *testing.T) {
	wantOrder, want := verdicts(t, engine(t), shared(t, "magic ring"))
	e := engineWith(t, `(function () {
		var responseAsBuilt = response;
		response = function (item, tables, dict) {
			if (tables.length > 1) tables = tables.concat([tables[0]]);
			return responseAsBuilt(item, tables, dict);
		};
	})();`)
	it, err := e.ReadText(magicRing(t, false))
	if err != nil {
		t.Fatal(err)
	}
	gotOrder, got := verdicts(t, e, it)
	sameVerdictsBut(t, wantOrder, gotOrder, want, got, map[string]bool{wantOrder[0]: true})
	if g := got[wantOrder[0]]; !errors.Is(g, ErrInconsistent) || !strings.Contains(g.Error(), "twice") {
		t.Errorf("%s: %v; want ErrInconsistent, answered twice", wantOrder[0], g)
	}
}

// withoutLastGroup is an item's text without its last header group (the copy's last lines).
func withoutLastGroup(t *testing.T, text string) string {
	t.Helper()
	i := strings.LastIndex(text, "\n{ ")
	if i < 0 {
		t.Fatal("no header group")
	}
	j := strings.Index(text[i+1:], "--------")
	if j < 0 {
		return text[:i+1]
	}
	return text[:i+1] + text[i+1+j:]
}

// TestAssumedShare: Distribution.AssumedShare on real items, each expected value worked out by hand
// from the 1.0 data (mods.json: each eligible tier's weight and weightSource; base_items.json: the
// pool), not by the formula in steps.go. Upstream's draw: the normal pool's tiers on the open sides,
// item level at most the item's, no family the item holds (a crafted modifier's families are
// "crafted:…" and hold none), weight over the summed weight. No corpus item or fixture is a sword,
// dagger or shield, the classes whose every weight is inferred.
func TestAssumedShare(t *testing.T) {
	e := engine(t)
	bowText := withoutLastGroup(t, corpusText(t, "bows/001"))
	for _, tc := range []struct {
		name, text string
		step       Step
		want       float64
	}{
		// Item level 80, prefixes open: 11 eligible prefixes, summed weight 57,600; none inferred,
		// none a placeholder (Rings carry no assumed weight).
		{"rings/001, Exalted Orb", corpusText(t, "rings/001"), Step{Currency: "exalt"}, 0},
		// Item level 79, prefixes open: 6 eligible prefixes (summed weight 29,605), none inferred;
		// one placeholder, Belts/AllFlaskChargeGeneration (weight 1 a tier): K/N = 1/6, I = 0.
		{"belts/002, Exalted Orb", corpusText(t, "belts/002"), Step{Currency: "exalt"}, 1.0 / 6},
		// Item level 82, its desecrated suffix removed, suffixes open: 14 eligible suffixes, summed
		// weight 46,404, of which 3,875 inferred (I = 0.0835); and 3 placeholders, Bows/
		// AdditionalFrenzyChargeChance, DamagingAilmentEffect and MovementVelocityPenaltyWhilePerforming-
		// Action (K/N = 3/14): 1 − (11/14)(1 − 3875/46404) = 0.27989736106.
		{"bows/001 less its last suffix, Exalted Orb", bowText, Step{Currency: "exalt"}, 0.2798973610649329},
		// Item level 67, prefixes open: 10 eligible prefixes, summed weight 32,150, of which 17,150
		// inferred; no placeholder: 17150/32150 = 0.53343701400.
		{"staves/002, Exalted Orb", corpusText(t, "staves/002"), Step{Currency: "exalt"}, 0.5334370139968896},
		// Each of its 5 modifiers removed with P 1/5 (none fractured), then an Exalted Orb's draw on
		// what is left, which may bring the removed modifier back. Per removal, none inferred and one
		// placeholder (Belts/AllFlaskChargeGeneration) among N_r: a prefix removed leaves the prefixes
		// open, N_r = 7 (summed weight 38,605 and 39,605); Lightning Resistance or Charm Charges
		// removed leaves both sides open, N_r = 16 (88,855 and 85,855); the crafted Cold Resistance
		// removed, N_r = 15 (81,855: its ordinary twin is not held, so its family stays taken).
		// (1/7 + 1/7 + 1/16 + 1/16 + 1/15) / 5.
		{"belts/002, Chaos Orb", corpusText(t, "belts/002"), Step{Currency: "chaos"}, (1.0/7 + 1.0/7 + 1.0/16 + 1.0/16 + 1.0/15) / 5},
		// The omen's removal is one of the 3 suffixes, P 1/3 each, then the same draws as above:
		// (1/16 + 1/16 + 1/15) / 3.
		{"belts/002, Chaos Orb, Omen of Dextral Erasure", corpusText(t, "belts/002"), Step{Currency: "chaos", Omen: "OmenofDextralErasure"},
			(1.0/16 + 1.0/16 + 1.0/15) / 3},
		// Per removal, P 1/5 each. A prefix removed: only prefixes open, 11 eligible, no placeholder;
		// inferred 17,150 of 34,650 (Damage Gained as Lightning removed) and 21,350 of 36,350 (the
		// hybrid removed). A suffix removed: both sides open, 27 eligible, 7 placeholders, inferred
		// 17,150 of 77,157, 78,407 and 76,907: 1 − (20/27)(1 − 17150/W). The mean of the five.
		{"staves/002, Chaos Orb", corpusText(t, "staves/002"), Step{Currency: "chaos"}, 0.47038504489940125},
		// A bone draws from the desecrated pool, whose weights upstream assumes: 1.
		{"rings/001, Gnawed Collarbone", corpusText(t, "rings/001"), Step{Currency: "desecrate", Strength: "gnawed", Variant: "collarbone"}, 1},
		// An annulment draws no weight: 0.
		{"rings/001, Orb of Annulment", corpusText(t, "rings/001"), Step{Currency: "annul"}, 0},
	} {
		it, err := e.ReadText(tc.text)
		if err != nil {
			t.Fatal(err)
		}
		d, err := e.Outcomes(it, tc.step)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if math.Abs(d.AssumedShare-tc.want) > 1e-9 || d.Assumed != (tc.want > 0) {
			t.Errorf("%s: AssumedShare %.12f, Assumed %v; want %.12f", tc.name, d.AssumedShare, d.Assumed, tc.want)
		}
	}
}

// TestAssumedSharePerRemoval: the P-weighting across removals, on made-up outcomes (every real
// removing step removes each modifier with the same P, where a plain mean would agree). Removing
// modifier 0 (P 0.75 in all) adds one of two modifiers, one a placeholder: 1/2. Removing modifier 1
// (P 0.2) adds one inferred tier: 1. Removing modifier 2 (P 0.05) adds nothing: it counts, with
// share 0. 0.75 × 0.5 + 0.2 × 1 + 0.05 × 0 = 0.575. No real step can carry this case (each removes
// every modifier with the same P): this test alone pins the P weighting.
func TestAssumedSharePerRemoval(t *testing.T) {
	add := func(id string) *Roll { return &Roll{ModID: id} }
	outs := []Outcome{
		{P: 0.5, Removed: 0, Added: add("A")},
		{P: 0.25, Removed: 0, Added: add("B")},
		{P: 0.2, Removed: 1, Added: add("C")},
		{P: 0.05, Removed: 2},
	}
	kinds := []weightKind{weightPublished, weightPlaceholder, weightInferred, weightPublished}
	if got, want := assumedShare("chaos", outs, kinds), 0.575; math.Abs(got-want) > 1e-15 {
		t.Errorf("assumedShare = %v; want %v", got, want)
	}
	// One removal only: the share of its draw, whatever its P.
	if got, want := assumedShare("chaos", outs[:2], kinds[:2]), 0.5; math.Abs(got-want) > 1e-15 {
		t.Errorf("one removal: assumedShare = %v; want %v", got, want)
	}
}

// TestAssumedShareOverTheCorpus: on every listed step of every craftable corpus item, 0 ≤ AssumedShare
// ≤ 1; it is 1 for a desecration and 0 for a step with no weighted draw; it is above 0 exactly when
// Assumed; and where no added modifier has a placeholder weight (K = 0) it is the summed P of the
// outcomes whose added tier Roll.Assumed marks, over the summed P of those that add (all of them, on
// every such step of the corpus), within 1e-9. Skipped under -short: it evaluates every step of 489
// items.
func TestAssumedShareOverTheCorpus(t *testing.T) {
	if testing.Short() {
		t.Skip("evaluates every step of every craftable corpus item")
	}
	items := corpusItems(t)
	jobs := make(chan corpusItem)
	type tally struct{ items, steps, weighted, k0 int }
	var mu sync.Mutex
	var total tally
	var wg sync.WaitGroup
	for range min(runtime.NumCPU(), 8) {
		e, err := New()
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for c := range jobs {
				var n tally
				it, err := e.ReadText(c.text)
				if err != nil || it.Craftable() != nil {
					continue
				}
				steps, err := e.Steps(it)
				if err != nil {
					t.Errorf("%s: Steps: %v", c.name, err)
					continue
				}
				n.items++
				for _, s := range steps {
					d, err := e.Outcomes(it, s)
					if err != nil {
						t.Errorf("%s %s: %v", c.name, s, err)
						continue
					}
					n.steps++
					if msg := shareProblem(d); msg != "" {
						t.Errorf("%s %s: %s", c.name, s, msg)
					}
					if weighted(s.Currency) && s.Currency != "desecrate" {
						n.weighted++
						if placeholders(d) == 0 {
							n.k0++
						}
					}
				}
				mu.Lock()
				total.items, total.steps, total.weighted, total.k0 = total.items+n.items, total.steps+n.steps, total.weighted+n.weighted, total.k0+n.k0
				mu.Unlock()
			}
		}()
	}
	for _, c := range items {
		jobs <- c
	}
	close(jobs)
	wg.Wait()
	if total.items != 489 {
		t.Errorf("%d craftable items; want 489", total.items)
	}
	t.Logf("%d items, %d steps, %d weighted draws (not desecrations), %d of them with K = 0", total.items, total.steps, total.weighted, total.k0)
}

func placeholders(d *Distribution) int {
	ids := map[string]bool{}
	for _, o := range d.Outcomes {
		if o.Added != nil && strings.HasPrefix(o.Added.WeightSource, "placeholder") {
			ids[o.Added.ModID] = true
		}
	}
	return len(ids)
}

// shareProblem is what is wrong with d's AssumedShare, by the rules TestAssumedShareOverTheCorpus
// states; "" when nothing is.
func shareProblem(d *Distribution) string {
	s := d.AssumedShare
	switch {
	case math.IsNaN(s) || s < 0 || s > 1:
		return "AssumedShare outside [0, 1]: " + fmt.Sprint(s)
	case d.Step.Currency == "desecrate":
		if s != 1 || !d.Assumed {
			return "a desecration's share is not 1"
		}
		return ""
	case !weighted(d.Step.Currency):
		if s != 0 || d.Assumed {
			return "a step with no weighted draw has a share"
		}
		return ""
	case (s > 0) != d.Assumed:
		return "AssumedShare " + fmt.Sprint(s) + " and Assumed disagree"
	}
	if placeholders(d) > 0 {
		return ""
	}
	var adds, assumed float64
	for _, o := range d.Outcomes {
		if o.Added == nil {
			continue
		}
		adds += o.P
		if o.Added.Assumed {
			assumed += o.P
		}
	}
	if math.Abs(adds-1) > 1e-9 {
		return "an outcome adds nothing" // none does on this corpus; the rule below would divide
	}
	if math.Abs(s-assumed) > 1e-9 {
		return "with no placeholder, AssumedShare " + fmt.Sprint(s) + " is not the summed P of assumed outcomes " + fmt.Sprint(assumed)
	}
	return ""
}

// TestWeightKindOf: where an added tier's weight comes from. The 1.0 data gives every tier of an
// assumed modifier a weightSource and puts no desecrated modifier in a normal pool, so the last two
// rows are for data to come.
func TestWeightKindOf(t *testing.T) {
	for _, tc := range []struct {
		m      modJSON
		source string
		want   weightKind
	}{
		{modJSON{Source: "normal"}, "", weightPublished},
		{modJSON{Source: "normal"}, "inferred:0.5.0-shield", weightInferred},
		{modJSON{Source: "normal", Assumed: true}, "placeholder:no-counterpart", weightPlaceholder},
		{modJSON{Source: "normal"}, "some-other-source", weightInferred},
		{modJSON{Source: "normal", Assumed: true}, "", weightInferred},
		{modJSON{Source: "desecrated"}, "", weightInferred},
	} {
		if got := weightKindOf(&tc.m, tc.source); got != tc.want {
			t.Errorf("weightKindOf(%+v, %q) = %d; want %d", tc.m, tc.source, got, tc.want)
		}
	}
}
