package craft

import "strings"

// The right column is the average gain or loss after costs. Keep the
// purchase price and the chance of a profitable roll beside the action.
func (r renderer) rollHint(s *Step) string {
	if s.Kind == KindReforge || !s.CostKnown || !finite(s.Cost) {
		return ""
	}
	hint := "Cost " + r.cost(s)
	if s.Why == Valued && !s.Ceiling && s.Kind != KindDesecrate && s.Odds != OddsOffers && s.Odds != OddsRough && withinUnvalued(s.Unvalued) && !s.Unconfirmed {
		if p, ok := pct(s.Ahead); ok {
			hint += "  ·  " + p + " chance of profit"
		}
	}
	return hint
}

// Give a reason for stopping without turning a losing route into instructions.
func (r renderer) skipped(steps []*Step) []Line {
	var out []Line
	for _, s := range steps {
		if s.Standing != Loses || !s.CostKnown || s.Ceiling || s.Why != Valued || s.Net >= 0 {
			continue
		}
		value, sign := r.right(s)
		if sign >= 0 {
			continue
		}
		if len(out) == 0 {
			out = append(out, Line{Kind: LineHeading, Text: "Average loss after costs"})
		}
		out = append(out, Line{Kind: LineFact, Text: Title(s, r.a.Class), Right: value, Gain: sign})
		if len(out) == 3 {
			break
		}
	}
	return out
}

func (r renderer) planComparison() []Line {
	p := r.a.Plan
	net, sign := r.signed(p.Net)
	why := "Two-step comparison"
	if sign < 0 {
		why = "Two steps · expected loss"
	}
	next := cmpOr(commonNext(p.Branches), "add or stop")
	d := details(r.planLines())
	return []Line{
		{Kind: LineHeading, Text: why},
		{Kind: LineStep, Text: p.First + "\n→ " + next, Right: net, Gain: min(sign, 0), Details: d,
			Hint: "Average net after costs  ·  " + share(p.Ahead) + " chance of profit"},
		{Kind: LineFact, Text: "Chance the item loses value", Right: share(p.Behind)},
		{Kind: LineFact, Text: "Maximum spend", Right: r.value(p.MaxCost)},
	}
}

func commonNext(branches []Branch) string {
	if len(branches) < 2 {
		return ""
	}
	next := branches[0].Next
	for _, b := range branches[1:] {
		if b.Next != next {
			return ""
		}
	}
	return strings.TrimSpace(next)
}

// In the game the omen has to be active before applying its currency.
// Explain the order only for a recommended craft.
func firstAction(s *Step) string {
	if s.Engine.OmenName != "" && s.Engine.Name != "" {
		return "Activate " + s.Engine.OmenName + ", then use " + s.Engine.Name + "."
	}
	switch s.Kind {
	case KindChaos:
		return "Replaces a random modifier. Check the item again after the roll."
	case KindExalt:
		return "Adds a random modifier. Check the item again after the roll."
	case KindAnnul:
		return "Removes one random modifier. Check what remains before spending more."
	}
	return ""
}
