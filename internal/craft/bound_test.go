package craft

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// Expected messages for a bounded price or an unavailable cost source.
const (
	wantCeilingVerdict = "No step is recommended: the price above is a ceiling, so a profit cannot be valued."
	wantCeilingRight   = "price is a ceiling"
	wantCeilingLine    = "Worked out from a ceiling, not from the item's price."
	wantFloorNote      = "The price above is a floor: profits may be larger."
	wantNinjaOffNote   = "Craft costs come from poe.ninja, which is switched off in config.json."
)

// boundAdvice is the m4 probe's Dire Nail (V0 1 div, every swap 1.045 div, everything else 0.5 div,
// the Chaos Orb 0.01 div: the Chaos Orb is the best step, the Orb of Annulment loses) with the price
// above it as bound says.
func boundAdvice(t *testing.T, bound PriceBound) *Advice {
	t.Helper()
	p := item(t, "ring_dire_nail.txt")
	self, n := memoKey(p), len(p.Mods)
	val := func(it *parser.Item) Valuation {
		x := 0.5
		switch {
		case memoKey(it) == self:
			x = 1
		case len(it.Mods) == n:
			x = 1.045
		}
		return Valuation{Divine: x, Low: x, High: x, Confidence: Medium, Listings: 20}
	}
	costs := maps.Clone(direCosts)
	costs["Chaos Orb"] = 0.01
	return advise(t, Inputs{Item: p, Value: &fake{value: val, costs: costs}, PriceBound: bound})
}

// sectionOf is the heading a step row sits under.
func sectionOf(lines []Line, title string) (string, Line, bool) {
	heading := ""
	for _, l := range lines {
		switch {
		case l.Kind == LineHeading:
			heading = l.Text
		case l.Kind == LineStep && l.Text == title:
			return heading, l, true
		}
	}
	return "", Line{}, false
}

// C1, a ceiling: no step is recommended; the step that would be profitable moves to "Could not be
// valued" with "price is a ceiling" and keeps its numbers; a losing step stays a loss; the worth now
// reads "under".
func TestAdviseCeiling(t *testing.T) {
	none := boundAdvice(t, BoundNone)
	if none.Verdict.ID != VBest || first(t, none).Kind != KindChaos {
		t.Fatalf("without a bound: verdict %+v; the case needs the Chaos Orb as the best step", none.Verdict)
	}
	a := boundAdvice(t, BoundCeiling)
	lines := Render(a, money)
	if a.Verdict.ID != VCeiling || lines[0].Kind != LineVerdict || lines[0].Text != wantCeilingVerdict {
		t.Fatalf("verdict %+v, first line %+v; want %q", a.Verdict, lines[0], wantCeilingVerdict)
	}
	for _, l := range lines {
		if l.Kind == LineHeading && (l.Text == headingProfitable || l.Text == headingAlsoProfitable) || strings.HasPrefix(l.Text, "Best next step") {
			t.Errorf("a ceiling recommends nothing, but the panel has %q:\n%s", l.Text, visible(lines))
		}
	}
	heading, row, ok := sectionOf(lines, "Chaos Orb")
	if !ok || heading != "Could not be valued" || row.Right != wantCeilingRight || row.Gain != 0 {
		t.Fatalf("Chaos Orb under %q, right %q (%d); want %q, %q:\n%s", heading, row.Right, row.Gain, "Could not be valued", wantCeilingRight, visible(lines))
	}
	if !slices.Contains(row.Details, wantCeilingLine) || !slices.Contains(row.Details, "Worth now\tunder 1 div") {
		t.Errorf("Chaos Orb details %q: want %q and the worth now under 1 div", row.Details, wantCeilingLine)
	}
	// It keeps its numbers: every fact but the worth now as without a bound.
	var noneChaos []string
	for _, l := range Render(none, money)[1:] {
		if l.Kind == LineFact && l.Text != "Worth now" && l.Text != "Estimated profit" {
			noneChaos = append(noneChaos, l.Text+"\t"+l.Right)
		}
		if l.Kind == LineHeading {
			break
		}
	}
	for _, f := range noneChaos {
		if !slices.Contains(row.Details, f) {
			t.Errorf("Chaos Orb details %q lack %q (the numbers stay)", row.Details, f)
		}
	}
	heading, row, ok = sectionOf(lines, "Orb of Annulment")
	if !ok || heading != headingLoses || !strings.HasPrefix(row.Right, minus) || row.Gain != -1 || slices.Contains(row.Details, wantCeilingLine) {
		t.Errorf("Orb of Annulment under %q, right %q, details %q; want a loss under %q", heading, row.Right, row.Details, headingLoses)
	}
	for _, l := range lines {
		for _, d := range l.Details {
			if strings.HasPrefix(d, "Worth now\t") && !strings.HasPrefix(d, "Worth now\tunder ") {
				t.Errorf("%s: %q", l.Text, d)
			}
		}
	}
}

// C1 on a hand-built panel: --debug's value model says the bound; a bone's offer bounds, worked out
// from a ceiling, carry the ceiling's line; a floor's worth now reads "over".
func TestRenderBound(t *testing.T) {
	bone := &Step{Kind: KindDesecrate, Engine: htc.Step{Currency: "desecrate", Strength: "preserved", Variant: "jawbone",
		Name: "Preserved Jawbone"}, Why: Valued, Odds: OddsOffers, Confidence: High, CostKnown: true, Cost: 0.2, AtLeast: 0.4,
		Standing: Unvalued}
	for _, c := range []struct {
		bound PriceBound
		now   string
		line  bool
	}{
		{BoundNone, "now 1 div", false},
		{BoundCeiling, "now under 1 div", true},
		{BoundFloor, "now over 1 div", false},
	} {
		a := &Advice{Final: true, Verdict: Verdict{ID: VNoneValued}, Steps: []*Step{bone}, PriceBound: c.bound,
			Now: Valuation{Divine: 1, Confidence: Medium}, Model: &ValueModel{Slope: 0.15, Listings: 20, Now: 1}, Patch: "1.0.0"}
		if d := debugOf(t, a); !strings.Contains(d, "; "+c.now+"\n") {
			t.Errorf("bound %d: --debug lacks %q:\n%s", c.bound, c.now, d)
		}
		_, row, _ := sectionOf(Render(a, money), "Preserved Jawbone")
		if got := slices.Contains(row.Details, wantCeilingLine); got != c.line {
			t.Errorf("bound %d: bone details %q, ceiling line %v", c.bound, row.Details, c.line)
		}
	}
}

// C1, a floor: the numbers and groups stay; one note under the verdict; the worth now reads "over".
func TestAdviseFloor(t *testing.T) {
	none := Render(boundAdvice(t, BoundNone), money)
	a := boundAdvice(t, BoundFloor)
	lines := Render(a, money)
	if a.Verdict.ID != VBest || len(lines) < 2 || lines[1].Kind != LineDetail || lines[1].Text != wantFloorNote {
		t.Fatalf("verdict %+v, lines %q; want the best step and %q under it", a.Verdict, visible(lines[:min(3, len(lines))]), wantFloorNote)
	}
	got := slices.Delete(slices.Clone(lines), 1, 2)
	for i := range got {
		if got[i].Kind == LineFact && got[i].Text == "Worth now" {
			if !strings.HasPrefix(got[i].Right, "over ") {
				t.Errorf("worth now %q, want over", got[i].Right)
			}
			got[i].Right = strings.TrimPrefix(got[i].Right, "over ")
		}
		got[i].Details = slices.Clone(got[i].Details)
		for j, d := range got[i].Details {
			if strings.HasPrefix(d, "Worth now\t") {
				if !strings.HasPrefix(d, "Worth now\tover ") {
					t.Errorf("%s: %q, want over", got[i].Text, d)
				}
				got[i].Details[j] = strings.Replace(d, "\tover ", "\t", 1)
			}
		}
	}
	if visible(got) != visible(none) || !slices.EqualFunc(got, none, func(x, y Line) bool { return slices.Equal(x.Details, y.Details) }) {
		t.Errorf("with a floor, less its note and \"over\":\n%s\nwithout a bound:\n%s", visible(got), visible(none))
	}
}

// C1, no bound: none of the bound's texts.
func TestAdviseNoBound(t *testing.T) {
	lines := Render(boundAdvice(t, BoundNone), money)
	for _, l := range lines {
		for _, s := range append([]string{l.Text, l.Right}, l.Details...) {
			if s == wantCeilingVerdict || s == wantCeilingRight || s == wantCeilingLine || s == wantFloorNote ||
				strings.Contains(s, "\tunder ") || strings.Contains(s, "\tover ") {
				t.Errorf("no bound, but %q", s)
			}
		}
	}
}

// C2: with the price source switched off and no price known, one note under the verdict says why;
// not when the source is on, nor when prices are known.
func TestAdviseCostSourceOff(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	for _, c := range []struct {
		name  string
		off   bool
		costs map[string]float64
		note  bool
	}{
		{"switched off, nothing priced", true, nil, true},
		{"switched on, nothing priced", false, nil, false},
		{"switched off, prices known", true, direCosts, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := advise(t, Inputs{Item: p, Value: &fake{value: lowFire(0.95), costs: c.costs}, CostSourceOff: c.off})
			lines := Render(a, money)
			at := slices.IndexFunc(lines, func(l Line) bool { return l.Text == wantNinjaOffNote })
			if (at >= 0) != c.note || at >= 0 && (at != 1 || lines[at].Kind != LineDetail) {
				t.Errorf("note at %d, want it %v under the verdict:\n%s", at, c.note, visible(lines))
			}
		})
	}
}

// Under a ceiling the verdict is V16 only when a step was moved for it. When every valued step
// loses, the ordinary verdict stands (a loss worked out from a ceiling is a loss), with no
// "price is a ceiling" row; the worth now still reads "under".
func TestAdviseCeilingNothingMoved(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	self := memoKey(p)
	val := func(it *parser.Item) Valuation {
		x := 0.5
		if memoKey(it) == self {
			x = 1
		}
		return Valuation{Divine: x, Low: x, High: x, Confidence: Medium, Listings: 20}
	}
	none := Render(advise(t, Inputs{Item: p, Value: &fake{value: val, costs: direCosts}}), money)
	a := advise(t, Inputs{Item: p, Value: &fake{value: val, costs: direCosts}, PriceBound: BoundCeiling})
	lines := Render(a, money)
	if a.Verdict.ID == VCeiling || a.Verdict.ID != VNoGain && a.Verdict.ID != VNoValuedGain || lines[0].Text != none[0].Text {
		t.Fatalf("verdict %+v %q; want the no-bound verdict %q", a.Verdict, lines[0].Text, none[0].Text)
	}
	for _, l := range lines {
		if l.Right == wantCeilingRight || slices.Contains(l.Details, wantCeilingLine) {
			t.Errorf("%s: %q, details %q: no step was moved", l.Text, l.Right, l.Details)
		}
		for _, d := range l.Details {
			if strings.HasPrefix(d, "Worth now\t") && d != "Worth now\tunder 1 div" {
				t.Errorf("%s: %q, want the worth now under 1 div", l.Text, d)
			}
		}
	}
}
