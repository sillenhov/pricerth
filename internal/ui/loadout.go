package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/character"
)

// Limits are full imported-build totals, separate from the direct equipment
// contributions scored on the Character page. Missing totals cannot pass.
type buildLimits struct {
	minimum        map[string]float64
	editing, value string
	open           bool
}

func (l *buildLimits) problems(perf character.Performance) []string {
	var problems []string
	for _, label := range slices.Sorted(maps.Keys(l.minimum)) {
		target := l.minimum[label]
		got, known := perf.Shared[label]
		if !known {
			problems = append(problems, label+" unavailable")
		} else if got.After+1e-8 < target {
			problems = append(problems, fmt.Sprintf("%s %.5g below %.5g", label, got.After, target))
		}
	}
	return problems
}

func (vm *viewModel) limitRows(results []shopResult) []formRow {
	l := &vm.desk.hero.limits
	title := "Protect build stats"
	if l.open {
		title = "Close limits"
	}
	rows := []formRow{buttons(button(title, func() { l.open = !l.open; vm.redraw() }))}
	for _, metric := range slices.Sorted(maps.Keys(l.minimum)) {
		rows = append(rows, fact("Minimum "+metric, decimal(l.minimum[metric])))
	}
	if !l.open {
		return rows
	}
	labels := map[string]float64{}
	for _, r := range results {
		for label, c := range r.perf.Shared {
			labels[label] = c.Before
		}
	}
	rows = append(rows, hint("Choose the lowest total you will accept after a swap. Limits apply to your current PoB2 import. An unknown total cannot pass."))
	if l.editing != "" {
		label := l.editing
		rows = append(rows, field(label+" minimum", &l.value, "Total after the swap"), buttons(button("Set minimum", func() {
			n, err := strconv.ParseFloat(strings.TrimSpace(l.value), 64)
			if err != nil || !finite(n) {
				vm.desk.problem = "Enter a numeric minimum."
				vm.redraw()
				return
			}
			if l.minimum == nil {
				l.minimum = map[string]float64{}
			}
			l.minimum[label] = n
			l.editing, vm.desk.problem = "", ""
			vm.redraw()
		}), button("Remove limit", func() { delete(l.minimum, label); l.editing, vm.desk.problem = "", ""; vm.redraw() })))
	}
	for name := range l.minimum {
		if _, ok := labels[name]; !ok {
			labels[name] = l.minimum[name]
		}
	}
	for group := range slices.Chunk(slices.Sorted(maps.Keys(labels)), 3) {
		var bs []formButton
		for _, label := range group {
			n, active := l.minimum[label]
			if !active {
				n = labels[label]
			}
			bs = append(bs, formButton{label, func() { l.editing, l.value = label, decimal(n); vm.redraw() }, active || l.editing == label})
		}
		rows = append(rows, buttons(bs...))
	}
	return rows
}

func (r *scanReport) replacements(u character.Upgrade) []character.Replacement {
	var items []character.Replacement
	seen := map[int]bool{}
	for _, s := range u.Swaps {
		if s.Key < 0 || s.Key >= len(r.entries) || seen[s.Key] {
			return nil
		}
		seen[s.Key] = true
		c := r.entries[s.Key]
		if c.item == nil || !slices.Contains(character.Slots(c.item.Class), s.Slot) {
			return nil
		}
		raw := swapText(c)
		if raw == "" {
			return nil
		}
		items = append(items, character.Replacement{Slot: s.Slot, Raw: raw})
	}
	if len(items) == 2 && items[0].Slot == "Weapon 2" && items[1].Slot == "Weapon 1" {
		slices.Reverse(items)
	}
	return items
}

func (vm *viewModel) verifyUpgrade(r *scanReport, n int) {
	h, d := vm.characterView(), &vm.desk.deals
	build := h.imported
	budget, err := readAmount(d.budget)
	if err != nil || r.budget != budget || d.report != r || n < 0 || n >= len(r.upgrades) || r.source != vm.candidateSource() || build == "" {
		vm.desk.problem = "Check the budget and imported build, then analyze offers again."
		vm.redraw()
		return
	}
	items := r.replacements(r.upgrades[n])
	vm.runJob("Calculating this setup in PoB2…", func(ctx context.Context) (func(), error) {
		perf, err := character.CalculateLoadout(ctx, build, items)
		if err == nil && perf.Partial {
			err = fmt.Errorf("PoB2 could not read every modifier. Try the advanced item text.")
		}
		return func() {
			if d.report == r && build == h.imported {
				if r.verified == nil {
					r.verified = map[int]character.Performance{}
				}
				r.verified[n] = perf
			}
		}, err
	})
}

func (vm *viewModel) upgradeRows(r *scanReport, n int, u character.Upgrade, before character.Values, canVerify bool) []formRow {
	title := "Single upgrade"
	if len(u.Swaps) > 1 {
		title = "Two items together"
	}
	rows := []formRow{heading(fmt.Sprintf("%d. %s", n+1, title)), fact("Total purchase cost", vm.targetCost(u.Cost))}
	var slots []string
	for _, s := range u.Swaps {
		c := r.entries[s.Key]
		slots = append(slots, s.Slot)
		rows = append(rows, fact(s.Slot+" · "+c.name, vm.targetCost(c.cost)))
	}
	for _, key := range character.Stats {
		if goal := r.profile.Goals[key]; goal > 0 && u.Totals[key] != before[key] {
			rows = append(rows, fact(key, fmt.Sprintf("%g → %g / %g", before[key], u.Totals[key], goal)))
		}
	}
	if !canVerify {
		return rows
	}
	h := vm.characterView()
	if p, ok := r.verified[n]; ok {
		if issues := h.limits.problems(p); len(issues) > 0 {
			rows = append(rows, warning("Outside your build limits · "+strings.Join(issues, " · ")))
		} else if len(h.limits.minimum) > 0 {
			rows = append(rows, callout("Meets your PoB2 limits"))
		}
		return append(rows, performanceRows(&characterView{result: &p, comparison: "PoB2 result", comparedSlot: strings.Join(slots, " and ")})...)
	}
	if len(r.replacements(u)) == 0 {
		return append(rows, hint("PoB2 needs an advanced copy of each item. Add any incomplete offers on the left."))
	}
	return append(rows, buttons(button("Test this setup in PoB2", func() { vm.verifyUpgrade(r, n) })))
}
