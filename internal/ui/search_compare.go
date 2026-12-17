package ui

import (
	"fmt"
	"slices"
	"strings"

	"pricerth/internal/price"
)

func (vm *viewModel) priceBrief(a answerView) []formRow {
	r := vm.res
	if r == nil {
		return []formRow{hint("Check an item to see comparable asks.")}
	}
	e := r.Evidence()
	rows := []formRow{heading("What sellers are asking")}
	if vm.panelAvailable(panelListings) {
		rows = append(rows, primary("Compare listings", func() { vm.goPanel("Listings") }))
	}
	if len(e.CloseAsks) > 0 {
		rows = append(rows, fact("Close matches · known sellers", fmt.Sprintf("%d · %d", e.Close, e.CloseSellers)))
		for _, l := range e.CloseAsks[:min(4, len(e.CloseAsks))] {
			rows = append(rows, vm.askDifference(l))
		}
	} else if len(a.Asks.Rows) > 0 {
		for _, x := range a.Asks.Rows {
			rows = append(rows, fact(x.Label+" · "+count(x.Count), x.Prices))
		}
	} else {
		rows = append(rows, hint("No individual comparable asks in this result."))
	}
	if e.Excluded > 0 {
		rows = append(rows, fact("Excluded from comparison", count(e.Excluded)))
	}
	if r.Basis == price.BasisSimilar {
		if h, ok := r.Rates.ToDivine(r.Headline); ok {
			for _, l := range vm.comparedListings() {
				if l.Standing == price.StandingBetter && l.Divine > 0 && l.Divine < h && !r.IsOwn(l) {
					rows = append(rows, warning("A stronger item is listed for "+vm.targetCost(l.Divine)+". Check its differences and age before listing."))
					break
				}
			}
		}
	}
	if len(a.Defences)+len(r.Drivers) > 0 {
		rows = append(rows, heading("What matters most"))
		for _, d := range a.Defences {
			rows = append(rows, fact(d[0]+" · yours vs listing", d[1]+" vs "+d[2]))
		}
		for _, d := range r.Drivers[:min(3, len(r.Drivers))] {
			rows = append(rows, fact(strings.TrimSuffix(d.Label+" · "+d.Role, " · "), d.Amount))
		}
		rows = append(rows, hint("These effects can overlap. A defence total already includes its local modifiers."))
	}
	return rows
}
func (vm *viewModel) askDifference(l price.Listing) formRow {
	name := strengthGroup(l.Standing)
	if name == "" {
		name = "Close match"
	}
	if l.Item != nil && l.Item.Uses > 0 {
		name = plural(l.Item.Uses, "use", "uses")
	}
	if l.Gap != "" {
		name += " · " + l.Gap
	}
	return fact(name, vm.targetCost(l.Divine))
}

func (vm *viewModel) searchSummary(label string, r *price.Result) []formRow {
	if r == nil {
		return nil
	}
	e := r.Evidence()
	amount := "No estimate"
	if !r.Headline.IsZero() {
		amount = strings.TrimSpace(qualifier(r.Basis) + " " + toMoney(r.Headline, headlineSig(r.Basis), r.Rates).String())
	}
	rows := []formRow{heading(label), fact("Estimate", amount)}
	if r.Confidence != "" {
		rows = append(rows, fact("Confidence", string(r.Confidence)))
	}
	rows = append(rows, fact("Close matches", count(e.Close)), fact("Independent sellers · close / all", fmt.Sprintf("%d / %d", e.CloseSellers, e.Independent)), fact("Excluded", count(e.Excluded)))
	for _, l := range e.CloseAsks[:min(3, len(e.CloseAsks))] {
		rows = append(rows, vm.askDifference(l))
	}
	if r.OwnListing != nil {
		rows = append(rows, hint("Your own listing is excluded."))
	}
	return rows
}

func (vm *viewModel) filterRows() ([]formRow, []formRow) {
	s := &vm.filters
	if s.original == nil {
		return []formRow{hint("No searchable stats for this item.")}, nil
	}
	redraw := vm.redraw
	left := []formRow{heading("Choose comparable items"), hint("Require keeps the base or minimum roll. Weight changes how much a difference matters.")}
	if vm.practice {
		left[1] = hint("Choose Require to keep only helmets with 37% Lightning Resistance or more. Preview the two remaining offers.")
	}
	if s.pending {
		left = append(left, callout("Checking your draft…"))
	}
	for i, row := range s.rows {
		label := "Require"
		if s.required(i) {
			label = "Required"
		}
		bs := []formButton{{label, func() { s.toggle(i); redraw() }, s.required(i)}}
		value := "Match only"
		if !row.LockOnly {
			value = s.weight(i)
			bs = append(bs, button("− Weight", func() { s.adjust(i, -1); redraw() }), button("+ Weight", func() { s.adjust(i, 1); redraw() }))
		}
		left = append(left, fact(row.Label, value))
		if s.pending {
			left = append(left, hint(label))
		} else {
			left = append(left, buttons(bs...))
		}
	}
	right := []formRow{heading("Compare before applying")}
	if vm.desk.items.review != nil && s.problem == "" && s.dirty() && s.original == vm.res {
		right = append(right, hint("Review the draft from this watch. Preview to see matching prices."))
	}
	if s.problem != "" {
		right = append(right, warning("Price unchanged. "+s.problem))
	}
	preview := s.preview != nil && slices.Equal(s.submitted, s.draft)
	switch {
	case vm.requestFilters == nil:
		right = append(right, hint("Search is unavailable in this preview."))
	case s.pending:
		right = append(right, hint("The current estimate stays in use."), primary("Cancel and restore original", func() { vm.requestFilters(true) }))
	case preview:
		right = append(right, primary("Use this result", func() { vm.requestFilters(false) }), buttons(button("Discard preview", func() { s.preview = nil; redraw() })))
	case s.dirty():
		if slices.ContainsFunc(s.draft, customized) {
			right = append(right, primary("Preview search", func() { s.trial = true; vm.requestFilters(false) }))
		}
		right = append(right, buttons(button("Undo edits", func() { s.preview = nil; s.problem = ""; s.draft = slices.Clone(s.applied); redraw() })))
	default:
		right = append(right, hint("Change a minimum or weight to preview a different search."))
	}
	if !s.pending && vm.requestFilters != nil && (s.dirty() || s.active()) {
		right = append(right, buttons(button("Restore original · offline", func() { vm.requestFilters(true) })))
	}
	if preview {
		right = append(vm.searchSummary("Preview · asking prices", s.preview), right[1:]...)
		a, ok := s.original.Rates.ToDivine(s.original.Headline)
		b, ok2 := s.preview.Rates.ToDivine(s.preview.Headline)
		if ok && ok2 && a > 0 && b > 0 && s.original.Basis == price.BasisSimilar && s.preview.Basis == price.BasisSimilar {
			right = append(right, fact("Change from original", fmt.Sprintf("%+.1f%%", 100*(b/a-1))))
		}
		if s.preview.Evidence().CloseSellers < 3 {
			right = append(right, warning("Few independent sellers. A higher ask does not establish a higher value."))
		}
	}
	if vm.res != s.original {
		active := vm.searchSummary("In use · custom", vm.res)
		if preview {
			right = append(right, active...)
		} else {
			right = append(active, right...)
		}
	}
	original := vm.searchSummary("Original search", s.original)
	if preview || s.active() {
		left = append(original, left...)
	} else {
		right = append(right, original...)
	}
	if !s.pending {
		gains := s.original.Relaxations(s.rows, s.draft)
		added := false
		for i, c := range s.draft {
			if !c.Required {
				continue
			}
			if !added {
				right = append(right, heading("Try without one requirement"), hint("Additional known sellers in the original sample. This only edits the draft."))
				added = true
			}
			right = append(right, buttons(button(fmt.Sprintf("Relax · %s  (+%d)", s.rows[i].Label, gains[c.ID]), func() { s.toggle(i); redraw() })))
		}
		if vm.sessions.store.Dir != "" {
			right = append(right, buttons(button("Save draft as preset…", func() { vm.desk.projects.page = "Presets"; vm.goPanel("Projects") })))
		}
		if !vm.practice && vm.res != nil && !s.dirty() && vm.res.OfferRule() != nil {
			right = append(right, buttons(button("Watch this search…", func() { vm.desk.watches.gear = true; vm.goPanel("Watch") })))
		}
	}
	return left, right
}
