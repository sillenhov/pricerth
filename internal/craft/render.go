package craft

import (
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/numfmt"
)

// The kinds of panel line (spec §7; overlay spec §7.3 says how each looks).
const (
	LineVerdict LineKind = "verdict"
	LineFact    LineKind = "fact"
	LineDetail  LineKind = "detail"
	LineHeading LineKind = "heading"
	LineStep    LineKind = "step"
	LineNote    LineKind = "note"
)

// SummaryFact identifies the expected net and odds for the recommendation.
// Keep these labels in the renderer so the overlay need not parse the prose.
func (l Line) SummaryFact() bool {
	if l.Kind != LineFact {
		return false
	}
	switch l.Text {
	case factProfit, factAhead, factAheadNoCost, factBehind, prepNet, prepModelNet, prepMaxNet:
		return true
	}
	return false
}

const minus = "−" // U+2212, the sign of a loss (§9)

// The panel's texts that speak of profit (spec §9, Revision 8: the user's word). Profit is the net: the
// average worth after a step, minus the worth now and the step's cost. Each is written here only.
const (
	// roughEstimate is §9.3 line 13 (Revision 6 rule 5), on a row under Profitable whose net is above 0
	// and whose guarded net is not.
	roughEstimate = "Rough estimate: the profit does not hold if buyers pay half as much for each modifier as estimated."
	// lowPriceNote is the note before the two notes of §9.4 when V0's confidence is low (Revision 6 rule 5).
	lowPriceNote = "This item's price is a low-confidence estimate; profits and losses scale with it."
	// profitNote is the first note of §9.4: the definition of profit, then what values are.
	profitNote = "Profit is the average worth after a step, minus the worth now and the step's cost. " +
		"Values are this item's price, scaled by what its modifiers are worth after the craft."

	verdictNoProfit       = "Leave it as it is: no step makes a profit on average."                      // V7
	verdictNoValuedProfit = "Leave it as it is: no step that could be valued makes a profit on average." // V8

	headingProfitable     = "Profitable on average"      // §9.4 item 2 without a verdict step
	headingAlsoProfitable = "Also profitable on average" // §9.4 item 2 under a verdict step
	headingLoses          = "Loses on average"

	factProfit      = "Estimated profit"                   // §9.3 line 4a, the verdict's step only
	factAhead       = "Chance of a profit"                 // line 5
	factAheadNoCost = "Chance it ends worth more"          // line 5 when the cost is not known
	factBehind      = "Chance it ends worth less"          // line 6
	factFiller      = "Chance of a modifier buyers ignore" // line 7

	noOutcomeProfit = "No outcome makes a profit."          // line 9 without a gain
	offerProfit     = "At least one offer makes a profit"   // desecration
	noOfferProfit   = "No offer is known to make a profit." // desecration, a bound of 0
	costNotKnown    = "The cost is not known, so no profit can be given."
	debugOffer      = "an offer makes a profit in at least " // --debug, a desecration's variant line

	// The price above the panel is a bound (final wave, C1) and the price source is off (C2).
	verdictCeiling = "No step is recommended: the price above is a ceiling, so a profit cannot be valued." // V16
	ceilingRight   = "price is a ceiling"                                                                  // a step that would be profitable
	ceilingLine    = "Worked out from a ceiling, not from the item's price."                               // its details
	floorNote      = "The price above is a floor: profits may be larger."                                  // under the verdict
	costSourceOff  = "Craft costs come from poe.ninja, which is switched off in config.json."              // under the verdict
)

// headings of the row sections (§9.4), by Standing; a Best row that is not the verdict's sits with Gains.
var headings = map[Standing]string{
	Best:     headingAlsoProfitable,
	Gains:    headingAlsoProfitable,
	Unvalued: "Could not be valued",
	Loses:    headingLoses,
}

// shortWhy is the right text of a step that is not valued (§9.2).
var shortWhy = map[Why]string{
	TextNotKnown:     "text not known",
	PricedByDPS:      "damage not known",
	PricedByDefences: "defences not known",
	NoTradeStat:      "no trade stat",
	NoPrice:          "no price for this item",
	TookTooLong:      "took too long",
}

// longWhy is why outcomes are not valued, in a sentence (§6.1, §9.3 line 12).
var longWhy = map[Why]string{
	TextNotKnown:     "modifier text not known",
	PricedByDPS:      "the weapon's damage after the craft cannot be worked out from its lines",
	PricedByDefences: "the item's armour, evasion and energy shield after the craft cannot be worked out from its lines",
	NoTradeStat:      "no trade stat",
	NoPrice:          "no price for this item",
	TookTooLong:      "took too long",
}

// unconfirmedClasses are the item classes whose Reforge title says it is not confirmed for them (§5).
var unconfirmedClasses = []string{"wands", "staves", "sceptres", "foci"}

// Render writes the panel's lines for a (spec §9): the verdict, the verdict step's lines, the rows by
// section, what cannot be used, the quality line and the notes. Every amount goes through money.
func Render(a *Advice, money Money) []Line {
	if a == nil {
		return nil
	}
	if a.Verdict.ID == 0 || a.Verdict.ID == VBest && len(a.Steps) == 0 {
		return []Line{{Kind: LineVerdict, Text: "No craft advice."}} // never made by Advise (A5)
	}
	r := renderer{a: a, money: orDivine(money)}
	steps := slices.Clone(a.Steps)
	blocked := a.Blocked
	// The separate material comparison includes all grades, one mark
	// at a time. Avoid a second row charging for every target at once.
	if slices.ContainsFunc(a.Finishes, func(f Finish) bool { return f.Forgemark }) {
		steps = slices.DeleteFunc(steps, func(s *Step) bool { return s.Kind == KindReforge })
		blocked = slices.DeleteFunc(slices.Clone(blocked), func(b Blocked) bool { return b.ID == NothingToMark })
	}
	slices.SortStableFunc(steps, func(x, y *Step) int { return section(x) - section(y) })
	var verdictStep *Step
	if a.Verdict.ID == VBest && len(steps) > 0 {
		verdictStep, steps = steps[0], steps[1:]
	}
	lines := []Line{{Kind: LineVerdict, Text: r.verdict(verdictStep)}}
	if a.BudgetDivine > 0 {
		text := "Craft budget " + r.value(a.BudgetDivine)
		if a.OverBudget > 0 {
			text += fmt.Sprintf(" · %d over budget", a.OverBudget)
		}
		lines = append(lines, Line{Kind: LineDetail, Text: text})
	}
	if len(a.Steps) > 0 && a.PriceBound == BoundFloor {
		lines = append(lines, Line{Kind: LineDetail, Text: floorNote}) // C1
	}
	if (len(a.Steps) > 0 || len(a.Finishes) > 0 && len(a.BaseOptions) == 0) && a.CostSourceOff {
		lines = append(lines, Line{Kind: LineDetail, Text: costSourceOff}) // C2
	}
	if len(a.BaseOptions) > 0 {
		lines = append(lines, r.baseLines()...)
		return append(lines, r.finishLines()...)
	}
	if verdictStep != nil {
		if hint := firstAction(verdictStep); hint != "" {
			lines = append(lines, Line{Kind: LineDetail, Text: hint})
		}
		lines = append(lines, r.stepLines(verdictStep, true)...)
	}
	if a.Verdict.ID == VPlan {
		lines = append(lines, r.planLines()...)
	}
	lines = append(lines, r.marketLines()...)
	if a.Verdict.ID == VNoGain && len(a.Finishes) > 0 {
		lines = append(lines, r.skipped(steps)...)
	}
	if a.Plan != nil && a.Verdict.ID != VPlan {
		lines = append(lines, r.planComparison()...)
	}
	last := ""
	for _, s := range steps {
		h := headings[Standing(section(s))]
		if verdictStep == nil && (s.Standing == Gains || s.Standing == Best) {
			h = headingProfitable
			if a.Verdict.ID == VPlan {
				h = "Single-step alternatives"
			}
			if a.Verdict.ID == VMarketConflict {
				h = "Model estimates only"
			}
			// no verdict step: these are not "also" (Revision 6 rule 3)
		}
		if h != last {
			right := "Average net"
			if s.Standing == Unvalued {
				right = "Status"
			}
			lines = append(lines, Line{Page: "Rolls", Kind: LineHeading, Text: h, Right: right})
			last = h
		}
		right, gain := r.right(s)
		lines = append(lines, Line{Page: "Rolls", Kind: LineStep, Text: Title(s, a.Class), Hint: r.rollHint(s), Indent: 1, Right: right, Gain: gain,
			Details: details(r.stepLines(s, false))})
	}
	lines = append(lines, r.finishLines()...)
	special := r.specialLines()
	for i := range special {
		special[i].Page = "Bones"
		if a.LightRemoval == "" {
			special[i].Page = "Omens"
		}
	}
	lines = append(lines, special...)
	if len(blocked) > 0 {
		lines = append(lines, Line{Page: "Rolls", Kind: LineHeading, Text: "Cannot be used on this item", Right: "Reason"})
		for _, b := range blocked {
			title, right, sentence := blockedRow(b)
			lines = append(lines, Line{Page: "Rolls", Kind: LineStep, Text: title, Indent: 1, Right: right, Details: []string{sentence}})
		}
	}
	if a.QualityNote && len(a.Preparation) == 0 {
		lines = append(lines, Line{Kind: LineHeading, Text: "Before you list it"},
			Line{Kind: LineDetail, Indent: 1, Text: "Quality is " + strconv.Itoa(a.Quality) +
				"%: buyers see it as if it were 20%, so raising it does not change the price."})
	}
	if len(a.Steps) > 0 && a.Now.Confidence == Low {
		lines = append(lines, Line{Kind: LineNote, Text: lowPriceNote}) // Revision 6 rule 5
	}
	if len(a.Steps) > 0 || len(a.Blocked) > 0 {
		lines = append(lines,
			Line{Page: "Rolls", Kind: LineNote, Text: profitNote},
			Line{Page: "Rolls", Kind: LineNote, Text: "Odds from POE2 How To Craft, patch " + a.Patch + "."})
	}
	return r.preparation(lines)
}

// section is the §9.4 section of a row, as a Standing; a row without one counts as not valued.
func section(s *Step) int {
	if s.Standing == 0 {
		return int(Unvalued)
	}
	return int(s.Standing)
}

// orDivine is money, or plain divine amounts without one.
func orDivine(money Money) Money {
	if money != nil {
		return money
	}
	return func(v float64, sig int) string { return numfmt.Num(v, sig) + " div" }
}

// details turns a step's lines into hover details: facts as "label\tvalue".
func details(lines []Line) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l.Kind == LineFact {
			out = append(out, l.Text+"\t"+l.Right)
			continue
		}
		out = append(out, l.Text)
	}
	return out
}

type renderer struct {
	a     *Advice
	money Money
}

// verdict is the §9.1 line; best is the verdict's step under VBest.
func (r renderer) verdict(best *Step) string {
	v := r.a.Verdict
	switch v.ID {
	case VBase:
		if r.a.PriceBound == BoundCeiling {
			return "For resale, save your currency."
		}
		if b := basePick(r.a.BaseOptions); b != nil {
			return "Suggested upgrade · " + b.Name
		}
		return "No upgrade to recommend at current prices."
	case VPlan:
		return "Best plan · " + r.a.Plan.First
	case VMarketConflict:
		return "Hold off. Similar items are listed far below the model estimate."
	case VOverBudget:
		return "All priced options exceed your craft budget."
	case VFinishing:
		if len(r.a.Finishes) == 0 && r.a.OverBudget > 0 {
			return "All priced options exceed your craft budget."
		}
		return "Compare permanent changes before spending."
	case VTwiceCorrupted:
		return "Twice corrupted. No further corruption is available."
	case VCorrupted:
		if len(r.a.Finishes) > 0 {
			return "Already corrupted. A second corruption can destroy this item."
		}
		return "Corrupted. Ordinary crafting is locked."
	case VMirrored:
		return "Leave it as it is: mirrored copies cannot be modified."
	case VSanctified:
		return "Sanctified. Most crafting is locked."
	case VUnmodifiable:
		return "Leave it as it is: this item cannot be modified."
	case VUnidentified:
		return "Identify the item first."
	case VBest:
		title := ""
		if best != nil {
			title = Title(best, r.a.Class)
		}
		if !r.a.Final {
			return "Best so far: " + title + "."
		}
		return "Best next step: " + title + "."
	case VNoGain:
		if len(r.a.Finishes) > 0 {
			return "Keep it as it is. No reliable profit from ordinary crafts."
		}
		return verdictNoProfit
	case VNoValuedGain:
		return verdictNoValuedProfit
	case VNoneValued:
		return "No step could be valued well enough to recommend; the possible ones are below."
	case VNothingApplies:
		if len(r.a.Finishes) > 0 {
			return "Only permanent changes are available."
		}
		return "Leave it as it is: no craft the advisor knows applies to this item."
	case VRarity:
		if v.Text == "" {
			return "No craft advice for this item yet."
		}
		return "No craft advice for " + strings.ToLower(v.Text) + " items yet."
	case VClass:
		class := strings.ToLower(v.Text)
		if class == "" {
			class = "this item"
		}
		return "No craft advice for " + class + " yet."
	case VNoAdvice:
		if len(r.a.Finishes) > 0 {
			return strings.Replace(noAdvice(v), "No craft advice:", "No ordinary roll estimate ·", 1)
		}
		return noAdvice(v)
	case VNoPrice:
		if len(r.a.Finishes) > 0 {
			return "No item price to compare against. You can still check costs and risks."
		}
		return "No step can be valued: this item has no price."
	case VCeiling:
		return verdictCeiling
	}
	return ""
}

// noAdvice is V13 with its reason (§9.1).
func noAdvice(v Verdict) string {
	var reason string
	switch v.Reason {
	case PlainCopy:
		reason = "the copy has no modifier headers"
	case Unidentified:
		reason = numfmt.Plural(v.N, "modifier", "modifiers") + " could not be identified"
	case PendingForgemark:
		reason = "it has a pending Forgemark"
	case SlotsUncertain:
		reason = "open slots are not certain for this item"
		if v.Text != "" {
			reason += " (" + v.Text + ")"
		}
	case EngineMissing:
		reason = "the crafting engine could not be loaded"
	case NowNotValued:
		reason = "no listing is close enough to this item to value a craft"
	case BaseNotKnown:
		reason = "the crafting data has no base named " + v.Text
	case EngineTimeout:
		return "No craft advice: working out the odds took too long. Close this panel and press S to try again."
	case Refused:
		reason = reasonText(v.Text) // first letter lower-cased, no full stop at the end
	}
	if reason == "" {
		return "No craft advice."
	}
	return "No craft advice: " + reason + "."
}

// Title is a step's title (§9.2); class is Advice.Class, for the Reforge note of §5.
func Title(s *Step, class string) string {
	switch s.Kind {
	case KindDivine:
		return "Divine Orb"
	case KindReforge:
		t := "Reforge with " + s.Material
		if c := strings.ToLower(class); slices.Contains(unconfirmedClasses, c) {
			t += " (not confirmed for " + c + ")"
		}
		return t
	}
	name, omen := s.Engine.Name, s.Engine.OmenName
	if s.Kind == KindLight {
		name, omen = cmpOr(name, "Orb of Annulment"), cmpOr(omen, "Omen of Light")
	}
	if omen != "" {
		return name + " with " + omen
	}
	return name
}

func cmpOr(s, or string) string {
	if s == "" {
		return or
	}
	return s
}

// right is a row's right text and its colour (§9.2, Revision 6 rule 3): the first that applies
// of not valued, unknown cost (a loss before cost when it loses whatever it costs), rough odds
// (Assumed, desecration), more than 10% not valued as printed, R13 with a gain; else the net, in
// the neutral tone with ", rough" when the guarded net is not above 0, and in the neutral tone
// when it is a sampled net within its sampling noise.
func (r renderer) right(s *Step) (string, int) {
	switch {
	case s.Ceiling: // C1: a profit worked out from a ceiling
		return ceilingRight, 0
	case s.Why != Valued:
		return shortWhy[s.Why], 0
	case !s.CostKnown && losesBeforeCost(s):
		loss, gain := r.signed(lossBeforeCost(s)) // computed; "0 {unit}" when it neither gains nor loses
		return loss + " before cost", gain
	case !s.CostKnown:
		return "price unknown", 0
	case s.Kind == KindReforge:
		return "result is random", 0
	case s.Kind == KindDesecrate || s.Odds == OddsRough || s.Odds == OddsOffers:
		return "rough odds", 0
	case !withinUnvalued(s.Unvalued):
		return share(s.Unvalued) + " not valued", 0
	case !finite(s.Net):
		return "not valued", 0 // not made by evaluate: a valued step with a known cost has a finite net
	case s.Unconfirmed && display(placed(s)) > 0:
		return "not confirmed here", 0
	case closeCall(s): // within twice the sampling error, under Could not be valued
		return "too close to call", 0
	case rough(s):
		net, _ := r.signed(s.Net)
		return net + ", rough", 0 // the gain colour says "this holds"
	}
	return r.signed(s.Net)
}

// signed is {±m}: an amount with "+" or "−", and its colour.
func (r renderer) signed(v float64) (string, int) {
	switch d := display(v); {
	case d > 0:
		return "+" + r.money(v, numfmt.SigEstimate), 1
	case d < 0:
		return minus + r.money(-v, numfmt.SigEstimate), -1
	}
	return r.money(0, numfmt.SigEstimate), 0
}

func (r renderer) value(v float64) string { return r.money(v, numfmt.SigEstimate) }

// now is the worth now (V0) as the price above the panel reads it: "under {m}" from a ceiling, "over
// {m}" from a floor (final wave, C1).
func (r renderer) now(v float64) string {
	switch r.a.PriceBound {
	case BoundCeiling:
		return "under " + r.value(v)
	case BoundFloor:
		return "over " + r.value(v)
	}
	return r.value(v)
}

// cost is a step's cost, or "price unknown".
func (r renderer) cost(s *Step) string {
	if !s.CostKnown {
		return "price unknown"
	}
	return r.money(s.Cost, numfmt.SigQuoted)
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// share is a share for --debug: "not known" when it is not finite.
func share(v float64) string {
	if p, ok := pct(v); ok {
		return p
	}
	return "not known"
}

// pct is a share as the panel writes it; false when it is not finite (A3). A share within 1e-9
// of 1 prints 100%, one within 1e-9 of 0 prints 0% (a sum of chances carries rounding).
func pct(v float64) (string, bool) {
	switch {
	case math.Abs(v-1) < 1e-9:
		v = 1
	case math.Abs(v) < 1e-9:
		v = 0
	}
	return numfmt.Percent(v), finite(v)
}

func gainOf(v, than float64) int {
	switch a, b := display(v), display(than); {
	case a > b:
		return 1
	case a < b:
		return -1
	}
	return 0
}

// lineSet collects a step's lines (§9.3) at indent 1.
type lineSet []Line

func (l *lineSet) fact(label, value string, gain int) {
	*l = append(*l, Line{Kind: LineFact, Text: label, Indent: 1, Right: value, Gain: gain})
}

// factIf adds a fact whose value is known to be finite; a value that is not is left out (A3).
func (l *lineSet) factIf(ok bool, label, value string, gain int) {
	if ok {
		l.fact(label, value, gain)
	}
}

func (l *lineSet) detail(text string) { *l = append(*l, Line{Kind: LineDetail, Text: text, Indent: 1}) }

// oddsLine is the detail about a step's odds: rough odds say so; exact odds that rest partly on
// estimated weights say how much, when that rounds to 1% or more.
func oddsLine(l *lineSet, s *Step) {
	switch n := estimatedPct(s.AssumedShare); {
	case s.Odds == OddsRough:
		l.detail("Rough odds: some weights in this pool are estimates, not published.")
	case s.Odds == OddsExact && n >= 1:
		l.detail("About " + strconv.Itoa(n) + "% of these odds rest on estimated weights.")
	}
}

// estimatedPct is a share of estimated weights in whole percent; 0 when it is not finite.
func estimatedPct(share float64) int {
	if !finite(share) {
		return 0
	}
	return int(math.Round(share * 100))
}

// oddsWord is --debug's word for a step's odds, with the share of estimated weights when it
// rounds to 1% or more: "exact (17% estimated)".
func oddsWord(s *Step) string {
	if n := estimatedPct(s.AssumedShare); n >= 1 && (s.Odds == OddsExact || s.Odds == OddsRough) {
		return string(s.Odds) + " (" + strconv.Itoa(n) + "% estimated)"
	}
	return string(s.Odds)
}

// stepLines are the lines of a step (§9.3): the panel's lines for the verdict's step (verdict true),
// every other row's Details. A number that needs the cost is not stated when the cost is not known (A1);
// a fact whose value is not finite is left out (A3).
func (r renderer) stepLines(s *Step, verdict bool) []Line {
	var l lineSet
	if s.Kind == KindReforge {
		r.reforgeLines(&l, s)
		return l
	}
	switch s.Kind {
	case KindDivine:
		l.detail("Rerolls every modifier value on the item, the good rolls too.")
		if s.Unconfirmed {
			l.detail("What it does to fractured and desecrated values is not confirmed.")
		}
	case KindLight:
		if len(s.Outcomes) > 0 && s.Outcomes[0].Removed != "" {
			l.detail("Removes " + quoted(s.Outcomes[0].Removed) + ", the item's desecrated modifier.")
		}
	}
	l.factIf(!s.CostKnown || finite(s.Cost), "Cost", r.cost(s), 0)
	if len(s.Uses) >= 2 {
		parts := make([]string, len(s.Uses))
		for i, u := range s.Uses {
			parts[i] = u.Name + " price unknown"
			if u.Known && finite(u.Each) {
				parts[i] = u.Name + " " + r.money(u.Each, numfmt.SigQuoted)
			}
		}
		l.detail(numfmt.JoinAnd(parts) + ".")
	}
	if s.Kind == KindDesecrate {
		r.boneLines(&l, s)
		return l
	}
	if s.Why != Valued {
		// Not valued: only what is known without values.
		if s.Kind != KindDivine && s.Count > 0 {
			l.detail(outcomesLine(s))
		}
		oddsLine(&l, s)
		return l
	}
	now := r.a.Now.Divine
	l.factIf(finite(now), "Worth now", r.now(now), 0)
	l.factIf(finite(s.EV), "Worth after, on average", r.value(s.EV), gainOf(s.EV, now))
	if verdict {
		net, gain := r.signed(s.Net)
		l.factIf(finite(s.Net), factProfit, net, gain) // A2
	}
	ahead, ok := pct(s.Ahead)
	if s.CostKnown {
		l.factIf(ok, factAhead, ahead, 0)
	} else {
		l.factIf(ok, factAheadNoCost, ahead, 0) // a cost of 0: exactly "worth more than now"
	}
	behind, ok := pct(s.Behind)
	l.factIf(ok, factBehind, behind, 0)
	if !s.CostKnown {
		l.detail(costNotKnown)
	}
	if s.Ceiling {
		l.detail(ceilingLine) // C1: the numbers above are kept
	}
	if filler, ok := pct(s.Filler); s.Filler > 0 {
		l.factIf(ok, factFiller, filler, 0)
	}
	if s.CostKnown && finite(s.Top) && display(s.Top) > display(now+s.Cost) {
		l.fact("One result in twenty is worth at least", r.value(s.Top), 0)
	}
	if s.CostKnown && s.Kind != KindDivine {
		if line, ok := r.likelyLine(s.Likely); ok {
			l.detail(line)
		}
	}
	if s.Count > 0 {
		switch {
		case closeCall(s): // its own sentence ends the details
		case s.Kind == KindDivine:
			l.detail("Valued over " + strconv.Itoa(DivineSamples) + " sample rerolls.")
		default:
			l.detail(outcomesLine(s))
		}
	}
	if s.TierUnknown {
		l.detail("Tier not known: the game's tier for this essence modifier is not in the data, so it is valued as an unknown tier.")
	}
	oddsLine(&l, s)
	if u, ok := pct(s.Unvalued); s.Unvalued > 0 && ok {
		u += " of outcomes cannot be valued"
		if why := mainWhy(s.Outcomes); why != Valued {
			u += " (" + longWhy[why] + ")"
		}
		l.detail(u + "; they count as the lowest valued outcome, and never as more than the item is worth now.")
	}
	if standing(s) == Gains && rough(s) && !s.Ceiling { // under Gains only
		l.detail(roughEstimate)
	}
	if closeCall(s) {
		net, _ := r.signed(s.Net)
		l.detail("The average is " + net + " over " + strconv.Itoa(DivineSamples) + " sample rerolls, give or take " +
			r.value(2*s.SE) + ": too close to call.")
	}
	return l
}

// outcomesLine is §9.3 line 10, singular for 1 (Revision 4 item 15).
func outcomesLine(s *Step) string {
	return numfmt.Plural(s.Count, "outcome", "outcomes") + " from " + numfmt.Plural(s.Mods, "modifier", "modifiers") + "."
}

// likelyLine is §9.3 line 9; false when its numbers are not finite.
func (r renderer) likelyLine(l *Likely) (string, bool) {
	if l == nil {
		return noOutcomeProfit, true
	}
	if !finite(l.P) || !finite(l.Value) {
		return "", false
	}
	p, _ := pct(l.P)
	tail := ", " + p + ", then worth about " + r.value(l.Value) + "."
	added := oneLine(l.Added)
	switch {
	case l.Removed == "":
		return "Most likely gain: " + added + tail, true
	case added == "":
		return "Most likely gain: without " + quoted(l.Removed) + tail, true
	}
	return "Most likely gain: " + added + " in place of " + quoted(l.Removed) + tail, true
}

// mainWhy is the reason that carries the most chance among the outcomes that are not valued.
func mainWhy(outs []Outcome) Why {
	p := map[Why]float64{}
	for _, o := range outs {
		if o.Why != Valued {
			p[o.Why] += o.P
		}
	}
	best, bestP := Valued, 0.0
	for w := TextNotKnown; w <= TookTooLong; w++ {
		if p[w] > bestP {
			best, bestP = w, p[w]
		}
	}
	return best
}

// boneLines are a desecration's lines after its cost (§9.3).
func (r renderer) boneLines(l *lineSet, s *Step) {
	l.detail("It offers three modifiers and you keep one.")
	if slices.Contains(bossOmens, s.Engine.Omen) {
		l.detail("The engine assumes each eligible boss modifier has the same chance.")
	} else {
		l.detail("Rough odds: the weights of desecrated modifiers are not published.")
	}
	switch {
	case s.Why != Valued:
	case !s.CostKnown:
		l.detail(costNotKnown) // the bounds need the cost (A1)
	case s.AtLeast <= 0: // a bound of 0 is no bound
		l.detail(noOfferProfit)
	default:
		q, ok := pct(s.AtLeast)
		l.factIf(ok, offerProfit, "at least "+q+" of bones", 0)
		for _, o := range s.Offers[:min(3, len(s.Offers))] {
			x, ok := pct(o.AtLeast)
			l.factIf(ok, oneLine(o.Text), "at least "+x+" of bones", 0)
		}
		if r.a.PriceBound == BoundCeiling {
			l.detail(ceilingLine) // C1: these bounds are worked out from a ceiling
		}
	}
	switch s.Engine.Strength {
	case "gnawed":
		l.detail("Gnawed bones work up to item level 64.")
	case "ancient":
		l.detail("Ancient bones only offer modifiers of level 40 or more.")
	}
	if s.FullSide != "" {
		l.detail("With the " + s.FullSide + " side full, which side a bone adds to without a Necromancy omen is not confirmed.")
	}
}

// reforgeLines are Reforge's lines (§9.3).
func (r renderer) reforgeLines(l *lineSet, s *Step) {
	l.detail("This cannot be undone.")
	l.factIf(!s.CostKnown || finite(s.Cost), "Cost", r.cost(s), 0)
	for _, m := range s.Marks {
		l.detail("Mark: " + quoted(m) + ".")
	}
	l.detail("Each mark becomes a random fractured modifier at the bench.")
	l.detail("The item must not be equipped.")
	iron := false
	for _, m := range s.Materials {
		v := "price unknown"
		if m.Known {
			v = r.money(m.Each, numfmt.SigQuoted)
		}
		if m.Floor > 0 {
			v += " · level " + strconv.Itoa(m.Floor) + "+"
		}
		l.factIf(!m.Known || finite(m.Each), m.Name, v, 0)
		iron = iron || strings.HasSuffix(m.Name, " Iron")
	}
	if iron {
		l.detail("Crimson Iron works up to item level 64.")
	}
}

// quoted is a modifier's lines in quotes: "a", or "a" and "b" for a hybrid.
func quoted(text string) string {
	lines := strings.Split(text, "\n")
	for i, s := range lines {
		lines[i] = `"` + s + `"`
	}
	return numfmt.JoinAnd(lines)
}

// oneLine is a modifier's lines in a sentence: a, or a and b for a hybrid.
func oneLine(text string) string { return numfmt.JoinAnd(strings.Split(text, "\n")) }

// blockedRow is a "Cannot be used" row of §9.4: title, right text and the sentence for Details.
func blockedRow(b Blocked) (title, right, sentence string) {
	switch b.ID {
	case NoOpenSlot:
		title = cmpOr(b.Name, "Exalted Orb")
		return title, "no open slot", title + ": no open slot."
	case LevelTooLow:
		return b.Name, "item level too low",
			fmt.Sprintf("%s: no modifier of level %d or more can roll at item level %d.", b.Name, b.Floor, b.Level)
	case AlreadyDesecrated:
		return "Desecration", "already desecrated", "Desecration: the item already has a desecrated modifier (one per item)."
	case DesecrationNoSlot:
		return "Desecration", "no open slot", "Desecration: no open slot."
	case AlreadyCrafted:
		return "Essences and alloys", "already crafted",
			"Essences and alloys: the item already has a crafted modifier (one per item)."
	case WhittlingTied:
		return "Omen of Whittling", "not confirmed here",
			"Omen of Whittling: several modifiers share the lowest level; what Whittling does then is not confirmed."
	case WhittlingLowest:
		return "Omen of Whittling", "not confirmed here",
			"Omen of Whittling: the lowest-level modifier is " + b.What + "; what Whittling does then is not confirmed."
	case NothingToMark:
		return "Reforge", "no cheap target", "Every ordinary modifier carries value or affects a key search. Review the cost of giving one up."
	case ReforgeFractured:
		return "Reforge", "already fractured", "An existing fracture blocks new Forgemarks and Bloodmarks."
	}
	return "", "", ""
}

// WriteText writes lines as the --crafts text (§10): two spaces per indent, the text, two spaces and
// the right text; a row's Details under it one indent deeper, "label\tvalue" as "label  value".
func WriteText(w io.Writer, lines []Line) error {
	var b strings.Builder
	for _, l := range lines {
		indent := strings.Repeat("  ", l.Indent)
		b.WriteString(indent + l.Text)
		if l.Right != "" {
			b.WriteString("  " + l.Right)
		}
		b.WriteByte('\n')
		if l.Hint != "" {
			b.WriteString(indent + "  " + strings.ReplaceAll(l.Hint, "\n", "\n"+indent+"  ") + "\n")
		}
		for _, d := range l.Details {
			b.WriteString(indent + "  " + strings.Replace(d, "\t", "  ", 1) + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Debug writes the --debug --crafts sections of spec §10 from "--- variants ---" to "--- reading ---"
// (the engine line is main's: craft does not know the engine's commit).
func Debug(w io.Writer, a *Advice, money Money) error {
	if a == nil {
		return nil
	}
	r := renderer{a: a, money: orDivine(money)}
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	list := func(heading string, items []string) {
		line(heading)
		if len(items) == 0 {
			line("(none)")
		}
		for _, s := range items {
			line(strings.ReplaceAll(s, "\n", " / "))
		}
	}
	if m := a.Model; m != nil {
		fitted := "none"
		if m.HasFit {
			fitted = strconv.FormatFloat(m.Fitted, 'f', 2, 64)
		}
		line("value model: " + strconv.FormatFloat(m.Slope, 'f', 2, 64) + " per unit (" + numfmt.Plural(m.Listings, "listing", "listings") +
			", fitted " + fitted + "); now " + r.now(m.Now))
	}
	var variants []string
	for _, s := range a.Steps {
		for _, v := range append([]*Step{s}, s.Variants...) {
			variants = append(variants, r.variantLine(v))
		}
	}
	list("--- variants ---", variants)
	if a.Plan != nil {
		p := a.Plan
		line(fmt.Sprintf("--- plan: %s ---", p.First))
		line(fmt.Sprintf("net %.5g div, guarded %.5g div, mean spend %.5g div, max %.5g div", p.Net, p.Guarded, p.Cost, p.MaxCost))
		for _, b := range p.Branches {
			line(fmt.Sprintf("%s lose %s, %s, spend %.5g div", share(b.P), oneLine(b.Removed), cmpOr(b.Next, "stop"), b.Cost))
		}
	}
	for _, s := range a.SpecialOffers {
		line("--- offers: " + Title(s, a.Class) + " ---")
		r.outcomes(line, s)
	}
	for _, b := range a.BaseOptions {
		list("--- most likely rolls: "+b.Name+" ---", b.Outcomes)
	}
	for _, s := range a.Steps {
		line("--- outcomes: " + Title(s, a.Class) + " ---")
		r.outcomes(line, s)
	}
	if len(a.Searches) == 0 {
		line("--- searches ---")
		line("none") // spec Revision 5: no search ran
	} else {
		list("--- searches ---", a.Searches)
	}
	list("--- withheld ---", a.Withheld)
	list("--- reading ---", a.Reasons)
	_, err := io.WriteString(w, b.String())
	return err
}

// variantLine is one evaluated variant for --debug: "{title}: net {±m}, ahead {p}, behind {p},
// {odds}, {confidence}"; "net not known (price unknown)" when the cost is not known ("net {−m}
// before cost (price unknown)" when it loses before its cost, B.1); "net {±m} ±{m}" with a
// sampled step's error; ", guarded {±m}" when the guarded net (§6.3) prints differently. A
// desecration: "{title}: an offer makes a profit in at least {p} of bones, {odds},
// {confidence}", or "{title}: net not known (price unknown), {odds}, {confidence}" when its cost
// is not known.
func (r renderer) variantLine(s *Step) string {
	title := Title(s, r.a.Class) + ": "
	switch {
	case s.Why != Valued:
		return title + shortWhy[s.Why]
	case s.Kind == KindReforge:
		return title + "result is random"
	case s.Kind == KindDesecrate && !s.CostKnown: // no bound without the cost
		return title + "net not known (price unknown), " + string(s.Odds) + ", " + confidenceWord(s.Confidence)
	case s.Kind == KindDesecrate:
		return title + debugOffer + share(s.AtLeast) + " of bones, " +
			string(s.Odds) + ", " + confidenceWord(s.Confidence)
	}
	net, _ := r.signed(s.Net)
	if realError(s.SE, s.EV) { // no "±" for rounding noise
		net += " " + r.plusMinus(s.SE)
	}
	switch {
	case !s.CostKnown && losesBeforeCost(s):
		loss, _ := r.signed(lossBeforeCost(s))
		net = loss + " before cost (price unknown)"
	case !s.CostKnown:
		net = "not known (price unknown)" // A6
	case !finite(s.Net):
		net = "not known"
	case finite(s.Guarded) && display(s.Guarded) != display(s.Net):
		g, _ := r.signed(s.Guarded)
		net += ", guarded " + g // Revision 6 rule 1
	}
	return title + "net " + net + ", ahead " + share(s.Ahead) + ", behind " + share(s.Behind) + ", " +
		oddsWord(s) + ", " + confidenceWord(s.Confidence)
}

// plusMinus is a sampling error for --debug: "±{m}"; in divine when the panel's money turns an amount
// that small round ("350 per ex"), which reads as nothing like an error.
func (r renderer) plusMinus(v float64) string {
	if m := r.money(v, numfmt.SigEstimate); !strings.Contains(m, " per ") {
		return "±" + m
	}
	return "±" + numfmt.Num(v, numfmt.SigEstimate) + " div"
}

// outcomes lists a row's outcomes for --debug under the §6.3 headings, then those not valued, each
// "{p}  {value}  {confidence}  {text}" in the engine's order.
func (r renderer) outcomes(line func(string), s *Step) {
	if len(s.Outcomes) == 0 {
		line("(none)")
		return
	}
	now := r.a.Now.Divine // on the computed values, as the chances
	raises := func(o Outcome) bool { return o.Why == Valued && above(o.Value.Divine, now, now) }
	lowers := func(o Outcome) bool { return o.Why == Valued && below(o.Value.Divine, now, now) }
	groups := []struct {
		heading string
		in      func(o Outcome) bool
	}{
		{"raises the value", raises},
		{"same value", func(o Outcome) bool { return o.Why == Valued && !raises(o) && !lowers(o) }},
		{"lowers the value", lowers},
		{"not valued", func(o Outcome) bool { return o.Why != Valued }},
	}
	for _, g := range groups {
		first := true
		for _, o := range s.Outcomes {
			if !g.in(o) {
				continue
			}
			if first {
				line(g.heading)
				first = false
			}
			p := "not known"
			if finite(o.P) {
				p = strconv.FormatFloat(o.P*100, 'f', 2, 64) + "%"
			}
			if o.Why != Valued {
				line(p + "  " + shortWhy[o.Why] + "  " + outcomeText(o))
				continue
			}
			line(p + "  " + r.value(o.Value.Divine) + "  " + confidenceWord(o.Value.Confidence) + "  " + outcomeText(o))
		}
	}
}

// outcomeText is what an outcome does, on one line.
func outcomeText(o Outcome) string {
	added := strings.ReplaceAll(o.Added, "\n", " / ")
	switch {
	case o.Added == "" && o.Removed == "":
		return "(no change)"
	case o.Removed == "":
		return added
	case o.Added == "":
		return "without " + quoted(o.Removed)
	}
	return added + " in place of " + quoted(o.Removed)
}

func confidenceWord(c Confidence) string {
	switch c {
	case High:
		return "high"
	case Medium:
		return "medium"
	case Low:
		return "low"
	}
	return "not valued"
}
