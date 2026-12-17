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
	return items
}

func (vm *viewModel) verifyUpgrades(r *scanReport, indices ...int) {
	h, d := vm.characterView(), &vm.desk.deals
	build := h.imported
	budget, err := readAmount(d.budget)
	if err != nil || r.budget != budget || d.report != r || r.source != vm.candidateSource() || build == "" {
		vm.desk.problem = "Check the budget and imported build, then analyze offers again."
		vm.redraw()
		return
	}
	type test struct {
		index int
		items []character.Replacement
	}
	var jobs []test
	for _, n := range indices {
		if n < 0 || n >= len(r.setups) {
			continue
		}
		if items := r.replacements(r.setups[n]); len(items) > 0 {
			jobs = append(jobs, test{n, items})
		}
		if len(jobs) == 4 {
			break
		}
	}
	if len(jobs) == 0 {
		return
	}
	vm.runJob("Calculating "+plural(len(jobs), "setup", "setups")+" in PoB2…", func(ctx context.Context) (func(), error) {
		passed := map[int]character.Performance{}
		failed := map[int]string{}
		for _, j := range jobs {
			perf, err := character.CalculateLoadout(ctx, build, j.items)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			switch {
			case err != nil:
				failed[j.index] = err.Error()
			case perf.Partial:
				failed[j.index] = "PoB2 could not read every modifier. Try the advanced item text."
			default:
				passed[j.index] = perf
			}
		}
		return func() {
			if d.report != r || h.imported != build {
				return
			}
			if r.verified == nil {
				r.verified = map[int]character.Performance{}
			}
			if r.failed == nil {
				r.failed = map[int]string{}
			}
			for n, p := range passed {
				r.verified[n] = p
				delete(r.failed, n)
			}
			for n, msg := range failed {
				r.failed[n] = msg
				delete(r.verified, n)
			}
		}, nil
	})
}

func (r *scanReport) issues(n int, limits *buildLimits) []string {
	p, ok := r.verified[n]
	if !ok {
		return []string{"Not checked in PoB2"}
	}
	problems := limits.problems(p)
	required := map[string]int{}
	for _, s := range r.setups[n].Swaps {
		if item := r.entries[s.Key].item; item != nil {
			req := item.Requirements
			required["Strength"] = max(required["Strength"], req.Str)
			required["Intelligence"] = max(required["Intelligence"], req.Int)
			required["Dexterity"] = max(required["Dexterity"], req.Dex)
		}
	}
	for _, k := range []string{"Strength", "Dexterity", "Intelligence"} {
		if need := required[k]; need > 0 {
			if stat, ok := p.Shared[k]; !ok || stat.After < float64(need) {
				problems = append(problems, fmt.Sprintf("check %d %s required", need, k))
			}
		}
	}
	return problems
}

func (vm *viewModel) upgradeRows(r *scanReport, n, position int, u character.Upgrade, before character.Values, canVerify bool) []formRow {
	title := "Single upgrade"
	if len(u.Swaps) > 1 {
		title = count(len(u.Swaps)) + " items together"
	}
	rows := []formRow{heading(fmt.Sprintf("%d. %s · +%.3g points", position+1, title, 100*u.Gain)), fact("Combined cost", vm.targetCost(u.Cost))}
	if u.Cost > 0 {
		rows = append(rows, fact("Points per divine", fmt.Sprintf("%.3g", 100*u.Gain/u.Cost)))
	}
	if r.budget > 0 {
		rows = append(rows, fact("Budget left", vm.targetCost(max(0, r.budget-u.Cost))))
	}
	gear := map[int]character.Gear{}
	for _, s := range u.Swaps {
		gear[s.Key] = gearFor(r.entries[s.Key], r.source.Item.Class).Gear
	}
	order := r.profile.EquipOrder(u, gear)
	if len(order) == 0 {
		order = u.Swaps
		rows = append(rows, warning("Equip together. Every order temporarily drops a met gear goal."))
	} else if len(order) > 1 {
		rows = append(rows, hint("Equip in this order to keep your current gear goals."))
	}
	var slots []string
	for i, s := range order {
		c := r.entries[s.Key]
		slots = append(slots, s.Slot)
		label := s.Slot + " · " + c.name
		if len(order) > 1 {
			label = fmt.Sprintf("%d. %s", i+1, label)
		}
		rows = append(rows, fact(label, vm.targetCost(c.cost)))
	}
	for _, key := range character.Stats {
		if goal := r.profile.Goals[key]; goal > 0 && u.Totals[key] != before[key] {
			rows = append(rows, fact(key, fmt.Sprintf("%g → %g / %g", before[key], u.Totals[key], goal)))
		}
	}
	if slices.ContainsFunc(order, func(x character.Swap) bool { return r.entries[x.Key].crafted }) {
		rows = append(rows, warning("Includes a simulated outcome. The branch cost excludes retries and the owned base."))
	}
	rows = append(rows, buttons(button("Save upgrade roadmap", func() { vm.proposeRoad(r, order, len(order) > 1 && len(r.profile.EquipOrder(u, gear)) == 0) })))
	if !canVerify {
		return rows
	}
	h := vm.characterView()
	if p, ok := r.verified[n]; ok {
		if issues := r.issues(n, &h.limits); len(issues) > 0 {
			rows = append(rows, warning("Outside your build limits · "+strings.Join(issues, " · ")))
		} else if len(h.limits.minimum) > 0 {
			rows = append(rows, callout("Meets your PoB2 limits"))
		}
		return append(rows, performanceRows(&characterView{result: &p, comparison: "PoB2 result", comparedSlot: strings.Join(slots, " and ")})...)
	}
	if len(r.replacements(u)) == 0 {
		return append(rows, hint("PoB2 needs an advanced copy of each item. Add any incomplete offers on the left."))
	}
	if msg := r.failed[n]; msg != "" {
		rows = append(rows, warning(msg))
	}
	return append(rows, buttons(button("Test this setup in PoB2", func() { vm.verifyUpgrades(r, n) })))
}
