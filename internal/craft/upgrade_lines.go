package craft

import (
	"fmt"
	"math"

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
		p := &a.Preparation[i]
		for _, q := range []*PrepQuote{p, p.withQuality} {
			if q != nil && q.Supported() && q.Net() > net && q.After.Low > q.Current.High+q.Cost && (a.BudgetDivine <= 0 || q.Cost <= a.BudgetDivine) {
				best, net = q, q.Net()
			}
		}
	}
	return best
}

// A sale comparison always uses a pair of prices from the same source.
// Independent stage comparisons take precedence over a projection from
// the original valuation. A separate search is only a cross-check.
type prepSale struct {
	now, after  float64
	independent bool
}

func (a *Advice) sale(q *PrepQuote) prepSale {
	if a.PriceBound != BoundNone {
		return prepSale{now: a.prepPrice}
	}
	if q.Current.Supported && q.After.Supported {
		return prepSale{q.Current.Fair, q.After.Fair, true}
	}
	return prepSale{a.prepPrice, q.modeled, false}
}

func (s prepSale) net(q *PrepQuote) (float64, bool) {
	if !q.Known || !(s.now > 0 && s.after > 0) {
		return 0, false
	}
	n := s.after - s.now - q.Cost
	return n, finite(n)
}

const (
	prepNet      = "Net after materials"
	prepModelNet = "Estimated net after materials"
	prepMaxNet   = "Net at full cost"
)

func (r renderer) prepNetLine(q *PrepQuote, s prepSale) Line {
	title := prepNet
	if q.UpperBound {
		title = prepMaxNet
	} else if !s.independent {
		title = prepModelNet
	}
	n, ok := s.net(q)
	if !ok {
		if !q.UpperBound {
			title = prepNet
		}
		return Line{Kind: LineFact, Text: title, Right: "Unknown"}
	}
	// Use the precision of the bill so the displayed arithmetic reconciles.
	amount := r.money(math.Abs(n), numfmt.SigQuoted)
	sign := 0
	if n < 0 {
		amount, sign = minus+amount, -1
	} else if n > 0 {
		amount = "+" + amount
		if s.independent && q.After.Low > q.Current.High+q.Cost {
			sign = 1
		}
	}
	return Line{Kind: LineFact, Text: title, Right: amount, Gain: sign}
}

func (r renderer) breakEven(q *PrepQuote, s prepSale) string {
	if !q.Known || !(s.now > 0) || !finite(s.now+q.Cost) {
		return "Unknown"
	}
	amount := r.money(s.now+q.Cost, numfmt.SigQuoted)
	switch r.a.PriceBound {
	case BoundCeiling:
		return "Under " + amount
	case BoundFloor:
		return "Over " + amount
	}
	return amount
}

func (r renderer) prepComparison(q *PrepQuote, s prepSale, combined bool) []Line {
	var out []Line
	if !combined || s.independent {
		switch {
		case s.now > 0 && s.after > 0:
			label := "Sell now → after upgrade"
			if s.independent {
				label = "Comparable asks · now → after"
			}
			out = append(out, Line{Kind: LineFact, Text: label, Right: r.money(s.now, numfmt.SigQuoted) + " → " + r.money(s.after, numfmt.SigQuoted)})
		case s.now > 0:
			out = append(out, Line{Kind: LineFact, Text: "Sell now", Right: r.now(s.now)})
		}
	}
	label, be := "Total material cost", "Break-even sale"
	if combined {
		label = "Total including quality"
	} else if q.UpperBound {
		label = fmt.Sprintf("%d × %s", q.Count, q.Material)
	}
	cost := r.prepCost(q.Cost, q.Known)
	if q.UpperBound {
		be = "Break-even at full cost"
		if q.Known {
			cost = "Up to " + cost
		}
	}
	out = append(out, Line{Kind: LineFact, Text: label, Right: cost}, Line{Kind: LineFact, Text: be, Right: r.breakEven(q, s)})
	switch {
	case !q.Known:
		out = append(out, Line{Kind: LineNote, Text: "Missing material prices prevent a net estimate."})
	case r.a.PriceBound != BoundNone:
		out = append(out, Line{Kind: LineNote, Text: "Only a price bound is available. Profit is unknown."})
	case !(s.now > 0 && s.after > 0):
		out = append(out, Line{Kind: LineNote, Text: "Too few comparable sellers to estimate the resale gain."})
	case q.UpperBound && !s.independent:
		out = append(out, Line{Kind: LineNote, Text: "Prices already assume 20% quality. No extra resale value counted."})
	case s.independent && q.Net() > 0 && q.After.Low <= q.Current.High+q.Cost:
		out = append(out, Line{Kind: LineNote, Text: "The price ranges overlap after costs. Profit is uncertain."})
	case !s.independent && s.after > s.now+q.Cost:
		out = append(out, Line{Kind: LineNote, Text: "Possible gain only. Comparable listings do not confirm a profit."})
	}
	return out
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
	case q.Material != socketOrb:
		label = "Insert " + label
	}
	out = append(out, Line{Kind: LineFact, Text: label, Right: r.prepCost(q.Cost-q.SocketCost, q.MaterialKnown)})
	if p := q.Preview; p.Value > 0 {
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
		out = append(out, Line{Kind: LineFact, Text: fmt.Sprintf("Separate search · %d of %d close", p.Like, p.Sellers), Right: estimate},
			Line{Kind: LineNote, Text: "Different listings make the gain uncertain."})
	}
	return out
}

func (r renderer) prepLines(q, best *PrepQuote) []Line {
	s := r.a.sale(q)
	f := q.withQuality
	if f != nil && r.a.BudgetDivine > 0 && (!f.Known || f.Cost > r.a.BudgetDivine) {
		f = nil
	}
	// If only the complete route qualifies, show its net first. A loss at
	// the intermediate stage must not become the recommendation's net.
	if f != nil && best == f {
		fs := r.a.sale(f)
		lines := []Line{{Kind: LineHeading, Text: f.Action + " · " + f.Change}, r.prepNetLine(f, fs)}
		lines = append(lines, r.prepComparison(f, fs, true)...)
		lines = append(lines, r.prepSteps(q)...)
		return append(lines, r.qualityMaterials(q, f))
	}
	title, what := "Rune preview", "runes"
	switch {
	case q.UpperBound:
		title, what = "Optional quality", "quality"
	case q.Material == socketOrb:
		title, what = "Socket preview", "sockets"
	case q.Sockets > 0:
		what = "sockets and runes"
	}
	if best != nil {
		title = best.Action
	} else if net, ok := s.net(q); ok && net < 0 {
		title = "Skip " + what + " for resale"
	}
	if q.Change != "" {
		title += " · " + q.Change
	}
	lines := []Line{{Kind: LineHeading, Text: title}, r.prepNetLine(q, s)}
	lines = append(lines, r.prepComparison(q, s, false)...)
	if !q.UpperBound {
		lines = append(lines, r.prepSteps(q)...)
	}
	if f != nil {
		fs := r.a.sale(f)
		if !fs.independent {
			fs = prepSale{now: s.now, after: s.after}
		}
		title := "Optional quality"
		if change := statChange(q.Item, f.Item); change != "" {
			title += " · " + change
		}
		lines = append(lines, Line{Kind: LineHeading, Text: title}, r.qualityMaterials(q, f))
		lines = append(lines, r.prepNetLine(f, fs))
		lines = append(lines, r.prepComparison(f, fs, true)...)
	}
	return lines
}

func (r renderer) qualityMaterials(q, f *PrepQuote) Line {
	return Line{Kind: LineFact, Text: fmt.Sprintf("Up to %d × %s", f.Count, f.Material), Right: r.prepCost(f.Cost-q.Cost, f.MaterialKnown)}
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
	} else {
		for i := range a.Preparation {
			if a.Preparation[i].withQuality == best {
				q = &a.Preparation[i]
				break
			}
		}
	}
	var options []Line
	if q != nil {
		options = r.prepLines(q, best)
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
		if x == q || x.Material == socketOrb && q != nil && q.Sockets > 0 {
			continue
		}
		if x.UpperBound && q != nil && q.withQuality != nil && (a.BudgetDivine <= 0 || q.withQuality.Known && q.withQuality.Cost <= a.BudgetDivine) {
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
		s := a.sale(x)
		net := r.prepNetLine(x, s)
		hint := cost
		if x.Known {
			hint = "Cost " + cost
			if x.UpperBound {
				hint = "Max cost " + cost
			}
		}
		if x.Known && s.now > 0 {
			hint += " · Break even at " + r.breakEven(x, s)
		}
		if !s.independent && net.Right != "Unknown" {
			hint += " · Model estimate"
		}
		alternatives = append(alternatives, Line{Page: "Rolls", Kind: LineStep, Text: label, Right: net.Right, Gain: net.Gain, Hint: hint})
	}
	if len(alternatives) != 0 {
		lines = append(lines, Line{Page: "Rolls", Kind: LineHeading, Text: "Other upgrades", Right: "Net after cost"})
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
