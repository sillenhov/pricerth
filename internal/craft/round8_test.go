package craft

import (
	"context"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// m-5 and m-7: the odds of a step's measured share, on a hand-built distribution (no engine). A share
// within 1e-9 of RoughShare is exact; anything above it, NaN included, is rough; a draw that is not
// exclusive is rough whatever its share.
func TestRoughShareBoundary(t *testing.T) {
	for _, c := range []struct {
		share     float64
		exclusive bool
		want      Odds
	}{
		{0, true, OddsExact},
		{0.19999999999999996, true, OddsExact},
		{0.2, true, OddsExact},
		{0.20000000000000004, true, OddsExact},
		{0.20000000000000007, true, OddsExact},
		{0.2 + 0.9e-9, true, OddsExact},
		{0.2001, true, OddsRough},
		{math.NaN(), true, OddsRough},
		{math.Inf(1), true, OddsRough},
		{0.1, false, OddsRough},
		{0.34, true, OddsRough},
	} {
		v := &variant{kind: KindExalt}
		prepare(v, &htc.Distribution{Exclusive: c.exclusive, AssumedShare: c.share}, &parser.Item{}, &htc.Item{}, nil, rollCache{})
		if v.odds != c.want {
			t.Errorf("share %v (exclusive %v): odds %s, want %s", c.share, c.exclusive, v.odds, c.want)
		}
	}
}

// The widening line on an engine-free advisor. It shows when the pool is thin and the Valuer can
// send a search; not when it cannot, nor on a wide pool (whose Valuer is not asked). Widen is
// called every time (it sends nothing when it cannot).
func TestWidenChecked(t *testing.T) {
	for _, c := range []struct {
		name  string
		model ValueModel
		can   bool
		line  bool
		asked int
	}{
		{"thin pool, nothing can be sent", thinModel, false, false, 1},
		{"thin pool, a search can be sent", thinModel, true, true, 1},
		{"wide pool", wideModel, true, false, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{}
			asked := 0
			var statuses []string
			ad := &advisor{ctx: context.Background(), in: Inputs{Widen: true,
				Value:  canWiden{modelled{f, func() ValueModel { return c.model }}, c.can, &asked},
				Report: func(s string, _ *Advice) { statuses = append(statuses, s) }}}
			if err := ad.widen(); err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(statuses, statusWidening); got != c.line || asked != c.asked || f.widened != 1 {
				t.Errorf("statuses %q, CanWiden asked %d times, %d Widen calls: line %v; want %v, asked %d, one call",
					statuses, asked, f.widened, got, c.line, c.asked)
			}
		})
	}
}

// A desecration whose price is not known prints the "price unknown" form in --debug, as every
// other variant does; no --debug line says "makes a profit" where no cost was subtracted.
func TestDebugBonePriceUnknown(t *testing.T) {
	known := &Step{Kind: KindDesecrate, Engine: htc.Step{Currency: "desecrate", Strength: "preserved", Variant: "jawbone",
		Name: "Preserved Jawbone"}, Why: Valued, Odds: OddsOffers, Confidence: High, CostKnown: true, Cost: 0.2, AtLeast: 0.4}
	unknown := *known
	unknown.Engine.Name, unknown.Engine.Variant = "Preserved Rib", "rib"
	unknown.CostKnown, unknown.Cost, unknown.AtLeast = false, 0, 1
	a := &Advice{Final: true, Verdict: Verdict{ID: VNoValuedGain}, Steps: []*Step{known, &unknown},
		Now: Valuation{Divine: 1, Confidence: Medium}, Patch: "1.0.0"}
	d := debugOf(t, a)
	for _, want := range []string{
		"\nPreserved Jawbone: an offer makes a profit in at least 40% of bones, offers, high\n",
		"\nPreserved Rib: net not known (price unknown), offers, high\n",
	} {
		if !strings.Contains(d, want) {
			t.Errorf("--debug lacks %q:\n%s", want, d)
		}
	}
	if strings.Count(d, "makes a profit") != 1 {
		t.Errorf("only the bone whose price is known may say \"makes a profit\":\n%s", d)
	}
}

// debugOf is Debug's text for a.
func debugOf(t *testing.T, a *Advice) string {
	t.Helper()
	var b strings.Builder
	if err := Debug(&b, a, money); err != nil {
		t.Fatal(err)
	}
	return "\n" + b.String()
}

// A best step, a Divine Orb too close to call and a loss. The verdict is the best step (V6); the
// property's V8 check does not apply to it.
func TestVerdictPropertyBestWithClose(t *testing.T) {
	best := &Step{Kind: KindExalt, Engine: htc.Step{Name: "Exalted Orb"}, Why: Valued, Odds: OddsExact, CostKnown: true,
		Cost: 0.1, v0: 1, EV: 1.6, Gain: 0.6, Net: 0.5, Guarded: 0.2}
	close := &Step{Kind: KindDivine, Why: Valued, Odds: OddsExact, CostKnown: true, Cost: 1, v0: 1, EV: 2.2, Gain: 1.2,
		Net: 0.2, Guarded: 0.1, SE: 0.13}
	loss := &Step{Kind: KindChaos, Engine: htc.Step{Name: "Chaos Orb"}, Why: Valued, Odds: OddsExact, CostKnown: true,
		Cost: 0.1, v0: 1, EV: 0.9, Gain: -0.1, Net: -0.2, Guarded: -0.3}
	rows := []*Step{best, close, loss}
	for _, s := range rows {
		s.Standing = standing(s)
	}
	v, closeRows, others, losses := checkVerdictPanel(t, "the review's shape", rows)
	if v.ID != VBest || closeRows != 1 || others != 0 || losses != 1 {
		t.Errorf("verdict %d, %d too close, %d others, %d losses; want V6, 1, 0, 1", v.ID, closeRows, others, losses)
	}
}

// The parser's "— N% Increased" rule, copied here (increase): on the reader's Gloom Lash, every marked
// modifier's printed values and ranges map to its effective ones.
func TestIncreaseMatchesParser(t *testing.T) {
	p := gloomLash(t)
	marked := 0
	for _, m := range p.Mods {
		if m.Increased == 0 {
			if m.PrintedValues != nil || m.PrintedRanges != nil {
				t.Errorf("%q: printed numbers without the marker", m.Text)
			}
			continue
		}
		marked++
		if len(m.PrintedValues) != len(m.Values) || len(m.PrintedRanges) != len(m.Ranges) {
			t.Fatalf("%q: printed %v %v, effective %v %v", m.Text, m.PrintedValues, m.PrintedRanges, m.Values, m.Ranges)
		}
		for j, v := range m.PrintedValues {
			dec := printedDecimal(m, j)
			if got := increase(v, m.Increased, dec); got != m.Values[j] {
				t.Errorf("%q: value %v +%d%% = %v, the parser's %v", m.Text, v, m.Increased, got, m.Values[j])
			}
			if j >= len(m.PrintedRanges) {
				continue
			}
			r := m.PrintedRanges[j]
			if got := (parser.Range{Min: increase(r.Min, m.Increased, dec), Max: increase(r.Max, m.Increased, dec)}); got != m.Ranges[j] {
				t.Errorf("%q: range %v +%d%% = %v, the parser's %v", m.Text, r, m.Increased, got, m.Ranges[j])
			}
		}
	}
	if marked != 3 {
		t.Errorf("%d marked modifiers, want the Gloom Lash's 3", marked)
	}
	// Two decimals for a number written with decimals, toward zero, and the parser's epsilon.
	for _, c := range []struct {
		v    float64
		n    int
		dec  bool
		want float64
	}{
		{33, 22, false, 40}, {35, 22, false, 42}, {31, 22, false, 37}, {50, 20, false, 60},
		{1.5, 22, true, 1.83}, {-10, 22, false, -12}, {2.5, 20, true, 3},
	} {
		if got := increase(c.v, c.n, c.dec); got != c.want {
			t.Errorf("increase(%v, %d, %v) = %v, want %v", c.v, c.n, c.dec, got, c.want)
		}
	}
}

// The marker under a Divine Orb: a marked modifier's printed value is drawn in its printed range, and
// its effective value and text follow from it by the parser's rule; an unmarked one rerolls in its
// range as before.
func TestRerollIncreased(t *testing.T) {
	p := gloomLash(t)
	rng := rand.New(rand.NewPCG(3, 5))
	seen := map[string]map[float64]bool{}
	for range 600 {
		h, ok := reroll(p, rng)
		if !ok {
			t.Fatal("the Gloom Lash's reroll is not known")
		}
		for i, m := range h.Mods {
			was := p.Mods[i]
			if m.Increased != was.Increased || m.Increased > 0 && (len(m.PrintedValues) != len(m.Values)) {
				t.Fatalf("%q: marker %d, printed %v", m.Text, m.Increased, m.PrintedValues)
			}
			if m.Increased == 0 {
				if m.PrintedValues != nil {
					t.Fatalf("%q: printed values %v without the marker", m.Text, m.PrintedValues)
				}
				for j, r := range m.Ranges {
					if r != (parser.Range{}) && (m.Values[j] < r.Min || m.Values[j] > r.Max) {
						t.Fatalf("%q: %v outside %v", m.Text, m.Values[j], r)
					}
				}
				continue
			}
			pv, r := m.PrintedValues[0], m.PrintedRanges[0]
			if pv < r.Min || pv > r.Max || pv != math.Trunc(pv) {
				t.Fatalf("%q: printed %v outside %v or not whole", m.Text, pv, r)
			}
			if want := increase(pv, m.Increased, false); m.Values[0] != want {
				t.Fatalf("%q: value %v, printed %v +%d%% is %v", m.Text, m.Values[0], pv, m.Increased, want)
			}
			if want := "+" + num(m.Values[0]) + strings.TrimLeft(was.Text, "+0123456789"); m.Text != want {
				t.Fatalf("text %q, want %q", m.Text, want)
			}
			if !slices.Equal(m.Ranges, was.Ranges) || !slices.Equal(m.PrintedRanges, was.PrintedRanges) {
				t.Fatalf("%q: ranges %v %v changed", m.Text, m.Ranges, m.PrintedRanges)
			}
			if seen[was.Text] == nil {
				seen[was.Text] = map[float64]bool{}
			}
			seen[was.Text][pv] = true
		}
		if p.Mods[len(p.Mods)-3].PrintedValues[0] != 33 || p.Mods[len(p.Mods)-3].Values[0] != 40 {
			t.Fatal("the reroll changed the checked item")
		}
	}
	// Every printed roll comes up: 31 to 35 for the Lightning Resistance (37, 39, 40, 41 or 42 after 22%).
	for text, vs := range seen {
		var printed *parser.Mod
		for i := range p.Mods {
			if p.Mods[i].Text == text {
				printed = &p.Mods[i]
			}
		}
		r := printed.PrintedRanges[0]
		if len(vs) != int(r.Max-r.Min)+1 {
			t.Errorf("%q: printed rolls %v, want every one of %v", text, vs, r)
		}
	}
	if len(seen) != 3 {
		t.Errorf("%d marked modifiers rerolled, want 3", len(seen))
	}
}

// Under the marker, a number printed without a range (a constant of the wording) is neither
// drawn nor increased; the ranged one is drawn in its printed range and increased.
func TestRerollIncreasedConstant(t *testing.T) {
	p := parse(t, `Item Class: Sceptres
Rarity: Rare
Glory Stem
Rattling Sceptre
--------
Item Level: 81
--------
{ Prefix Modifier "Glorious" (Tier: 1) — 20% Increased }
25(20-30)% chance for Skills to retain 40% of Glory on use
`)
	if len(p.Mods) != 1 || p.Mods[0].Increased != 20 || len(p.Mods[0].PrintedValues) != 2 {
		t.Fatalf("mods %+v: want the one marked line with two printed numbers", p.Mods)
	}
	rng := rand.New(rand.NewPCG(9, 4))
	seen := map[float64]bool{}
	for range 400 {
		h, ok := reroll(p, rng)
		if !ok {
			t.Fatal("the reroll's text is not known")
		}
		m := h.Mods[0]
		pv, v := m.PrintedValues, m.Values
		if pv[0] < 20 || pv[0] > 30 || pv[0] != math.Trunc(pv[0]) || v[0] != increase(pv[0], 20, false) || v[0] < 24 || v[0] > 36 {
			t.Fatalf("printed %v, values %v: want a whole 20–30 increased by 20%% (24–36)", pv, v)
		}
		if pv[1] != 40 || v[1] != 40 {
			t.Fatalf("printed %v, values %v: the constant 40 must stay 40", pv, v)
		}
		if want := num(v[0]) + "% chance for Skills to retain 40% of Glory on use"; m.Text != want {
			t.Fatalf("text %q, want %q", m.Text, want)
		}
		seen[pv[0]] = true
	}
	if len(seen) != 11 {
		t.Errorf("printed rolls %v, want every one of 20–30", seen)
	}
}

// gloomLash is the reader's third-party copy with three modifiers under "— 22% Increased".
func gloomLash(t *testing.T) *parser.Item {
	t.Helper()
	raw, err := os.ReadFile("../parser/testdata/clipboard/thirdparty/sidekick_Gloom_Lash_30154a14.txt")
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, string(raw))
}

// A number printed without a range is a constant of the wording; the parser trims trailing ones
// from Ranges. (a) An unmarked line with one is rerolled in its ranged number and keeps the
// constant, and the Divine Orb step is evaluated; (c) a line with no range at all is not
// rerolled and does not block the step.
func TestDivineUnrangedConstant(t *testing.T) {
	p := parse(t, `Item Class: Sceptres
Rarity: Rare
Glory Stem
Rattling Sceptre
--------
Item Level: 81
--------
{ Implicit Modifier }
20% of Flask Recovery applied Instantly
--------
{ Prefix Modifier "Glorious" (Tier: 1) }
25(20-30)% chance for Skills to retain 40% of Glory on use
{ Suffix Modifier "of the Furnace" (Tier: 4) — Elemental, Fire, Resistance }
+29(26-30)% to Fire Resistance
`)
	glory, flask := -1, -1
	for i, m := range p.Mods {
		switch {
		case strings.Contains(m.Text, "Glory"):
			glory = i
		case strings.Contains(m.Text, "Flask"):
			flask = i
		}
	}
	if glory < 0 || flask < 0 || p.Mods[glory].Increased != 0 || len(p.Mods[glory].Values) != 2 || len(p.Mods[glory].Ranges) != 1 ||
		len(p.Mods[flask].Ranges) != 0 || rerolled(p.Mods[flask]) {
		t.Fatalf("mods %+v: want an unmarked Glory line with one range for two numbers, and a Flask line without a range", p.Mods)
	}
	v := divine(p, &htc.Item{})
	if v == nil {
		t.Fatal("no Divine Orb step")
	}
	prepareDivine(v, p)
	if v.why != Valued || len(v.outs) != DivineSamples {
		t.Fatalf("Divine Orb: %v, %d outcomes; want it evaluated over %d rerolls", v.why, len(v.outs), DivineSamples)
	}
	seen := map[float64]bool{}
	for _, o := range v.outs {
		m := o.hyp.Mods[glory]
		if m.Values[0] < 20 || m.Values[0] > 30 || m.Values[1] != 40 || m.Text != num(m.Values[0])+"% chance for Skills to retain 40% of Glory on use" {
			t.Fatalf("rerolled %q, values %v: want 20–30 and the 40 kept", m.Text, m.Values)
		}
		if f := o.hyp.Mods[flask]; f.Text != p.Mods[flask].Text {
			t.Fatalf("the line without a range changed: %q", f.Text)
		}
		seen[m.Values[0]] = true
	}
	if len(seen) < 2 {
		t.Errorf("first numbers %v: want the reroll to vary them", seen)
	}
}

// A modifier with more ranges than values, or whose text has another number count, still makes
// the reroll's text unknown.
func TestRerollRefusesMismatch(t *testing.T) {
	for _, m := range []parser.Mod{
		{Text: "+5 to Strength", Type: parser.ModExplicit, Values: []float64{5}, Ranges: []parser.Range{{Min: 1, Max: 5}, {Min: 2, Max: 3}}},
		{Text: "+5 to 7 Strength", Type: parser.ModExplicit, Values: []float64{5}, Ranges: []parser.Range{{Min: 1, Max: 5}}},
		{Text: "+5 to Strength", Type: parser.ModExplicit, Values: []float64{5}, Ranges: []parser.Range{{Min: 1, Max: 5}, {Min: 2, Max: 3}},
			Increased: 20, PrintedValues: []float64{4}, PrintedRanges: []parser.Range{{Min: 1, Max: 4}, {Min: 2, Max: 3}}},
	} {
		if h, ok := reroll(&parser.Item{Mods: []parser.Mod{m}}, rand.New(rand.NewPCG(1, 2))); ok {
			t.Errorf("%q, values %v, ranges %v: rerolled to %+v, want the text not known", m.Text, m.Values, m.Ranges, h.Mods)
		}
	}
}
