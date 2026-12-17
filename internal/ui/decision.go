package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

type decisionView struct {
	sale   string
	result *decisionReport
}

type decisionInputs struct {
	check, offers *price.Result
	generation    int
	sale, budget  float64
	blank         string
	manual        bool
}
type decisionReport struct {
	decisionInputs
	scan   flipScan
	craft  *flip
	starts []reversePlan
	reason string
}

func (vm *viewModel) decisionInputs() (decisionInputs, error) {
	d := &vm.desk
	in := decisionInputs{check: vm.res, offers: vm.candidateSource(), generation: vm.target.generation, blank: d.reverse.blank}
	if !vm.canSpend() {
		return in, fmt.Errorf("Review the current item, locks and project budget in Plan first.")
	}
	if d.budget != "" {
		n, err := readAmount(d.budget)
		if err != nil {
			return in, err
		}
		in.budget = n
	}
	if s := vm.sessions.current; s != nil && s.Budget > 0 {
		spent, _ := s.Spent()
		if in.budget == 0 || in.budget > s.Budget-spent {
			in.budget = s.Budget - spent
		}
	}
	if in.blank != "" {
		if _, err := readAmount(in.blank); err != nil {
			return in, err
		}
	}
	if d.decision.sale != "" {
		n, err := readAmount(d.decision.sale)
		if err != nil || n <= 0 {
			return in, fmt.Errorf("Enter a positive sale value or leave it blank.")
		}
		in.sale, in.manual = n, true
	} else if r := vm.res; r != nil && r.Suggestions != nil && r.BoundKind == price.BoundNone && r.Basis == price.BasisSimilar {
		in.sale = r.Suggestions.Fair
	}
	return in, nil
}

// Rank viable routes for a single owned item by probability of beating
// the sale alternative, breaking ties on the conservative net return.
func bestImprovement(routes []flip) *flip {
	var best *flip
	for _, f := range routes {
		if !f.viable() {
			continue
		}
		if best == nil || f.chance > best.chance+1e-8 || f.chance >= best.chance-1e-8 && f.margin > best.margin {
			best = &f
		}
	}
	return best
}

func (vm *viewModel) compareDecision() {
	d := &vm.desk
	v := &d.decision
	in, err := vm.decisionInputs()
	p := vm.plannerForItem()
	if err != nil {
		d.problem = err.Error()
		vm.redraw()
		return
	}
	if p == nil || in.check == nil || in.offers == nil || vm.target.solving {
		d.problem = "Wait for the checked item and modifier data."
		vm.redraw()
		return
	}
	v.result = nil
	keep := slices.Clone(vm.target.keep)
	it, summarize := vm.item, vm.summarize
	report := &decisionReport{decisionInputs: in, scan: flipScan{source: in.offers, budget: in.budget}}
	options, _ := vm.reverseInputs()
	base := p.Blank()
	options = slices.DeleteFunc(options, func(c candidate) bool {
		name := c.item.BaseType
		if c.item.Rarity == "Magic" {
			name = c.item.MagicBaseType()
		}
		return c.cost <= 0 || !strings.EqualFold(name, base.BaseType) || in.budget > 0 && c.cost > in.budget ||
			c.offer != nil && (c.offer.Stuck || in.check.IsOwn(*c.offer) || in.check.OwnListing != nil && c.offer.Seller != "" && strings.EqualFold(in.check.OwnListing.Seller, c.offer.Seller))
	})
	slices.SortStableFunc(options, func(a, b candidate) int { return cmp.Compare(a.cost, b.cost) })
	options = options[:min(6, len(options))]
	if in.blank != "" {
		n, _ := readAmount(in.blank)
		options = append(options, candidate{name: "Clean " + base.BaseType, item: base, cost: n})
	}
	vm.runJob("Checking sale, crafting and replacement costs…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if in.sale > 0 && summarize != nil {
			original := price.Listing{Item: summarize(it)}
			if original.Item != nil {
				routes, err := report.scan.evaluate(ctx, p, candidate{item: it}, original, summarize, keep, in.sale)
				if err != nil {
					return nil, err
				}
				report.craft = bestImprovement(routes)
			}
		}
		if goals, err := p.Recipe(nil); err != nil {
			report.reason = err.Error()
		} else if len(options) > 0 {
			plans, err := compareStarts(ctx, p, goals, options, craft.Economics{Budget: in.budget})
			if err != nil {
				return nil, err
			}
			report.starts = plans
		}
		return func() { v.result = report }, ctx.Err()
	})
}

func (vm *viewModel) saleRows() ([]formRow, []formRow) {
	d := &vm.desk
	v := &d.decision
	r := vm.res
	l := []formRow{heading("Sell or improve this item?")}
	if r == nil {
		return append(l, hint("Check an item first.")), nil
	}
	in, err := vm.decisionInputs()
	if in.sale > 0 {
		label := "Sell now · market estimate"
		if in.manual {
			label = "Sell now · your assumption"
		}
		l = append(l, fact(label, sessionAmount(in.sale)))
		if !in.manual && vm.sessions.store.Dir != "" && vm.loadLibrary() == nil {
			if c := d.projects.library.PersonalAsk(vm.leagueName(), r, time.Now()); c.Ask > 0 {
				l = append(l, fact("Your suggested listing", sessionAmount(c.Ask)), hint("Comparisons still use the independent market estimate."))
			}
		}
	} else if err == nil {
		l = append(l, warning("No reliable sale baseline. Enter a value to test a scenario, or compare replacements only."))
	}
	afterSale := len(l)
	l = append(l, buttons(button("See price evidence", func() { vm.changePage("Evidence") })))
	if !vm.targets || !vm.canCraft() {
		return l, vm.evidenceRowsForDecision()
	}
	if vm.plannerForItem() == nil || vm.target.solving {
		return append(l, hint(vm.planSummary()), warning(vm.target.problem)), vm.evidenceRowsForDecision()
	}
	l = append(l, field("Spending limit in divine", &d.budget, "0 means no limit"), field("Sale value in divine", &v.sale, "Leave blank for the market estimate"), field("Cost of a clean base in divine", &d.reverse.blank, "Optional · 0 if owned"), primary("Compare my options", vm.compareDecision))
	if err != nil {
		l = append(l, warning(err.Error()))
	}
	if vm.sessions.current != nil && in.budget > 0 {
		l = append(l, fact("Limit after project costs", sessionAmount(in.budget)))
	}
	if vm.target.selectedCount() > 0 {
		l = append(l, hint("This comparison is for resale. Additions preserve the current rolls but can fill slots needed for your goals."), buttons(button("Continue my plan", func() { vm.changePage("Plan") })))
	}
	s := v.result
	if err != nil || s == nil || s.decisionInputs != in {
		if s != nil {
			l = append(l, warning("The item or inputs changed. Compare again."))
		}
		l = append(l, hint("Use one item. Keep every current modifier. Check one or two additions with verified odds. Buying another item uses the same limit and assumes no sale proceeds."))
		return l, vm.evidenceRowsForDecision()
	}
	result := []formRow{hint("Last comparison · one item · all current modifiers preserved")}
	switch f := s.craft; {
	case in.sale <= 0:
		result = append(result, hint("No resale estimate used."))
	case f != nil:
		result = append(result, callout("Improving could beat selling now"), fact("Chance to come out ahead", targetOdds(min(1, f.chance))), fact("Estimated extra after costs", sessionAmount(f.margin-in.sale)))
		result = append(result, vm.personalDecision(*f, in.sale)...)
		result = append(result, costSteps(*f, 1, sessionAmount)...)
		result = append(result, fact("Materials at risk", sessionAmount(f.cost)), fact("Weighted low asks", sessionAmount(f.value)), fact("Rolls with price support", targetChance(min(1, f.coverage))), fact("Minimum close sellers", count(f.near)))
		if f.first != "" {
			result = append(result, hint("Check the item after step 1. Its actual roll can change the next estimate."))
		}
	case s.scan.actions == s.scan.unsupported:
		result = append(result, callout("Hold off on spending"), hint("No affordable addition had enough independent price evidence."))
	default:
		result = append(result, callout("List as is"), hint("No checked route beat the sale value after costs with at least a 50% chance of getting ahead."))
	}
	if in.sale > 0 {
		result = append(result, hint(fmt.Sprintf("%d routes checked, including %d two-step routes. At least 80%% of rolls need prices. Missing prices count as zero. Asking prices can exceed sales.", s.scan.actions, s.scan.chains)))
		if s.scan.limited > 0 {
			result = append(result, hint("Limited search. Some setups or large roll tables were skipped."))
		}
	}
	// Keep the decision visible without scrolling past the inputs.
	l = slices.Insert(l, afterSale, result...)
	return l, vm.replacementRows(s)
}

func (vm *viewModel) evidenceRowsForDecision() []formRow {
	r := vm.res
	var rows []formRow
	if r.Confidence != "" || r.ConfidenceReason != "" || r.BoundReason != "" || r.Suggestions != nil || r.Mine != nil && r.Mine.SlotsKnown {
		rows = append(rows, heading("What affects this price"))
	}
	if r.Confidence != "" {
		rows = append(rows, fact("Confidence", string(r.Confidence)))
	}
	if r.ConfidenceReason != "" {
		rows = append(rows, hint(r.ConfidenceReason))
	}
	if r.BoundReason != "" {
		rows = append(rows, warning(r.BoundReason))
	}
	if x := r.Suggestions; x != nil {
		rows = append(rows, fact("Quick listing", sessionAmount(x.Quick)), fact("Patient listing", sessionAmount(x.Patient)))
	}
	if m := r.Mine; m != nil && m.SlotsKnown && !m.Corrupted {
		rows = append(rows, fact("Open prefixes", count(m.OpenPrefixes)), fact("Open suffixes", count(m.OpenSuffixes)))
	}
	rows = append(rows, standoutRows(r.Standouts())...)
	if vm.targets && vm.canCraft() {
		rows = append(rows, heading("Buy or rebuild a replacement"), fact("Offers available", count(len(vm.candidates()))), buttons(button("Add offers in Recreate", func() { vm.changePage("Recreate") })))
	}
	return rows
}

func (vm *viewModel) replacementRows(s *decisionReport) []formRow {
	rows := []formRow{heading("Buy or rebuild a replacement"), hint("Same base and modifier tiers or better. Rolls, sockets, quality and special sources can differ. The six cheapest eligible offers and an optional clean base are checked.")}
	if s.reason != "" {
		rows = append(rows, warning(s.reason))
	}
	buy, build := -1, -1
	for i, x := range s.starts {
		if x.problem != "" {
			continue
		}
		if x.proposal.Result.Complete && buy < 0 {
			buy = i
		}
		if x.proposal.Found && build < 0 {
			build = i
		}
	}
	if buy >= 0 {
		x := s.starts[buy]
		rows = append(rows, heading("Buy ready to use"), fact(x.input.name, sessionAmount(x.input.cost)))
	} else {
		rows = append(rows, hint("No confirmed ready match among the checked offers."))
	}
	if build >= 0 {
		x := s.starts[build]
		r := x.proposal.Best.Route
		rows = append(rows, heading("Best chance to rebuild"), fact(x.input.name, sessionAmount(x.input.cost)), fact("Complete on this copy", targetOdds(r.Chance)), fact("Average including purchase", sessionAmount(r.Cost+x.input.cost)), fact("Reserve including purchase", sessionAmount(r.MaxCost+x.input.cost)))
		if buy >= 0 && s.starts[buy].input.cost <= r.Cost+x.input.cost {
			rows = append(rows, callout("Buying the match costs no more than one average try."))
		}
		rows = append(rows, buttons(button("View rebuild steps", func() {
			d := &vm.desk.reverse
			d.res, d.generation, d.plans, d.selected, d.budget, d.usePlan, d.notice = vm.res, s.generation, s.starts, build, s.budget, false, ""
			vm.changePage("Recreate")
		})))
	} else {
		rows = append(rows, hint("No complete rebuild within budget using verified odds."))
	}
	return append(rows, buttons(button("Explore other bases", func() { vm.changePage("Recreate") })))
}
