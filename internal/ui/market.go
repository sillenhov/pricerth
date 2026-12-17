package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

type marketView struct {
	audit               auditView
	cohort              price.Cohort
	groups              []price.RollGroup
	cheaper             []price.CheaperAsk
	standouts           price.Standouts
	premiums            []price.Premium
	res                 *price.Result
	evidence            price.MarketEvidence
	actions             []craft.CraftAction
	query, search, name string
	generation          int
	result              *craft.PotentialResult
}

func (vm *viewModel) evidenceRows() ([]formRow, []formRow) {
	r := vm.res
	if r == nil {
		return []formRow{hint("Check an item to see market evidence.")}, nil
	}
	v := &vm.desk.market
	if v.res != r {
		*v = marketView{res: r, cohort: r.Cohort(), groups: r.RollGroups(), cheaper: r.CheaperAsks(), evidence: r.Evidence(), standouts: r.Standouts(), premiums: r.Premiums()}
	}
	e := v.evidence
	if v.audit.page != "" {
		return vm.auditRows()
	}
	left := []formRow{heading("What supports this estimate")}
	if a, ok := vm.rawHeadline(); ok {
		label := "Current estimate"
		if r.Basis == price.BasisBelow {
			label = "Estimated below"
		} else if r.Basis == price.BasisAbove {
			label = "Estimated above"
		}
		left = append(left, fact(label, toMoney(a, headlineSig(r.Basis), r.Rates).String()))
	} else {
		left = append(left, warning("No reliable estimate for this item."))
	}
	if r.Confidence != "" {
		left = append(left, fact("Confidence", string(r.Confidence)))
	}
	if r.ConfidenceReason != "" {
		left = append(left, hint(r.ConfidenceReason))
	}
	if r.BoundReason != "" {
		left = append(left, warning(r.BoundReason))
	}
	for _, c := range r.Cautions {
		left = append(left, warning(c))
	}
	if r.OwnListing != nil {
		left = append(left, hint("Your listing is excluded from the estimate."))
	}
	if s := r.Suggestions; s != nil {
		left = append(left, heading("Suggested asking prices"), fact("Quick listing", vm.estimateText(s.Quick)), fact("Market estimate", vm.estimateText(s.Fair)), fact("Patient listing", vm.estimateText(s.Patient)))
	}
	right := vm.cohortRows()
	right = append(right, vm.groupRows(v.groups)...)
	if e.Hybrid && e.CloseSellers < 3 && len(v.groups) == 0 && vm.reprice && vm.filters.original != nil && !vm.filters.pending {
		var totals []price.FilterRow
		for _, f := range vm.filters.rows {
			if f.ID == "Energy Shield" || f.ID == "Evasion Rating" {
				totals = append(totals, f)
			}
		}
		if len(totals) == 2 {
			right = append(right, heading("Few close alternatives"), hint("Try requiring the same base and both defence totals. A strict search may return no matches."), buttons(button("Review both defence minimums", func() { vm.reviewRequirements(totals) })))
		}
	}
	right = append(right, standoutRows(v.standouts)...)
	if len(v.cheaper) > 0 {
		right = append(right, heading("Why are these listings cheaper?"))
		for _, a := range v.cheaper {
			right = append(right, fact(a.Reason, vm.targetCost(a.Price)))
		}
	}
	left = append(left, vm.premiumRows(v.premiums)...)
	if h := r.History; h != nil && h.Count > 0 && !vm.desk.hideHistory {
		left = append(left, heading("Earlier checks · "+plural(h.Count, "estimate", "estimates")), fact("Previous range", vm.estimateText(h.Min)+" – "+vm.estimateText(h.Max)))
		if now, ok := r.Rates.ToDivine(r.Headline); ok && h.Previous > 0 {
			left = append(left, fact("Change since last check", fmt.Sprintf("%+.1f%%", 100*(now/h.Previous-1))))
		}
		if len(h.Recent) == 0 {
			left = append(left, fact(h.At.Local().Format("2 Jan 15:04"), vm.estimateText(h.Previous)))
		}
		for _, p := range h.Recent {
			left = append(left, fact(p.At.Local().Format("2 Jan 15:04"), vm.estimateText(p.Divine)))
		}
		left = append(left, hint("Your checks of this item. These estimates reflect asking prices."))
	}
	if !vm.desk.noHistory {
		left = append(left, buttons(button("See price trends", func() { vm.changePage("Trends") })))
	}
	if len(r.Drivers) > 0 {
		left = append(left, heading("Stats affecting value"))
		for _, m := range r.Drivers {
			label := m.Label
			if m.Role != "" {
				label += " · " + m.Role
			}
			left = append(left, fact(label, m.Amount))
		}
	}
	for _, s := range r.Sources {
		if s.Err == nil && s.Estimate.Value > 0 {
			left = append(left, fact(sourceLabel(s.Source), toMoney(s.Estimate, 3, r.Rates).String()))
		}
	}
	right = append(right, heading("Comparable listings"), hint("These are asking prices. A listing may be withdrawn or repriced without a sale."))
	if !r.EstimatedAt.IsZero() {
		right = append(right, fact("Checked", r.EstimatedAt.Local().Format("2 Jan 15:04")))
	}
	if len(r.MarketListings()) == 0 {
		return left, append(right, hint("No individual listings available from this check."))
	}
	right = append(right, fact("Distinct known sellers", count(e.Independent)), fact("Close matches", count(e.Close)), fact("Known sellers with close matches", count(e.CloseSellers)), fact("Same base", count(e.SameBase)))
	if e.Close >= 2 && e.CloseSellers < 2 {
		right = append(right, warning("These close matches do not confirm prices from two independent sellers."))
	}
	if vm.res.OfferRule() != nil {
		right = append(right, buttons(button("Watch matching gear", func() { vm.desk.watches.gear = true; vm.changePage("Watch") })))
	}
	if e.Hybrid {
		right = append(right, fact("At least 90% of both evasion and ES", count(e.BothDefences)))
	}
	if e.Old > 0 {
		right = append(right, fact("Listed for at least 12 hours", count(e.Old)))
	}
	if e.MissingSeller > 0 {
		right = append(right, fact("Seller unknown", count(e.MissingSeller)))
	}
	if e.Excluded > 0 {
		right = append(right, fact("Excluded from this comparison", count(e.Excluded)))
	}
	if e.TypicalLow > 0 {
		right = append(right, fact("Middle half of close asks", vm.targetCost(e.TypicalLow)+" – "+vm.targetCost(e.TypicalHigh)))
	}
	if e.Anchor != nil {
		l := *e.Anchor
		right = append(right, heading("Main comparison"), fact("Asking price", vm.targetCost(l.Divine)))
		if l.Item != nil {
			right = append(right, hint(l.Item.BaseType))
		}
		if l.Gap != "" {
			right = append(right, hint(l.Gap))
		}
		for i, line := range vm.defenceRows([]price.Listing{l}) {
			if i == 0 {
				right = append(right, hint(line[0]+" · yours / theirs"))
				continue
			}
			right = append(right, fact(line[0], line[1]+" / "+line[2]))
		}
		if e.Without > 0 {
			label := "Without this seller"
			if l.Seller == "" {
				label = "Without this listing"
			}
			right = append(right, fact(label, vm.estimateText(e.Without)))
			if value, ok := r.Rates.ToDivine(r.Headline); ok && value > 0 {
				delta := 100 * (e.Without/value - 1)
				right = append(right, fact("Change in estimate", fmt.Sprintf("%+.1f%%", delta)))
				if delta <= -25 || delta >= 25 {
					right = append(right, warning("One comparison moves the estimate by at least 25%. Check the other listings before setting a price."))
				}
			}
		} else {
			right = append(right, warning("A second estimate without the main listing is unavailable."))
		}
	}
	if len(e.CloseAsks) > 0 {
		right = append(right, heading("Closest asking prices"))
		for _, l := range e.CloseAsks[:min(6, len(e.CloseAsks))] {
			name := l.Gap
			if name == "" && l.Item != nil {
				name = l.Item.BaseType
			}
			right = append(right, fact(name, vm.targetCost(l.Divine)))
		}
	}
	return left, right
}
func (vm *viewModel) potentialRows() ([]formRow, []formRow) {
	d, s := &vm.desk.market, &vm.target
	if d.res != vm.res || d.generation != s.generation {
		*d = marketView{res: vm.res, evidence: vm.res.Evidence(), standouts: vm.res.Standouts(), premiums: vm.res.Premiums(), generation: s.generation}
	}
	p := vm.plannerForItem()
	l := []formRow{heading("What could one step be worth?"), hint("Choose a craft to compare it with selling now. Keep locks apply. This preview uses the existing market pool and representative rolls.")}
	r := []formRow{heading("Projected value after crafting"), hint("This is an estimate of asking prices. It cannot predict a sale.")}
	if p == nil || !vm.canSpend() {
		return append(l, warning("Complete the item check and review any paused locks or budget first.")), r
	}
	if vm.res.Basis == price.BasisBelow || vm.res.Basis == price.BasisAbove || vm.res.BoundKind != price.BoundNone {
		return append(l, warning("The price check found only a bound. A comparable estimate is needed to evaluate a gain.")), r
	}
	if vm.valuer == nil {
		return append(l, hint("This preview needs a price check with comparable listings.")), r
	}
	if len(d.actions) == 0 {
		l = append(l, buttons(button("Load available steps", func() {
			locks := slices.Clone(s.keep)
			vm.runJob("Checking actions and costs…", func(ctx context.Context) (func(), error) {
				actions, err := p.Actions(ctx, locks)
				if err == nil && len(actions) == 0 {
					err = fmt.Errorf("No modeled steps preserve these locks.")
				}
				return func() { d.actions = actions }, err
			})
		})))
		return l, r
	}
	l = append(l, field("Find an action", &d.query, "Exalted, Essence, Regal"), buttons(button("Filter steps", func() { d.search = d.query; vm.redraw() })))
	candidates := 0
	for _, a := range d.actions {
		if !strings.Contains(strings.ToLower(a.Name), strings.ToLower(strings.TrimSpace(d.search))) {
			continue
		}
		candidates++
		if candidates > 16 {
			continue
		}
		cost := "Cost unknown"
		if a.Known {
			cost = vm.targetCost(a.Cost)
		}
		l = append(l, hint(a.Name), buttons(button("Preview · "+a.Evidence+" · "+cost, func() {
			locks, check, f := slices.Clone(s.keep), vm.res, vm.valuer
			vm.runJob("Valuing possible rolls…", func(ctx context.Context) (func(), error) {
				ctx, cancel := context.WithTimeout(ctx, time.Minute)
				defer cancel()
				v, err := f(ctx, check)
				if err != nil {
					return nil, err
				}
				if v == nil {
					return nil, fmt.Errorf("No comparable listings support a projection.")
				}
				result, err := p.Potential(ctx, locks, a, v.Value)
				return func() { d.result = &result; d.name = a.Name }, err
			})
		})))
	}
	if candidates > 16 {
		l = append(l, hint("Showing 16 of "+count(candidates)+". Narrow your filter for more."))
	} else if candidates == 0 {
		l = append(l, hint("No matching steps."))
	}
	q := d.result
	if q == nil {
		return l, r
	}
	r = append(r, heading(d.name))
	if q.Detail != "" {
		r = append(r, warning(q.Detail))
	}
	if q.BeforeKnown {
		r = append(r, fact("Sell unchanged", vm.targetCost(q.Before)))
	}
	if q.CostKnown {
		r = append(r, fact("Step cost", vm.targetCost(q.Cost)))
	}
	if q.ValuesKnown {
		r = append(r, fact("Middle 80% of priced rolls", vm.targetCost(q.Low)+" – "+vm.targetCost(q.High)), fact("Average of priced rolls", vm.targetCost(q.Average)))
	}
	if q.Unknown > 1e-8 {
		r = append(r, warning("Unpriced outcomes · "+targetChance(q.Unknown)))
	}
	if q.OddsKnown {
		label := ""
		if q.Unknown > 1e-8 {
			label = " at least"
		}
		r = append(r, fact("Ahead after cost"+label, targetChance(q.Ahead)), fact("Behind after cost"+label, targetChance(q.Behind)), fact("Best modeled gain", vm.targetCost(q.Upside)), fact("Worst modeled loss", vm.targetCost(q.Downside)))
	}
	if q.NetKnown {
		r = append(r, fact("Average change after cost", fmt.Sprintf("%+.4g div", q.Net)))
	} else {
		r = append(r, hint("Insufficient coverage for an overall profit estimate."))
	}
	if len(q.Top) > 0 {
		r = append(r, heading("Highest valued rolls"))
	}
	for _, o := range q.Top {
		r = append(r, hint(o.Name), fact(targetOdds(o.Chance), vm.targetCost(o.Value)))
	}
	return l, r
}

func (vm *viewModel) premiumRows(premiums []price.Premium) []formRow {
	r := vm.res
	var rows []formRow
	if len(premiums) > 0 {
		var goals map[string]float64
		if vm.sessions.store.Dir != "" {
			goals = vm.characterView().profile.Goals
		}
		rows = append(rows, heading("Which features attract higher asks?"))
		ordered := slices.Clone(premiums)
		slices.SortStableFunc(ordered, func(a, b price.Premium) int {
			if a.MatchesGoal(goals) == b.MatchesGoal(goals) {
				return 0
			}
			if a.MatchesGoal(goals) {
				return -1
			}
			return 1
		})
		for i, p := range ordered[:min(len(ordered), 3)] {
			title := p.Label()
			if p.MatchesGoal(goals) {
				title += " · your goal"
			}
			match, control := "Both stats", "One stat"
			if p.Base != "" {
				match, control = "This base", "Other bases"
			}
			rows = append(rows, heading(title), fact(fmt.Sprintf("%s · %d sellers", match, p.Matched), vm.targetCost(p.Median)), fact(fmt.Sprintf("%s · %d sellers", control, p.Others), vm.targetCost(p.Typical)))
			if i == 0 && r.Suggestions != nil && p.Low > r.Suggestions.Fair {
				ask := min(p.Low, r.Suggestions.Patient)
				if ask > r.Suggestions.Fair {
					rows = append(rows, fact("Ask to try for this feature", vm.estimateText(ask)))
				}
			}
		}
		rows = append(rows, hint("Median asking prices from close items. Pairs use the same base with each stat at 90–115% of yours. Other differences can affect prices. Don’t add these premiums together."))
	}
	if vm.sessions.store.Dir != "" && r.Suggestions != nil && r.Basis == price.BasisSimilar && r.Mine != nil && (r.Mine.Rarity == "Magic" || r.Mine.Rarity == "Rare") {
		if err := vm.loadLibrary(); err != nil {
			return append(rows, warning(err.Error()))
		}
		c := vm.desk.projects.library.PersonalAsk(vm.leagueName(), r, time.Now())
		rows = append(rows, heading("Based on your confirmed sales"))
		switch {
		case c.Ask > 0:
			rows = append(rows, fact("Personal asking price", vm.estimateText(c.Ask)), hint(fmt.Sprintf("You received a median %.0f%% of the estimate on %d comparable sales in 30 days. Adjusted by at most 15%% within the market range.", 100*c.Ratio, c.Count)))
		case c.Paused:
		case c.Count >= 5:
			rows = append(rows, hint("Your sales vary too widely for an adjustment."))
		default:
			rows = append(rows, hint(fmt.Sprintf("%d of 5 comparable sales in 30 days. Record completed trades in Projects → Sales.", c.Count)))
		}
		rows = append(rows, accuracyRows(c)...)
		rows = append(rows, saleWindowRows(c.Timing)...)
	}
	return rows
}

func saleTime(hours float64) string {
	if hours < 1 {
		return fmt.Sprintf("%.0f min", max(1, hours*60))
	}
	if hours < 48 {
		return fmt.Sprintf("%.2g h", hours)
	}
	return fmt.Sprintf("%.2g days", hours/24)
}
func saleWindowRows(w project.SaleWindow) []formRow {
	if w.Median == 0 {
		return []formRow{hint(fmt.Sprintf("Time to sell · %d of 5 comparable sales with elapsed hours and an ask within 10%% of the estimate.", w.Count))}
	}
	return []formRow{heading("Time to sell near market price"), fact("Median of "+count(w.Count)+" confirmed sales", saleTime(w.Median)), fact("Middle half", saleTime(w.Low)+" – "+saleTime(w.High)), hint("Asks within 10% of the estimate. Only completed sales are included. Unsold items could take longer.")}
}

func (vm *viewModel) groupRows(groups []price.RollGroup) []formRow {
	var rows []formRow
	if len(groups) > 0 {
		rows = append(rows, heading("Which rolls change the asking price?"), hint("Close sellers on this base. Each group compares your minimum rolls with items missing one. Other stats may differ."))
	}
	for _, g := range groups {
		var names []string
		for _, f := range g.Required {
			names = append(names, f.Label)
		}
		rows = append(rows, heading(strings.Join(names, " + ")), fact("Meet every minimum", fmt.Sprintf("%d of %d sellers", g.Matches, g.Sellers)))
		if g.Supported {
			rows = append(rows, fact("Median matching ask", vm.targetCost(g.Median)), fact("Missing one · "+count(g.Controls)+" sellers", vm.targetCost(g.Other)))
			if p := vm.res.Suggestions; p != nil && min(p.Patient, g.Low) > p.Fair {
				rows = append(rows, fact("Listing to test", vm.estimateText(min(p.Patient, g.Low))))
			}
		} else {
			rows = append(rows, hint("Scarce in this search. Too little support to raise your price."))
		}
		if vm.reprice && !vm.filters.pending && vm.filters.original != nil {
			rows = append(rows, buttons(button("Review these required rolls", func() { vm.reviewRequirements(g.Required) })))
		}
	}
	return rows
}

func (vm *viewModel) reviewRequirements(rows []price.FilterRow) {
	if vm.filters.pending {
		return
	}
	vm.filters.preview = nil
	for i, f := range vm.filters.rows {
		if slices.ContainsFunc(rows, func(x price.FilterRow) bool { return x.ID == f.ID }) || f.ID == "base" {
			vm.filters.draft[i].Required = true
		}
	}
	if vm.desk.open {
		vm.goPanel("Filters")
		return
	}
	vm.Panel = panelFilters
	vm.pinned = true
}
