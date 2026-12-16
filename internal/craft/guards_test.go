package craft

import (
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/htc"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
)

// ---- the verdict's guards and the numbers behind them (B1, B3, B4) --------------------

// addRule values an outcome by the modifier it adds: the first rule whose suffix ends one of the added
// lines decides. Unpriced not Valued makes the outcome unvalued.
type addRule struct {
	suffix   string
	v        float64
	c        Confidence
	unpriced Why
}

// addedMods are the mods of h under a header p does not have: what an outcome added.
func addedMods(p, h *parser.Item) []parser.Mod {
	top := 0
	for _, m := range p.Mods {
		top = max(top, m.Header)
	}
	var out []parser.Mod
	for _, m := range h.Mods {
		if m.Header > top {
			out = append(out, m)
		}
	}
	return out
}

func ruleFor(rules []addRule, lines []string) (addRule, bool) {
	for _, r := range rules {
		for _, l := range lines {
			if strings.HasSuffix(l, r.suffix) {
				return r, true
			}
		}
	}
	return addRule{}, false
}

// byAdded values the checked item at v0 and every other item by the rule for what it added; an item
// no rule matches is worth v0 with high confidence.
func byAdded(p *parser.Item, v0 Valuation, rules []addRule) func(*parser.Item) Valuation {
	self := modTexts(p)
	return func(h *parser.Item) Valuation {
		if slices.Equal(modTexts(h), self) {
			return v0
		}
		var lines []string
		for _, m := range addedMods(p, h) {
			lines = append(lines, m.Text)
		}
		if r, ok := ruleFor(rules, lines); ok {
			return Valuation{Divine: r.v, Confidence: r.c, Unpriced: r.unpriced, Listings: 10}
		}
		return Valuation{Divine: v0.Divine, Confidence: High, Listings: 10}
	}
}

// expected are a step's numbers worked out in the test from the engine's own table (not from
// Advise's outcomes) with the same rules: §6.3, stand-ins at the lowest valued outcome, at most
// V0, for EV and Behind only (B4).
type expected struct{ ev, behind, filler, u, ahead float64 }

func expect(t *testing.T, p *parser.Item, s htc.Step, v0, cost float64, rules []addRule) expected {
	t.Helper()
	d, err := engine(t).Outcomes(read(t, p), s)
	if err != nil {
		t.Fatal(err)
	}
	type out struct {
		p, v          float64
		valued, trash bool
	}
	var outs []out
	lowest := math.Inf(1)
	for _, o := range d.Outcomes {
		lines := strings.Split(o.Added.Text, "\n")
		x := out{p: o.P, v: v0, valued: true, trash: modvalue.Default().Role(p.Class, o.Added.Text) == modvalue.Trash}
		if r, ok := ruleFor(rules, lines); ok {
			x.v, x.valued = r.v, r.unpriced == Valued
		}
		if x.valued {
			lowest = min(lowest, x.v)
		}
		outs = append(outs, x)
	}
	var e expected
	for _, o := range outs {
		v := o.v
		if !o.valued {
			v, e.u = min(lowest, v0), e.u+o.p
		}
		e.ev += o.p * v
		if display(v) < display(v0) {
			e.behind += o.p
			if o.valued && o.trash {
				e.filler += o.p
			}
		}
		if o.valued && display(v) > display(v0+cost) {
			e.ahead += o.p
		}
	}
	return e
}

// guardCosts make the plain Exalted Orb the only step that can be the verdict on the Dire Nail: the
// other exalt variants cost too much, the Chaos Orb and the essences have no price.
var guardCosts = map[string]float64{"Exalted Orb": 0.01, "Greater Exalted Orb": 5, "Omen of Dextral Exaltation": 5,
	"Omen of Sinistral Exaltation": 5, "Orb of Annulment": 0.02}

// The added modifiers of the Dire Nail's Exalted Orb the cases use, with their chance (the engine's,
// probed): Fire Resistance 0.051787; the two trash suffixes 0.038840 each; Evasion 0.062144; Lightning
// Resistance 0.051787; Mana 0.072501, Mana Leech 0.020715, all Attributes 0.016572, Chaos Resistance
// 0.007768, Accuracy 0.049715, Mana Regeneration 0.041429 (and 0.031072 in the Light Radius hybrid).
var (
	gainRule   = addRule{suffix: "to Fire Resistance", v: 1.3, c: High}
	trashRules = []addRule{{suffix: "Life per enemy killed", v: 0.2, c: High}, {suffix: "Mana per enemy killed", v: 0.2, c: High}}
	lowerRule  = addRule{suffix: "to Evasion Rating", v: 0.25, c: High}
)

func baseRules(extra ...addRule) []addRule {
	return append(append(append([]addRule{gainRule}, trashRules...), lowerRule), extra...)
}

// strongRules are baseRules with Fire Resistance at 2 divine.
func strongRules(extra ...addRule) []addRule {
	return append(append(append([]addRule{{suffix: "to Fire Resistance", v: 2, c: High}}, trashRules...), lowerRule), extra...)
}

func unpriced(suffixes ...string) []addRule {
	var out []addRule
	for _, s := range suffixes {
		out = append(out, addRule{suffix: s, unpriced: NoTradeStat})
	}
	return out
}

// Table cases on the Dire Nail's Exalted Orb whose values also fall (Behind and Filler are not
// 0), each asserting the numbers, the confidence, the standing and the verdict.
func TestAdviseGuards(t *testing.T) {
	if testing.Short() {
		t.Skip("many full advices; slow under -race")
	}
	p := item(t, "ring_dire_nail.txt")
	const v0 = 0.35
	high := Valuation{Divine: v0, Confidence: High, Listings: 10}
	exalt := htc.Step{Currency: "exalt", Name: "Exalted Orb"}

	// The influence of the base rules' outcomes, all High: fire, the trash pair and Evasion.
	inflHigh := 0.051787*0.95 + 2*0.038840*0.15 + 0.062144*0.10
	// A Lightning Resistance group whose influence is the share s of the step's total.
	lightning := func(s float64, c Confidence) addRule {
		return addRule{suffix: "to Lightning Resistance", v: v0 - s/(1-s)*inflHigh/0.051787, c: c}
	}

	for _, tc := range []struct {
		name     string
		v0       Valuation
		rules    []addRule
		conf     Confidence
		standing Standing
		verdict  VerdictID
	}{
		{"guards hold", high, baseRules(), High, Best, VBest},
		// Revision 6: V0's confidence and the step's are no conditions (the step's stays, for --debug).
		{"V0 low", Valuation{Divine: v0, Confidence: Low, Listings: 2}, baseRules(), High, Best, VBest},
		// The U cases gain more, so the guarded net holds once the stand-ins take their share. U
		// is compared as printed; just above 10% prints "10%" and is within the limit.
		{"U just above 10%, printed 10%", high, strongRules(unpriced("to maximum Mana", "Physical Attack Damage as Mana", "to Chaos Resistance")...),
			High, Best, VBest},
		{"U printed above 10%", high, strongRules(unpriced("to maximum Mana", "Physical Attack Damage as Mana", "to Chaos Resistance",
			"to all Attributes")...), High, Unvalued, VNoValuedGain},
		{"U just below 10%", high, strongRules(unpriced("to maximum Mana", "to all Attributes", "to Chaos Resistance")...),
			High, Best, VBest},
		{"U just below 10% at the base gain: rough", high, baseRules(unpriced("to maximum Mana", "to all Attributes", "to Chaos Resistance")...),
			High, Gains, VNoneValued},
		{"low share 9%: high", high, baseRules(lightning(0.09, Low)), High, Best, VBest},
		{"low share 11%: low", high, baseRules(lightning(0.11, Low)), Low, Best, VBest},
		{"medium share 11%: medium", high, baseRules(lightning(0.11, Medium)), Medium, Best, VBest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{value: byAdded(p, tc.v0, tc.rules), costs: guardCosts}
			a := advise(t, Inputs{Item: p, Value: f})
			s := stepOf(a, KindExalt, "", "")
			if s == nil {
				t.Fatal("no Exalted Orb")
			}
			e := expect(t, p, exalt, v0, 0.01, tc.rules)
			for _, c := range []struct {
				name      string
				got, want float64
			}{{"EV", s.EV, e.ev}, {"Behind", s.Behind, e.behind}, {"Filler", s.Filler, e.filler}, {"U", s.Unvalued, e.u},
				{"Ahead", s.Ahead, e.ahead}, {"Net", s.Net, e.ev - v0 - 0.01}} {
				if !near(c.got, c.want) {
					t.Errorf("%s = %.7f, want %.7f", c.name, c.got, c.want)
				}
			}
			if e.behind == 0 || e.filler == 0 {
				t.Errorf("the case does not exercise Behind %v and Filler %v", e.behind, e.filler)
			}
			if s.Confidence != tc.conf || s.Standing != tc.standing || a.Verdict.ID != tc.verdict {
				t.Errorf("Confidence %d, Standing %d, Verdict %d; want %d, %d, %d", s.Confidence, s.Standing, a.Verdict.ID,
					tc.conf, tc.standing, tc.verdict)
			}
			if tc.verdict == VBest && first(t, a) != s && (first(t, a).Kind != KindExalt || first(t, a).Engine != exalt) {
				t.Errorf("the verdict is %s %+v, not the Exalted Orb", first(t, a).Kind, first(t, a).Engine)
			}
		})
	}
}

// TestAdviseStandInsNeverGain is B4: an outcome that cannot be valued stands at the lowest valued
// outcome in EV, but counts as a gain nowhere (Ahead, Likely, Top), whatever that lowest value is.
func TestAdviseStandInsNeverGain(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	const v0 = 0.35
	// Every added modifier is worth 1.3 except three that cannot be valued (U 0.0968).
	rules := append(unpriced("to maximum Mana", "to all Attributes", "to Chaos Resistance"), addRule{suffix: "", v: 1.3, c: High})
	f := &fake{value: byAdded(p, Valuation{Divine: v0, Confidence: High, Listings: 10}, rules), costs: guardCosts}
	s := stepOf(advise(t, Inputs{Item: p, Value: f}), KindExalt, "", "")
	if s == nil {
		t.Fatal("no Exalted Orb")
	}
	if !near(s.Unvalued, 0.072501+0.016572+0.007768) {
		t.Fatalf("U = %v", s.Unvalued)
	}
	// Stand-ins at min(lowest valued, V0) = V0.
	if ev := (1-s.Unvalued)*1.3 + s.Unvalued*v0; !near(s.EV, ev) || !near(s.Ahead, 1-s.Unvalued) || s.Top != 1.3 {
		t.Errorf("EV %v (want %v: stand-ins at V0), Ahead %v (want %v), Top %v", s.EV, ev, s.Ahead, 1-s.Unvalued, s.Top)
	}
	if s.Likely == nil || strings.Contains(s.Likely.Added, "Mana") || strings.Contains(s.Likely.Added, "Attributes") ||
		strings.Contains(s.Likely.Added, "Chaos Resistance") {
		t.Errorf("Likely = %+v, from a stand-in", s.Likely)
	}
}

// TestAdviseTopTie: the top value is the largest v that outcomes worth v or more reach 5% with; equal
// values count together.
func TestAdviseTopTie(t *testing.T) {
	if testing.Short() {
		t.Skip("many full advices; slow under -race")
	}
	p := item(t, "ring_dire_nail.txt")
	high := Valuation{Divine: 0.35, Confidence: High, Listings: 10}
	top := func(third float64) float64 {
		rules := []addRule{{suffix: "to Chaos Resistance", v: 2, c: High}, // 0.0078
			{suffix: "to all Attributes", v: 0.9, c: High},                // 0.0166
			{suffix: "Physical Attack Damage as Mana", v: 0.9, c: High},   // 0.0207
			{suffix: "Physical Attack Damage as Life", v: third, c: High}, // 0.0207
			{suffix: "to Evasion Rating", v: 0.6, c: High}}
		s := stepOf(advise(t, Inputs{Item: p, Value: &fake{value: byAdded(p, high, rules), costs: guardCosts}}), KindExalt, "", "")
		if s == nil {
			t.Fatal("no Exalted Orb")
		}
		return s.Top
	}
	if got := top(0.9); got != 0.9 {
		t.Errorf("three outcomes at 0.9 (with 2.0, 6.6%%): Top %v, want 0.9", got)
	}
	if got := top(0.89); got != 0.89 {
		t.Errorf("two at 0.9 reach 4.5%%, the third at 0.89: Top %v, want 0.89", got)
	}
}

// TestAdviseConfidenceFollowsInfluence is B1 with the case D: the Fire Resistance outcomes carry
// the whole gain, so the step's confidence is theirs whatever the other 95% say. Since Revision
// 6 the confidence is for --debug only: the Exalted Orb is the verdict either way.
func TestAdviseConfidenceFollowsInfluence(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	withFire := func(it *parser.Item) bool {
		return slices.ContainsFunc(it.Mods, func(m parser.Mod) bool { return explicit(m) && strings.HasSuffix(m.Text, "to Fire Resistance") })
	}
	self := modTexts(p)
	for _, tc := range []struct {
		name               string
		fireConf, restConf Confidence
		want               Confidence
	}{
		{"gain low, rest high", Low, High, Low},
		{"gain high, rest low", High, Low, High},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{costs: direCosts}
			f.value = func(it *parser.Item) Valuation {
				v := fire(0.35, 0.95)(it)
				switch {
				case slices.Equal(modTexts(it), self):
				case withFire(it):
					v.Confidence = tc.fireConf
				default:
					v.Confidence = tc.restConf
				}
				return v
			}
			f.search = func(context.Context, *parser.Item, func(time.Duration)) (int, error) {
				return 0, errors.New("trade site down")
			}
			a := advise(t, Inputs{Item: p, Value: f})
			s := stepOf(a, KindExalt, "", "")
			if s == nil || s.Confidence != tc.want {
				t.Fatalf("Exalted Orb = %+v, want confidence %d", s, tc.want)
			}
			if a.Verdict.ID != VBest || first(t, a) != s {
				t.Errorf("Verdict %+v, first %+v; want the Exalted Orb", a.Verdict, first(t, a).Engine)
			}
		})
	}
}

// TestAdviseDivineVerdict: the Divine Orb may be the verdict on an item without fractured or desecrated
// modifiers (spec §6.5); on one with them (R13) it never is (TestDivineRerolls' bow).
func TestAdviseDivineVerdict(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	f := &fake{costs: direCosts, value: func(h *parser.Item) Valuation {
		v := 0.35
		if isReroll(p, h) {
			v += 3 // at half, 1.5 div still covers the Divine Orb's 1 div
		}
		return Valuation{Divine: v, Confidence: High, Listings: 10}
	}}
	a := advise(t, Inputs{Item: p, Value: f})
	if a.Verdict.ID != VBest || first(t, a).Kind != KindDivine || first(t, a).Unconfirmed {
		t.Errorf("Verdict %+v, first %s; want the Divine Orb", a.Verdict, first(t, a).Kind)
	}
}

// A group's row shows its best case. A certain small loss does not hide an uncertain gain in the
// same group.
func TestAdviseShownVariant(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	self := modTexts(p)
	exaltSteps := func(a *Advice) []*Step {
		var out []*Step
		for _, s := range allSteps(a) {
			if s.Kind == KindExalt {
				out = append(out, s)
			}
		}
		return out
	}

	t.Run("probe D: a rough gain beats a certain loss", func(t *testing.T) {
		f := &fake{costs: direCosts}
		f.value = func(it *parser.Item) Valuation {
			v := fire(0.35, 0.95)(it)
			if !slices.Equal(modTexts(it), self) && slices.ContainsFunc(it.Mods, func(m parser.Mod) bool {
				return explicit(m) && strings.HasSuffix(m.Text, "to Fire Resistance")
			}) {
				v.Low, v.High = 0.45, 3 // at half the slope the gain does not cover the cost
			}
			return v
		}
		f.search = func(context.Context, *parser.Item, func(time.Duration)) (int, error) {
			return 0, errors.New("trade site down")
		}
		a := advise(t, Inputs{Item: p, Value: f})
		r := rowOf(a, KindExalt)
		if r == nil || r.Engine.Strength != "" || r.Engine.Omen != "" || r.Standing != Gains || !rough(r) {
			t.Fatalf("Exalted Orb row = %+v, want the plain orb as a rough gain", r)
		}
		lines := Render(a, money)
		i := slices.IndexFunc(lines, func(l Line) bool { return l.Kind == LineStep && l.Text == "Exalted Orb" })
		h := slices.IndexFunc(lines, func(l Line) bool { return l.Text == "Profitable on average" })
		l := slices.IndexFunc(lines, func(l Line) bool { return l.Text == "Loses on average" })
		if i < 0 || !strings.HasSuffix(lines[i].Right, ", rough") || h < 0 || h > i || l >= 0 && l < i {
			t.Errorf("row %d, heading %d, loses %d:\n%s", i, h, l, visible(lines))
		}
	})

	t.Run("all valued well and all lose: the largest net, under Loses", func(t *testing.T) {
		costs := map[string]float64{"Exalted Orb": 1, "Greater Exalted Orb": 2, "Omen of Dextral Exaltation": 1,
			"Omen of Sinistral Exaltation": 1, "Orb of Annulment": 0.02}
		a := advise(t, Inputs{Item: p, Value: &fake{value: fire(0.35, 0.95), costs: costs}})
		r := rowOf(a, KindExalt)
		if r == nil || r.Standing != Loses {
			t.Fatalf("Exalted Orb row = %+v, want Loses", r)
		}
		for _, s := range exaltSteps(a) {
			if !usable(s) || display(s.Net) > 0 {
				t.Fatalf("%+v: no usable net, or gains", s.Engine)
			}
			if display(s.Net) > display(r.Net) {
				t.Errorf("shown %+v net %v, but %+v nets %v", r.Engine, r.Net, s.Engine, s.Net)
			}
		}
	})

	t.Run("a qualifying gain beats a larger gain on rough odds and is the verdict", func(t *testing.T) {
		dextral := htc.Step{Currency: "exalt", Omen: "OmenofDextralExaltation"}
		e := wrapped{Engine: engine(t), outcomes: func(it *htc.Item, s htc.Step) (*htc.Distribution, error) {
			d, err := engine(t).Outcomes(it, s)
			if err == nil && s.Currency == dextral.Currency && s.Strength == "" && s.Omen == dextral.Omen {
				c := *d
				c.Assumed, c.AssumedShare = true, 0.5 // rough odds: above RoughShare
				d = &c
			}
			return d, err
		}}
		costs := maps.Clone(direCosts)
		costs["Omen of Dextral Exaltation"] = 0.001 // the rough Dextral orb gains most
		costs["Greater Exalted Orb"] = 5            // (so the well-valued Greater Dextral does not)
		a := advise(t, Inputs{Item: p, Engine: e, Value: &fake{value: fire(0.35, 0.95), costs: costs}})
		rough := stepOf(a, KindExalt, "", dextral.Omen)
		r := rowOf(a, KindExalt)
		if rough == nil || r == nil {
			t.Fatalf("rough Dextral %v, row %v", rough != nil, r != nil)
		}
		if rough.Odds != OddsRough || display(rough.Net) <= display(r.Net) {
			t.Fatalf("rough Dextral %s net %v, row %+v net %v: the case needs a rough larger gain", rough.Odds, rough.Net, r.Engine, r.Net)
		}
		if r.Engine.Omen != "" || r.Engine.Strength != "" || a.Verdict.ID != VBest || first(t, a) != r {
			t.Errorf("row %+v, verdict %+v; want the plain orb as the verdict", r.Engine, a.Verdict)
		}
	})
}

// ---- the net must hold without the guesses (I1, m1–m3) --------------------------------

// direLossP is the chance of the Dire Nail Exalted Orb's added modifiers the cancellation cases value
// below V0: Evasion, the two "per enemy killed" suffixes, maximum Mana and Accuracy.
const direLossP = 0.062144 + 2*0.038840 + 0.072501 + 0.049715

// cancelRules are the cancellation case: Fire Resistance adds gH (p·Δ, High), Lightning
// Resistance adds gL (p·Δ, at lowConf; negative is a loss), the five loss modifiers take lH
// (p·Δ, High).
func cancelRules(v0, gH, lH, gL float64, lowConf Confidence) []addRule {
	x := lH / direLossP
	return []addRule{
		{suffix: "to Fire Resistance", v: v0 + gH/0.051787, c: High},
		{suffix: "to Lightning Resistance", v: v0 + gL/0.051787, c: lowConf},
		{suffix: "to Evasion Rating", v: v0 - x, c: High},
		{suffix: "Life per enemy killed", v: v0 - x, c: High},
		{suffix: "Mana per enemy killed", v: v0 - x, c: High},
		{suffix: "to maximum Mana", v: v0 - x, c: High},
		{suffix: "to Accuracy Rating", v: v0 - x, c: High},
	}
}

// guardedOf is the guarded net worked out in the test from a step's outcomes (Revision 6 rule 1):
// PriceGuard × (EV_low − V0) − C, valued outcomes at their Low, unvalued ones at min(lowest valued, V0).
func guardedOf(s *Step, v0 float64) float64 {
	lowest := math.Inf(1)
	for _, o := range s.Outcomes {
		if o.Why == Valued {
			lowest = min(lowest, o.Value.Divine)
		}
	}
	ev := 0.0
	for _, o := range s.Outcomes {
		v := min(lowest, v0)
		if o.Why == Valued {
			v = min(o.Value.Low, o.Value.Divine)
		}
		ev += o.P * v
	}
	return PriceGuard*(ev-v0) - s.Cost
}

// TestAdviseGuardedNet: when gains and losses nearly cancel, the net is above 0 but the gain
// does not cover the cost at half (Revision 6 rule 1): a rough gain, never the verdict, whatever
// the confidence of the outcomes; a gain that holds at half is the verdict.
func TestAdviseGuardedNet(t *testing.T) {
	if testing.Short() {
		t.Skip("four full advices; slow under -race (the plain run covers it)")
	}
	p := item(t, "ring_dire_nail.txt")
	const v0 = 0.35
	high := Valuation{Divine: v0, Confidence: High, Listings: 10}
	for _, tc := range []struct {
		name       string
		gH, lH, gL float64
		conf       Confidence
		best       bool // the plain Exalted Orb is the verdict
	}{
		{"high gains cancel high losses, a low-confidence gain tips", 0.07, 0.072, 0.0155, Low, false},
		{"exact cancel", 0.06, 0.06, 0.012, Low, false},
		{"the same at medium: confidence changes nothing", 0.07, 0.072, 0.0155, Medium, false},
		{"a gain that covers the cost at half", 0.09, 0.05, 0, High, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{value: byAdded(p, high, cancelRules(v0, tc.gH, tc.lH, tc.gL, tc.conf)), costs: guardCosts}
			a := advise(t, Inputs{Item: p, Value: f})
			s := stepOf(a, KindExalt, "", "")
			if s == nil || display(s.Net) <= 0 {
				t.Fatalf("plain Exalted Orb %+v: the case needs a net above 0", s)
			}
			if want := guardedOf(s, v0); math.Abs(s.Guarded-want) > 1e-9 || s.Guarded > s.Net+1e-12 {
				t.Errorf("guarded %v, want %v (and ≤ net %v)", s.Guarded, want, s.Net)
			}
			r := renderer{a: a, money: money}
			net, _ := r.signed(s.Net)
			guarded, _ := r.signed(s.Guarded)
			var dbg strings.Builder
			if err := Debug(&dbg, a, money); err != nil {
				t.Fatal(err)
			}
			if line := "\nExalted Orb: net " + net + ", guarded " + guarded + ", ahead "; !strings.Contains(dbg.String(), line) {
				t.Errorf("--debug has no line starting %q:\n%s", line[1:], dbg.String())
			}
			lines := Render(a, money)
			if tc.best {
				if a.Verdict.ID != VBest || first(t, a) != s {
					t.Errorf("verdict %+v, first %s; want the plain Exalted Orb", a.Verdict, Title(first(t, a), ""))
				}
				return
			}
			if a.Verdict.ID != VNoneValued || rowOf(a, KindExalt) != s || s.Standing != Gains {
				t.Errorf("verdict %+v, row %s, standing %v; want V9 and the plain orb a rough gain",
					a.Verdict, Title(rowOf(a, KindExalt), ""), s.Standing)
			}
			row, heading := rowLine(t, lines, "Exalted Orb")
			if heading != "Profitable on average" || row.Right != net+", rough" || row.Gain != 0 ||
				!slices.Contains(row.Details, roughEstimate) {
				t.Errorf("under %q: %q gain %d, details %q", heading, row.Right, row.Gain, row.Details)
			}
		})
	}
}

// An outcome that cannot be valued stands at min(lowest valued outcome, V0), so it never adds
// gain; a step whose valued outcomes all gain a little is not recommended on the unvalued ones.
func TestAdviseStandInsAtMostNow(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	const v0, d = 0.35, 0.0105
	rules := append(unpriced("to maximum Mana", "to all Attributes", "to Chaos Resistance"), addRule{suffix: "", v: v0 + d, c: High})
	a := advise(t, Inputs{Item: p, Value: &fake{value: byAdded(p, Valuation{Divine: v0, Confidence: High, Listings: 10}, rules), costs: guardCosts}})
	s := stepOf(a, KindExalt, "", "")
	if s == nil || s.Unvalued <= 0 || s.Unvalued > maxUnvalued {
		t.Fatalf("plain Exalted Orb %+v: the case needs 0 < U ≤ 10%%", s)
	}
	if want := (1-s.Unvalued)*d - 0.01; math.Abs(s.Net-want) > 1e-9 {
		t.Errorf("net %v, want %v (stand-ins at V0)", s.Net, want)
	}
	if a.Verdict.ID == VBest || s.Standing != Loses {
		t.Errorf("verdict %+v, standing %v; want no recommendation and the orb under Loses", a.Verdict, s.Standing)
	}
}

// A usable loss hidden behind a row without a usable net (a larger net with more than 10% not
// valued) still counts, so the verdict is V8, not V9 ("no step has a usable net at all").
func TestAdviseVerdictCountsHiddenVariants(t *testing.T) {
	loser := &Step{Kind: KindExalt, Why: Valued, Odds: OddsExact, CostKnown: true, Cost: 0.05, EV: 0.3, Net: -0.1, Guarded: -0.2}
	row := &Step{Kind: KindExalt, Why: Valued, Odds: OddsExact, CostKnown: true, Cost: 0.01, EV: 0.4, Net: 0.04, Guarded: 0.01,
		Unvalued: 0.34}
	for _, s := range []*Step{loser, row} {
		s.Standing = standing(s)
	}
	if k := shown([]*Step{row, loser}); k != 0 || row.Standing != Unvalued || loser.Standing != Loses {
		t.Fatalf("shown %d, row %v, loser %v: the case needs the unusable row shown over the usable loser", k, row.Standing, loser.Standing)
	}
	row.Variants = []*Step{loser}
	if _, v := verdictOf([]*Step{row}); v.ID != VNoValuedGain {
		t.Errorf("verdict %d, want V8", v.ID)
	}
	row.Variants = nil
	if _, v := verdictOf([]*Step{row}); v.ID != VNoneValued {
		t.Errorf("without the hidden loser: verdict %d, want V9", v.ID)
	}
}

// When no variant has a value and a known cost, a valued one with an unknown price is shown
// before one with no value: the first in engine order (micro- without a cost a larger expected
// value does not make a variant better), so the plain orb.
func TestAdviseShownValuedUnknownCost(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	e := wrapped{Engine: engine(t), outcomes: func(it *htc.Item, s htc.Step) (*htc.Distribution, error) {
		if s.Currency == "exalt" && s.Strength != "" {
			return nil, htc.ErrTimeout
		}
		return engine(t).Outcomes(it, s)
	}}
	f := &fake{value: fire(0.35, 0.95), costs: map[string]float64{"Greater Exalted Orb": 0.05, "Perfect Exalted Orb": 1, "Orb of Annulment": 0.02}}
	a := advise(t, Inputs{Item: p, Engine: e, Value: f})
	r := rowOf(a, KindExalt)
	if r == nil {
		t.Fatal("no Exalted Orb row")
	}
	if r.Why != Valued || r.CostKnown || r.Engine.Strength != "" || r.Engine.Omen != "" {
		t.Errorf("row %s (why %v, cost known %v); want the plain Exalted Orb, valued, its price unknown", Title(r, ""), r.Why, r.CostKnown)
	}
	if !slices.ContainsFunc(r.Variants, func(v *Step) bool { return v.Why == Valued && !v.CostKnown && display(v.EV) > display(r.EV) }) {
		t.Error("no valued variant with a larger expected value: the case does not tell first-in-order from largest EV")
	}
	if right, _ := (renderer{a: a, money: money}).right(r); right != "price unknown" {
		t.Errorf("right text %q, want price unknown", right)
	}
}

// TestShownUnknownCostFirstInOrder pins m2's step on its own: no variant has a value and a known cost,
// so the first valued one with an unknown price wins, whatever the expected values; with none, the
// cheapest with a known cost.
func TestShownUnknownCostFirstInOrder(t *testing.T) {
	timedOut := &Step{Kind: KindExalt, Why: TookTooLong, CostKnown: true, Cost: 0.05}
	small := &Step{Kind: KindExalt, Why: Valued, EV: 0.36}
	large := &Step{Kind: KindExalt, Why: Valued, EV: 0.5}
	if got := shown([]*Step{timedOut, small, large}); got != 1 {
		t.Errorf("shown = %d, want 1 (the first valued variant with an unknown price)", got)
	}
	if got := shown([]*Step{timedOut, large, small}); got != 1 {
		t.Errorf("shown = %d, want 1", got)
	}
	cheap := &Step{Kind: KindExalt, Why: TookTooLong, CostKnown: true, Cost: 0.01}
	if got := shown([]*Step{timedOut, cheap}); got != 1 {
		t.Errorf("shown = %d, want 1 (the cheapest with a known cost)", got)
	}
}
