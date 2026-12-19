package craft

import (
	"fmt"

	"pricerth/internal/numfmt"
	"pricerth/internal/price"
)

func (r renderer) prepCost(v float64, known bool) string {
	if !known {
		return "Cost unknown"
	}
	return r.money(v, numfmt.SigQuoted)
}

// Only independent, comparable stages with separated price ranges can
// replace the ordinary recommendation. The preview has no vote.
func (a *Advice) profitablePrep() *PrepQuote {
	var best *PrepQuote
	net := 0.
	if a.Verdict.ID == VBest && len(a.Steps) > 0 {
		net = a.Steps[0].Net
	}
	if a.Verdict.ID == VPlan && a.Plan != nil {
		net = a.Plan.Net
	}
	if a.PriceBound != BoundNone || a.Verdict.ID == VMarketConflict {
		return nil
	}
	for i := range a.Preparation {
		q := &a.Preparation[i]
		if q.Supported() && q.Net() > net && q.After.Low > q.Current.High+q.Cost && (a.BudgetDivine <= 0 || q.Cost <= a.BudgetDivine) {
			best, net = q, q.Net()
		}
	}
	return best
}

func (r renderer) prepSteps(q *PrepQuote) []Line {
	var out []Line
	if q.Sockets > 0 {
		out = append(out, Line{Kind: LineFact, Text: fmt.Sprintf("1. Add sockets · %d × %s", q.Sockets, socketOrb), Right: r.prepCost(q.SocketCost, q.SocketKnown)})
	}
	label := fmt.Sprintf("%d × %s", q.Count, q.Material)
	switch {
	case q.Sockets > 0:
		label = "2. Insert " + label
	case q.UpperBound:
		label = "Up to " + label
	case q.Material != socketOrb:
		label = "Insert " + label
	}
	out = append(out, Line{Kind: LineFact, Text: label, Right: r.prepCost(q.Cost-q.SocketCost, q.MaterialKnown)})
	if q.Sockets > 0 {
		out = append(out, Line{Kind: LineFact, Text: "Total material cost", Right: r.prepCost(q.Cost, q.Known)})
	}
	if q.Supported() && r.a.PriceBound == BoundNone {
		out = append(out, Line{Kind: LineFact, Text: "Comparable asks", Right: r.value(q.Current.Fair) + " → " + r.value(q.After.Fair)})
		net, sign := r.signed(q.Net())
		out = append(out, Line{Kind: LineFact, Text: "Estimated net after materials", Right: net, Gain: sign})
		if q.After.Low <= q.Current.High+q.Cost && q.Net() > 0 {
			out = append(out, Line{Kind: LineNote, Text: "The price ranges overlap after costs. Profit is uncertain."})
		}
	} else if q.UpperBound {
		out = append(out, Line{Kind: LineNote, Text: "The price comparison already assumes 20% quality."})
	} else if p := q.Preview; p.Value > 0 {
		qualifier := "About "
		switch p.Basis {
		case price.BasisAbove:
			qualifier = "Over "
		case price.BasisBelow:
			qualifier = "Under "
		}
		estimate := qualifier + r.value(p.Value)
		if p.Basis == price.BasisSimilar && p.Low > 0 && p.High > price.WideSpreadRatio*p.Low {
			estimate = r.value(p.Low) + " – " + r.value(p.High)
		}
		out = append(out, Line{Kind: LineFact, Text: "After runes · separate search", Right: estimate},
			Line{Kind: LineNote, Text: fmt.Sprintf("%d sellers · %d close. Different listings make the gain uncertain.", p.Sellers, p.Like)})
	} else {
		out = append(out, Line{Kind: LineNote, Text: "Too few comparable sellers to estimate the resale gain."})
	}
	return out
}

func (r renderer) preparation(lines []Line) []Line {
	a := r.a
	rolls := r.openRolls()
	if len(a.Preparation) == 0 && len(rolls) == 0 {
		return lines
	}
	best := a.profitablePrep()
	q := best
	if q == nil {
		q = examplePrep(a.Preparation, a.BudgetDivine)
	}
	var options []Line
	if q != nil {
		title := "Rune preview"
		if q.UpperBound {
			title = "Optional quality"
		}
		if best != nil {
			title = best.Action
		}
		if q.Change != "" {
			title += " · " + q.Change
		}
		options = append(options, Line{Kind: LineHeading, Text: title})
		options = append(options, r.prepSteps(q)...)
	}
	for i := range a.Preparation {
		x := &a.Preparation[i]
		if q == nil || !x.UpperBound || x == q || a.BudgetDivine > 0 && (!x.Known || !q.Known || x.Cost+q.Cost > a.BudgetDivine) {
			continue
		}
		full := *q.Item
		full.Quality = 20
		if props, ok := price.ProjectProperties(q.Item, &full); ok {
			full.Properties = props
			if change := statChange(q.Item, &full); change != "" {
				cost := r.prepCost(x.Cost, x.Known)
				if x.Known {
					cost = "Up to " + cost + " extra"
				}
				options = append(options, Line{Kind: LineFact, Text: fmt.Sprintf("Then up to %d × %s · %s", x.Count, x.Material, change), Right: cost})
			}
		}
	}
	options = append(options, rolls...)
	switch a.Verdict.ID {
	case VNoGain, VNoValuedGain, VNoneValued, VNothingApplies:
		if len(options) > 0 {
			if q != nil {
				options[0].Kind = LineVerdict
			} else {
				options = append([]Line{{Kind: LineVerdict, Text: "No clear profit · optional rolls"}}, options...)
			}
			lines = append(options, lines[1:]...)
		}
	default:
		if best != nil {
			options[0].Kind = LineVerdict
			lines = append(append(options, Line{Kind: LineHeading, Text: "Other crafting options"}), lines...)
		} else {
			lines = append(lines, options...)
		}
	}
	var alternatives []Line
	for i := range a.Preparation {
		x := &a.Preparation[i]
		if x == q || x.UpperBound || x.Material == socketOrb && q != nil && q.Sockets > 0 {
			continue
		}
		label := x.label()
		if x.Change != "" {
			label += " · " + x.Change
		}
		cost := r.prepCost(x.Cost, x.Known)
		if a.BudgetDivine > 0 && x.Known && x.Cost > a.BudgetDivine {
			cost += " · over budget"
		}
		alternatives = append(alternatives, Line{Page: "Rolls", Kind: LineFact, Text: label, Right: cost})
	}
	if len(alternatives) != 0 {
		lines = append(lines, Line{Page: "Rolls", Kind: LineHeading, Text: "Other socket options", Right: "Total cost"})
		lines = append(lines, alternatives...)
	}
	return lines
}

func (a *Advice) plainRoll(kind Kind) *Step {
	var pick *Step
	consider := func(s *Step) {
		if s.Kind != kind || s.Engine.Omen != "" || s.Engine.Name == "" || kind == KindExalt && s.Engine.Name != "Exalted Orb" ||
			a.BudgetDivine > 0 && (!s.CostKnown || s.Cost > a.BudgetDivine) {
			return
		}
		if pick == nil || s.CostKnown && (!pick.CostKnown || s.Cost < pick.Cost) {
			pick = s
		}
	}
	for _, s := range a.Steps {
		if s.Kind != kind {
			continue
		}
		consider(s)
		for _, v := range s.Variants {
			consider(v)
		}
	}
	return pick
}

func openLabel(prefixes, suffixes int) string {
	if prefixes > 0 && suffixes > 0 {
		return fmt.Sprintf("Open slots · %d prefix / %d suffix", prefixes, suffixes)
	}
	n, side := suffixes, "suffix"
	if prefixes > 0 {
		n, side = prefixes, "prefix"
	}
	if n > 1 {
		side += "es"
	}
	return fmt.Sprintf("%d open %s", n, side)
}

func (r renderer) openRolls() []Line {
	a := r.a
	if a.OpenPrefixes+a.OpenSuffixes <= 0 || a.Verdict.ID == VBest || a.Verdict.ID == VPlan {
		return nil
	}
	var rolls []Line
	for _, kind := range []Kind{KindExalt, KindDesecrate} {
		s := a.plainRoll(kind)
		if s == nil {
			continue
		}
		what := "Random modifier"
		if a.OpenPrefixes == 0 {
			what = "Random suffix"
		} else if a.OpenSuffixes == 0 {
			what = "Random prefix"
		}
		hint := "Profit chance unknown."
		valued := a.PriceBound == BoundNone && s.CostKnown && s.Why == Valued && finite(s.Cost)
		if kind == KindDesecrate {
			what = "Desecrate · choose 1 of 3"
			hint = "Offer odds are estimates."
			if valued && s.AtLeast > 0 && len(s.Offers) > 0 {
				hint = "Possible offer · " + oneLine(s.Offers[0].Text) + " (rough odds)"
			}
			if s.FullSide != "" {
				hint += "\nWhich side gets the modifier is unconfirmed."
			}
		} else if valued && s.Odds == OddsExact && withinUnvalued(s.Unvalued) && finite(s.Net) {
			net, _ := r.signed(s.Net)
			hint = "Estimated " + share(s.Ahead) + " chance of profit · average net " + net
			if s.Unvalued > eps {
				hint += " · " + share(s.Unvalued) + " unpriced"
			}
			if s.Likely != nil && s.Likely.Added != "" && s.Likely.Value > 0 {
				hint += "\nExample · " + oneLine(s.Likely.Added) + " → " + r.value(s.Likely.Value)
			}
		}
		extra := details(r.stepLines(s, false))
		if a.PriceBound != BoundNone {
			extra = []string{"The price is a bound. Recheck after rolling to compare new listings."}
		}
		rolls = append(rolls, Line{Kind: LineStep, Text: Title(s, a.Class) + " · " + what, Right: r.cost(s), Hint: hint, Details: extra})
	}
	if len(rolls) == 0 {
		return nil
	}
	title := openLabel(a.OpenPrefixes, a.OpenSuffixes)
	if a.OpenPrefixes+a.OpenSuffixes == 1 {
		title += " · pick one or leave open"
	} else {
		title += " · risky alternatives"
	}
	return append([]Line{{Kind: LineHeading, Text: title, Right: "Cost per try"}}, rolls...)
}
