package ui

import (
	"fmt"
	"slices"
	"strings"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// A frame pays only for the materials actually used on its incoming edge.
// Manual edits and resolving marks already paid for consume no currency.
func (f *simulationFrame) charge(uses []craft.Use) {
	f.uses = slices.Clone(uses)
	unpriced := false
	for _, u := range uses {
		if u.Known {
			f.paid += u.Each
		} else {
			unpriced = true
		}
	}
	if unpriced {
		f.unknown++
	}
}

func (s *sandboxView) consumption(cost func(float64) string) []formRow {
	type amount struct {
		n, missing int
		paid       float64
	}
	totals := map[string]amount{}
	var names []string
	for i := s.current; i > 0; i = s.frames[i].parent {
		for _, u := range s.frames[i].uses {
			a := totals[u.Name]
			if a.n == 0 {
				names = append(names, u.Name)
			}
			a.n++
			if u.Known {
				a.paid += u.Each
			} else {
				a.missing++
			}
			totals[u.Name] = a
		}
	}
	if len(names) == 0 {
		return []formRow{hint("No materials used.")}
	}
	slices.Sort(names)
	rows := []formRow{heading("Used on this branch")}
	for _, name := range names {
		a := totals[name]
		total := cost(a.paid)
		if a.missing == a.n {
			total = "Unpriced"
		} else if a.missing > 0 {
			total += " + unpriced"
		}
		rows = append(rows, fact(fmt.Sprintf("%d × %s", a.n, name), total))
	}
	return rows
}

type practiceLimit struct {
	limit       float64
	unavailable string
}

func (vm *viewModel) practiceBudget() practiceLimit {
	s := &vm.desk.sim
	if s.limit != nil {
		return practiceLimit{limit: *s.limit}
	}
	budget := vm.desk.econ.Budget
	if !s.custom {
		if vm.target.outcomeBudget > 0 {
			budget = vm.target.outcomeBudget
		}
		if project := vm.sessions.current; project != nil && project.Budget > 0 {
			paid, known := project.Spent()
			if !known {
				return practiceLimit{unavailable: "Project spending is unknown."}
			}
			if paid >= project.Budget {
				return practiceLimit{unavailable: "No project budget remains."}
			}
			budget = project.Budget - paid
		}
	}
	return practiceLimit{limit: budget}
}

func (vm *viewModel) applyPracticeBudget() {
	s := &vm.desk.sim
	limit, err := vm.readCost(s.budgetInput)
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	s.limit = &limit
	s.details = false
	vm.desk.problem = ""
	vm.refreshBenchPlan()
	vm.redraw()
}

func (vm *viewModel) balanceRows() []formRow {
	s := &vm.desk.sim
	b := vm.practiceBudget()
	f := s.frames[s.current]
	if b.unavailable != "" {
		return []formRow{warning(b.unavailable + " Practice can continue.")}
	}
	if b.limit == 0 {
		return []formRow{fact("Practice budget", "Unlimited")}
	}
	left := b.limit - f.paid
	switch {
	case left < -1e-10:
		prefix := ""
		if f.unknown > 0 {
			prefix = "at least "
		}
		return []formRow{warning("Over practice budget by " + prefix + vm.targetCost(-left) + ".")}
	case f.unknown > 0:
		return []formRow{warning("Remaining budget unknown · missing prices")}
	case left <= 1e-10:
		return []formRow{warning("Practice budget spent. Further rolls can exceed it.")}
	case s.selected != nil && s.selected.Known && s.selected.Cost > left+1e-10:
		return []formRow{warning(vm.targetCost(left) + " left · this step exceeds the practice budget.")}
	}
	return []formRow{fact("Practice budget left", vm.targetCost(left))}
}

func (f simulationFrame) change(m htc.Placed, before simulationFrame) string {
	for _, old := range before.state.Affixes {
		if old.Header != m.Header || old.Side != m.Side || old.Text != m.Text {
			continue
		}
		if old.Tier == m.Tier && slices.Equal(old.Lines, m.Lines) && old.Fractured == m.Fractured {
			return ""
		}
		return "Changed"
	}
	return "New"
}
func (f simulationFrame) removed(before simulationFrame) []formRow {
	var rows []formRow
	for _, old := range before.state.Affixes {
		if slices.ContainsFunc(f.state.Affixes, func(m htc.Placed) bool { return old.Header == m.Header && old.Side == m.Side && old.Text == m.Text }) {
			continue
		}
		name := strings.Join(old.Lines, " / ")
		if name == "" {
			name = old.Text
		}
		prefix := "Removed"
		if slices.ContainsFunc(f.state.Pending, func(m craft.PendingMark) bool { return m.Header == old.Header }) {
			prefix = "Marked"
		}
		rows = append(rows, warning(prefix+" · "+name))
	}
	return rows
}

func (s *sandboxView) limitsHint() string {
	f := s.frames[s.current]
	if len(f.state.Pending) > 0 {
		return "Resolve pending marks together or undo them before spending other currency."
	}
	var lines []string
	switch f.state.Item.Rarity {
	case parser.RarityNormal:
		lines = append(lines, "Transmute first. Exalted and Chaos Orbs require a rare item.")
	case parser.RarityMagic:
		lines = append(lines, "Upgrade to rare before using Exalted or Chaos Orbs.")
		if len(f.state.Affixes) >= 2 {
			lines = append(lines, "Both magic slots are full, so Augmentation is unavailable.")
		}
	case parser.RarityRare:
		pre, pmax := f.slots("prefix")
		suf, smax := f.slots("suffix")
		if pre >= pmax && suf >= smax {
			lines = append(lines, "All slots are full. Remove a modifier before adding another.")
		}
	}
	if len(s.locks) > 0 {
		lines = append(lines, "Keep locks hide any step that could remove or reroll a protected modifier.")
	}
	if s.omen != "" {
		lines = append(lines, "Disarm the omen to see other currency.")
	}
	if f.state.Fractured() {
		lines = append(lines, "Fractured modifiers are fixed. New marks are unavailable.")
	}
	if len(lines) == 0 {
		return "Only currency supported for this item, its level and its open slots is shown."
	}
	return strings.Join(lines, " ")
}
