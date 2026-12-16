package craft

import (
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

// ---- grouping and verdict by the numbers (spec Revision 6) ---------------------------------

const (
	wantPriceNote = "This item's price is a low-confidence estimate; profits and losses scale with it."
	wantRoughLine = "Rough estimate: the profit does not hold if buyers pay half as much for each modifier as estimated."
)

// fireAt values the Dire Nail at 0.35 and any item with an explicit Fire Resistance modifier at divine
// (Low low), every value at confidence c.
func fireAt(divine, low float64, c Confidence) func(*parser.Item) Valuation {
	return func(it *parser.Item) Valuation {
		for _, m := range it.Mods {
			if explicit(m) && strings.HasSuffix(m.Text, "to Fire Resistance") {
				return Valuation{Divine: divine, Low: low, High: divine * 2, Confidence: c, Listings: 10}
			}
		}
		return Valuation{Divine: 0.35, Low: 0.35, High: 0.35, Confidence: c, Listings: 10}
	}
}

// rowLine is the panel line of the row titled title and the heading above it.
func rowLine(t *testing.T, lines []Line, title string) (Line, string) {
	t.Helper()
	heading := ""
	for _, l := range lines {
		if l.Kind == LineHeading {
			heading = l.Text
		}
		if l.Kind == LineStep && l.Text == title {
			return l, heading
		}
	}
	t.Fatalf("no row %q in\n%s", title, visible(lines))
	return Line{}, ""
}

// anyText reports whether some line or detail of lines starts with prefix.
func anyText(lines []Line, prefix string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l.Text, prefix) || slices.ContainsFunc(l.Details, func(d string) bool { return strings.HasPrefix(d, prefix) }) {
			return true
		}
	}
	return false
}

// A step whose net and guarded net are above 0 is the best next step on an item priced at low
// confidence: confidence is no condition of the verdict any more (Revision 6 rule 2). The panel says
// once that the item's price is a low-confidence estimate, and has no rough-estimate line about it.
func TestAdviseBestOnLowConfidenceItem(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	a := advise(t, Inputs{Item: p, Value: &fake{value: fireAt(1.3, 1.3, Low), costs: guardCosts}})
	s := stepOf(a, KindExalt, "", "")
	if a.Now.Confidence != Low || s == nil || display(s.Net) <= 0 || display(s.Guarded) <= 0 {
		t.Fatalf("V0 %+v, Exalted Orb %+v: the case needs a low V0 and a step that gains at Low too", a.Now, s)
	}
	if a.Verdict.ID != VBest || first(t, a) != s || s.Standing != Best {
		t.Errorf("verdict %+v, first %q; want Best next step: Exalted Orb", a.Verdict, Title(first(t, a), ""))
	}
	lines := Render(a, money)
	notes := []string{}
	for _, l := range lines {
		if l.Kind == LineNote {
			notes = append(notes, l.Text)
		}
	}
	if len(notes) != 3 || notes[0] != wantPriceNote {
		t.Errorf("notes %q, want the low-confidence note before the two notes", notes)
	}
	if anyText(lines, "Rough estimate: the price of the item") || anyText(lines, wantRoughLine) {
		t.Errorf("a rough-estimate line:\n%s", visible(lines))
	}
}

// A step with net > 0 whose guarded net is not above 0 is a rough gain: under "Gains on average,
// after cost" (no verdict step) with "{+net}, rough" in the neutral tone, line 13 in its
// details, and V9 when it is the only gain.
func TestAdviseRoughGain(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	a := advise(t, Inputs{Item: p, Value: &fake{value: fireAt(1.3, 0.45, Medium), costs: guardCosts}})
	s := stepOf(a, KindExalt, "", "")
	if s == nil || display(s.Net) <= 0 || display(s.Guarded) > 0 {
		t.Fatalf("Exalted Orb %+v: the case needs net > 0 and guarded net ≤ 0", s)
	}
	gains := 0
	for _, r := range a.Steps {
		if r.Standing == Gains || r.Standing == Best {
			gains++
		}
	}
	if a.Verdict.ID != VNoneValued || s.Standing != Gains || gains != 1 {
		t.Errorf("verdict %+v, standing %v, %d gains; want V9 with the orb the only gain", a.Verdict, s.Standing, gains)
	}
	lines := Render(a, money)
	row, heading := rowLine(t, lines, "Exalted Orb")
	want := "+" + money(s.Net, 2) + ", rough"
	if heading != "Profitable on average" || row.Right != want || row.Gain != 0 || !slices.Contains(row.Details, wantRoughLine) {
		t.Errorf("under %q: %q (gain %d), details %q; want %q under Profitable on average, with line 13",
			heading, row.Right, row.Gain, row.Details, want)
	}
	if anyText(lines, wantPriceNote) {
		t.Errorf("the low-confidence note on a medium item:\n%s", visible(lines))
	}
}

// PriceGuard: the guarded net is 0.5 × (EV_low − V0) − C. With EV_low − V0 = 0.3 div a cost of 0.2 div
// fails it (0.15 − 0.2 < 0) although the net is 0.4; a cost of 0.1 div passes (0.15 − 0.1 > 0).
func TestAdvisePriceGuard(t *testing.T) {
	if PriceGuard != 0.5 {
		t.Errorf("PriceGuard %v, want 0.5", PriceGuard)
	}
	p := item(t, "ring_dire_nail.txt")
	const pFire = 0.051787 // the plain Exalted Orb's chance of Fire Resistance on the Dire Nail (probed)
	for _, tc := range []struct {
		cost    float64
		verdict VerdictID
	}{{0.2, VNoneValued}, {0.1, VBest}} {
		costs := maps.Clone(guardCosts)
		costs["Exalted Orb"] = tc.cost
		a := advise(t, Inputs{Item: p, Value: &fake{value: fireAt(0.35+0.6/pFire, 0.35+0.3/pFire, High), costs: costs}})
		s := stepOf(a, KindExalt, "", "")
		evLow := 0.0
		for _, o := range s.Outcomes {
			evLow += o.P * o.Value.Low
		}
		if math.Abs(evLow-0.35-0.3) > 1e-4 || math.Abs(s.Net-(0.6-tc.cost)) > 1e-4 {
			t.Fatalf("cost %v: EV_low − V0 %v, net %v; the case needs 0.3 and %v", tc.cost, evLow-0.35, s.Net, 0.6-tc.cost)
		}
		if want := PriceGuard*(evLow-0.35) - tc.cost; math.Abs(s.Guarded-want) > 1e-9 {
			t.Errorf("cost %v: guarded %v, want %v", tc.cost, s.Guarded, want)
		}
		if a.Verdict.ID != tc.verdict || (tc.verdict == VBest) != (s.Standing == Best) {
			t.Errorf("cost %v: verdict %+v, standing %v; want %v", tc.cost, a.Verdict, s.Standing, tc.verdict)
		}
	}
}

// standing places a step by what is known about it (Revision 6 rule 3), whatever its confidence.
func TestStandingByNumbers(t *testing.T) {
	base := func() *Step {
		return &Step{Kind: KindExalt, Why: Valued, Odds: OddsExact, CostKnown: true, Cost: 0.01, EV: 1, Net: 0.1, Guarded: 0.05,
			Confidence: Low}
	}
	for _, tc := range []struct {
		name string
		edit func(*Step)
		want Standing
	}{
		{"gains at low confidence", func(*Step) {}, Gains},
		{"rough gain", func(s *Step) { s.Guarded = -0.01 }, Gains},
		{"loses at low confidence", func(s *Step) { s.Net, s.Guarded = -0.1, -0.2 }, Loses},
		{"zero", func(s *Step) { s.Net, s.Guarded = 0, -0.01 }, Loses},
		{"U 34%", func(s *Step) { s.Unvalued = 0.34 }, Unvalued},
		{"U 34% losing", func(s *Step) { s.Unvalued, s.Net = 0.34, -0.1 }, Unvalued},
		{"U 10% exactly", func(s *Step) { s.Unvalued = 0.10 }, Gains},
		{"price unknown", func(s *Step) { s.CostKnown = false }, Unvalued},
		{"rough odds", func(s *Step) { s.Odds = OddsRough }, Unvalued},
		{"not valued", func(s *Step) { s.Why = NoTradeStat }, Unvalued},
		{"R13 gains", func(s *Step) { s.Kind, s.Unconfirmed = KindDivine, true }, Unvalued},
		{"R13 loses", func(s *Step) { s.Kind, s.Unconfirmed, s.Net = KindDivine, true, -0.3 }, Loses},
	} {
		s := base()
		tc.edit(s)
		if got := standing(s); got != tc.want {
			t.Errorf("%s: standing %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The verdicts of Revision 6 rule 4.
func TestVerdictByNumbers(t *testing.T) {
	step := func(net, guarded float64, edit func(*Step)) *Step {
		s := &Step{Kind: KindExalt, Why: Valued, Odds: OddsExact, CostKnown: true, Cost: 0.01, EV: 1, Net: net, Guarded: guarded,
			Confidence: Low}
		if edit != nil {
			edit(s)
		}
		s.Standing = standing(s)
		return s
	}
	unknown := func(s *Step) { s.CostKnown = false }
	for _, tc := range []struct {
		name string
		rows []*Step
		want VerdictID
	}{
		{"a qualifying gain", []*Step{step(-0.1, -0.2, nil), step(0.1, 0.02, nil)}, VBest},
		{"only losses", []*Step{step(-0.1, -0.2, nil), step(-0.3, -0.4, nil)}, VNoGain},
		{"losses and a price unknown", []*Step{step(-0.1, -0.2, nil), step(0.3, 0.2, unknown)}, VNoValuedGain},
		{"a rough gain", []*Step{step(-0.1, -0.2, nil), step(0.1, -0.01, nil)}, VNoneValued},
		{"no usable net", []*Step{step(0.3, 0.2, unknown), step(-0.1, -0.2, func(s *Step) { s.Odds = OddsRough })}, VNoneValued},
		{"a rough gain behind a shown loss", []*Step{step(-0.1, -0.2, func(s *Step) {
			s.Variants = []*Step{step(0.1, -0.01, nil)}
		})}, VNoneValued},
	} {
		_, v := verdictOf(tc.rows)
		if v.ID != tc.want {
			t.Errorf("%s: verdict %d, want %d", tc.name, v.ID, tc.want)
		}
	}
}

// The right texts and headings of Revision 6 rule 3, and line 13 and the low-confidence note (rule 5).
func TestRenderByNumbers(t *testing.T) {
	gain := valued(KindExalt, "Exalted Orb", "", 0.1, Gains)
	gain.Cost, gain.EV = 0.01, 0.46
	rough := valued(KindChaos, "Chaos Orb", "", 0.05, Gains)
	rough.Cost, rough.EV, rough.Guarded = 0.01, 0.41, -0.01
	share := valued(KindAnnul, "Orb of Annulment", "", 0.2, Unvalued)
	share.Cost, share.EV, share.Unvalued = 0.02, 0.57, 0.34
	loss := valued(KindDivine, "Divine Orb", "", -0.3, Loses)
	loss.Cost, loss.EV = 1, 1.05
	a := &Advice{Final: true, Verdict: Verdict{ID: VNoneValued}, Patch: "1.0.0", Now: Valuation{Divine: 0.35, Confidence: Low},
		Steps: []*Step{rough, gain, share, loss}}
	lines := Render(a, money)
	for _, tc := range []struct{ title, heading, right string }{
		{"Exalted Orb", "Profitable on average", "+0.1 div"},
		{"Chaos Orb", "Profitable on average", "+0.05 div, rough"},
		{"Orb of Annulment", "Could not be valued", "34% not valued"},
		{"Divine Orb", "Loses on average", "−0.3 div"},
	} {
		row, heading := rowLine(t, lines, tc.title)
		if heading != tc.heading || row.Right != tc.right {
			t.Errorf("%s: %q under %q, want %q under %q", tc.title, row.Right, heading, tc.right, tc.heading)
		}
		if has := slices.Contains(row.Details, wantRoughLine); has != (tc.title == "Chaos Orb") {
			t.Errorf("%s: line 13 %v in %q", tc.title, has, row.Details)
		}
	}
	n := len(lines)
	if lines[n-3].Text != wantPriceNote || lines[n-3].Kind != LineNote {
		t.Errorf("the notes:\n%s", visible(lines[n-3:]))
	}

	// With a verdict step the other gains are "Also gains…"; at medium confidence there is no price note.
	gain.Standing = Best
	b := &Advice{Final: true, Verdict: Verdict{ID: VBest}, Patch: "1.0.0", Now: Valuation{Divine: 0.35, Confidence: Medium},
		Steps: []*Step{gain, rough, loss}}
	lines = Render(b, money)
	if _, heading := rowLine(t, lines, "Chaos Orb"); heading != "Also profitable on average" {
		t.Errorf("with a verdict: %q", heading)
	}
	if anyText(lines, wantPriceNote) {
		t.Errorf("the price note at medium confidence")
	}
}

// An unknown base: V12 when the crafting data has no base of the item's class, else V13 with the base's
// name (htc.Item.ClassKnown, Revision 6).
func TestReadGateUnknownBase(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	it := read(t, p)
	it.BaseID = ""
	for _, known := range []bool{false, true} {
		it.ClassKnown = known
		v, _, stop := readGate(p, it, classKnown(it))
		want := Verdict{ID: VClass, Text: p.Class}
		text := "No craft advice for rings yet."
		if known {
			want = Verdict{ID: VNoAdvice, Reason: BaseNotKnown, Text: it.BaseName}
			text = "No craft advice: the crafting data has no base named " + it.BaseName + "."
		}
		got := Render(&Advice{Final: true, Verdict: v}, money)
		if !stop || v != want || len(got) != 1 || got[0].Text != text {
			t.Errorf("ClassKnown %v: %+v stop %v, %q; want %+v, %q", known, v, stop, visible(got), want, text)
		}
	}
	if it.BaseName == "" {
		t.Error("the reading has no base name")
	}
}
