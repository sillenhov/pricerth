package ui

import (
	"cmp"
	"fmt"
	"maps"
	"pricerth/internal/character"
	"slices"
	"strings"
)

func (vm *viewModel) aimGoalRows() []formRow {
	v, h := &vm.desk.aim, vm.characterView()
	var rows []formRow
	if !v.build {
		rows = append(rows, hint("Equipment contributions only. Set targets in Character. Met targets are protected."))
		for _, s := range slices.Sorted(maps.Keys(h.profile.Goals)) {
			rows = append(rows, fact(s, fmt.Sprintf("%.5g → %.5g", h.profile.Totals()[s], h.profile.Goals[s])))
		}
		return append(rows, buttons(button("Edit equipment goals", func() { vm.changePage("Character") })))
	}
	if !character.EngineAvailable() || h.imported == "" {
		return []formRow{hint("Import your build in Character and enable local PoB2 for full character totals."), buttons(button("Open Character", func() { vm.changePage("Character") }))}
	}
	rows = append(rows, hint("Choose a final value, a percentage increase or Keep to preserve the starting total. Existing PoB2 minimums apply."))
	for _, label := range slices.Sorted(maps.Keys(v.goals)) {
		g := v.goals[label]
		text := decimal(g.Value)
		if g.Mode == character.Increase {
			text = "+" + text + "%"
		} else if g.Mode == character.Maintain {
			text = "Keep current"
		}
		rows = append(rows, buttons(button(label+" · "+text, func() { v.editing, v.mode, v.value = label, g.Mode, decimal(g.Value); vm.redraw() }), button("Remove", func() { delete(v.goals, label); v.editing = ""; vm.redraw() })))
	}
	if v.editing != "" {
		rows = append(rows, heading(v.editing))
		var modes []formButton
		for i, name := range []string{"At least", "Increase %", "Keep"} {
			mode := character.GoalMode(i)
			modes = append(modes, formButton{name, func() { v.mode = mode; vm.redraw() }, v.mode == mode})
		}
		rows = append(rows, buttons(modes...))
		if v.mode != character.Maintain {
			rows = append(rows, field("Target", &v.value, "Number"))
		}
		rows = append(rows, primary("Apply target", func() {
			var n float64
			var e error
			if v.mode != character.Maintain {
				n, e = readAmount(v.value)
			}
			if e != nil || n > 1e12 {
				vm.desk.problem = "Enter a valid nonnegative target."
				vm.redraw()
				return
			}
			if v.goals == nil {
				v.goals = character.BuildGoals{}
			}
			v.goals[v.editing] = character.BuildGoal{Mode: v.mode, Value: n}
			v.editing = ""
			vm.desk.problem = ""
			vm.redraw()
		}))
	}
	labels := slices.Sorted(maps.Values(character.Metrics))
	for group := range slices.Chunk(labels, 3) {
		var bs []formButton
		for _, label := range group {
			g, active := v.goals[label]
			bs = append(bs, formButton{label, func() {
				v.editing = label
				v.mode = g.Mode
				v.value = ""
				if active {
					v.value = decimal(g.Value)
				}
				vm.redraw()
			}, active || v.editing == label})
		}
		rows = append(rows, buttons(bs...))
	}
	return rows
}
func (vm *viewModel) aimRows() ([]formRow, []formRow) {
	v, h := &vm.desk.aim, vm.characterView()
	setMode := func(b bool) func() { return func() { v.build = b; v.result = nil; vm.redraw() } }
	left := []formRow{heading("What should the next upgrade achieve?"), buttons(formButton{"Equipment", setMode(false), !v.build}, formButton{"PoB2 totals", setMode(true), v.build}), field("Budget in divine", &v.budget, "0 or blank · no limit")}
	if vm.plannerForItem() != nil {
		left = append(left, buttons(formButton{"Buy only", func() { v.include = false; vm.redraw() }, !v.include}, formButton{"Buy + craft", func() { v.include = true; vm.redraw() }, v.include}))
		if v.include {
			left = append(left, hint("Compare verified additions and a legal sequence from the selected Plan on your owned item. Roll values are examples."))
		}
	}
	check, ready := vm.aimChecklist()
	if ready {
		left = append(left, primary("Find upgrades", vm.runAim))
	} else {
		left = append(left, hint("Complete the setup on the right to compare."))
	}
	left = append(left, vm.aimGoalRows()...)
	left = append(left, heading("Protected slots"))
	var held []formButton
	for _, slot := range slices.Sorted(maps.Keys(h.profile.Items)) {
		held = append(held, formButton{slot, func() {
			if h.held == nil {
				h.held = map[string]bool{}
			}
			h.held[slot] = !h.held[slot]
			vm.desk.deals.report = nil
			h.shopping = nil
			vm.redraw()
		}, h.held[slot]})
	}
	for group := range slices.Chunk(held, 3) {
		left = append(left, buttons(group...))
	}
	if len(held) == 0 {
		left = append(left, hint("Equip an item in Character to lock its slot."))
	}
	left = append(left, vm.candidateRows()...)
	r := v.result
	right := []formRow{heading("Which upgrade first?"), hint("Searches up to four slots at once. Add other bases or priced items on the left. An incomplete shortlist can miss better combinations.")}
	if r == nil {
		right = append(right, check...)
		if v.build {
			right = append(right, hint("Checks up to 18 shortlisted sets in local PoB2. Missing metrics, unparsed modifiers and breached minimums cannot pass. Use the movement multiplier as a ratio, or select Keep."))
		}
		return left, right
	}
	if r.key != vm.aimKey() || r.source != vm.candidateSource() || len(r.rolls) > 0 && !vm.canSpend() {
		return left, append(right, warning("Inputs changed. Find upgrades again."))
	}
	right = append(right, fact("Keep current equipment", "0 div · no change"), fact("Equipment sets considered", count(r.evaluated)))
	if r.budget > 0 {
		right = append(right, fact("Budget", sessionAmount(r.budget)))
	}
	right = append(right, vm.aimPathRows(r.paths)...)
	if v.include {
		right = append(right, fact("Craft actions / shortlisted outcomes", fmt.Sprintf("%d / %d", r.actions, len(r.rolls))))
	}
	if r.build {
		right = append(right, fact("PoB2 sets checked", count(r.checked)), fact("Excluded items or sets", count(r.skipped)))
		if h.alternate != "" {
			right = append(right, hint("Both builds checked. The lower goal progress is shown."))
		}
	}
	if r.limited {
		right = append(right, warning("Search limit reached. These are the best checked options."))
	}
	if len(r.picks) == 0 {
		right = append(right, hint("No checked upgrade closed a gap while preserving your limits. Check whether targets are already met, or add other items."))
		if r.note != "" {
			right = append(right, warning(r.note))
		}
		return left, right
	}
	if best := r.picks[0]; !best.Complete {
		right = append(right, heading("Closest affordable option"))
		for _, x := range best.Changes {
			if x.After < x.Target {
				right = append(right, fact(x.Metric+" still needed", fmt.Sprintf("%.5g", x.Target-x.After)))
			}
		}
	}
	picks := slices.Clone(r.picks)
	if v.efficient {
		slices.SortStableFunc(picks, func(a, b character.Loadout) int { return cmp.Compare(b.Efficiency(), a.Efficiency()) })
	}
	right = append(right, buttons(formButton{"Goal progress", func() { v.efficient = false; vm.redraw() }, !v.efficient}, formButton{"Gain per divine", func() { v.efficient = true; vm.redraw() }, v.efficient}))
	for i, x := range picks[:min(len(picks), 10)] {
		kind := "Partial upgrade"
		if x.Complete {
			kind = "All targets met"
		}
		if x.Craft {
			kind += " on the example roll"
		}
		right = append(right, heading(fmt.Sprintf("%d. %s", i+1, kind)), fact("Reserve", sessionAmount(x.Cost)))
		if r.budget > 0 {
			right = append(right, fact("Remaining after reserve", sessionAmount(max(0, r.budget-x.Cost))))
		}
		order := slices.Clone(x.Swaps)
		slices.SortStableFunc(order, func(a, b character.Swap) int {
			if r.entries[a.Key].crafted == r.entries[b.Key].crafted {
				return 0
			}
			if r.entries[a.Key].crafted {
				return -1
			}
			return 1
		})
		if !x.Craft && !r.build {
			gear := map[int]character.Gear{}
			for _, s := range order {
				gear[s.Key] = gearFor(r.entries[s.Key], r.source.Item.Class).Gear
			}
			if seq := r.profile.EquipOrder(character.Upgrade{Swaps: order}, gear); len(seq) > 0 {
				order = seq
			}
		}
		for k, s := range order {
			c := r.entries[s.Key]
			prefix := "Then"
			if k == 0 {
				prefix = "First"
			}
			right = append(right, fact(prefix+" · "+s.Slot, sessionAmount(c.cost)), hint(c.name))
			if vm.sessions.store.Dir != "" && !vm.desk.noHistory && !c.crafted && c.cost > 0 {
				if rule := vm.reviewOffer(c); rule != nil {
					right = append(right, buttons(button("Review watch · "+s.Slot, func() {
						v := &vm.desk.watches
						v.draft = rule
						v.gear = true
						v.ceiling = decimal(c.cost)
						v.upgrade = false
						v.belowOthers = 0
						vm.goPanel("Watch")
					})))
				}
			}
			if o, ok := r.rolls[s.Key]; ok {
				m := o.action.Outcomes[o.index].Added
				details := []string{}
				for j := len(r.source.Item.Mods); j < len(c.item.Mods); j++ {
					details = append(details, c.item.Mods[j].Text)
				}
				right = append(right, hint(fmt.Sprintf("T%d example · %s", m.Tier, strings.Join(details, " / "))), fact("This tier outcome", targetOdds(o.probability)), buttons(button("Inspect outcome in Sandbox", func() { vm.aimPreview(o) })))
				id := m.Side + "|" + m.Text
				if mod := vm.target.mod(id); mod.ID != "" && vm.target.intent(id) == "" && vm.sessions.current == nil && !slices.Contains(vm.target.rules.Avoid, id) && slices.Contains(mod.Tiers, m.Tier) {
					if v.transfer != s.Key+1 {
						right = append(right, buttons(button("Review as craft goal", func() { v.transfer = s.Key + 1; vm.redraw() })))
					} else {
						right = append(right, hint("Add "+mod.Label()+" · "+tierName(m.Tier)+". Existing goals and exact locks stay in place."), buttons(button("Add goal to Plan", func() {
							if vm.sessions.current != nil || r.key != vm.aimKey() || vm.target.intent(id) != "" || !vm.target.setTier(id, m.Tier) {
								vm.desk.problem = "Review the available slots and current goals in Plan."
								vm.redraw()
								return
							}
							vm.target.startOver()
							v.transfer = 0
							vm.goPanel("Plan")
							vm.solve()
						}), button("Cancel", func() { v.transfer = 0; vm.redraw() })))
					}
				}
			}
		}
		if x.Craft {
			right = append(right, hint("Stop on any other roll. Buy the remaining gear only after a match. Assumes no progress on a miss and excludes retries and base value."), fact("Average spend", sessionAmount(x.ExpectedSpend)))
		}
		right = append(right, fact("Expected gap closed", fmt.Sprintf("%.2f%%", 100*x.Benefit())))
		if x.ExpectedSpend > 0 {
			right = append(right, fact("Gap closed per divine", fmt.Sprintf("%.3g%%", 100*x.Efficiency())))
		}
		for _, g := range x.Changes {
			label := g.Metric + " · target " + decimal(g.Target)
			right = append(right, fact(label, fmt.Sprintf("%.5g → %.5g", g.Before, g.After)))
			if x.ExpectedSpend > 0 && g.After != g.Before {
				right = append(right, fact("Expected "+g.Metric+" per divine", fmt.Sprintf("%+.4g", (g.After-g.Before)*x.Probability/x.ExpectedSpend)))
			}
		}
		together := len(order) > 1 && (r.build || x.Craft)
		if !together && len(order) > 1 {
			gear := map[int]character.Gear{}
			for _, s := range order {
				gear[s.Key] = gearFor(r.entries[s.Key], r.source.Item.Class).Gear
			}
			together = len(r.profile.EquipOrder(character.Upgrade{Swaps: order}, gear)) == 0
		}
		if together {
			right = append(right, warning("Equip together. Only the complete set has been checked."))
		}
		right = append(right, buttons(button("Review upgrade roadmap", func() { vm.proposeRoad(&r.scanReport, order, together) })))
	}
	return left, right
}
