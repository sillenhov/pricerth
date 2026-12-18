package ui

import (
	"fmt"
	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"slices"
	"strings"
)

// Keep the editable goals and the two read-only views separate. A requested
// tier describes a minimum, never a promise of any particular roll.
func (vm *viewModel) planTabs() formRow {
	t := &vm.target
	var tabs []formButton
	for _, tab := range []string{"Edit goals", "Current", "Target"} {
		id := tab
		if id == "Edit goals" {
			id = ""
		}
		tabs = append(tabs, formButton{tab, func() { t.previewTab = id; t.editing = ""; vm.redraw() }, t.previewTab == id})
	}
	return buttons(tabs...)
}
func (vm *viewModel) previewRows() []formRow {
	s := &vm.target
	if vm.item == nil {
		return nil
	}
	target := s.previewTab == "Target"
	item := itemTile(vm.item, "Checked item", nil)
	if target {
		tile := &item.tiles[0]
		tile.title = htc.BaseName(vm.item)
		tile.caption = "Target · Item level " + count(vm.item.ItemLevel) + "\nRequested modifiers only"
		tile.rarity = "rare"
	}
	rows := []formRow{item}
	if !target {
		if info := benchStats(vm.item); info != "" {
			rows = append(rows, hint(info))
		}
	} else if s.selectedCount() == 0 {
		return append(rows, hint("Use Edit goals to keep, remove or add modifiers."))
	}
	for _, side := range []string{"prefix", "suffix"} {
		title := "Prefixes"
		if side == "suffix" {
			title = "Suffixes"
		}
		used, limit := s.slots(side)
		if target && limit > 0 {
			title += fmt.Sprintf("   %d / %d planned", used, limit)
		}
		rows = append(rows, heading(title))
		before := len(rows)
		for _, m := range s.mods {
			if m.Side != side || !m.Current {
				continue
			}
			state := s.intent(m.ID)
			if m.Fractured {
				state = "Fractured"
			}
			if target && state != "Keep" && state != "Fractured" {
				continue
			}
			status := state
			if m.CurrentTier > 0 {
				status = strings.TrimSpace(fmt.Sprintf("T%d %s", m.CurrentTier, state))
			}
			rows = append(rows, fact(m.CurrentText, status))
		}
		if target {
			for _, g := range s.goals {
				m := s.mod(g.ID)
				if m.Side != side {
					continue
				}
				name, tier := m.Label(), "Any tier"
				if g.Tier > 0 {
					tier = fmt.Sprintf("T%d or better", g.Tier)
					if g.Tier == 1 {
						tier = "T1"
					}
					if text := m.TierText[g.Tier]; text != "" {
						name = text
					}
				}
				rows = append(rows, fact(name, tier))
			}
		}
		if before == len(rows) {
			if target {
				rows = append(rows, hint("No required modifiers"))
			} else {
				rows = append(rows, hint("Empty"))
			}
		}
	}
	if target {
		if len(s.remove) > 0 {
			rows = append(rows, heading("Remove from the original"))
			for _, id := range s.remove {
				rows = append(rows, warning(s.mod(id).CurrentText))
			}
		}
		rows = append(rows, vm.ruleRows()...)
		rows = append(rows, hint("Ranges show the minimum acceptable tier. Other rolls may change."))
		if vm.plannerForItem() != nil && vm.currentRoute() != nil && !s.result.Partial {
			rows = append(rows, vm.tryPlanButton())
		}
	}
	return rows
}
func (vm *viewModel) tryPlanButton() formRow {
	label := "Try plan in Simulate"
	if len(vm.desk.sim.frames) > 1 {
		label = "Restart simulation with this plan"
	}
	return primary(label, func() {
		// Prepare the selected tool on a fresh copy. Applying it still needs an
		// explicit click, keypress or drop.
		p := vm.plannerForItem()
		if p == nil || vm.desk.job != "" {
			return
		}
		vm.desk.sim = sandboxView{}
		vm.changePage("Sandbox")
	})
}
func (vm *viewModel) prepareSuggestion() {
	s := &vm.desk.sim
	if s.custom || s.selected != nil || !slices.Equal(s.locks, vm.target.keep) {
		return
	}
	if s.current != 0 || s.limit != nil {
		if vm.target.selectedCount() > len(vm.target.keep) {
			vm.simulatedPlan()
		}
		return
	}
	r := vm.currentRoute()
	if r != nil && !vm.target.result.Partial {
		s.recommend(*r)
	}
}
func (s *sandboxView) recommend(r craft.TargetRoute) {
	if len(r.Supplies) == 0 || !r.Safe() {
		s.caution = "Only priced, verified steps that protect your rolls can be preselected."
		return
	}
	use := r.Supplies[0]
	for i := range s.actions {
		a := &s.actions[i]
		if !a.Known || a.Step.Name != use.Currency || a.Step.OmenName != use.Omen || a.Evidence != "Verified" || a.Step.Currency == "forgemark" || a.Step.Currency == "reforge" {
			continue
		}
		s.group = benchGroup(*a)
		s.selected = a
		s.omen = a.Step.OmenName
		s.recommended = a
		s.caution = ""
		return
	}
	s.caution = "The recommended step is unavailable for this copy. Replan or choose a legal step."
}

func (vm *viewModel) openPlan() bool {
	if vm.desk.open || vm.res == nil || !vm.panelAvailable(panelTargets) || vm.Panel == panelTargets {
		return false
	}
	vm.Panel = panelNone
	vm.desk.page = "Plan"
	vm.target.previewTab = ""
	vm.toggleWorkspace()
	return true
}

func (vm *viewModel) planStartRows() []formRow {
	var rows []formRow
	if vm.target.previewTab == "" && vm.item != nil {
		detail := benchStats(vm.item)
		if detail == "" {
			detail = "Starting item"
		}
		rows = append(rows, itemTile(vm.item, detail, nil))
	}
	return append(rows, heading("Choose your goals"),
		hint("Keep protects an exact roll. Remove requires it to be gone at the end."),
		hint("Add accepts any tier. Use Min tier to require a stronger roll. T3+ includes T3, T2 and T1."),
		hint("Unmarked modifiers can change. Fractured modifiers are locked."),
		heading("Try it first"),
		hint("Preview the target, then test the steps in Simulate. Your project stays unchanged."))
}

func (vm *viewModel) refreshBenchPlan() {
	s := &vm.desk.sim
	if s.custom || s.edit != nil || s.picker || s.finish != "" || len(s.frames) == 0 {
		return
	}
	if !slices.Equal(s.locks, vm.target.keep) && len(s.frames) == 1 {
		vm.startSimulation()
		return
	}
	if s.selected != nil && s.selected == s.recommended {
		s.selected = nil
		s.omen = ""
	}
	s.recommended = nil
	s.caution = ""
	for i := range s.frames {
		s.frames[i].next = craft.TargetResult{}
	}
	vm.prepareSuggestion()
}
