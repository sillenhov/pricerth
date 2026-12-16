package craft

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

const noOffer = "No offer is known to make a profit."

// beforeCost makes s a step whose price is unknown, worth ev on average against an item worth v0: its
// net is worked out with a cost of 0, as evaluate does.
func beforeCost(ev, v0 float64) func(*Step) {
	return func(s *Step) {
		s.CostKnown, s.Cost, s.EV, s.Gain, s.Net, s.Guarded, s.v0 = false, 0, ev, ev-v0, ev-v0, ev-v0, v0
	}
}

// sampled makes s a Divine Orb with a net of net and a sampling error of se.
func sampled(net, se float64) func(*Step) {
	return func(s *Step) {
		s.Kind, s.Engine, s.Net, s.Guarded, s.SE = KindDivine, htc.Step{Name: "Divine Orb"}, net, net, se
	}
}

func both(a, b func(*Step)) func(*Step) { return func(s *Step) { a(s); b(s) } }

// Where a step goes (B.1, M1, M6): a step whose price is unknown and that loses before its cost is a
// loss; U is compared as printed; a sampled step is a gain only above twice its sampling error.
func TestStandingRound5(t *testing.T) {
	base := func() *Step {
		return &Step{Kind: KindExalt, Why: Valued, Odds: OddsExact, CostKnown: true, Cost: 0.01, EV: 0.46, Gain: 0.11, Net: 0.1,
			Guarded: 0.05, Confidence: Medium}
	}
	for _, tc := range []struct {
		name string
		edit func(*Step)
		want Standing
	}{
		{"price unknown, loses before its cost", beforeCost(0.3, 0.35), Loses},
		{"price unknown, gains before its cost by less than prints", beforeCost(0.354, 0.35), Unvalued},
		{"price unknown, gains before its cost", beforeCost(0.4, 0.35), Unvalued},
		{"price unknown, loses, U 34%", both(beforeCost(0.3, 0.35), func(s *Step) { s.Unvalued = 0.34 }), Unvalued},
		{"price unknown, loses, rough odds", both(beforeCost(0.3, 0.35), func(s *Step) { s.Odds = OddsRough }), Unvalued},
		{"price unknown, loses, U prints 10%", both(beforeCost(0.3, 0.35), func(s *Step) { s.Unvalued = 0.103 }), Loses},
		{"price unknown, not valued", both(beforeCost(0.3, 0.35), func(s *Step) { s.Why = NoTradeStat }), Unvalued},
		{"U prints 10%", func(s *Step) { s.Unvalued = 0.103 }, Gains},
		{"U prints 11%", func(s *Step) { s.Unvalued = 0.106 }, Unvalued},
		{"sampled, within twice its error", sampled(0.2, 0.13), Unvalued}, // too close to call
		{"sampled, above twice its error", sampled(0.3, 0.13), Gains},
		{"sampled, a loss", sampled(-0.1, 0.13), Loses},
		{"R13 sampled, within twice its error", both(sampled(0.2, 0.13), func(s *Step) { s.Unconfirmed = true }), Unvalued},
		{"R13 sampled, above twice its error", both(sampled(0.3, 0.13), func(s *Step) { s.Unconfirmed = true }), Unvalued},
	} {
		s := base()
		tc.edit(s)
		if got := standing(s); got != tc.want {
			t.Errorf("%s: standing %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The verdict and order with those steps: a loss before cost is a usable loss (V7, not V8),
// sorted by that loss; a sampled step that loses is sorted by the net it prints, and one whose
// gain is within its error is too close to call, a row that could not be valued (V8).
func TestVerdictRound5(t *testing.T) {
	step := func(edit func(*Step)) *Step {
		s := &Step{Kind: KindExalt, Engine: htc.Step{Name: "Exalted Orb"}, Why: Valued, Odds: OddsExact, CostKnown: true, Cost: 0.01,
			EV: 0.25, Gain: -0.09, Net: -0.1, Guarded: -0.2}
		if edit != nil {
			edit(s)
		}
		s.Standing = standing(s)
		return s
	}
	known := step(nil)
	essence := step(beforeCost(0.3, 0.35))
	essence.Kind, essence.Engine = KindEssence, htc.Step{Name: "Perfect Essence of the Mind"}
	divine := step(sampled(-0.08, 0.13))
	rows, v := verdictOf([]*Step{known, divine, essence})
	if v.ID != VNoGain {
		t.Errorf("verdict %d, want V7", v.ID)
	}
	if !slices.Equal(rows, []*Step{essence, divine, known}) {
		t.Errorf("order %q, want the essence (−0.05), the Divine Orb (−0.08, as printed), the Exalted Orb (−0.1)",
			[]string{Title(rows[0], ""), Title(rows[1], ""), Title(rows[2], "")})
	}
	close := step(sampled(0.2, 0.13))
	rows, v = verdictOf([]*Step{known, close, essence})
	if v.ID != VNoValuedGain || !slices.Equal(rows, []*Step{close, essence, known}) || close.Standing != Unvalued {
		t.Errorf("verdict %d, order %q, Divine Orb under %v; want V8, the Divine Orb (too close to call), the essence, the Exalted Orb",
			v.ID, []string{Title(rows[0], ""), Title(rows[1], ""), Title(rows[2], "")}, close.Standing)
	}
	// Without the loss before cost, a row whose price is unknown is "could not be valued": V8.
	gainsBefore := step(beforeCost(0.4, 0.35))
	if _, v := verdictOf([]*Step{known, gainsBefore}); v.ID != VNoValuedGain {
		t.Errorf("with a price unknown that gains before its cost: verdict %d, want V8", v.ID)
	}
}

// The panel for those steps (B.1, B.2, M2, M6 and the neutral rough gain).
func TestRenderRound5(t *testing.T) {
	now := Valuation{Divine: 0.35, Confidence: Medium}
	essence := valued(KindEssence, "Perfect Essence of the Mind", "", 0, Loses)
	beforeCost(0.3, 0.35)(essence)
	essence.Uses, essence.Count, essence.Mods, essence.Behind = []Use{{Name: "Perfect Essence of the Mind"}}, 3, 1, 1
	divine := valued(KindDivine, "Divine Orb", "", 0, Unvalued)
	sampled(0.2, 0.13)(divine)
	divine.Guarded, divine.Cost, divine.EV, divine.Count = -0.05, 0.01, 0.56, DivineSamples
	rough := valued(KindChaos, "Chaos Orb", "", 0.05, Gains)
	rough.Cost, rough.EV, rough.Guarded = 0.01, 0.41, -0.01
	share := valued(KindAnnul, "Orb of Annulment", "", 0.05, Unvalued)
	share.Cost, share.EV, share.Guarded, share.Unvalued = 0.02, 0.42, -0.01, 0.34
	bone := &Step{Kind: KindDesecrate, Engine: htc.Step{Name: "Preserved Collarbone"}, Why: Valued, Odds: OddsOffers, CostKnown: true,
		Cost: 0.1, Standing: Unvalued}
	a := &Advice{Final: true, Verdict: Verdict{ID: VNoneValued}, Patch: "1.0.0", Now: now,
		Steps: []*Step{rough, divine, share, bone, essence}}
	lines := Render(a, money)
	for _, tc := range []struct {
		title, heading, right string
		gain                  int
		line13                bool
	}{
		{"Chaos Orb", "Profitable on average", "+0.05 div, rough", 0, true},
		{"Orb of Annulment", "Could not be valued", "34% not valued", 0, false},
		{"Perfect Essence of the Mind", "Loses on average", "−0.05 div before cost", -1, false},
		{"Divine Orb", "Could not be valued", "too close to call", 0, false},
	} {
		row, heading := rowLine(t, lines, tc.title)
		if heading != tc.heading || row.Right != tc.right || row.Gain != tc.gain {
			t.Errorf("%s: %q (tone %d) under %q, want %q (tone %d) under %q", tc.title, row.Right, row.Gain, heading, tc.right, tc.gain, tc.heading)
		}
		if has := slices.Contains(row.Details, wantRoughLine); has != tc.line13 {
			t.Errorf("%s: line 13 %v, want %v; details %q", tc.title, has, tc.line13, row.Details)
		}
	}
	// The loss before cost keeps its cost lines.
	row, _ := rowLine(t, lines, "Perfect Essence of the Mind")
	for _, want := range []string{"Cost\tprice unknown", "Chance it ends worth more\t0%", costNotKnown} {
		if !slices.ContainsFunc(row.Details, func(d string) bool { return strings.HasPrefix(d, want) }) {
			t.Errorf("essence details %q lack %q", row.Details, want)
		}
	}
	// B.2: a bone whose bound is 0.
	row, _ = rowLine(t, lines, "Preserved Collarbone")
	if !slices.Contains(row.Details, noOffer) || slices.ContainsFunc(row.Details, func(d string) bool { return strings.Contains(d, "0% of bones") }) {
		t.Errorf("bone details %q, want %q and no 0%% bound", row.Details, noOffer)
	}
	bone.AtLeast, bone.Offers = 0.15, []Offer{{Text: "+(31–35)% to Fire Resistance", AtLeast: 0.15}}
	row, _ = rowLine(t, Render(a, money), "Preserved Collarbone")
	if !slices.Contains(row.Details, "At least one offer makes a profit\tat least 15% of bones") || slices.Contains(row.Details, noOffer) {
		t.Errorf("bone details with a bound %q", row.Details)
	}
	// The sampling error in --debug.
	if d := debugText(t, a); !strings.Contains(d, "Divine Orb: net +0.2 div ±0.13 div,") {
		t.Errorf("--debug lacks the Divine Orb's error:\n%s", d)
	}
	// A sampling error too small for the panel's money (which turns it round) reads in divine.
	r := renderer{a: a, money: func(v float64, sig int) string {
		if v < 0.01 {
			return "350 per ex"
		}
		return money(v, sig)
	}}
	if got := r.plusMinus(0.0000146); got != "±0.000015 div" {
		t.Errorf("plusMinus(0.0000146) = %q", got)
	}
	if got := r.plusMinus(0.13); got != "±0.13 div" {
		t.Errorf("plusMinus(0.13) = %q", got)
	}
	// No low-confidence note on the V14 panel.
	v14 := &Advice{Final: true, Verdict: Verdict{ID: VNoPrice}, Patch: "1.0.0",
		Steps: []*Step{{Kind: KindExalt, Engine: htc.Step{Name: "Exalted Orb"}, Why: NoPrice, Odds: OddsExact, Count: 3, Mods: 3}}}
	if lines := Render(v14, money); anyText(lines, wantPriceNote) || anyText(lines, "This item's price") {
		t.Errorf("V14 panel with the low-confidence note:\n%s", visible(lines))
	}
}

// In EV_low an outcome that cannot be valued counts at min(the lowest Low of the valued
// outcomes, V0).
func TestGuardedStandIn(t *testing.T) {
	h := &parser.Item{}
	v := &variant{kind: KindExalt, odds: OddsExact, costKnown: true, cost: 0.01,
		outs: []prepared{{p: 0.5, hyp: h, key: "a"}, {p: 0.4, hyp: h, key: "b"}, {p: 0.1, hyp: h, key: "c"}}}
	vals := []Valuation{{Divine: 2, Low: 0.5, High: 4, Confidence: Medium}, {Divine: 1, Low: 0.9, High: 1.1, Confidence: Medium},
		{Unpriced: NoTradeStat}}
	s := evaluate(v, vals, Valuation{Divine: 1, Low: 1, High: 1, Confidence: Medium}, false)
	evLow := 0.5*0.5 + 0.4*0.9 + 0.1*0.5
	if want := PriceGuard*(evLow-1) - 0.01; math.Abs(s.Guarded-want) > 1e-12 {
		t.Errorf("guarded %v, want %v (the stand-in at the lowest Low, 0.5)", s.Guarded, want)
	}
	if want := 0.5*2 + 0.4*1 + 0.1*1 - 1; math.Abs(s.Gain-want) > 1e-12 {
		t.Errorf("gain %v, want %v (the stand-in at the lowest value, 1, in EV)", s.Gain, want)
	}
}

// A Divine Orb's sampling error is the standard error of its sampled mean.
func TestDivineSE(t *testing.T) {
	h := &parser.Item{}
	v := &variant{kind: KindDivine, odds: OddsExact, costKnown: true, cost: 1}
	var vals []Valuation
	for i := range 4 {
		v.outs = append(v.outs, prepared{p: 0.25, hyp: h, key: string(rune('a' + i))})
		vals = append(vals, Valuation{Divine: float64(2 * (i % 2)), Low: float64(2 * (i % 2)), Confidence: Medium})
	}
	s := evaluate(v, vals, Valuation{Divine: 1, Low: 1, High: 1, Confidence: Medium}, false)
	// values 0, 2, 0, 2: mean 1, sample variance 4/3, SE sqrt(4/3 / 4)
	if want := math.Sqrt(1.0 / 3); math.Abs(s.SE-want) > 1e-12 {
		t.Errorf("SE %v, want %v", s.SE, want)
	}
	x := &variant{kind: KindExalt, odds: OddsExact, costKnown: true, cost: 1, outs: v.outs}
	if s := evaluate(x, vals, Valuation{Divine: 1, Low: 1, High: 1, Confidence: Medium}, false); s.SE != 0 {
		t.Errorf("an exact step with SE %v", s.SE)
	}
}

// A cost is known only when it is reported, finite and above 0.
func TestAdviseCostKnown(t *testing.T) {
	if testing.Short() {
		t.Skip("several full advices; slow under -race")
	}
	p := item(t, "ring_dire_nail.txt")
	for _, c := range []float64{0, -0.5, math.NaN(), math.Inf(1)} {
		costs := maps.Clone(direCosts)
		costs["Exalted Orb"] = c
		a := advise(t, Inputs{Item: p, Value: &fake{value: fire(0.35, 0.95), costs: costs}})
		s := stepOf(a, KindExalt, "", "")
		if s == nil || s.CostKnown || len(s.Uses) != 1 || s.Uses[0].Known || s.Uses[0].Each != 0 {
			t.Errorf("Exalted Orb at %v: %+v; want its price unknown", c, s)
		}
		if a.Verdict.ID == VBest && first(t, a) == s {
			t.Errorf("Exalted Orb at %v is the verdict", c)
		}
	}
}

// B.1 at Advise level: on the Dire Nail every outcome loses; the Chaos Orb, whose price is unknown, is a
// loss before its cost under Loses, not a row that could not be valued.
func TestAdviseLossBeforeCost(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	self := memoKey(p)
	val := func(it *parser.Item) Valuation {
		if memoKey(it) == self {
			return Valuation{Divine: 0.35, Low: 0.35, High: 0.35, Confidence: Medium, Listings: 10}
		}
		return Valuation{Divine: 0.2, Low: 0.1, High: 0.3, Confidence: Medium, Listings: 10}
	}
	a := advise(t, Inputs{Item: p, Value: &fake{value: val, costs: direCosts}})
	r := rowOf(a, KindChaos)
	if r == nil || r.CostKnown || r.Standing != Loses {
		t.Fatalf("Chaos Orb row %+v: want its price unknown and the row under Loses", r)
	}
	row, heading := rowLine(t, Render(a, money), Title(r, a.Class))
	if heading != "Loses on average" || row.Right != "−0.15 div before cost" || row.Gain != -1 {
		t.Errorf("%q (tone %d) under %q", row.Right, row.Gain, heading)
	}
}

// The m1 rule at Advise level: a usable loss behind a row that has no usable net counts for the
// verdict (V8, not V9). On the Dire Nail the plain Exalted Orb gains most but leaves too many
// outcomes unvalued (any added suffix but Fire Resistance); Omen of Sinistral Exaltation adds a
// prefix only, is valued, and loses by its cost. Every other row has no usable net.
func TestAdviseHiddenUsableVariant(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	had := map[string]bool{}
	for _, m := range p.Mods {
		had[m.Text] = true
	}
	val := func(it *parser.Item) Valuation {
		gain := Valuation{Divine: 0.4, Low: 0.4, High: 0.4, Confidence: Medium, Listings: 10}
		if memoKey(it) == memoKey(p) {
			gain.Divine, gain.Low, gain.High = 0.35, 0.35, 0.35
			return gain
		}
		for _, m := range it.Mods {
			switch {
			case had[m.Text] || m.Affix != parser.AffixSuffix:
			case strings.HasSuffix(m.Text, "to Fire Resistance"):
				gain.Divine, gain.Low, gain.High = 3, 3, 3
			default:
				return Valuation{Unpriced: NoTradeStat}
			}
		}
		return gain
	}
	costs := map[string]float64{"Exalted Orb": 0.01, "Omen of Dextral Exaltation": 5, "Omen of Sinistral Exaltation": 5}
	a := advise(t, Inputs{Item: p, Value: &fake{value: val, costs: costs}})
	r := rowOf(a, KindExalt)
	if r == nil || r.Standing != Unvalued || !slices.ContainsFunc(r.Variants, func(v *Step) bool { return v.Standing == Loses }) {
		t.Fatalf("Exalted Orb row %+v: the case needs a row without a usable net and a usable loss behind it", r)
	}
	for _, row := range a.Steps {
		for _, v := range append([]*Step{row}, row.Variants...) {
			if v.Standing == Gains || v.Standing == Best || v != r && v.Standing == Loses && !slices.Contains(r.Variants, v) {
				t.Fatalf("%s is under %v: the case needs the hidden variant the only usable step", Title(v, ""), v.Standing)
			}
		}
	}
	if a.Verdict.ID != VNoValuedGain {
		t.Errorf("verdict %+v, want V8", a.Verdict)
	}
}
