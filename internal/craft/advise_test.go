package craft

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// ---- 2b. Gates and verdicts that need no values --------------------------------------------------

func TestGateVerdicts(t *testing.T) {
	sw := itemText(t, "ring_skull_whorl.txt")
	const astrid = "Can have 1 additional Crafted Modifier (rune)\n"
	thunder := itemText(t, "bow_plague_thunder.txt")
	if !strings.Contains(thunder, astrid) {
		t.Fatal("no Astrid's Creativity line on the Plague Thunder bow")
	}
	serle := strings.Replace(thunder, astrid, astrid+"+1 Suffix Modifier allowed (rune)\n", 1)

	// A fourth prefix on the Skull Whorl (the Rift Eye's "Robust"): more than a rare holds, a
	// refusal that is not about one modifier. And a Dire Nail without its item level.
	const thunderhead = "{ Suffix Modifier \"of the Thunderhead\""
	crowded := strings.Replace(sw, thunderhead, "{ Prefix Modifier \"Robust\" (Tier: 3) }\n+85(80-99) to maximum Life\n"+thunderhead, 1)
	dire := itemText(t, "ring_dire_nail.txt")
	noLevel := strings.Replace(dire, "Item Level: 51\n--------\n", "", 1)
	if crowded == sw || noLevel == dire {
		t.Fatal("could not derive the refused Dire Nails")
	}

	timeout := fmt.Errorf("htc: htcRead: %w", htc.ErrTimeout)
	for _, tc := range []struct {
		name    string
		text    string
		in      func(*Inputs)
		want    Verdict
		reasons string // a substring of one of Advice.Reasons
	}{
		{"corrupted", sw + "--------\nCorrupted\n", nil, Verdict{ID: VCorrupted}, ""},
		{"mirrored", sw + "--------\nMirrored\n", nil, Verdict{ID: VMirrored}, ""},
		{"sanctified", sw + "--------\nSanctified\n", nil, Verdict{ID: VSanctified}, ""},
		{"unmodifiable", sw + "--------\nUnmodifiable\n", nil, Verdict{ID: VUnmodifiable}, ""},
		{"unidentified", sw + "--------\nUnidentified\n", nil, Verdict{ID: VUnidentified}, ""},
		{"oblivion branch", itemText(t, "bow_corrupted_oblivion_branch.txt"), nil, Verdict{ID: VCorrupted}, ""},
		// The data has sceptres but not this base (a newer patch): V13 with its name.
		{"hate star", itemText(t, "sceptre_hate_star.txt"), nil, Verdict{ID: VNoAdvice, Reason: BaseNotKnown, Text: "Rattling Sceptre"}, ""},
		{"hypnotic collar", itemText(t, "amulet_hypnotic_collar.txt"), nil, Verdict{ID: VNoAdvice, Reason: PendingForgemark}, ""},
		{"no engine", sw, func(in *Inputs) { in.Engine, in.EngineErr = nil, errors.New("x") },
			Verdict{ID: VNoAdvice, Reason: EngineMissing}, "x"},
		{"engine build timed out", sw, func(in *Inputs) { in.Engine, in.EngineErr = nil, timeout },
			Verdict{ID: VNoAdvice, Reason: EngineTimeout}, "took too long"},
		{"read failed", sw, func(in *Inputs) {
			in.Engine = wrapped{Engine: engine(t), read: func(*parser.Item) (*htc.Item, error) { return nil, errors.New("broken glue") }}
		}, Verdict{ID: VNoAdvice, Reason: EngineMissing}, "broken glue"},
		{"read timed out", sw, func(in *Inputs) {
			in.Engine = wrapped{Engine: engine(t), read: func(*parser.Item) (*htc.Item, error) { return nil, timeout }}
		}, Verdict{ID: VNoAdvice, Reason: EngineTimeout}, "took too long"},
		{"not an item", sw, func(in *Inputs) {
			in.Engine = wrapped{Engine: engine(t), read: func(*parser.Item) (*htc.Item, error) { return nil, htc.ErrNotItem }}
		}, Verdict{ID: VClass, Text: "Rings"}, ""},
		{"enchant", sw + "--------\n+1 Prefix Modifier allowed (enchant)\n", nil,
			Verdict{ID: VNoAdvice, Reason: SlotsUncertain, Text: "+1 Prefix Modifier allowed"}, "+1 Prefix Modifier allowed"},
		{"serle's triumph", serle, nil, Verdict{ID: VNoAdvice, Reason: SlotsUncertain, Text: "+1 Suffix Modifier allowed"}, ""},
		{"too many prefixes", crowded, nil,
			Verdict{ID: VNoAdvice, Reason: Refused, Text: "read 4 prefixes and 3 suffixes, more than a rare item holds (3 and 3)"}, "4 prefixes"},
		{"no item level", noLevel, nil,
			Verdict{ID: VNoAdvice, Reason: Refused, Text: "the copy prints no Item Level, and every tier the engine allows depends on it"}, "Item Level"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{}
			in := Inputs{Item: parse(t, tc.text), Engine: engine(t), Value: f}
			if tc.in != nil {
				tc.in(&in)
			}
			var listed, tables int
			if in.Engine != nil {
				in.Engine = counting{Engine: in.Engine, steps: &listed, outcomes: &tables}
			}
			a, err := Advise(context.Background(), in)
			if err != nil {
				t.Fatalf("Advise: %v", err)
			}
			if a.Verdict != tc.want {
				t.Errorf("Verdict = %+v, want %+v (reasons %q)", a.Verdict, tc.want, a.Reasons)
			}
			if len(a.Steps) != 0 || len(a.Blocked) != 0 {
				t.Errorf("%d steps and %d blocked rows, want none", len(a.Steps), len(a.Blocked))
			}
			if n := f.sawItem(); n != 0 {
				t.Errorf("the valuer saw %d items, want none", n)
			}
			if listed != 0 || tables != 0 || f.searched != 0 {
				t.Errorf("a gate verdict called Steps %d, Outcomes %d and Search %d times, want none", listed, tables, f.searched)
			}
			if !a.Final {
				t.Error("a gate's advice is not Final")
			}
			if tc.reasons != "" && !slices.ContainsFunc(a.Reasons, func(r string) bool { return strings.Contains(r, tc.reasons) }) {
				t.Errorf("Reasons %q have no %q", a.Reasons, tc.reasons)
			}
			if want := strings.ToLower(in.Item.Class); a.Class != want {
				t.Errorf("Class = %q, want %q", a.Class, want)
			}
		})
	}
}

// The game's default copy key gives no headers, so there are no sides and no ranges: no engine
// step and no Divine Orb.
func TestAdvisePlainCopy(t *testing.T) {
	f := &fake{}
	a := advise(t, Inputs{Item: parse(t, plainCopy(itemText(t, "ring_dire_nail.txt"))), Value: f})
	if want := (Verdict{ID: VNoAdvice, Reason: PlainCopy}); a.Verdict != want {
		t.Errorf("Verdict = %+v, want %+v", a.Verdict, want)
	}
	if len(a.Steps) != 0 {
		t.Errorf("%d steps, want none (no Divine Orb either)", len(a.Steps))
	}
	if len(a.Reasons) == 0 {
		t.Error("no reasons for --debug")
	}
	if f.sawItem() != 0 {
		t.Error("the plain copy was valued")
	}
}

// A modifier the reading cannot settle stops the advice with its count, and there are no odds
// for a reading that is not the item. The Hate Pelt's hybrid was such a modifier until the
// wrapper read multi-line modifiers; the case now changes one line of the Dire Nail in memory
// (the fixture file is not touched) into a text no ring modifier has.
func TestAdviseUnreadableHybrid(t *testing.T) {
	text := itemText(t, "ring_dire_nail.txt")
	if !strings.Contains(text, "\n18(17-18)% increased Cast Speed\n") {
		t.Fatal("the Dire Nail has no Cast Speed line to change")
	}
	p := parse(t, strings.Replace(text, "\n18(17-18)% increased Cast Speed\n", "\n18(17-18)% increased Spell Echo Duration\n", 1))
	it := read(t, p)
	n := len(it.Unresolved) + len(it.Ambiguous) + len(p.Dropped)
	for _, m := range it.Mods {
		if m.Sanctified {
			n++
		}
	}
	if n < 1 {
		t.Fatalf("the changed Dire Nail reads cleanly (n = %d)", n)
	}
	var refusal *htc.RefusalError
	if !errors.As(it.Craftable(), &refusal) {
		t.Fatalf("Craftable = %v, want a refusal", it.Craftable())
	}
	f := &fake{}
	a := advise(t, Inputs{Item: p, Value: f})
	if want := (Verdict{ID: VNoAdvice, Reason: Unidentified, N: n}); a.Verdict != want {
		t.Errorf("Verdict = %+v, want %+v", a.Verdict, want)
	}
	if len(a.Steps) != 0 {
		t.Errorf("%d steps, want none", len(a.Steps))
	}
	if !slices.Equal(a.Reasons, refusal.Reasons) {
		t.Errorf("Reasons = %q, want the refusal's %q", a.Reasons, refusal.Reasons)
	}
	if f.sawItem() != 0 {
		t.Error("an unread item was valued")
	}
}

// ---- 2c. Catalogue, rules on steps, numbers and the verdict ---------------------------------------

const tol = 1e-6

func near(a, b float64) bool { return math.Abs(a-b) <= tol }

// groupOf is the panel group of a step: Light is a variant of Orb of Annulment.
func groupOf(k Kind) Kind {
	if k == KindLight {
		return KindAnnul
	}
	return k
}

// oneRowPerGroup fails when two rows share a group.
func oneRowPerGroup(t *testing.T, a *Advice) {
	t.Helper()
	seen := map[Kind]bool{}
	for _, s := range a.Steps {
		g := groupOf(s.Kind)
		if seen[g] {
			t.Errorf("two rows of group %s", g)
		}
		seen[g] = true
		for _, v := range s.Variants {
			if groupOf(v.Kind) != g {
				t.Errorf("row %s has a variant of group %s", g, groupOf(v.Kind))
			}
		}
	}
}

// first is the first row; the test stops when there is none.
func first(t *testing.T, a *Advice) *Step {
	t.Helper()
	if len(a.Steps) == 0 {
		t.Fatalf("no rows; verdict %+v, blocked %+v, reasons %q", a.Verdict, a.Blocked, a.Reasons)
	}
	return a.Steps[0]
}

func rowOf(a *Advice, g Kind) *Step {
	for _, s := range a.Steps {
		if groupOf(s.Kind) == g {
			return s
		}
	}
	return nil
}

var direCosts = map[string]float64{"Exalted Orb": 0.01, "Greater Exalted Orb": 0.05, "Omen of Dextral Exaltation": 0.06,
	"Omen of Sinistral Exaltation": 0.06, "Orb of Annulment": 0.02}

func TestAdviseDireNailExalted(t *testing.T) {
	a := advise(t, Inputs{Item: item(t, "ring_dire_nail.txt"), Value: &fake{value: fire(0.35, 0.95), costs: direCosts}})
	if !a.Final || a.Verdict.ID != VBest {
		t.Fatalf("Final %v, Verdict %+v; want a final VBest", a.Final, a.Verdict)
	}
	if !near(a.Now.Divine, 0.35) || a.Now.Confidence != High {
		t.Errorf("Now = %+v, want 0.35 high", a.Now)
	}
	s := first(t, a)
	if s.Kind != KindExalt || s.Engine.Strength != "" || s.Engine.Omen != "" || s.Standing != Best || s.Odds != OddsExact ||
		s.Confidence != High || s.Count != 121 || s.Mods != 27 || !s.CostKnown || !near(s.Cost, 0.01) {
		t.Errorf("verdict step = %s %q %q standing %d odds %s conf %d count %d mods %d cost %v %v",
			s.Kind, s.Engine.Strength, s.Engine.Omen, s.Standing, s.Odds, s.Confidence, s.Count, s.Mods, s.Cost, s.CostKnown)
	}
	if !slices.Equal(s.Uses, []Use{{Name: "Exalted Orb", Each: 0.01, Known: true}}) {
		t.Errorf("Uses = %+v", s.Uses)
	}
	for _, c := range []struct {
		name      string
		got, want float64
	}{
		{"EV", s.EV, 0.3991973}, {"Gain", s.Gain, 0.0491973}, {"Net", s.Net, 0.0391973}, {"Ahead", s.Ahead, 0.0517866},
		{"Behind", s.Behind, 0}, {"Unvalued", s.Unvalued, 0}, {"Top", s.Top, 1.3},
	} {
		if !near(c.got, c.want) {
			t.Errorf("%s = %.7f, want %.7f", c.name, c.got, c.want)
		}
	}
	if l := s.Likely; l == nil || l.Added != "+(6–30)% to Fire Resistance" || l.Removed != "" || !near(l.P, 0.0517866) || !near(l.Value, 1.3) {
		t.Errorf("Likely = %+v", l)
	}
	variant := func(strength, omen string) *Step {
		for _, v := range s.Variants {
			if v.Engine.Strength == strength && v.Engine.Omen == omen {
				return v
			}
		}
		t.Fatalf("no exalt variant %q %q", strength, omen)
		return nil
	}
	const dex, sin = "OmenofDextralExaltation", "OmenofSinistralExaltation"
	if v := variant("", dex); v.Count != 66 || v.Mods != 16 || !near(v.Net, 0.0115451) {
		t.Errorf("Dextral: count %d mods %d net %.7f", v.Count, v.Mods, v.Net)
	}
	if v := variant("greater", ""); v.Count != 30 || v.Mods != 25 || !near(v.Net, 0.0270791) {
		t.Errorf("Greater: count %d mods %d net %.7f", v.Count, v.Mods, v.Net)
	}
	if v := variant("greater", dex); !near(v.Net, 0.0121865) {
		t.Errorf("Greater+Dextral: net %.7f", v.Net)
	}
	if v := variant("", sin); !near(v.Net, -0.07) || v.Standing != Loses {
		t.Errorf("Sinistral: net %.7f standing %d", v.Net, v.Standing)
	}
	if v := variant("greater", sin); !near(v.Net, -0.11) {
		t.Errorf("Greater+Sinistral: net %.7f", v.Net)
	}
	if len(s.Variants) != 5 {
		t.Errorf("%d exalt variants, want 5 (no perfect one)", len(s.Variants))
	}
	if want := []Blocked{{ID: LevelTooLow, Name: "Perfect Exalted Orb", Floor: 50, Level: 51}, {ID: NothingToMark}}; !slices.Equal(a.Blocked, want) {
		t.Errorf("Blocked = %+v, want %+v", a.Blocked, want)
	}
	if !slices.ContainsFunc(a.Withheld, func(w string) bool { return strings.Contains(w, "chaos/perfect") }) {
		t.Errorf("Withheld %q has no chaos/perfect", a.Withheld)
	}
	oneRowPerGroup(t, a)
	if r := rowOf(a, KindChaos); r == nil || r.Standing != Unvalued {
		t.Errorf("Chaos row = %+v, want Unvalued (costs unknown)", r)
	}
	if r := rowOf(a, KindAnnul); r == nil || r.Standing != Loses || !near(r.Net, -0.02) {
		t.Errorf("Annulment row = %+v, want Loses with net -0.02", r)
	}
	if !slices.IsSortedFunc(a.Steps[1:], func(x, y *Step) int { return int(x.Standing) - int(y.Standing) }) {
		t.Error("rows are not in Gains, Unvalued, Loses order")
	}
}

func TestAdviseVerdictSkipsUnknownCost(t *testing.T) {
	costs := maps.Clone(direCosts)
	delete(costs, "Exalted Orb")
	costs["Greater Exalted Orb"] = 0.01 // its gain of 0.0770791 covers the cost at half
	a := advise(t, Inputs{Item: item(t, "ring_dire_nail.txt"), Value: &fake{value: fire(0.35, 0.95), costs: costs}})
	s := first(t, a)
	if a.Verdict.ID != VBest || s.Kind != KindExalt || s.Engine.Strength != "greater" || s.Engine.Omen != "" || !near(s.Net, 0.0670791) {
		t.Errorf("verdict %+v: %s %q %q net %.7f; want Greater Exalted Orb, net 0.0670791", a.Verdict, s.Kind, s.Engine.Strength, s.Engine.Omen, s.Net)
	}
	if v := stepOf(a, KindExalt, "", ""); v == nil || v.CostKnown || v.Standing != Unvalued {
		t.Errorf("Exalted Orb with no price: %+v", v)
	}
}

// explicitCount is how many explicit modifiers an item has.
func explicitCount(p *parser.Item) int {
	n := 0
	for _, m := range p.Mods {
		if explicit(m) {
			n++
		}
	}
	return n
}

// TestAdviseVerdictSkipsRoughOdds: on the Sorrow Rosary without its gem-level suffix, three placeholder
// suffix tiers are drawn (htc's TestAssumedIsPerStep). They are a small share of the draw (3% for the
// plain orb, 5% with Dextral Exaltation), so since Revision 8 the odds are exact and the plain orb is
// the verdict, stating its share. Raised above RoughShare, the same steps are rough and the verdict
// skips them for the one exalt with no estimated weight, Sinistral Exaltation.
func TestAdviseVerdictSkipsRoughOdds(t *testing.T) {
	text := itemText(t, "amulet_sorrow_rosary.txt")
	cut := "{ Suffix Modifier \"of the Sharpshooter\" (Tier: 1) }\n+3 to Level of all Projectile Skills\n"
	if !strings.Contains(text, cut) {
		t.Fatal("no Sharpshooter suffix to cut")
	}
	p := parse(t, strings.Replace(text, cut, "", 1))
	base := explicitCount(p)
	value := func(it *parser.Item) Valuation {
		v := 1.0
		if explicitCount(it) > base {
			v = 2
		}
		return Valuation{Divine: v, Confidence: High, Listings: 10}
	}
	costs := map[string]float64{"Exalted Orb": 0.01, "Omen of Sinistral Exaltation": 0.06, "Omen of Dextral Exaltation": 0.06}

	a := advise(t, Inputs{Item: p, Value: &fake{value: value, costs: costs}})
	s := first(t, a)
	if a.Verdict.ID != VBest || s.Kind != KindExalt || s.Engine.Strength != "" || s.Engine.Omen != "" || !near(s.Net, 0.99) ||
		s.Odds != OddsExact || !near(s.AssumedShare, 0.032258) {
		t.Errorf("verdict %+v: %s %q %q net %.7f, %s odds, share %.6f; want the plain Exalted Orb, net 0.99, exact, share 0.032258",
			a.Verdict, s.Kind, s.Engine.Strength, s.Engine.Omen, s.Net, s.Odds, s.AssumedShare)
	}
	if !panelHas(Render(a, money), estimatedLine("3%")) {
		t.Errorf("no line %q", estimatedLine("3%"))
	}
	if v := stepOf(a, KindExalt, "", "OmenofDextralExaltation"); v == nil || v.Odds != OddsExact || !near(v.AssumedShare, 0.047619) {
		t.Errorf("Dextral Exaltation: %+v, want exact odds, share 0.047619", v)
	}

	above := wrapped{Engine: engine(t), outcomes: func(it *htc.Item, st htc.Step) (*htc.Distribution, error) {
		d, err := engine(t).Outcomes(it, st)
		if err == nil && d.AssumedShare > 0 && d.Exclusive {
			c := *d
			c.AssumedShare = RoughShare + 0.01
			d = &c
		}
		return d, err
	}}
	a = advise(t, Inputs{Item: p, Engine: above, Value: &fake{value: value, costs: costs}})
	s = first(t, a)
	if a.Verdict.ID != VBest || s.Kind != KindExalt || s.Engine.Strength != "" || s.Engine.Omen != "OmenofSinistralExaltation" || !near(s.Net, 0.93) {
		t.Errorf("verdict %+v: %s %q %q net %.7f; want Exalted Orb with Omen of Sinistral Exaltation, net 0.93", a.Verdict, s.Kind, s.Engine.Strength, s.Engine.Omen, s.Net)
	}
	for _, omen := range []string{"", "OmenofDextralExaltation"} {
		if v := stepOf(a, KindExalt, "", omen); v == nil || v.Odds != OddsRough || v.Standing != Unvalued {
			t.Errorf("exalt %q: %+v, want rough odds, Unvalued", omen, v)
		}
	}
}

// TestAdviseSkullWhorl is the user's ring: both sides full, "of Raiding" desecrated and the lowest level.
func TestAdviseSkullWhorl(t *testing.T) {
	p := item(t, "ring_skull_whorl.txt")
	f := &fake{value: fire(1.2, 1.0), costs: map[string]float64{"Chaos Orb": 0.01, "Omen of Dextral Erasure": 0.3, "Orb of Annulment": 0.02, "Omen of Light": 0.28}}
	a := advise(t, Inputs{Item: p, Value: f})
	const raiding = "13% increased Rarity of Items found"
	s := first(t, a)
	if a.Verdict.ID != VBest || s.Kind != KindChaos || s.Engine.Strength != "" || s.Engine.Omen != "" || !near(s.Net, 0.0389709) {
		t.Errorf("verdict %+v: %s %q %q net %.7f; want Chaos Orb, net 0.0389709", a.Verdict, s.Kind, s.Engine.Strength, s.Engine.Omen, s.Net)
	}
	if l := s.Likely; l == nil || l.Added != "+(6–40)% to Fire Resistance" || l.Removed != raiding || !near(l.P, 0.0169438) || !near(l.Value, 2.2) {
		t.Errorf("Chaos Orb Likely = %+v", l)
	}
	if v := stepOf(a, KindChaos, "", "OmenofDextralErasure"); v == nil || v.Likely == nil || !near(v.Likely.P, 0.0338876) || v.Likely.Removed != raiding {
		t.Errorf("Dextral Erasure = %+v", v)
	}

	light := stepOf(a, KindLight, "", "OmenofLight")
	if light == nil {
		t.Fatal("no Omen of Light step")
	}
	if light.Count != 1 || len(light.Outcomes) != 1 || !near(light.Net, -0.3) || light.Standing != Loses ||
		light.Engine != (htc.Step{Currency: "annul", Omen: "OmenofLight", Name: "Orb of Annulment", OmenName: "Omen of Light"}) {
		t.Errorf("Light = %+v", light)
	} else if o := light.Outcomes[0]; !near(o.P, 1) || o.Removed != raiding || o.Added != "" {
		t.Errorf("Light outcome = %+v", o)
	}
	if !slices.ContainsFunc(f.seen, func(h *parser.Item) bool {
		return explicitCount(h) == 5 && !hasMod(h, raiding) && hasMod(h, "14% increased Rarity of Items found")
	}) {
		t.Error("no valued item lost \"of Raiding\" and kept Collector's")
	}

	removedBy := func(omen string) []string {
		v := stepOf(a, KindAnnul, "", omen)
		if v == nil {
			t.Fatalf("no annulment %q", omen)
		}
		var out []string
		for _, o := range v.Outcomes {
			if !near(o.P, 1/float64(len(v.Outcomes))) || o.Added != "" {
				t.Errorf("annulment %q outcome %+v", omen, o)
			}
			out = append(out, o.Removed)
		}
		slices.Sort(out)
		return out
	}
	if got := removedBy(""); len(got) != 6 {
		t.Errorf("Orb of Annulment removes %q, want 6", got)
	}
	if got, want := removedBy("OmenofSinistralAnnulment"), []string{"+158 to maximum Mana", "14% increased Rarity of Items found", "Adds 3 to 66 Lightning damage to Attacks"}; !slices.Equal(got, want) {
		t.Errorf("Sinistral Annulment removes %q, want %q", got, want)
	}
	if got, want := removedBy("OmenofDextralAnnulment"), []string{"+24% to Lightning Resistance", "+36% to Cold Resistance", raiding}; !slices.Equal(got, want) {
		t.Errorf("Dextral Annulment removes %q, want %q", got, want)
	}

	for _, v := range allSteps(a) {
		switch {
		case v.Kind == KindExalt || v.Kind == KindDesecrate:
			t.Errorf("a %s step on a ring with no open slot and a desecrated modifier", v.Kind)
		case v.Engine.Omen == "OmenofWhittling":
			t.Error("a Whittling variant though the lowest modifier is desecrated")
		case v.Engine.Currency == "perfect-essence" && v.Engine.Omen == "":
			t.Errorf("an essence without an omen: %s", v.Engine)
		case v.Engine.Name == "Essence of the Abyss" || v.Engine.Name == "Essence of the Breach":
			t.Errorf("%s is offered", v.Engine.Name)
		}
	}
	n := 0
	for _, w := range a.Withheld {
		if strings.HasPrefix(w, "htc: perfect-essence/") {
			n++
		}
	}
	if n != 7 {
		t.Errorf("%d withheld perfect essences, want 7 (D8): %q", n, a.Withheld)
	}
	if a.Quality != 0 || a.QualityNote {
		t.Errorf("Quality %d, note %v on a ring", a.Quality, a.QualityNote)
	}
	if want := []Blocked{{ID: NoOpenSlot, Name: "Exalted Orb"}, {ID: AlreadyDesecrated}, {ID: WhittlingLowest, What: "desecrated"}, {ID: NothingToMark}}; !slices.Equal(a.Blocked, want) {
		t.Errorf("Blocked = %+v, want %+v", a.Blocked, want)
	}
	oneRowPerGroup(t, a)
}

func TestAdviseBonesAndCrafted(t *testing.T) {
	a := advise(t, Inputs{Item: item(t, "ring_rift_eye.txt"), Value: &fake{}})
	if !slices.Contains(a.Blocked, Blocked{ID: AlreadyCrafted}) {
		t.Errorf("Rift Eye: Blocked %+v has no AlreadyCrafted", a.Blocked)
	}
	bones := 0
	for _, v := range allSteps(a) {
		if v.Kind == KindEssence {
			t.Errorf("Rift Eye: essence %s offered on an item with a crafted modifier (R8)", v.Engine)
		}
		if v.Kind != KindDesecrate {
			continue
		}
		bones++
		if v.Engine.Strength == "gnawed" {
			t.Errorf("Rift Eye: a Gnawed bone at item level 70 (R9): %s", v.Engine)
		}
		if slices.Contains([]string{"OmenoftheBlackblooded", "OmenoftheLiege", "OmenoftheSovereign"}, v.Engine.Omen) {
			t.Errorf("Rift Eye: a boss omen: %s", v.Engine)
		}
		want := ""
		if v.Engine.Omen == "" {
			want = "suffix"
		}
		if v.FullSide != want {
			t.Errorf("Rift Eye: %s FullSide %q, want %q", v.Engine, v.FullSide, want)
		}
	}
	if bones == 0 {
		t.Error("Rift Eye: no bone")
	}
	if r := rowOf(a, KindDesecrate); r == nil || r.Odds != OddsOffers || r.Standing != Unvalued {
		t.Errorf("Rift Eye: bone row %+v, want offers odds, Unvalued", r)
	}

	a = advise(t, Inputs{Item: item(t, "ring_dire_nail.txt"), Value: &fake{}})
	gnawed := false
	for _, v := range allSteps(a) {
		if v.Kind != KindDesecrate {
			continue
		}
		gnawed = gnawed || v.Engine.Strength == "gnawed"
		if v.FullSide != "" {
			t.Errorf("Dire Nail: %s FullSide %q with both sides open", v.Engine, v.FullSide)
		}
	}
	if !gnawed {
		t.Error("Dire Nail: no Gnawed bone at item level 51")
	}

	a = advise(t, Inputs{Item: item(t, "bow_plague_thunder.txt"), Value: &fake{}})
	if !slices.Contains(a.Blocked, Blocked{ID: AlreadyCrafted}) {
		t.Errorf("Plague Thunder: Blocked %+v has no AlreadyCrafted (two crafted, Astrid's Creativity)", a.Blocked)
	}
}

// TestAdviseDesecrationBound: a bone has no expected value, only lower bounds on its offers
// (§4.4). The Rift Eye has a full suffix side, so a plain bone draws only prefixes and adds no
// Fire Resistance: the bound is tested on the Dire Nail, and the Rift Eye's empty bound below.
func TestAdviseDesecrationBound(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	a := advise(t, Inputs{Item: p, Value: &fake{value: fire(1, 1), costs: map[string]float64{"Preserved Collarbone": 0.04}}})
	s := stepOf(a, KindDesecrate, "preserved", "")
	if s == nil {
		t.Fatal("no Preserved Collarbone")
	}
	d, err := engine(t).Outcomes(read(t, p), s.Engine)
	if err != nil || d.Offers != 3 {
		t.Fatalf("Outcomes: %v, offers %d", err, d.Offers)
	}
	var q float64
	var ranges [][2]float64
	template := ""
	for _, o := range d.Outcomes {
		if o.Added == nil || !strings.HasSuffix(o.Added.Text, "to Fire Resistance") {
			continue
		}
		q += o.P
		template = o.Added.Text
		if ranges == nil {
			ranges = slices.Clone(o.Added.Ranges)
		}
		for i, r := range o.Added.Ranges {
			ranges[i] = [2]float64{min(ranges[i][0], r[0]), max(ranges[i][1], r[1])}
		}
	}
	if q == 0 {
		t.Fatal("no Fire Resistance offer")
	}
	want := 1 - math.Pow(1-q, 3)
	text, _ := rangeText(template, ranges)
	if math.Abs(s.AtLeast-want) > 1e-9 || len(s.Offers) == 0 || s.Offers[0].Text != text || math.Abs(s.Offers[0].AtLeast-want) > 1e-9 {
		t.Errorf("AtLeast %v, Offers %+v; want %v and [{%q %v}]", s.AtLeast, s.Offers, want, text, want)
	}
	if s.Odds != OddsOffers || s.Standing != Unvalued || !s.CostKnown {
		t.Errorf("odds %s standing %d cost known %v", s.Odds, s.Standing, s.CostKnown)
	}
	if len(a.Steps) > 0 && a.Verdict.ID == VBest && a.Steps[0].Kind == KindDesecrate {
		t.Error("a bone is the verdict")
	}

	a = advise(t, Inputs{Item: item(t, "ring_rift_eye.txt"), Value: &fake{value: fire(1, 1), costs: map[string]float64{"Preserved Collarbone": 0.04}}})
	if s := stepOf(a, KindDesecrate, "preserved", ""); s == nil || s.AtLeast != 0 || len(s.Offers) != 0 || s.FullSide != "suffix" {
		t.Errorf("Rift Eye Preserved Collarbone = %+v; want no gain offered from the prefix side", s)
	}
}

// TestAdviseNoPrice is V14: no comparable listings, so nothing is valued.
func TestAdviseNoPrice(t *testing.T) {
	a := advise(t, Inputs{Item: item(t, "ring_dire_nail.txt")})
	if a.Verdict.ID != VNoPrice || !a.Final {
		t.Errorf("Verdict %+v, Final %v; want a final VNoPrice", a.Verdict, a.Final)
	}
	if len(a.Steps) == 0 {
		t.Fatal("no steps listed")
	}
	for _, s := range allSteps(a) {
		if s.Why != NoPrice || s.Standing != Unvalued {
			t.Errorf("%s %s: why %d standing %d; want NoPrice, Unvalued", s.Kind, s.Engine, s.Why, s.Standing)
		}
	}
	if len(a.Searches) != 0 {
		t.Errorf("searches %q", a.Searches)
	}
}

// With every price unknown no verdict rests on a price and nothing is "too expensive". The
// standings are written by hand: the valuer pays only for Fire Resistance, a suffix, so a step
// that cannot add it ends worth what the item is worth now and loses whatever it costs; one that
// can add it gains before its cost and could not be valued; a bone has no expected value.
func TestAdviseOfflineCosts(t *testing.T) {
	a := advise(t, Inputs{Item: item(t, "ring_dire_nail.txt"), Value: &fake{value: fire(0.35, 0.95)}})
	loses := []string{
		"Exalted Orb with Omen of Sinistral Exaltation", // a prefix only
		"Greater Exalted Orb with Omen of Sinistral Exaltation",
		"Perfect Chaos Orb with Omen of Dextral Erasure", // no Fire Resistance tier at its level floor
		"Orb of Annulment", "Orb of Annulment with Omen of Sinistral Annulment", "Orb of Annulment with Omen of Dextral Annulment",
		"Runic Alloy", "Runic Alloy with Omen of Sinistral Crystallisation", "Runic Alloy with Omen of Dextral Crystallisation",
		"Swift Alloy", "Swift Alloy with Omen of Sinistral Crystallisation", "Swift Alloy with Omen of Dextral Crystallisation",
	}
	unvalued := []string{
		"Exalted Orb", "Exalted Orb with Omen of Dextral Exaltation", "Greater Exalted Orb", "Greater Exalted Orb with Omen of Dextral Exaltation",
		"Chaos Orb", "Chaos Orb with Omen of Whittling", "Chaos Orb with Omen of Sinistral Erasure", "Chaos Orb with Omen of Dextral Erasure",
		"Greater Chaos Orb", "Greater Chaos Orb with Omen of Whittling", "Greater Chaos Orb with Omen of Sinistral Erasure",
		"Greater Chaos Orb with Omen of Dextral Erasure",
		"Gnawed Collarbone", "Gnawed Collarbone with Omen of Sinistral Necromancy", "Gnawed Collarbone with Omen of Dextral Necromancy",
		"Preserved Collarbone", "Preserved Collarbone with Omen of Sinistral Necromancy", "Preserved Collarbone with Omen of Dextral Necromancy",
		"Ancient Collarbone", "Ancient Collarbone with Omen of Sinistral Necromancy", "Ancient Collarbone with Omen of Dextral Necromancy",
	}
	want := map[string]Standing{}
	for _, n := range loses {
		want[n] = Loses
	}
	for _, n := range unvalued {
		want[n] = Unvalued
	}
	seen := 0
	for _, s := range allSteps(a) {
		if s.Kind == KindDivine {
			continue
		}
		title := Title(s, a.Class)
		w, ok := want[title]
		if !ok {
			t.Errorf("%s: a step the case does not list", title)
			continue
		}
		seen++
		if s.CostKnown || s.Standing != w {
			t.Errorf("%s: cost known %v, standing %d; want unknown, %d", title, s.CostKnown, s.Standing, w)
		}
	}
	if seen != len(want) {
		t.Errorf("%d of the %d listed steps", seen, len(want))
	}
	if a.Verdict.ID == VNoGain || a.Verdict.ID == VBest {
		t.Errorf("Verdict %+v rests on unknown prices", a.Verdict)
	}
	// The Divine Orb costs 1 divine without a lookup: valued, and it loses (2d).
	if d := stepOf(a, KindDivine, "", ""); d == nil || !d.CostKnown || d.Standing != Loses {
		t.Errorf("Divine Orb = %+v, want a known cost and Loses", d)
	}
	if a.Verdict.ID != VNoValuedGain {
		t.Errorf("Verdict %+v, want VNoValuedGain (V8)", a.Verdict)
	}
}

// timedOut returns, for each step, the engine's own ErrTimeout: an Engine whose budget is 1 µs runs the
// step on an item no Steps call has evaluated (Outcomes then runs the step under the call budget).
func timedOut(t *testing.T, p *parser.Item, steps []htc.Step) []*htc.StepError {
	t.Helper()
	slow, err := htc.New()
	if err != nil {
		t.Fatal(err)
	}
	slow.SetBudget(time.Microsecond)
	fresh := read(t, p)
	var out []*htc.StepError
	for _, s := range steps {
		_, err := slow.Outcomes(fresh, s)
		var se *htc.StepError
		if !errors.As(err, &se) || !errors.Is(err, htc.ErrTimeout) {
			t.Fatalf("%s on a 1 µs budget: %v, want a timed-out StepError", s, err)
		}
		out = append(out, se)
	}
	return out
}

func TestAdviseTimedOutStep(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	var exalts []htc.Step
	steps, err := engine(t).Steps(read(t, p))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		if s.Currency == "exalt" {
			exalts = append(exalts, s)
		}
	}
	timeouts := timedOut(t, p, exalts)
	e := wrapped{Engine: engine(t),
		steps: func(it *htc.Item) ([]htc.Step, error) {
			all, err := engine(t).Steps(it)
			return slices.DeleteFunc(all, func(s htc.Step) bool { return s.Currency == "exalt" }), err
		},
		withheld: func(it *htc.Item) ([]*htc.StepError, error) {
			w, err := engine(t).Withheld(it)
			return append(w, timeouts...), err
		},
	}
	a := advise(t, Inputs{Item: p, Engine: e, Value: &fake{value: fire(0.35, 0.95), costs: direCosts}})
	r := rowOf(a, KindExalt)
	if r == nil || r.Engine.Name != "Exalted Orb" || r.Engine.Omen != "" || r.Why != TookTooLong || r.Standing != Unvalued || r.Odds != OddsNone {
		t.Fatalf("exalt row = %+v; want Exalted Orb, TookTooLong, Unvalued, no odds", r)
	}
	if len(r.Variants) != len(exalts)-1 {
		t.Errorf("%d exalt variants, want %d", len(r.Variants), len(exalts)-1)
	}
	for _, v := range r.Variants {
		if v.Why != TookTooLong {
			t.Errorf("variant %s: why %d", v.Engine, v.Why)
		}
	}
	for _, se := range timeouts {
		if !slices.Contains(a.Withheld, se.Error()) {
			t.Errorf("Withheld %q lacks %q", a.Withheld, se.Error())
		}
	}
	for _, b := range a.Blocked {
		if b.ID == LevelTooLow {
			t.Errorf("a LevelTooLow row from a timeout: %+v", b)
		}
	}
}

// ---- 2d. Divine Orb and Reforge -----------------------------------------------------------------

// sameShape: h has p's modifiers under the same headers (a Divine Orb's reroll, or p itself).
func sameShape(p, h *parser.Item) bool {
	if len(p.Mods) != len(h.Mods) {
		return false
	}
	for i := range p.Mods {
		if p.Mods[i].Header != h.Mods[i].Header || p.Mods[i].Type != h.Mods[i].Type {
			return false
		}
	}
	return true
}

// isReroll: h is p after a Divine Orb that changed something.
func isReroll(p, h *parser.Item) bool {
	return sameShape(p, h) && !slices.Equal(modTexts(p), modTexts(h))
}

func divineAdded(t *testing.T, a *Advice) []string {
	t.Helper()
	d := stepOf(a, KindDivine, "", "")
	if d == nil {
		t.Fatal("no Divine Orb step")
	}
	var out []string
	for _, o := range d.Outcomes {
		out = append(out, o.Added)
	}
	return out
}

func TestDivineRerolls(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	const v0 = 0.35
	f := &fake{value: func(*parser.Item) Valuation { return Valuation{Divine: v0, Confidence: High, Listings: 10} }}
	a := advise(t, Inputs{Item: p, Value: f})
	d := stepOf(a, KindDivine, "", "")
	if d == nil {
		t.Fatal("no Divine Orb step")
	}
	if d.Count != DivineSamples || len(d.Outcomes) != DivineSamples || d.Engine.Name != "Divine Orb" || d.Odds != OddsExact ||
		!slices.Equal(d.Uses, []Use{{Name: "Divine Orb", Each: 1, Known: true}}) || d.Unconfirmed {
		t.Errorf("Divine Orb = count %d, %d outcomes, %+v, odds %s, uses %+v, unconfirmed %v", d.Count, len(d.Outcomes), d.Engine, d.Odds, d.Uses, d.Unconfirmed)
	}
	for _, o := range d.Outcomes {
		if !near(o.P, 1.0/DivineSamples) || o.Removed != "" || o.Roll != nil {
			t.Fatalf("Divine outcome %+v", o)
		}
	}
	if d.Likely != nil {
		t.Errorf("Divine Likely = %+v, want none (coordinator ruling 8)", d.Likely)
	}
	again := advise(t, Inputs{Item: p, Value: &fake{value: f.value}})
	if !slices.Equal(divineAdded(t, a), divineAdded(t, again)) {
		t.Error("two runs drew different rerolls")
	}
	samples, implicitChanged := 0, false
	for _, h := range f.seen {
		if !isReroll(p, h) {
			continue
		}
		samples++
		for i, m := range h.Mods {
			o := p.Mods[i]
			if m.Type == parser.ModImplicit && m.Text != o.Text {
				implicitChanged = true
			}
			if len(m.Values) != len(o.Ranges) {
				t.Fatalf("%q: %d values for %d ranges", m.Text, len(m.Values), len(o.Ranges))
			}
			for j, v := range m.Values {
				if r := o.Ranges[j]; v < r.Min || v > r.Max || v != math.Trunc(v) {
					t.Errorf("%q: value %v outside %v or not an integer", m.Text, v, r)
				}
			}
		}
	}
	if samples < DivineSamples/2 {
		t.Errorf("the valuer saw %d rerolls", samples)
	}
	if !implicitChanged {
		t.Error("no reroll changed the implicit \"+27% to Lightning Resistance\"")
	}

	// Fractured values stay (R11); on a fractured or desecrated item the Divine Orb is not confirmed (R13)
	// and is never the verdict, even when every reroll gains.
	bow := item(t, "bow_plague_strike.txt")
	fb := &fake{value: func(h *parser.Item) Valuation {
		v := 1.0
		if isReroll(bow, h) {
			v += 5
		}
		return Valuation{Divine: v, Confidence: High, Listings: 10}
	}}
	a = advise(t, Inputs{Item: bow, Value: fb})
	rerolls := 0
	for _, h := range fb.seen {
		if !isReroll(bow, h) {
			continue
		}
		rerolls++
		for i, m := range h.Mods {
			if m.Type == parser.ModFractured && m.Text != bow.Mods[i].Text {
				t.Errorf("a fractured value changed: %q to %q", bow.Mods[i].Text, m.Text)
			}
		}
	}
	if rerolls == 0 {
		t.Error("the bow was never rerolled")
	}
	if d := stepOf(a, KindDivine, "", ""); d == nil || !d.Unconfirmed || d.Standing != Unvalued || d.Net <= 0 {
		t.Errorf("bow Divine Orb = %+v, want Unconfirmed, Unvalued, net > 0", d)
	}
	if a.Verdict.ID == VBest && first(t, a).Kind == KindDivine {
		t.Error("an unconfirmed Divine Orb is the verdict")
	}

	// A reroll the valuer cannot price: the step says why.
	fd := &fake{value: func(h *parser.Item) Valuation {
		if isReroll(p, h) {
			return Valuation{Unpriced: PricedByDPS}
		}
		return Valuation{Divine: v0, Confidence: High, Listings: 10}
	}}
	if d := stepOf(advise(t, Inputs{Item: p, Value: fd}), KindDivine, "", ""); d == nil || d.Why != PricedByDPS || d.Standing != Unvalued {
		t.Errorf("Divine Orb with unpriced rerolls = %+v, want PricedByDPS, Unvalued", d)
	}

	if a := advise(t, Inputs{Item: parse(t, plainCopy(itemText(t, "ring_dire_nail.txt"))), Value: &fake{}}); stepOf(a, KindDivine, "", "") != nil {
		t.Error("a Divine Orb on a plain copy")
	}
}

// TestAdviseQuality: Advice.Quality is the item's quality; the "Before you list it" line shows
// for armour and martial weapons below 20%, 0% included.
func TestAdviseQuality(t *testing.T) {
	text := itemText(t, "bow_plague_strike.txt")
	const q20 = "Quality: +20% (augmented)\n"
	if !strings.Contains(text, q20) {
		t.Fatal("no quality line on the bow")
	}
	for _, tc := range []struct {
		name    string
		text    string
		quality int
		note    bool
	}{
		{"12%", strings.Replace(text, q20, "Quality: +12% (augmented)\n", 1), 12, true},
		{"20%", text, 20, false},
		{"none", strings.Replace(text, q20, "", 1), 0, true},
	} {
		a := advise(t, Inputs{Item: parse(t, tc.text), Value: &fake{}})
		if a.Quality != tc.quality || a.QualityNote != tc.note {
			t.Errorf("%s: Quality %d, note %v; want %d, %v", tc.name, a.Quality, a.QualityNote, tc.quality, tc.note)
		}
	}
	if a := advise(t, Inputs{Item: item(t, "ring_dire_nail.txt"), Value: &fake{}}); a.QualityNote {
		t.Error("a quality note on a ring")
	}
}

// headerOf is the header of the parser mod with the text.
func headerOf(t *testing.T, p *parser.Item, text string) int {
	t.Helper()
	for _, m := range p.Mods {
		if m.Text == text {
			return m.Header
		}
	}
	t.Fatalf("no mod %q", text)
	return 0
}

func TestReforge(t *testing.T) {
	const rarity = "13% increased Rarity of Items found"
	p := item(t, "ring_dire_nail.txt")
	h := headerOf(t, p, rarity)
	a := advise(t, Inputs{Item: p, Value: &fake{
		replaceable: func(*parser.Item) []int { return []int{h} },
		costs:       map[string]float64{"Vermilion Gold": 0.5, "Auric Gold": 1},
	}})
	var rows []*Step
	for _, s := range allSteps(a) {
		if s.Kind == KindReforge {
			rows = append(rows, s)
		}
	}
	if len(rows) != 1 {
		t.Fatalf("%d reforge steps, want 1", len(rows))
	}
	r := rows[0]
	wantMats := []Material{{Name: "Vermilion Gold", Each: 0.5, Known: true}, {Name: "Auric Gold", Each: 1, Known: true, Floor: 35}, {Name: "Eternal Gold", Floor: 50}}
	if r.Material != "Vermilion Gold" || !slices.Equal(r.Marks, []string{rarity}) || r.Odds != OddsNone || r.Standing != Unvalued ||
		!slices.Equal(r.Materials, wantMats) || !slices.Equal(r.Uses, []Use{{Name: "Vermilion Gold", Each: 0.5, Known: true}}) ||
		!r.CostKnown || !near(r.Cost, 0.5) {
		t.Errorf("Reforge = material %q marks %q odds %s standing %d materials %+v uses %+v cost %v %v",
			r.Material, r.Marks, r.Odds, r.Standing, r.Materials, r.Uses, r.Cost, r.CostKnown)
	}
	for _, b := range a.Blocked {
		if b.ID == NothingToMark || b.ID == ReforgeFractured {
			t.Errorf("a Reforge row and %+v", b)
		}
	}

	blocked := func(name string, p *parser.Item, headers []int) []Blocked {
		a := advise(t, Inputs{Item: p, Value: &fake{replaceable: func(*parser.Item) []int { return headers }}})
		for _, s := range allSteps(a) {
			if s.Kind == KindReforge {
				t.Errorf("%s: a Reforge step", name)
			}
		}
		return a.Blocked
	}
	bow := item(t, "bow_plague_strike.txt")
	if b := blocked("bow", bow, []int{headerOf(t, bow, "+32 to Dexterity")}); !slices.Contains(b, Blocked{ID: ReforgeFractured}) {
		t.Errorf("bow: Blocked %+v, want ReforgeFractured (R18 first)", b)
	}
	if b := blocked("nothing", p, nil); !slices.Contains(b, Blocked{ID: NothingToMark}) {
		t.Errorf("nothing replaceable: Blocked %+v, want NothingToMark", b)
	}
	sw := item(t, "ring_skull_whorl.txt")
	if b := blocked("desecrated", sw, []int{headerOf(t, sw, rarity)}); !slices.Contains(b, Blocked{ID: NothingToMark}) {
		t.Errorf("only the desecrated \"of Raiding\": Blocked %+v, want NothingToMark (R19)", b)
	}
	high := advise(t, Inputs{Item: sw, Value: &fake{replaceable: func(*parser.Item) []int { return []int{headerOf(t, sw, "+158 to maximum Mana")} }}})
	if !slices.ContainsFunc(high.Steps, func(s *Step) bool {
		return s.Kind == KindReforge && s.Material == "Auric Gold" && len(s.Materials) == 2
	}) {
		t.Errorf("missing high-level ring grades")
	}
}

// ---- 2e. Searches, reports, cancellation ----------------------------------------------------------

type reported struct {
	status   string
	sofar    *Advice
	searched int // Search calls made before the report
}

// lowUntilSearched values like fire(0.35, 0.95), with low confidence until the first search.
func lowUntilSearched(f *fake) func(*parser.Item) Valuation {
	return func(it *parser.Item) Valuation {
		v := fire(0.35, 0.95)(it)
		if f.searched == 0 {
			v.Confidence = Low
		}
		return v
	}
}

func hasFire(it *parser.Item) bool {
	for _, m := range it.Mods {
		if explicit(m) && strings.HasSuffix(m.Text, "to Fire Resistance") {
			return true
		}
	}
	return false
}

func TestAdviseReportsFirstPassBeforeSearching(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	f := &fake{costs: direCosts}
	low := lowUntilSearched(f)
	sawAfter := false
	f.value = func(it *parser.Item) Valuation {
		if f.searched == MaxTargetedSearches && memoKey(it) == memoKey(p) {
			sawAfter = true
		}
		return low(it)
	}
	var searchedItems []*parser.Item
	f.search = func(_ context.Context, it *parser.Item, _ func(time.Duration)) (int, error) {
		searchedItems = append(searchedItems, it)
		return 3, nil
	}
	var reports []reported
	a := advise(t, Inputs{Item: p, Value: f, TargetedSearches: MaxTargetedSearches, Report: func(s string, sofar *Advice) { reports = append(reports, reported{s, sofar, f.searched}) }})

	if len(reports) == 0 || reports[0].status != statusStart || reports[0].sofar != nil {
		t.Fatalf("first report %+v, want %q with no advice", reports[:min(1, len(reports))], statusStart)
	}
	i := 1
	n := 0
	for ; i < len(reports) && strings.HasPrefix(reports[i].status, "Valuing outcomes"); i++ {
		var k, m int
		if _, err := fmt.Sscanf(reports[i].status, statusValuing, &k, &m); err != nil || k != i || (n != 0 && m != n) || reports[i].sofar != nil {
			t.Errorf("report %d = %+v", i, reports[i])
		}
		n = m
	}
	if n == 0 || i-1 != n {
		t.Errorf("%d valuing reports, the last of %d", i-1, n)
	}
	if i >= len(reports) {
		t.Fatal("no search report")
	}
	r := reports[i]
	if r.status != fmt.Sprintf(statusSearching, 1, MaxTargetedSearches) || r.sofar == nil || r.sofar.Final || r.searched != 0 {
		t.Errorf("report after valuing = %q, advice %v, %d searches before it; want the first search with the first-pass advice", r.status, r.sofar, r.searched)
	}
	// Confidence is no condition of the verdict: a first-pass verdict reads "Best so far".
	if r.sofar != nil && r.sofar.Verdict.ID == VBest && !strings.HasPrefix(Render(r.sofar, money)[0].Text, "Best so far: ") {
		t.Errorf("first pass: %q", Render(r.sofar, money)[0].Text)
	}
	// The contract the overlay relies on (B8): a report with a nil advice is a status line only, so the
	// panel keeps the first-pass advice until Advise returns.
	for _, r := range reports[i+1:] {
		if r.sofar != nil {
			t.Errorf("report %q after the first pass carries an advice", r.status)
		}
	}
	var searching []string
	for _, r := range reports[i:] {
		if strings.HasPrefix(r.status, "Searching") {
			searching = append(searching, r.status)
		}
	}
	var want []string
	for k := 1; k <= MaxTargetedSearches; k++ {
		want = append(want, fmt.Sprintf(statusSearching, k, MaxTargetedSearches))
	}
	if !slices.Equal(searching, want) {
		t.Errorf("search reports %q, want %q", searching, want)
	}
	if f.searched != MaxTargetedSearches {
		t.Errorf("%d searches, want %d", f.searched, MaxTargetedSearches)
	}
	for _, it := range searchedItems {
		if !hasFire(it) {
			t.Errorf("searched an item whose value does not move: %q", modTexts(it))
		}
	}
	if !a.Final || !sawAfter || len(a.Searches) != MaxTargetedSearches {
		t.Errorf("Final %v, valued again %v, %d search lines", a.Final, sawAfter, len(a.Searches))
	}
	for _, s := range a.Searches {
		if !strings.HasPrefix(s, "\"") || !strings.HasSuffix(s, ": 3 listings added") || !strings.Contains(s, "Fire Resistance") {
			t.Errorf("search line %q", s)
		}
	}
	if a.Verdict.ID != VBest || first(t, a).Kind != KindExalt {
		t.Errorf("final verdict %+v, want the Exalted Orb once the values are high", a.Verdict)
	}
}

func TestAdviseSearchErrorStops(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	f := &fake{costs: direCosts}
	f.value = func(it *parser.Item) Valuation {
		v := fire(0.35, 0.95)(it)
		v.Confidence = Low
		return v
	}
	f.search = func(_ context.Context, _ *parser.Item, wait func(time.Duration)) (int, error) {
		if f.searched == 2 {
			return 0, errors.New("rate limit")
		}
		wait(3500 * time.Millisecond)
		return 1, nil
	}
	var reports []string
	a := advise(t, Inputs{Item: p, Value: f, TargetedSearches: MaxTargetedSearches, Report: func(s string, _ *Advice) { reports = append(reports, s) }})
	if f.searched != 2 || len(a.Searches) != 2 || !strings.HasSuffix(a.Searches[1], ": rate limit") {
		t.Errorf("%d searches, lines %q; want 2, the second ending \": rate limit\"", f.searched, a.Searches)
	}
	if !slices.Contains(reports, "Waiting 4 s for the trade site's rate limit…") {
		t.Errorf("reports %q have no wait", reports)
	}
	if !a.Final {
		t.Error("not Final")
	}
}

// Closing the overlay cancels the context; nothing more is searched or reported, and no advice
// is returned (the next S runs again).
func TestAdviseCancelledDuringSearch(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fake{costs: direCosts}
	f.value = lowUntilSearched(f)
	cancelled := false
	f.search = func(context.Context, *parser.Item, func(time.Duration)) (int, error) {
		cancel()
		cancelled = true
		return 2, nil
	}
	var after []string
	a, err := Advise(ctx, Inputs{Item: p, Engine: engine(t), Value: f, TargetedSearches: MaxTargetedSearches, Report: func(s string, _ *Advice) {
		if cancelled {
			after = append(after, s)
		}
	}})
	if a != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("Advise = %v, %v; want nil, context.Canceled", a, err)
	}
	if f.searched != 1 || len(after) != 0 {
		t.Errorf("%d searches, reports after the cancel %q", f.searched, after)
	}

	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	f = &fake{}
	a, err = Advise(ctx, Inputs{Item: p, Engine: engine(t), Value: f, TargetedSearches: MaxTargetedSearches})
	if a != nil || !errors.Is(err, context.Canceled) || f.sawItem() != 0 {
		t.Errorf("cancelled before: Advise = %v, %v, valuer saw %d", a, err, f.sawItem())
	}
}

// BenchmarkAdviseSkullWhorl times one advice on the user's ring with a valuer that answers at once:
// the engine's part (spec §4.1: at most 3 s before any search).
func BenchmarkAdviseSkullWhorl(b *testing.B) {
	p := item(b, "ring_skull_whorl.txt")
	e := engine(b)
	e.SetBudget(0) // the shipped budgets
	defer e.SetBudget(5 * time.Minute)
	for b.Loop() {
		if _, err := Advise(context.Background(), Inputs{Item: p, Engine: e, Value: &fake{}}); err != nil {
			b.Fatal(err)
		}
	}
}

// TestAdviseSearchLabelRemovalOnly: a searched item that only lacks a modifier (an annulment's
// outcome) is named "without "{removed}"" in --debug.
func TestAdviseSearchLabelRemovalOnly(t *testing.T) {
	const rarity = "13% increased Rarity of Items found"
	p := item(t, "ring_dire_nail.txt")
	if !hasMod(p, rarity) {
		t.Fatalf("Dire Nail lacks %q", rarity)
	}
	f := &fake{costs: direCosts}
	f.value = func(it *parser.Item) Valuation {
		v := Valuation{Divine: 0.35, Confidence: Low, Listings: 3}
		if !slices.ContainsFunc(it.Mods, func(m parser.Mod) bool { return strings.HasSuffix(m.Text, "increased Rarity of Items found") }) {
			v.Divine = 0.1
		}
		return v
	}
	a := advise(t, Inputs{Item: p, Value: f, TargetedSearches: MaxTargetedSearches})
	if want := `without "` + rarity + `": 0 listings added`; len(a.Searches) == 0 || a.Searches[0] != want {
		t.Errorf("Searches %q, want the first %q", a.Searches, want)
	}
}

// TestAdviseValuesAgainAfterSearching: once the searches added listings, V0 and every outcome are
// valued again, with the first pass's "Valuing outcomes (i of n)…" statuses; when they added none,
// nothing is valued again.
func TestAdviseValuesAgainAfterSearching(t *testing.T) {
	for _, added := range []int{3, 0} {
		p := item(t, "ring_dire_nail.txt")
		f := &fake{costs: direCosts}
		f.value = lowUntilSearched(f)
		f.search = func(context.Context, *parser.Item, func(time.Duration)) (int, error) { return added, nil }
		var statuses []string
		advise(t, Inputs{Item: p, Value: f, TargetedSearches: MaxTargetedSearches, Report: func(s string, _ *Advice) { statuses = append(statuses, s) }})
		firstSearch := slices.IndexFunc(statuses, func(s string) bool { return strings.HasPrefix(s, "Searching") })
		lastSearch := -1
		for i, s := range statuses {
			if strings.HasPrefix(s, "Searching") {
				lastSearch = i
			}
		}
		if firstSearch < 0 {
			t.Fatalf("added %d: no search in %q", added, statuses)
		}
		var firstPass []string
		for _, s := range statuses[:firstSearch] {
			if strings.HasPrefix(s, "Valuing outcomes") {
				firstPass = append(firstPass, s)
			}
		}
		after := statuses[lastSearch+1:]
		switch {
		case added > 0 && !slices.Equal(after, firstPass):
			t.Errorf("added %d: after the searches %q, want the first pass's %q", added, after, firstPass)
		case added == 0 && len(after) != 0:
			t.Errorf("added none: after the searches %q", after)
		}
	}
}

// counting is an Engine that counts the calls that list steps and read their tables.
type counting struct {
	Engine
	steps, outcomes *int
}

func (c counting) Steps(it *htc.Item) ([]htc.Step, error) {
	*c.steps++
	return c.Engine.Steps(it)
}

func (c counting) Outcomes(it *htc.Item, s htc.Step) (*htc.Distribution, error) {
	*c.outcomes++
	return c.Engine.Outcomes(it, s)
}

// TestAdviseCancelledAfterRead is B7: the context is checked between Read and Steps.
func TestAdviseCancelledAfterRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var listed, tables int
	e := wrapped{Engine: engine(t), read: func(p *parser.Item) (*htc.Item, error) {
		defer cancel()
		return engine(t).Read(p)
	}}
	a, err := Advise(ctx, Inputs{Item: item(t, "ring_dire_nail.txt"), Engine: counting{Engine: e, steps: &listed, outcomes: &tables}, Value: &fake{}})
	if a != nil || !errors.Is(err, context.Canceled) || listed != 0 {
		t.Errorf("Advise = %v, %v after %d Steps calls; want nil, context.Canceled, none", a, err, listed)
	}
}

func TestReasonTextEmpty(t *testing.T) {
	if got := reasonText(""); got != "" {
		t.Errorf("reasonText(\"\") = %q", got)
	}
	if got := reasonText("The copy prints no Item Level."); got != "the copy prints no Item Level" {
		t.Errorf("reasonText = %q", got)
	}
}

// TestAdviseExaltOmensNeedBothSides is B6 (spec §4.3): with one side full the plain Exalted Orb can
// only add to the other, so the side omens are not steps.
func TestAdviseExaltOmensNeedBothSides(t *testing.T) {
	a := advise(t, Inputs{Item: item(t, "ring_rift_eye.txt"), Value: &fake{costs: direCosts}})
	plain := false
	for _, s := range allSteps(a) {
		if s.Kind != KindExalt {
			continue
		}
		if s.Engine.Omen != "" {
			t.Errorf("Rift Eye (suffixes full): %s with %s", s.Engine.Name, s.Engine.OmenName)
		}
		plain = plain || s.Engine.Strength == "" && s.Engine.Omen == ""
	}
	if !plain {
		t.Error("Rift Eye: no plain Exalted Orb")
	}
	if stepOf(advise(t, Inputs{Item: item(t, "ring_dire_nail.txt"), Value: &fake{costs: direCosts}}), KindExalt, "", "OmenofDextralExaltation") == nil {
		t.Error("Dire Nail (both sides open): no Omen of Dextral Exaltation")
	}
}

// TestSearchesGoToVerdictStepsFirst is B5: the five searches go first to the items of steps that could
// be the verdict (exact odds, a known cost, no unconfirmed rule), by influence inside each group.
func TestSearchesGoToVerdictStepsFirst(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	ad := &advisor{in: Inputs{TargetedSearches: MaxTargetedSearches}, p: p, v0: Valuation{Divine: 1, Confidence: High, Listings: 10}, vals: map[*variant][]Valuation{}}
	n := 0
	add := func(v *variant, value float64) {
		n++
		h := *p
		h.Mods = append(slices.Clone(p.Mods), parser.Mod{Text: fmt.Sprintf("+%d to Strength", n), Type: parser.ModExplicit,
			Affix: parser.AffixSuffix, Header: 9})
		v.outs = append(v.outs, prepared{p: 0.1, hyp: &h, key: memoKey(&h), added: h.Mods[len(h.Mods)-1].Text, removedIdx: -1})
		ad.vals[v] = append(ad.vals[v], Valuation{Divine: value, Confidence: Low, Listings: 1})
	}
	order := func() []string {
		var out []string
		for _, c := range ad.candidates() {
			out = append(out, c.added)
		}
		return out
	}

	exact := &variant{kind: KindExalt, odds: OddsExact, costKnown: true}
	rough := &variant{kind: KindChaos, odds: OddsRough, costKnown: true}
	for _, v := range []float64{1.4, 1.3, 1.2, 1.1} {
		add(exact, v)
	}
	add(rough, 9) // the largest influence
	add(rough, 8)
	ad.groups = []*group{{kind: KindExalt, vars: []*variant{exact}}, {kind: KindChaos, vars: []*variant{rough}}}
	want := []string{"+1 to Strength", "+2 to Strength", "+3 to Strength", "+4 to Strength", "+5 to Strength"}
	if got := order(); !slices.Equal(got, want) {
		t.Errorf("searched %q, want %q", got, want)
	}

	// An unknown cost or an unconfirmed rule keeps a step from the verdict too.
	unknown := &variant{kind: KindEssence, odds: OddsExact}
	r13 := &variant{kind: KindDivine, odds: OddsExact, costKnown: true, unconfirmed: true}
	add(unknown, 7)
	add(r13, 6)
	ad.groups = append(ad.groups, &group{kind: KindEssence, vars: []*variant{unknown}}, &group{kind: KindDivine, vars: []*variant{r13}})
	if got := order(); !slices.Equal(got, want) {
		t.Errorf("with an unknown cost and an R13 step: searched %q, want %q", got, want)
	}
}
