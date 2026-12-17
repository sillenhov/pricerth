package ui

import (
	"fmt"
	"pricerth/internal/character"
	"pricerth/internal/parser"
	"slices"
)

// Compare the checked base and the selected sandbox outcome separately.
// A chosen outcome has no purchase price or guaranteed chance of happening.
func (vm *viewModel) compareGear(r *scanReport) []formRow {
	p := r.profile
	base := p.Score()
	points := func(gain float64) string { return fmt.Sprintf("%.5g / %d pts", (base+gain)*100, len(p.Goals)*100) }
	rows := []formRow{heading("Keep, buy or craft"), fact("Keep equipped gear", points(0))}
	if len(r.upgrades) > 0 && !vm.desk.deals.passingOnly {
		top := r.upgrades[0]
		rows = append(rows, fact("Highest gear score · "+vm.targetCost(top.Cost), points(top.Gain)))
	}
	show := func(label string, it *parser.Item) {
		if it == nil {
			return
		}
		for _, slot := range character.Slots(it.Class) {
			if r.held[slot] {
				continue
			}
			q := p.Swap(slot, character.Equipped(it))
			totals, before := q.Totals(), p.Totals()
			value := points(q.Score() - base)
			for _, k := range character.Stats {
				if n := p.Goals[k]; n > 0 && before[k] >= n && totals[k] < n {
					value = "Drops " + k
					break
				}
			}
			rows = append(rows, fact(label+" · "+slot, value))
		}
	}
	show("Checked item", vm.item)
	s := &vm.desk.sim
	if s.current > 0 && s.current < len(s.frames) {
		f := s.frames[s.current]
		switch {
		case len(f.state.Pending) > 0:
			rows = append(rows, hint("Resolve pending marks in Sandbox before comparing."))
		default:
			show("Sandbox result", f.state.Item)
			msg := vm.targetCost(f.paid)
			if f.unknown > 0 {
				msg += " + unknown"
			} else if r.budget > 0 && f.paid > r.budget {
				msg += " · over budget"
			}
			rows = append(rows, fact("Simulated materials", msg), hint("One simulated outcome. Excludes the base and retries."))
		}
	} else if vm.plannerForItem() != nil {
		rows = append(rows, buttons(button("Try crafting in Sandbox", func() { vm.changePage("Sandbox") })))
	}
	rows = append(rows, fact("Gear combinations checked", count(r.evaluated)))
	if r.limited {
		rows = append(rows, warning("Search limit reached. More combinations may exist. Narrow the offers to compare further."))
	}
	return rows
}

func (vm *viewModel) rankUpgrades(rows []formRow, r *scanReport, canVerify bool) ([]formRow, []int) {
	d := &vm.desk.deals
	var modes []formButton
	for i, label := range []string{"Total gain", "Gain per divine", "Best per slot"} {
		modes = append(modes, formButton{label, func() { d.gearOrder = i; vm.redraw() }, d.gearOrder == i})
	}
	rows = append(rows, buttons(modes...))
	var indices []int
	for n := 0; n < len(r.upgrades); n++ {
		indices = append(indices, n)
	}
	switch d.gearOrder {
	case 1:
		slices.SortStableFunc(indices, func(a, b int) int { return character.MoreEfficient(r.upgrades[a], r.upgrades[b]) })
	case 2:
		indices = slices.Clone(r.bySlot)
		rows = append(rows, hint("One change per slot, ranked by points per divine. These are separate alternatives."))
	}
	if canVerify {
		h := vm.characterView()
		var batch []int
		for _, n := range indices {
			if _, ok := r.verified[n]; !ok && r.failed[n] == "" && len(r.replacements(r.setups[n])) > 0 {
				batch = append(batch, n)
				if len(batch) == 4 {
					break
				}
			}
		}
		var controls []formButton
		if len(batch) > 0 {
			controls = append(controls, button(fmt.Sprintf("Test next %d in PoB2", len(batch)), func() { vm.verifyUpgrades(r, batch...) }))
		}
		if len(r.verified) > 0 || d.passingOnly {
			controls = append(controls, formButton{"Passing checks only", func() { d.passingOnly = !d.passingOnly; vm.redraw() }, d.passingOnly})
		}
		if len(controls) > 0 {
			rows = append(rows, buttons(controls...))
		}
		if d.passingOnly {
			indices = slices.DeleteFunc(indices, func(n int) bool { return len(r.issues(n, &h.limits)) > 0 })
			if len(indices) == 0 {
				return append(rows, hint("No tested setup in this view passes your limits and known attribute requirements.")), nil
			}
		}
	}
	if len(indices) == 0 {
		return append(rows, hint("No single upgrade fits. Check combinations under Total gain.")), nil
	}
	if len(indices) > 8 && d.gearOrder != 2 {
		rows = append(rows, hint(fmt.Sprintf("Showing the first 8 of %d options.", len(indices))))
		indices = indices[:8]
	}
	return rows, indices
}
