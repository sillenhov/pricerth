package craft

import (
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

// ---- ratio values, no searches, the guard on every outcome's Low (spec Revision 5) -------

// lowFire values the Dire Nail at 0.35 (high) and an item with an explicit Fire Resistance modifier at
// 0.35 + 0.95 with Low 0.35 + low, at medium confidence: what a ratio value gives.
func lowFire(low float64) func(*parser.Item) Valuation {
	return func(it *parser.Item) Valuation {
		for _, m := range it.Mods {
			if explicit(m) && strings.HasSuffix(m.Text, "to Fire Resistance") {
				return Valuation{Divine: 1.3, Low: 0.35 + low, High: 3, Confidence: Medium, Listings: 10}
			}
		}
		return Valuation{Divine: 0.35, Low: 0.35, High: 0.35, Confidence: High, Listings: 10}
	}
}

// With no targeted searches allowed (TargetedSearches 0, what pricerth passes) the advisor never calls
// Search, never reports a first pass, and its advice is final with no search lines; the widening
// searches pricerth allows (Widen true, Revision 7) do not open the targeted path.
func TestAdviseNoSearchesByDefault(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	f := &fake{value: lowFire(0.95), costs: direCosts}
	f.value = func(it *parser.Item) Valuation { // low confidence, so there would be candidates
		v := lowFire(0.95)(it)
		if v.Divine > 0.35 {
			v.Confidence = Low
		}
		return v
	}
	var statuses []string
	sofar := 0
	a := advise(t, Inputs{Item: p, Value: f, Report: func(s string, adv *Advice) {
		statuses = append(statuses, s)
		if adv != nil {
			sofar++
		}
	}})
	if f.searched != 0 || len(a.Searches) != 0 || sofar != 0 || !a.Final {
		t.Errorf("%d searches, lines %q, %d reports with advice, Final %v; want none, none, none, true", f.searched, a.Searches, sofar, a.Final)
	}
	w := &fake{value: f.value, costs: direCosts}
	if b := advise(t, Inputs{Item: p, Value: w, Widen: true}); w.searched != 0 || w.widened != 1 || !b.Final {
		t.Errorf("Widen: %d targeted searches, %d widenings, Final %v; want 0, 1, true", w.searched, w.widened, b.Final)
	}
	if slices.ContainsFunc(statuses, func(s string) bool { return strings.HasPrefix(s, "Searching") || strings.HasPrefix(s, "Waiting") }) {
		t.Errorf("statuses %q", statuses)
	}

	// The same item with searches allowed: there are candidates, so the case tests something.
	g := &fake{value: f.value, costs: direCosts}
	if b := advise(t, Inputs{Item: p, Value: g, TargetedSearches: MaxTargetedSearches}); g.searched == 0 || len(b.Searches) == 0 {
		t.Errorf("with MaxTargetedSearches %d: %d searches; the case has no candidate", MaxTargetedSearches, g.searched)
	}
	// More than MaxTargetedSearches counts as MaxTargetedSearches; a few is a few.
	for _, c := range []struct{ max, want int }{{9, MaxTargetedSearches}, {2, 2}, {-1, 0}} {
		g := &fake{value: f.value, costs: direCosts}
		advise(t, Inputs{Item: p, Value: g, TargetedSearches: c.max})
		if g.searched != c.want {
			t.Errorf("MaxTargetedSearches %d: %d searches, want %d", c.max, g.searched, c.want)
		}
	}
}

// The guarded net reads every valued outcome's Low: a gain that holds only at Divine is a rough estimate.
func TestAdviseGuardOnLow(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	t.Run("gains at Divine, not at Low", func(t *testing.T) {
		a := advise(t, Inputs{Item: p, Value: &fake{value: lowFire(0.1), costs: direCosts}})
		s := stepOf(a, KindExalt, "", "")
		if s == nil || display(s.Net) <= 0 || display(s.Guarded) > 0 {
			t.Fatalf("plain Exalted Orb %+v: the case needs a net above 0 and a guarded net at or below it", s)
		}
		if a.Verdict.ID == VBest || s.Standing != Gains {
			t.Errorf("verdict %+v, standing %v; want no recommendation and the orb a rough gain (Revision 6)", a.Verdict, s.Standing)
		}
		lines := Render(a, money)
		row, heading := rowLine(t, lines, "Exalted Orb")
		if heading != "Profitable on average" || !strings.HasSuffix(row.Right, ", rough") || !slices.Contains(row.Details, roughEstimate) {
			t.Errorf("%q under %q:\n%s", row.Right, heading, visible(lines))
		}
	})
	t.Run("gains at Low too", func(t *testing.T) {
		a := advise(t, Inputs{Item: p, Value: &fake{value: lowFire(0.5), costs: direCosts}})
		s := stepOf(a, KindExalt, "", "")
		if s == nil || display(s.Guarded) <= 0 || a.Verdict.ID != VBest || first(t, a) != s {
			t.Errorf("verdict %+v, first %s, guarded %v; want Best next step: Exalted Orb", a.Verdict, Title(first(t, a), ""), s.Guarded)
		}
	})
	t.Run("loses at Divine, whatever High", func(t *testing.T) {
		value := func(it *parser.Item) Valuation {
			if slices.Equal(modTexts(it), modTexts(p)) {
				return Valuation{Divine: 0.35, Low: 0.35, High: 0.35, Confidence: High, Listings: 10}
			}
			return Valuation{Divine: 0.3, Low: 0.2, High: 5, Confidence: Medium, Listings: 10}
		}
		a := advise(t, Inputs{Item: p, Value: &fake{value: value, costs: direCosts}})
		s := stepOf(a, KindExalt, "", "")
		if s == nil || s.Standing != Loses || a.Verdict.ID == VBest {
			t.Errorf("Exalted Orb %+v, verdict %+v; want it under Loses", s, a.Verdict)
		}
	})
}

// The rough-estimate detail line (Revision 6 rule 5): one text, on a step whose net is above 0 and
// whose guarded net is not; never about the item's own price, whatever the confidence.
func TestRenderRoughEstimateLines(t *testing.T) {
	step := func() *Step {
		s := valued(KindExalt, "Exalted Orb", "", 0.05, Gains)
		s.Cost, s.Count, s.Mods = 0.01, 121, 27
		return s
	}
	for _, c := range []struct {
		name string
		edit func(*Step)
		now  Valuation
		want bool
	}{
		{"V0 low", func(s *Step) { s.Confidence = Low }, Valuation{Divine: 0.35, Confidence: Low}, false},
		{"rough", func(s *Step) { s.Guarded = -0.01 }, Valuation{Divine: 0.35, Confidence: Medium}, true},
		{"rough, V0 low", func(s *Step) { s.Guarded = -0.01 }, Valuation{Divine: 0.35, Confidence: Low}, true},
		{"step low", func(s *Step) { s.Confidence = Low }, Valuation{Divine: 0.35, Confidence: Medium}, false},
		{"a loss", func(s *Step) { s.Net, s.Guarded = -0.05, -0.1 }, Valuation{Divine: 0.35, Confidence: Medium}, false},
		{"price unknown", func(s *Step) { s.CostKnown, s.Guarded = false, -0.01 }, Valuation{Divine: 0.35, Confidence: Medium}, false},
		{"holds", func(*Step) {}, Valuation{Divine: 0.35, Confidence: Medium}, false},
	} {
		s := step()
		c.edit(s)
		d := detailsOf(t, &Advice{Now: c.now}, s)
		var got []string
		for _, l := range d {
			if strings.HasPrefix(l, "Rough estimate") {
				got = append(got, l)
			}
		}
		if c.want && !slices.Equal(got, []string{wantRoughLine}) || !c.want && len(got) != 0 {
			t.Errorf("%s: %q, want line 13 %v", c.name, got, c.want)
		}
	}
	for _, l := range Render(sketch2(), money) {
		if strings.Contains(l.Text, "listings found") || slices.ContainsFunc(l.Details, func(d string) bool { return strings.Contains(d, "few listings") }) {
			t.Errorf("old wording: %q", l.Text)
		}
	}
	if lines := Render(sketch2(), money); lines[len(lines)-2].Text != "Profit is the average worth after a step, minus the worth now and the step's cost. Values are this item's price, scaled by what its modifiers are worth after the craft." {
		t.Errorf("note = %q", lines[len(lines)-2].Text)
	}
}

type modeled struct {
	*fake
	m ValueModel
}

func (m modeled) Model() ValueModel { return m.m }

// --debug: "value model: …" before the variants; "--- searches ---" says none.
func TestDebugValueModel(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	for _, c := range []struct {
		m    ValueModel
		want string
	}{
		{ValueModel{Slope: 0.2353, Listings: 10, Fitted: 0.08, HasFit: true, Now: 6},
			"value model: 0.24 per unit (10 listings, fitted 0.08); now 6 div\n--- variants ---\n"},
		{ValueModel{Slope: 0.25, Listings: 4, Now: 0.35}, "value model: 0.25 per unit (4 listings, fitted none); now 0.35 div\n--- variants ---\n"},
	} {
		a := advise(t, Inputs{Item: p, Value: modeled{&fake{value: fire(0.35, 0.95), costs: direCosts}, c.m}})
		var b strings.Builder
		if err := Debug(&b, a, money); err != nil {
			t.Fatal(err)
		}
		if out := b.String(); !strings.HasPrefix(out, c.want) || !strings.Contains(out, "--- searches ---\nnone\n") {
			t.Errorf("debug starts %q, want %q and searches none:\n%s", out[:min(len(out), 120)], c.want, out)
		}
	}
	a := advise(t, Inputs{Item: p, Value: &fake{value: fire(0.35, 0.95), costs: direCosts}})
	var b strings.Builder
	_ = Debug(&b, a, money)
	if strings.Contains(b.String(), "value model") || !strings.HasPrefix(b.String(), "--- variants ---\n") {
		t.Errorf("without a model:\n%s", b.String())
	}
}

// The item itself cannot be valued although a Valuer exists, so no row may show "Worth now 0
// div" or shares against 0: V13, no rows.
func TestAdviseNowNotValued(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	self := modTexts(p)
	f := &fake{costs: guardCosts}
	f.value = func(h *parser.Item) Valuation {
		if slices.Equal(modTexts(h), self) {
			return Valuation{} // the adapter's "no value"
		}
		return fire(0.35, 0.95)(h)
	}
	a := advise(t, Inputs{Item: p, Value: f})
	lines := Render(a, money)
	want := "No ordinary roll estimate · no listing is close enough to this item to value a craft."
	if a.Verdict.ID != VNoAdvice || a.Verdict.Reason != NowNotValued || len(a.Steps) != 0 || len(lines) < 2 || lines[0].Text != want || strings.Contains(visible(lines), "Worth now") {
		t.Errorf("verdict %+v, %d rows:\n%s\nwant %q and costs only", a.Verdict, len(a.Steps), visible(lines), want)
	}
}
