package craft

import "slices"

// A bone offers a choice. Its chance of offering a profitable modifier
// cannot be ranked as an expected net against a single random roll.
func (ad *advisor) specialOffers(a *Advice) error {
	if ad.it == nil {
		return nil
	}
	it, p := ad.it, ad.p
	f := factsOf(it)
	var first *variant
	if f.desecrated > 0 {
		if f.desecratedIdx < 0 {
			return nil
		}
		first = &variant{kind: KindLight, step: lightStep}
		ad.price(first)
		if !ad.prepare(first) || len(first.outs) != 1 || first.outs[0].hyp == nil {
			return nil
		}
		p = first.outs[0].hyp
		var err error
		it, err = ad.in.Engine.Read(p)
		if err != nil || it == nil || it.Craftable() != nil || factsOf(it).desecrated != 0 {
			return ad.ctx.Err()
		}
		a.LightRemoval = first.outs[0].removed
	}
	if err := ad.ctx.Err(); err != nil {
		return err
	}
	listed, err := ad.in.Engine.Steps(it)
	if err != nil {
		return ad.ctx.Err()
	}
	for _, s := range listed {
		if err := ad.ctx.Err(); err != nil {
			return err
		}
		if s.Currency != "desecrate" || s.Strength == "gnawed" && it.Level > gnawedCap {
			continue
		}
		// Plain bones already appear under the normal single steps.
		if first == nil && !slices.Contains(bossOmens, s.Omen) {
			continue
		}
		v := &variant{kind: KindDesecrate, step: s}
		ad.price(v)
		if first != nil {
			v.cost += first.cost
			v.costKnown = v.costKnown && first.costKnown
			v.uses = append(slices.Clone(first.uses), v.uses...)
		}
		if a.BudgetDivine > 0 && v.costKnown && v.cost > a.BudgetDivine+eps {
			a.OverBudget++
			continue
		}
		d, err := ad.in.Engine.Outcomes(it, s)
		if err != nil || d.Exclusive || d.Offers != 3 {
			continue
		}
		prepare(v, d, p, it, ad.rules, ad.cache)
		if err := ad.valueVariant(v); err != nil {
			return err
		}
		a.SpecialOffers = append(a.SpecialOffers, evaluate(v, ad.vals[v], ad.v0, false))
	}
	return ad.ctx.Err()
}

func (r renderer) specialLines() []Line {
	a := r.a
	if len(a.SpecialOffers) == 0 {
		return nil
	}
	title := "Boss omens"
	if a.LightRemoval != "" {
		title = "Omen of Light followed by a bone"
	}
	lines := []Line{{Kind: LineHeading, Text: title, Right: "Total cost"}}
	if a.LightRemoval != "" {
		lines = append(lines, Line{Kind: LineDetail, Text: "Annulment with Omen of Light removes " + oneLine(a.LightRemoval) + ". Costs below include both steps."})
	}
	lines = append(lines, Line{Kind: LineDetail, Text: "Choose one of three offers. These odds are approximate and excluded from the recommendation."})
	for _, s := range a.SpecialOffers {
		name := Title(s, a.Class)
		row := Line{Kind: LineStep, Text: name, Right: r.cost(s), Details: append([]string{name}, details(r.stepLines(s, false))...)}
		lines = append(lines, row)
		note := "No profitable offer could be identified."
		switch {
		case !s.CostKnown:
			note = "Cannot estimate profit without the full cost."
		case s.Why != Valued:
			note = "The offers could not be priced."
		case s.AtLeast > 0:
			note = "Chance of a profitable offer · at least " + share(s.AtLeast)
		}
		lines = append(lines, Line{Kind: LineDetail, Indent: 1, Text: note})
	}
	return lines
}
