package craft

import (
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// ---- rough odds are measured --------------------------------------------------

const roughOddsLine = "Rough odds: some weights in this pool are estimates, not published."

// estimatedLine is the detail of a step with exact odds whose share of estimated weights rounds to n%.
func estimatedLine(n string) string {
	return "About " + n + " of these odds rest on estimated weights."
}

// panelHas: some line of the panel, or some row's detail, is text.
func panelHas(lines []Line, text string) bool {
	return slices.ContainsFunc(lines, func(l Line) bool { return l.Text == text || slices.Contains(l.Details, text) })
}

// panelHasPrefix: some line of the panel, or some row's detail, starts with prefix.
func panelHasPrefix(lines []Line, prefix string) bool {
	return slices.ContainsFunc(lines, func(l Line) bool {
		return strings.HasPrefix(l.Text, prefix) || slices.ContainsFunc(l.Details, func(d string) bool { return strings.HasPrefix(d, prefix) })
	})
}

// exaltShare is the shared engine with every exalt draw's share of estimated weights set to share,
// and its table's exclusivity to exclusive.
func exaltShare(t *testing.T, share float64, exclusive bool) Engine {
	return wrapped{Engine: engine(t), outcomes: func(it *htc.Item, s htc.Step) (*htc.Distribution, error) {
		d, err := engine(t).Outcomes(it, s)
		if err == nil && s.Currency == "exalt" {
			c := *d
			c.AssumedShare, c.Assumed, c.Exclusive = share, share > 0, exclusive
			d = &c
		}
		return d, err
	}}
}

// TestAdviseRoughShare: on the Dire Nail, whose plain Exalted Orb is the best step, the exalts'
// share of estimated weights decides whether their odds are rough: above RoughShare, or a table
// that is not exclusive, they are; at or below it they are exact, and the share is stated when
// it rounds to 1% or more.
func TestAdviseRoughShare(t *testing.T) {
	if testing.Short() {
		t.Skip("seven advices; TestRoughShareBoundary checks the boundary without the engine (round 8, m-7)")
	}
	fifth := 1 - (1-float64(len("k"))/float64(len("nnnnn")))*(1-0) // htc's 1 − (1 − K/N)(1 − I), K 1, N 5, I 0
	if fifth == RoughShare || fifth > RoughShare {
		t.Fatalf("1 − (1 − 1/5) = %v: the case needs the float a K of 1 in 5 computes", fifth)
	}
	p := item(t, "ring_dire_nail.txt")
	for _, tc := range []struct {
		name      string
		share     float64
		exclusive bool
		odds      Odds
		line      string // the detail about the odds; "" for none
	}{
		{"share 0.17", 0.17, true, OddsExact, estimatedLine("17%")},
		{"share 0.25", 0.25, true, OddsRough, roughOddsLine},
		{"share 0", 0, true, OddsExact, ""},
		{"share 0.004", 0.004, true, OddsExact, ""},
		{"share exactly RoughShare", RoughShare, true, OddsExact, estimatedLine("20%")},
		{"share 1 − (1 − 1/5)", fifth, true, OddsExact, estimatedLine("20%")},
		{"not exclusive, share 0", 0, false, OddsRough, roughOddsLine},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := advise(t, Inputs{Item: p, Engine: exaltShare(t, tc.share, tc.exclusive), Value: &fake{value: fire(0.35, 0.95), costs: direCosts}})
			s := stepOf(a, KindExalt, "", "")
			if s == nil {
				t.Fatal("no plain Exalted Orb step")
			}
			if s.Odds != tc.odds || s.AssumedShare != tc.share {
				t.Errorf("odds %s, share %v; want %s, %v", s.Odds, s.AssumedShare, tc.odds, tc.share)
			}
			lines := Render(a, money)
			rough := tc.odds == OddsRough
			if rough {
				r := rowOf(a, KindExalt)
				if a.Verdict.ID == VBest && groupOf(first(t, a).Kind) == KindExalt || r == nil || r.Standing != Unvalued {
					t.Errorf("verdict %+v, exalt row %+v: rough odds must sit under Could not be valued", a.Verdict, r)
				}
				if row, heading := rowLine(t, lines, Title(r, a.Class)); heading != "Could not be valued" || row.Right != "rough odds" {
					t.Errorf("exalt row %q under %q; want \"rough odds\" under Could not be valued", row.Right, heading)
				}
			} else if s := first(t, a); a.Verdict.ID != VBest || s.Kind != KindExalt || s.Engine.Strength != "" || s.Engine.Omen != "" {
				t.Errorf("verdict %+v, %s %q %q; want the plain Exalted Orb as the best step", a.Verdict, s.Kind, s.Engine.Strength, s.Engine.Omen)
			}
			if tc.line != "" && !panelHas(lines, tc.line) {
				t.Errorf("no line %q in\n%s", tc.line, visible(lines))
			}
			if has := panelHasPrefix(lines, "About "); has != strings.HasPrefix(tc.line, "About ") {
				t.Errorf("an \"About …\" line: %v; want %v", has, !has)
			}
			if has := panelHas(lines, roughOddsLine); has != rough {
				t.Errorf("a rough-odds line: %v; want %v", has, rough)
			}
		})
	}
}

// TestRenderAssumedShare: the detail about the odds on hand-built steps, and --debug's odds word.
func TestRenderAssumedShare(t *testing.T) {
	for _, tc := range []struct {
		name   string
		odds   Odds
		share  float64
		detail string // "" for no detail about the odds
		debug  string
	}{
		{"exact, none estimated", OddsExact, 0, "", ", exact, "},
		{"exact, 0.4% estimated", OddsExact, 0.004, "", ", exact, "},
		{"exact, 0.5% estimated", OddsExact, 0.005, estimatedLine("1%"), ", exact (1% estimated), "},
		{"exact, 17% estimated", OddsExact, 0.17, estimatedLine("17%"), ", exact (17% estimated), "},
		{"rough, 34% estimated", OddsRough, 0.34, roughOddsLine, ", rough (34% estimated), "},
		{"rough, not exclusive", OddsRough, 0, roughOddsLine, ", rough, "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := valued(KindExalt, "Exalted Orb", "", 0.05, Gains)
			s.Cost, s.EV, s.Odds, s.AssumedShare, s.Count, s.Mods = 0.01, 0.41, tc.odds, tc.share, 12, 12
			if tc.odds == OddsRough {
				s.Standing = Unvalued
			}
			a := &Advice{Final: true, Verdict: Verdict{ID: VNoneValued}, Patch: "1.0.0", Now: Valuation{Divine: 0.35, Confidence: High},
				Steps: []*Step{s}}
			row, _ := rowLine(t, Render(a, money), "Exalted Orb")
			var odds []string
			for _, d := range row.Details {
				if strings.HasPrefix(d, "About ") || strings.HasPrefix(d, "Rough odds") {
					odds = append(odds, d)
				}
			}
			if want := slices.DeleteFunc([]string{tc.detail}, func(d string) bool { return d == "" }); !slices.Equal(odds, want) {
				t.Errorf("odds details %q, want %q", odds, want)
			}
			if d := debugText(t, a); !strings.Contains(d, tc.debug) {
				t.Errorf("--debug lacks %q:\n%s", tc.debug, d)
			}
		})
	}
}

// TestAdviseMeasuredRoughOdds is the real engine on two corpus items with one open prefix
// (htc's testdata/corpus, sdd8/fix4/exalt-survey.txt): the belt belts/002 draws one prefix of six with
// no published weight (share 1/6), so its plain Exalted Orb is exact now and the best step; the wand
// wands/004 draws 0.34 of its prefixes on estimated weights, so its plain Exalted Orb stays rough.
func TestAdviseMeasuredRoughOdds(t *testing.T) {
	// Each added modifier is worth 0.5 div more: a slot filled pays.
	perMod := func(base int) func(it *parser.Item) Valuation {
		return func(it *parser.Item) Valuation {
			return Valuation{Divine: 1 + 0.5*float64(explicitCount(it)-base), Confidence: High, Listings: 20}
		}
	}
	costs := map[string]float64{"Exalted Orb": 0.01, "Greater Exalted Orb": 0.05, "Perfect Exalted Orb": 1, "Chaos Orb": 0.01,
		"Omen of Dextral Exaltation": 0.06, "Omen of Sinistral Exaltation": 0.06, "Orb of Annulment": 0.02}
	panel := func(t *testing.T, a *Advice) string {
		var b strings.Builder
		if err := WriteText(&b, Render(a, money)); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	plain := func(t *testing.T, a *Advice) *Step {
		s := stepOf(a, KindExalt, "", "")
		if s == nil {
			t.Fatalf("no plain Exalted Orb step; verdict %+v, blocked %+v", a.Verdict, a.Blocked)
		}
		return s
	}

	t.Run("belt: exact, and the best step", func(t *testing.T) {
		p := item(t, "belt_ghoul_harness.txt")
		a := advise(t, Inputs{Item: p, Value: &fake{value: perMod(explicitCount(p)), costs: costs}})
		s := plain(t, a)
		if s.Odds != OddsExact || !near(s.AssumedShare, 0.166667) {
			t.Errorf("plain Exalted Orb: odds %s, share %.6f; want exact, 0.166667", s.Odds, s.AssumedShare)
		}
		if a.Verdict.ID != VBest || first(t, a) != s {
			t.Errorf("verdict %+v, first %+v; want the plain Exalted Orb", a.Verdict, first(t, a).Engine)
		}
		lines := Render(a, money)
		if !panelHas(lines, estimatedLine("17%")) || panelHas(lines, roughOddsLine) {
			t.Errorf("want %q and no rough-odds line:\n%s", estimatedLine("17%"), visible(lines))
		}
		t.Logf("panel:\n%s", panel(t, a))
	})

	t.Run("wand: rough", func(t *testing.T) {
		p := item(t, "wand_blood_charm.txt")
		a := advise(t, Inputs{Item: p, Value: &fake{value: perMod(explicitCount(p)), costs: costs}})
		s := plain(t, a)
		if s.Odds != OddsRough || !near(s.AssumedShare, 0.337232) || s.Standing != Unvalued {
			t.Errorf("plain Exalted Orb: odds %s, share %.6f, standing %v; want rough, 0.337232, Unvalued", s.Odds, s.AssumedShare, s.Standing)
		}
		// The plain orb's larger profit is rough; the Greater Exalted Orb, 19% estimated, is exact and the verdict.
		if d := debugText(t, a); !strings.Contains(d, "\nExalted Orb: net +0.57 div, guarded +0.28 div, ahead 100%, behind 0%, rough (34% estimated), high\n") {
			t.Errorf("--debug lacks the plain orb's rough odds:\n%s", d)
		}
		if f := first(t, a); a.Verdict.ID != VBest || f.Engine.Strength != "greater" || f.Engine.Omen != "" || f.Odds != OddsExact {
			t.Errorf("verdict %+v, %+v %s; want the Greater Exalted Orb on exact odds", a.Verdict, f.Engine, f.Odds)
		}
		// Its share, 0.19 measured, is stated in the verdict's block.
		lines := Render(a, money)
		block := lines[:slices.IndexFunc(lines, func(l Line) bool { return l.Kind == LineHeading })]
		if !panelHas(block, "About 19% of these odds rest on estimated weights.") {
			t.Errorf("the verdict's block lacks the Greater Exalted Orb's share:\n%s", visible(lines))
		}
		t.Logf("panel:\n%s", panel(t, a))
	})
}
