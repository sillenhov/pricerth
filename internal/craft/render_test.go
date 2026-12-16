package craft

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/numfmt"
)

func money(v float64, sig int) string { return numfmt.Num(v, sig) + " div" }

// visible is the panel as text: each line's Text and Right ("  " per Indent, two spaces between),
// Details left out.
func visible(lines []Line) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(strings.Repeat("  ", l.Indent) + l.Text)
		if l.Right != "" {
			b.WriteString("  " + l.Right)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "golden", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// lineOf is the first line with the text.
func lineOf(t *testing.T, lines []Line, text string) Line {
	t.Helper()
	for _, l := range lines {
		if l.Text == text {
			return l
		}
	}
	t.Fatalf("no line %q in\n%s", text, visible(lines))
	return Line{}
}

// valued is a step valued well: exact odds, a known cost, high confidence.
func valued(kind Kind, name, omen string, net float64, st Standing) *Step {
	return &Step{Kind: kind, Engine: htc.Step{Name: name, OmenName: omen}, Odds: OddsExact, CostKnown: true,
		Confidence: High, Net: net, Guarded: net, Standing: st}
}

var lightEngine = htc.Step{Currency: "annul", Omen: "OmenofLight", Name: "Orb of Annulment", OmenName: "Omen of Light"}

func sketch1() *Advice {
	divine := valued(KindDivine, "Divine Orb", "", -0.31, Loses)
	divine.Unconfirmed = true
	light := valued(KindLight, "", "", -0.35, Loses)
	light.Engine = lightEngine
	essence := valued(KindEssence, "Perfect Essence of the Mind", "Omen of Sinistral Crystallisation", -0.48, Loses)
	essence.Engine.Currency = "perfect-essence"
	chaos := valued(KindChaos, "Chaos Orb", "Omen of Dextral Erasure", -0.62, Loses)
	chaos.Engine.Currency = "chaos"
	return &Advice{Final: true, Verdict: Verdict{ID: VNoGain}, Patch: "1.0.0", Now: Valuation{Divine: 1.2, Confidence: High},
		Steps: []*Step{divine, light, essence, chaos},
		Blocked: []Blocked{{ID: NoOpenSlot, Name: "Exalted Orb"}, {ID: AlreadyDesecrated}, {ID: WhittlingLowest, What: "desecrated"},
			{ID: NothingToMark}},
	}
}

func TestRenderSketch1(t *testing.T) {
	if got, want := visible(Render(sketch1(), money)), golden(t, "sketch1.txt"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func sketch2() *Advice {
	best := valued(KindExalt, "Exalted Orb", "Omen of Dextral Exaltation", 0.05, Best)
	best.Engine.Currency = "exalt"
	best.Uses = []Use{{Name: "Exalted Orb", Each: 0.01, Known: true}, {Name: "Omen of Dextral Exaltation", Each: 0.06, Known: true}}
	best.Cost, best.EV, best.Gain = 0.07, 0.47, 0.12
	best.Ahead, best.Behind, best.Filler, best.Top = 0.34, 0.41, 0.30, 1.1
	best.Likely = &Likely{Added: "+(16–30)% to Fire Resistance", P: 0.05, Value: 0.9}
	best.Count, best.Mods = 66, 16
	whittling := valued(KindChaos, "Chaos Orb", "Omen of Whittling", 0.02, Gains)
	bone := &Step{Kind: KindDesecrate, Engine: htc.Step{Currency: "desecrate", Strength: "preserved", Name: "Preserved Collarbone"},
		Odds: OddsOffers, CostKnown: true, Cost: 0.04, Confidence: High, Standing: Unvalued, AtLeast: 0.4,
		Offers: []Offer{{Text: "+(16–30)% to Fire Resistance", AtLeast: 0.12}}}
	return &Advice{Final: true, Verdict: Verdict{ID: VBest}, Patch: "1.0.0", Now: Valuation{Divine: 0.35, Confidence: High},
		Steps: []*Step{best, whittling, bone,
			valued(KindEssence, "Swift Alloy", "", -0.05, Loses),
			valued(KindAnnul, "Orb of Annulment", "", -0.08, Loses),
			valued(KindDivine, "Divine Orb", "", -0.64, Loses)},
		Blocked: []Blocked{{ID: LevelTooLow, Name: "Perfect Exalted Orb", Floor: 50, Level: 51}, {ID: NothingToMark}},
	}
}

func TestRenderSketch2(t *testing.T) {
	lines := Render(sketch2(), money)
	if got, want := visible(lines), golden(t, "sketch2.txt"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	var kinds []LineKind
	for _, l := range lines {
		kinds = append(kinds, l.Kind)
	}
	want := []LineKind{"verdict", "detail", "fact", "detail", "fact", "fact", "fact", "fact", "fact", "fact", "fact", "detail", "detail",
		"heading", "step", "heading", "step", "heading", "step", "step", "step", "heading", "step", "step", "note", "note"}
	if !slices.Equal(kinds, want) {
		t.Errorf("kinds %q,\nwant %q", kinds, want)
	}
	for _, l := range lines {
		wantGain := 0
		switch l.Text {
		case "Worth after, on average", "Estimated profit", "Chaos Orb with Omen of Whittling":
			wantGain = 1
		case "Swift Alloy", "Orb of Annulment", "Divine Orb":
			wantGain = -1
		}
		if l.Gain != wantGain {
			t.Errorf("%q: Gain %d, want %d", l.Text, l.Gain, wantGain)
		}
	}
	// Every row but the verdict's carries its lines as Details; the verdict's lines are in the panel.
	for _, l := range lines {
		if l.Kind == "step" && len(l.Details) == 0 {
			t.Errorf("row %q has no Details", l.Text)
		}
		if l.Kind != "step" && len(l.Details) > 0 {
			t.Errorf("%s line %q has Details", l.Kind, l.Text)
		}
	}

	a := sketch2()
	a.Final = false
	if got := Render(a, money)[0].Text; got != "Best so far: Exalted Orb with Omen of Dextral Exaltation." {
		t.Errorf("first pass: %q", got)
	}
}

func TestRenderVerdicts(t *testing.T) {
	best := valued(KindExalt, "Exalted Orb", "", 0.1, Best)
	for _, tc := range []struct {
		v     Verdict
		final bool
		want  string
	}{
		{Verdict{ID: VCorrupted}, true, "Corrupted. Ordinary crafting is locked."},
		{Verdict{ID: VMirrored}, true, "Leave it as it is: mirrored copies cannot be modified."},
		{Verdict{ID: VSanctified}, true, "Sanctified. Most crafting is locked."},
		{Verdict{ID: VUnmodifiable}, true, "Leave it as it is: this item cannot be modified."},
		{Verdict{ID: VUnidentified}, true, "Identify the item first."},
		{Verdict{ID: VBest}, true, "Best next step: Exalted Orb."},
		{Verdict{ID: VBest}, false, "Best so far: Exalted Orb."},
		{Verdict{ID: VNoGain}, true, "Leave it as it is: no step makes a profit on average."},
		{Verdict{ID: VNoValuedGain}, true, "Leave it as it is: no step that could be valued makes a profit on average."},
		{Verdict{ID: VNoneValued}, true, "No step could be valued well enough to recommend; the possible ones are below."},
		{Verdict{ID: VNothingApplies}, true, "Leave it as it is: no craft the advisor knows applies to this item."},
		{Verdict{ID: VRarity, Text: "Normal"}, true, "No craft advice for normal items yet."},
		{Verdict{ID: VRarity, Text: "magic"}, true, "No craft advice for magic items yet."},
		{Verdict{ID: VClass, Text: "Sceptres"}, true, "No craft advice for sceptres yet."},
		{Verdict{ID: VNoAdvice, Reason: PlainCopy}, true, "No craft advice: the copy has no modifier headers."},
		{Verdict{ID: VNoAdvice, Reason: Unidentified, N: 1}, true, "No craft advice: 1 modifier could not be identified."},
		{Verdict{ID: VNoAdvice, Reason: Unidentified, N: 2}, true, "No craft advice: 2 modifiers could not be identified."},
		{Verdict{ID: VNoAdvice, Reason: PendingForgemark}, true, "No craft advice: it has a pending Forgemark."},
		{Verdict{ID: VNoAdvice, Reason: SlotsUncertain, Text: "+1 Suffix Modifier allowed"}, true,
			"No craft advice: open slots are not certain for this item (+1 Suffix Modifier allowed)."},
		{Verdict{ID: VNoAdvice, Reason: EngineMissing}, true, "No craft advice: the crafting engine could not be loaded."},
		{Verdict{ID: VNoAdvice, Reason: EngineTimeout}, true,
			"No craft advice: working out the odds took too long. Close this panel and press S to try again."},
		{Verdict{ID: VNoAdvice, Reason: Refused, Text: "read 4 prefixes and 3 suffixes, more than a rare item holds (3 and 3)"}, true,
			"No craft advice: read 4 prefixes and 3 suffixes, more than a rare item holds (3 and 3)."},
		{Verdict{ID: VNoAdvice, Reason: Refused, Text: "this item has an effect the advisor cannot read: Forged by the Passion of Aldur."}, true,
			"No craft advice: this item has an effect the advisor cannot read: Forged by the Passion of Aldur."},
		{Verdict{ID: VNoAdvice, Reason: Refused, Text: "Item has an effect"}, true, "No craft advice: item has an effect."},
		{Verdict{ID: VNoPrice}, true, "No step can be valued: this item has no price."},
	} {
		a := &Advice{Final: tc.final, Verdict: tc.v, Patch: "1.0.0", Now: Valuation{Divine: 1, Confidence: High}}
		if tc.v.ID == VBest {
			a.Steps = []*Step{best}
		}
		lines := Render(a, money)
		if len(lines) == 0 || lines[0].Kind != "verdict" || lines[0].Text != tc.want || lines[0].Indent != 0 {
			t.Errorf("%+v: first line %+v, want verdict %q", tc.v, lines[:min(1, len(lines))], tc.want)
		}
	}
	lines := Render(&Advice{Final: true, Verdict: Verdict{ID: VCorrupted}}, money)
	if len(lines) != 1 {
		t.Errorf("a verdict-only advice renders %d lines:\n%s", len(lines), visible(lines))
	}
	if Render(nil, money) != nil {
		t.Error("Render(nil) is not nil")
	}
}

func TestRenderBlockedRows(t *testing.T) {
	for _, tc := range []struct {
		b                     Blocked
		title, right, details string
	}{
		{Blocked{ID: NoOpenSlot, Name: "Exalted Orb"}, "Exalted Orb", "no open slot", "Exalted Orb: no open slot."},
		{Blocked{ID: LevelTooLow, Name: "Perfect Exalted Orb", Floor: 50, Level: 51}, "Perfect Exalted Orb", "item level too low",
			"Perfect Exalted Orb: no modifier of level 50 or more can roll at item level 51."},
		{Blocked{ID: LevelTooLow, Name: "Greater Chaos Orb", Floor: 35, Level: 30}, "Greater Chaos Orb", "item level too low",
			"Greater Chaos Orb: no modifier of level 35 or more can roll at item level 30."},
		{Blocked{ID: AlreadyDesecrated}, "Desecration", "already desecrated",
			"Desecration: the item already has a desecrated modifier (one per item)."},
		{Blocked{ID: DesecrationNoSlot}, "Desecration", "no open slot", "Desecration: no open slot."},
		{Blocked{ID: AlreadyCrafted}, "Essences and alloys", "already crafted",
			"Essences and alloys: the item already has a crafted modifier (one per item)."},
		{Blocked{ID: WhittlingTied}, "Omen of Whittling", "not confirmed here",
			"Omen of Whittling: several modifiers share the lowest level; what Whittling does then is not confirmed."},
		{Blocked{ID: WhittlingLowest, What: "crafted"}, "Omen of Whittling", "not confirmed here",
			"Omen of Whittling: the lowest-level modifier is crafted; what Whittling does then is not confirmed."},
		{Blocked{ID: NothingToMark}, "Reforge", "no cheap target", "Every ordinary modifier carries value or affects a key search. Review the cost of giving one up."},
		{Blocked{ID: ReforgeFractured}, "Reforge", "already fractured",
			"An existing fracture blocks new Forgemarks and Bloodmarks."},
	} {
		lines := Render(&Advice{Final: true, Verdict: Verdict{ID: VNothingApplies}, Patch: "1.0.0", Blocked: []Blocked{tc.b}}, money)
		heading := lineOf(t, lines, "Cannot be used on this item")
		if heading.Kind != "heading" || heading.Indent != 0 {
			t.Errorf("heading %+v", heading)
		}
		var row *Line
		for i := range lines {
			if lines[i].Kind == "step" {
				row = &lines[i]
			}
		}
		if row == nil || row.Text != tc.title || row.Right != tc.right || row.Indent != 1 || row.Gain != 0 ||
			!slices.Equal(row.Details, []string{tc.details}) {
			t.Errorf("%+v: row %+v, want %q, %q, [%q]", tc.b, row, tc.title, tc.right, tc.details)
		}
	}
}

func TestRenderRightText(t *testing.T) {
	now := Valuation{Divine: 1, Confidence: High}
	base := func() *Step {
		s := valued(KindExalt, "Exalted Orb", "", 0.1, Unvalued)
		s.Cost = 0.01
		return s
	}
	for _, tc := range []struct {
		name  string
		edit  func(s *Step)
		now   Valuation
		right string
		gain  int
	}{
		{"not valued first", func(s *Step) { s.Why, s.CostKnown, s.Odds = NoTradeStat, false, OddsRough }, now, "no trade stat", 0},
		{"text not known", func(s *Step) { s.Why = TextNotKnown }, now, "text not known", 0},
		{"damage not known", func(s *Step) { s.Why = PricedByDPS }, now, "damage not known", 0},
		{"defences not known", func(s *Step) { s.Why = PricedByDefences }, now, "defences not known", 0},
		{"no price", func(s *Step) { s.Why = NoPrice }, now, "no price for this item", 0},
		{"took too long", func(s *Step) { s.Why, s.Odds = TookTooLong, OddsNone }, now, "took too long", 0},
		{"unknown cost before rough", func(s *Step) { s.CostKnown, s.Odds = false, OddsRough }, now, "price unknown", 0},
		{"rough", func(s *Step) { s.Odds = OddsRough }, now, "rough odds", 0},
		{"R13 gains", func(s *Step) {
			s.Kind, s.Engine, s.Unconfirmed, s.Net = KindDivine, htc.Step{Name: "Divine Orb"}, true, 0.2
		}, now,
			"not confirmed here", 0},
		{"R13 loses", func(s *Step) {
			s.Kind, s.Engine, s.Unconfirmed, s.Net = KindDivine, htc.Step{Name: "Divine Orb"}, true, -0.31
		}, now,
			"−0.31 div", -1},
		// Revision 6 rule 3: confidence is no condition; more than 10% not valued says so; a gain the
		// guarded net does not hold is ", rough".
		{"low confidence", func(s *Step) { s.Confidence = Low }, now, "+0.1 div", 1},
		{"unvalued share", func(s *Step) { s.Unvalued = 0.11 }, now, "11% not valued", 0},
		{"unvalued share of a loss", func(s *Step) { s.Unvalued, s.Net = 0.34, -0.2 }, now, "34% not valued", 0},
		{"V0 low", func(*Step) {}, Valuation{Divine: 1, Confidence: Low}, "+0.1 div", 1},
		{"gains", func(s *Step) { s.Net, s.Guarded = 0.0117, 0.0117 }, now, "+0.012 div", 1},
		{"gains only with the guesses", func(s *Step) { s.Net, s.Guarded = 0.0117, -0.004 }, now, "+0.012 div, rough", 0}, // neutral tone
		{"loses, guarded lower", func(s *Step) { s.Net, s.Guarded = -0.05, -0.2 }, now, "−0.05 div", -1},
		{"loses", func(s *Step) { s.Net = -0.05 }, now, "−0.05 div", -1},
		{"zero", func(s *Step) { s.Net = 0 }, now, "0 div", 0},
		{"reforge", func(s *Step) { s.Kind, s.Odds, s.Material = KindReforge, OddsNone, "Vermilion Gold" }, now, "result is random", 0},
		{"reforge price unknown", func(s *Step) {
			s.Kind, s.Odds, s.Material, s.CostKnown = KindReforge, OddsNone, "Vermilion Gold", false
		},
			now, "price unknown", 0},
		{"desecrate", func(s *Step) {
			s.Kind, s.Odds, s.Engine = KindDesecrate, OddsOffers, htc.Step{Name: "Preserved Collarbone"}
		}, now,
			"rough odds", 0},
	} {
		s := base()
		tc.edit(s)
		lines := Render(&Advice{Final: true, Verdict: Verdict{ID: VNoneValued}, Patch: "1.0.0", Now: tc.now, Steps: []*Step{s}}, money)
		row := lineOf(t, lines, Title(s, ""))
		if row.Kind != "step" || row.Right != tc.right || row.Gain != tc.gain {
			t.Errorf("%s: %q gain %d, want %q gain %d", tc.name, row.Right, row.Gain, tc.right, tc.gain)
		}
	}
}

func TestTitle(t *testing.T) {
	for _, tc := range []struct {
		s     *Step
		class string
		want  string
	}{
		{&Step{Kind: KindExalt, Engine: htc.Step{Name: "Exalted Orb"}}, "rings", "Exalted Orb"},
		{&Step{Kind: KindExalt, Engine: htc.Step{Name: "Exalted Orb", OmenName: "Omen of Dextral Exaltation"}}, "rings",
			"Exalted Orb with Omen of Dextral Exaltation"},
		{&Step{Kind: KindChaos, Engine: htc.Step{Name: "Greater Chaos Orb", OmenName: "Omen of Whittling"}}, "rings",
			"Greater Chaos Orb with Omen of Whittling"},
		{&Step{Kind: KindLight, Engine: lightEngine}, "rings", "Orb of Annulment with Omen of Light"},
		{&Step{Kind: KindLight}, "rings", "Orb of Annulment with Omen of Light"},
		{&Step{Kind: KindDivine, Engine: htc.Step{Name: "Divine Orb"}}, "rings", "Divine Orb"},
		{&Step{Kind: KindDivine}, "rings", "Divine Orb"},
		{&Step{Kind: KindEssence, Engine: htc.Step{Name: "Swift Alloy", OmenName: "Omen of Dextral Crystallisation"}}, "rings",
			"Swift Alloy with Omen of Dextral Crystallisation"},
		{&Step{Kind: KindDesecrate, Engine: htc.Step{Name: "Preserved Collarbone"}}, "rings", "Preserved Collarbone"},
		{&Step{Kind: KindReforge, Material: "Vermilion Gold"}, "rings", "Reforge with Vermilion Gold"},
		{&Step{Kind: KindReforge, Material: "Crimson Iron"}, "wands", "Reforge with Crimson Iron (not confirmed for wands)"},
		{&Step{Kind: KindReforge, Material: "Crimson Iron"}, "staves", "Reforge with Crimson Iron (not confirmed for staves)"},
		{&Step{Kind: KindReforge, Material: "Sanguine Iron"}, "sceptres", "Reforge with Sanguine Iron (not confirmed for sceptres)"},
		{&Step{Kind: KindReforge, Material: "Scarlet Hide"}, "foci", "Reforge with Scarlet Hide (not confirmed for foci)"},
		{&Step{Kind: KindReforge, Material: "Crimson Iron"}, "quarterstaves", "Reforge with Crimson Iron"},
	} {
		if got := Title(tc.s, tc.class); got != tc.want {
			t.Errorf("Title(%s %+v, %q) = %q, want %q", tc.s.Kind, tc.s.Engine, tc.class, got, tc.want)
		}
	}
}

// detailsOf renders a with s as its only row and returns that row's Details.
func detailsOf(t *testing.T, a *Advice, s *Step) []string {
	t.Helper()
	a.Final, a.Patch, a.Steps = true, "1.0.0", []*Step{s}
	if a.Verdict.ID == 0 {
		a.Verdict = Verdict{ID: VNoGain}
	}
	return lineOf(t, Render(a, money), Title(s, a.Class)).Details
}

func eqLines(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", name, got, want)
	}
}

func TestRenderDetails(t *testing.T) {
	now := Valuation{Divine: 1.2, Confidence: High}

	divine := valued(KindDivine, "Divine Orb", "", -0.31, Loses)
	divine.Uses, divine.Cost = []Use{{Name: "Divine Orb", Each: 1, Known: true}}, 1
	divine.EV, divine.Ahead, divine.Behind, divine.Count = 1.89, 0.31, 0.44, DivineSamples
	eqLines(t, "divine", detailsOf(t, &Advice{Now: now}, divine), []string{
		"Rerolls every modifier value on the item, the good rolls too.", "Cost\t1 div", "Worth now\t1.2 div",
		"Worth after, on average\t1.9 div", "Chance of a profit\t31%", "Chance it ends worth less\t44%",
		"Valued over 200 sample rerolls."})
	divine.Unconfirmed = true
	if d := detailsOf(t, &Advice{Now: now}, divine); len(d) < 2 || d[1] != "What it does to fractured and desecrated values is not confirmed." {
		t.Errorf("unconfirmed divine: %q", d)
	}

	light := valued(KindLight, "", "", -0.35, Loses)
	light.Engine = lightEngine
	light.Uses = []Use{{Name: "Orb of Annulment", Each: 0.02, Known: true}, {Name: "Omen of Light", Each: 0.28, Known: true}}
	light.Cost, light.EV, light.Ahead, light.Behind, light.Count, light.Mods = 0.3, 1.1, 0, 1, 1, 1
	light.Outcomes = []Outcome{{P: 1, Removed: "13% increased Rarity of Items found"}}
	eqLines(t, "light", detailsOf(t, &Advice{Now: now}, light), []string{
		"Removes \"13% increased Rarity of Items found\", the item's desecrated modifier.", "Cost\t0.3 div",
		"Orb of Annulment 0.02 div and Omen of Light 0.28 div.", "Worth now\t1.2 div", "Worth after, on average\t1.1 div",
		"Chance of a profit\t0%", "Chance it ends worth less\t100%", "No outcome makes a profit.",
		"1 outcome from 1 modifier."})

	exalt := valued(KindExalt, "Exalted Orb", "Omen of Dextral Exaltation", 0.05, Gains)
	exalt.Uses = []Use{{Name: "Exalted Orb", Each: 0.01, Known: true}, {Name: "Omen of Dextral Exaltation", Known: false}}
	exalt.CostKnown, exalt.Count, exalt.Mods, exalt.Odds = false, 66, 16, OddsRough
	exalt.EV, exalt.Unvalued, exalt.Confidence = 0.4, 0.3, Low
	exalt.Likely = &Likely{Added: "+(16–30)% to Fire Resistance", Removed: "+52 to maximum Mana", P: 0.004, Value: 0.9}
	exalt.Outcomes = []Outcome{{P: 0.2, Why: PricedByDPS}, {P: 0.1, Why: NoTradeStat}, {P: 0.7, Value: Valuation{Divine: 0.4, Confidence: Low}}}
	eqLines(t, "exalt", detailsOf(t, &Advice{Now: Valuation{Divine: 0.35, Confidence: High}}, exalt), []string{
		"Cost\tprice unknown", "Exalted Orb 0.01 div and Omen of Dextral Exaltation price unknown.", "Worth now\t0.35 div",
		"Worth after, on average\t0.4 div", "Chance it ends worth more\t0%", "Chance it ends worth less\t0%",
		"The cost is not known, so no profit can be given.",
		"66 outcomes from 16 modifiers.", "Rough odds: some weights in this pool are estimates, not published.",
		"30% of outcomes cannot be valued (the weapon's damage after the craft cannot be worked out from its lines); they count as the lowest valued outcome, and never as more than the item is worth now."})
	exalt.CostKnown, exalt.Cost = true, 0.07
	if d := detailsOf(t, &Advice{Now: Valuation{Divine: 0.35, Confidence: High}}, exalt); !slices.Contains(d,
		"Most likely gain: +(16–30)% to Fire Resistance in place of \"+52 to maximum Mana\", under 1%, then worth about 0.9 div.") {
		t.Errorf("exalt with a removal: %q", d)
	}

	bone := sketch2().Steps[2]
	eqLines(t, "bone", detailsOf(t, &Advice{Now: Valuation{Divine: 0.35, Confidence: High}}, bone), []string{
		"Cost\t0.04 div", "It offers three modifiers and you keep one.", "Rough odds: the weights of desecrated modifiers are not published.",
		"At least one offer makes a profit\tat least 40% of bones", "+(16–30)% to Fire Resistance\tat least 12% of bones"})
	bone.Engine.Strength, bone.Engine.Name, bone.FullSide = "gnawed", "Gnawed Collarbone", "prefix"
	d := detailsOf(t, &Advice{Now: now}, bone)
	eqLines(t, "gnawed bone", d[len(d)-2:], []string{"Gnawed bones work up to item level 64.",
		"With the prefix side full, which side a bone adds to without a Necromancy omen is not confirmed."})
	bone.Engine.Strength, bone.Engine.Name, bone.FullSide = "ancient", "Ancient Collarbone", ""
	d = detailsOf(t, &Advice{Now: now}, bone)
	eqLines(t, "ancient bone", d[len(d)-1:], []string{"Ancient bones only offer modifiers of level 40 or more."})

	reforge := &Step{Kind: KindReforge, Material: "Vermilion Gold", Marks: []string{"13% increased Rarity of Items found"},
		Materials: []Material{{Name: "Vermilion Gold", Each: 0.5, Known: true}, {Name: "Auric Gold", Each: 1, Known: true, Floor: 35},
			{Name: "Eternal Gold", Floor: 50}},
		Uses: []Use{{Name: "Vermilion Gold", Each: 0.5, Known: true}}, Cost: 0.5, CostKnown: true, Odds: OddsNone, Standing: Unvalued}
	eqLines(t, "reforge", detailsOf(t, &Advice{Now: now, Class: "rings"}, reforge), []string{
		"This cannot be undone.", "Cost\t0.5 div", "Mark: \"13% increased Rarity of Items found\".",
		"Each mark becomes a random fractured modifier at the bench.", "The item must not be equipped.", "Vermilion Gold\t0.5 div",
		"Auric Gold\t1 div · level 35+",
		"Eternal Gold\tprice unknown · level 50+"})
	reforge.Material = "Crimson Iron"
	reforge.Materials = []Material{{Name: "Crimson Iron", Each: 0.2, Known: true}}
	d = detailsOf(t, &Advice{Now: now, Class: "bows"}, reforge)
	eqLines(t, "iron", d[len(d)-1:], []string{"Crimson Iron works up to item level 64."})

	light.Count, light.Mods = 66, 16
	if d := detailsOf(t, &Advice{Now: now}, light); !slices.Contains(d, "66 outcomes from 16 modifiers.") {
		t.Errorf("light 66/16: %q", d)
	}

	essence := valued(KindEssence, "Swift Alloy", "", -0.05, Loses)
	essence.Count, essence.Mods, essence.TierUnknown, essence.EV = 4, 1, true, 1.1
	d = detailsOf(t, &Advice{Now: now}, essence)
	i := slices.Index(d, "4 outcomes from 1 modifier.")
	if i < 0 || i+1 >= len(d) ||
		d[i+1] != "Tier not known: the game's tier for this essence modifier is not in the data, so it is valued as an unknown tier." {
		t.Errorf("essence with an unknown tier: %q", d)
	}

	// Before you list it: shown when QualityNote says so, 0% included.
	for _, tc := range []struct {
		quality int
		note    bool
	}{{12, true}, {0, true}, {12, false}} {
		lines := Render(&Advice{Final: true, Verdict: Verdict{ID: VNoGain}, Patch: "1.0.0", Now: now,
			Steps: []*Step{valued(KindExalt, "Exalted Orb", "", -0.1, Loses)}, Quality: tc.quality, QualityNote: tc.note}, money)
		i := slices.IndexFunc(lines, func(l Line) bool { return l.Text == "Before you list it" })
		if !tc.note {
			if i >= 0 {
				t.Errorf("quality %d without the note: a heading", tc.quality)
			}
			continue
		}
		want := "Quality is " + numfmt.Count(tc.quality) + "%: buyers see it as if it were 20%, so raising it does not change the price."
		if i < 0 || lines[i].Kind != "heading" || i+1 >= len(lines) || lines[i+1].Text != want || lines[i+1].Kind != "detail" ||
			lines[i+1].Indent != 1 || lines[i+2].Kind != "note" {
			t.Errorf("quality %d:\n%s", tc.quality, visible(lines))
		}
	}
}

func TestWriteTextAndDebug(t *testing.T) {
	var b bytes.Buffer
	lines := []Line{{Kind: "verdict", Text: "Leave it as it is."}, {Kind: "heading", Text: "Loses on average"},
		{Kind: "step", Text: "Divine Orb", Indent: 1, Right: "−0.31 div", Gain: -1, Details: []string{"Rerolls.", "Cost\t1 div"}}}
	if err := WriteText(&b, lines); err != nil {
		t.Fatal(err)
	}
	want := "Leave it as it is.\nLoses on average\n  Divine Orb  −0.31 div\n    Rerolls.\n    Cost  1 div\n"
	if b.String() != want {
		t.Errorf("WriteText:\n%q\nwant\n%q", b.String(), want)
	}

	a := sketch2()
	best := a.Steps[0]
	best.Outcomes = []Outcome{
		{P: 0.0518, Added: "+25(16-30)% to Fire Resistance", Value: Valuation{Divine: 0.9, Confidence: High}},
		{P: 0.2, Added: "+5 to Strength", Value: Valuation{Divine: 0.35, Confidence: Medium}},
		{P: 0.3, Added: "+3 to Dexterity", Removed: "12% increased Cast Speed", Value: Valuation{Divine: 0.1, Confidence: Low}},
		{P: 0.01, Added: "Adds 1 to 2 Physical Damage", Why: PricedByDPS},
	}
	variant := valued(KindExalt, "Exalted Orb", "", -0.01, Loses)
	variant.Ahead, variant.Behind = 0.05, 0.4
	unknown := valued(KindExalt, "Greater Exalted Orb", "", 0.2, Unvalued)
	unknown.CostKnown, unknown.Ahead, unknown.Behind = false, 0.1, 0.3
	best.Variants = []*Step{variant, unknown}
	a.Withheld = []string{"htc: perfect-essence/x: outcomes do not sum to 1"}
	b.Reset()
	if err := Debug(&b, a, money); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	order := []string{
		"--- variants ---",
		"Exalted Orb with Omen of Dextral Exaltation: net +0.05 div, ahead 34%, behind 41%, exact, high",
		"Exalted Orb: net −0.01 div, ahead 5%, behind 40%, exact, high",
		"Greater Exalted Orb: net not known (price unknown), ahead 10%, behind 30%, exact, high",
		"Preserved Collarbone:",
		"--- outcomes: Exalted Orb with Omen of Dextral Exaltation ---",
		"raises the value",
		"5.18%  0.9 div  high  +25(16-30)% to Fire Resistance",
		"same value",
		"20.00%  0.35 div  medium  +5 to Strength",
		"lowers the value",
		"30.00%  0.1 div  low  +3 to Dexterity in place of \"12% increased Cast Speed\"",
		"not valued",
		"1.00%  damage not known  Adds 1 to 2 Physical Damage",
		"--- outcomes: Chaos Orb with Omen of Whittling ---",
		"--- searches ---\nnone",
		"--- withheld ---\nhtc: perfect-essence/x: outcomes do not sum to 1",
		"--- reading ---\n(none)",
	}
	at := 0
	for _, s := range order {
		i := strings.Index(out[at:], s)
		if i < 0 {
			t.Errorf("Debug lacks %q after offset %d:\n%s", s, at, out)
			break
		}
		at += i + len(s)
	}
}

// TestRenderRealAdvice renders the advice for every fixture item and checks what any panel must hold:
// a verdict first, no empty or multi-line text, no number numfmt could not print ("–"), a right text on
// every row, facts in Details as one "label\tvalue".
func TestRenderRealAdvice(t *testing.T) {
	if testing.Short() {
		t.Skip("many full advices; slow under -race")
	}
	files, err := filepath.Glob(filepath.Join("testdata", "items", "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		for _, f := range []*fake{{costs: direCosts}, {value: fire(0.35, 0.95), costs: direCosts}} {
			lines := Render(advise(t, Inputs{Item: item(t, name), Value: f}), money)
			if len(lines) == 0 || lines[0].Kind != LineVerdict || lines[0].Text == "" {
				t.Fatalf("%s: first line %+v", name, lines[:min(1, len(lines))])
			}
			for _, l := range lines {
				texts := append([]string{l.Text, l.Right}, l.Details...)
				for _, s := range texts {
					if strings.Contains(s, "\n") {
						t.Errorf("%s: %q in %+v", name, s, l)
					}
				}
				// Numbers numfmt cannot print read "–": never in a right text or a fact's value
				// (modifier texts, which hold ranges like "+(6–30)%", are not checked).
				values := []string{l.Right}
				for _, d := range l.Details {
					if _, v, ok := strings.Cut(d, "\t"); ok {
						values = append(values, v)
					}
				}
				for _, v := range values {
					if strings.Contains(v, "–") || strings.Contains(v, "NaN") || strings.Contains(v, "Inf") {
						t.Errorf("%s: value %q in %+v", name, v, l)
					}
				}
				if l.Text == "" || l.Kind == LineStep && (l.Right == "" || len(l.Details) == 0) {
					t.Errorf("%s: line %+v", name, l)
				}
				for _, d := range l.Details {
					if strings.Count(d, "\t") > 1 {
						t.Errorf("%s: detail %q", name, d)
					}
				}
			}
		}
	}
}

// TestRenderUnknownCost is A1: a step whose cost is not known states no number that needs the cost.
func TestRenderUnknownCost(t *testing.T) {
	now := Valuation{Divine: 0.35, Confidence: High}
	exalt := valued(KindExalt, "Exalted Orb", "Omen of Dextral Exaltation", 0.05, Unvalued)
	exalt.Uses = []Use{{Name: "Exalted Orb", Each: 0.01, Known: true}, {Name: "Omen of Dextral Exaltation"}}
	exalt.CostKnown, exalt.Cost, exalt.EV, exalt.Ahead, exalt.Behind, exalt.Top = false, 0.01, 0.5, 0.3, 0.4, 1.1
	exalt.Count, exalt.Mods = 66, 16
	exalt.Likely = &Likely{Added: "+(16–30)% to Fire Resistance", P: 0.05, Value: 0.9}
	d := detailsOf(t, &Advice{Now: now}, exalt)
	i := slices.Index(d, "Chance it ends worth less\t40%")
	if !slices.Contains(d, "Chance it ends worth more\t30%") || i < 0 || i+1 >= len(d) ||
		d[i+1] != "The cost is not known, so no profit can be given." {
		t.Errorf("exalt: %q", d)
	}
	bone := sketch2().Steps[2]
	bone.CostKnown = false
	db := detailsOf(t, &Advice{Now: now}, bone)
	if !slices.Contains(db, "The cost is not known, so no profit can be given.") {
		t.Errorf("bone: %q", db)
	}
	for _, s := range append(d, db...) {
		for _, bad := range []string{"plus the cost", "Most likely gain", "at least", "One result in twenty", "gains more than the cost"} {
			if strings.Contains(s, bad) {
				t.Errorf("%q with an unknown cost", s)
			}
		}
	}
}

// TestRenderNotFinite is A3: a number that is not finite is never printed.
func TestRenderNotFinite(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	best := sketch2().Steps[0]
	best.EV, best.Ahead, best.Behind, best.Top = nan, inf, nan, inf
	a := &Advice{Final: true, Verdict: Verdict{ID: VBest}, Patch: "1.0.0", Now: Valuation{Divine: 0.35, Confidence: High},
		Steps: []*Step{best, valued(KindChaos, "Chaos Orb", "", nan, Loses), valued(KindAnnul, "Orb of Annulment", "", inf, Gains),
			valued(KindDivine, "Divine Orb", "", math.Inf(-1), Loses)}}
	lines := Render(a, money)
	for _, l := range lines {
		for _, s := range append([]string{l.Text, l.Right}, l.Details...) {
			if strings.Contains(s, "NaN") || strings.Contains(s, "Inf") || strings.Contains(s, "–") && !strings.Contains(s, "(") {
				t.Errorf("%q in %+v", s, l)
			}
		}
		switch l.Text {
		case "Worth after, on average", "Chance of a profit", "Chance it ends worth less", "One result in twenty is worth at least":
			t.Errorf("a fact with a value that is not finite: %+v", l)
		case "Chaos Orb", "Orb of Annulment", "Divine Orb":
			if l.Right != "not valued" || l.Gain != 0 { // no usable net (Revision 6 rule 3)
				t.Errorf("row %q: %q gain %d, want not valued, 0", l.Text, l.Right, l.Gain)
			}
		}
	}
	if !slices.ContainsFunc(lines, func(l Line) bool { return l.Text == "Estimated profit" && l.Right == "+0.05 div" }) {
		t.Errorf("the finite net is gone:\n%s", visible(lines))
	}
	var b bytes.Buffer
	if err := Debug(&b, a, money); err != nil || strings.Contains(b.String(), "NaN") || strings.Contains(b.String(), "Inf") {
		t.Errorf("Debug: %v\n%s", err, b.String())
	}
}

// TestRenderEmptyCases is A5.
func TestRenderEmptyCases(t *testing.T) {
	for name, a := range map[string]*Advice{
		"zero advice":       {},
		"best, no step":     {Final: true, Verdict: Verdict{ID: VBest}, Patch: "1.0.0", Blocked: []Blocked{{ID: NothingToMark}}},
		"best so far, none": {Verdict: Verdict{ID: VBest}},
	} {
		lines := Render(a, money)
		if len(lines) != 1 || lines[0].Kind != LineVerdict || lines[0].Text != "No craft advice." {
			t.Errorf("%s:\n%s", name, visible(lines))
		}
	}
	if got := Render(&Advice{Final: true, Verdict: Verdict{ID: VRarity}}, money)[0].Text; got != "No craft advice for this item yet." {
		t.Errorf("rarity without text: %q", got)
	}
	s := valued(KindExalt, "Exalted Orb", "", -0.1, Loses)
	s.EV = 0.3
	for _, d := range detailsOf(t, &Advice{Now: Valuation{Divine: 0.35, Confidence: High}}, s) {
		if strings.Contains(d, "outcomes from") || strings.Contains(d, "outcome from") {
			t.Errorf("Count 0: %q", d)
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

// TestRenderWritersAndMoney is A7: a writer's error is returned; a nil money writes divine.
func TestRenderWritersAndMoney(t *testing.T) {
	a := sketch2()
	if err := WriteText(failingWriter{}, Render(a, money)); err == nil || err.Error() != "disk full" {
		t.Errorf("WriteText: %v", err)
	}
	if err := Debug(failingWriter{}, a, money); err == nil || err.Error() != "disk full" {
		t.Errorf("Debug: %v", err)
	}
	if got, want := visible(Render(a, nil)), visible(Render(a, money)); got != want {
		t.Errorf("nil money:\n%s\nwant\n%s", got, want)
	}
}
