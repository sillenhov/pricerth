package ui

import (
	"fmt"
	"pricerth/internal/craft"
	"pricerth/internal/project"
	"strings"
)

func (vm *viewModel) companionOpen() bool { return vm.desk.open && vm.renderPage() == "Companion" }
func (vm *viewModel) followCraft(id string) {
	if id == "" || vm.sessions.current == nil || vm.sessions.current.ID != id || vm.desk.items.preview {
		return
	}
	vm.cancelJob()
	vm.desk.prefs.Companion = id
	if !vm.desk.open {
		vm.desk.wasPinned = vm.pinned
	}
	vm.pinned, vm.desk.open, vm.desk.page = true, true, "Companion"
	vm.saveDisplay()
}

func (vm *viewModel) companionRows() []formRow {
	d := &vm.sessions
	s := d.current
	if s == nil {
		return []formRow{hint("Choose a tracked item in Plan.")}
	}
	if d.review || d.editing || d.stale || !vm.canSpend() {
		return vm.sessionRows()
	}
	rows := []formRow{heading(fmt.Sprintf("%s · %d confirmed", s.Name, len(s.History)))}
	if s.Current != nil {
		rows = append(rows, itemTile(s.Current, "Tracked item", nil))
	}
	if !d.history {
		rows = append(rows, latestConfirmed(s)...)
	}
	if d.problem != "" {
		rows = append(rows, warning(d.problem))
	}
	rows = append(rows, spendingRows(*s)...)
	switch {
	case vm.target.loading || vm.target.solving:
		rows = append(rows, hint("Finding a protected next step…"))
	case vm.target.result.Complete:
		rows = append(rows, callout("All goals met. Stop crafting."))
	case vm.guideActive() && d.guide.name != "":
		a := d.guide
		rows = append(rows, vm.guideStep(*s, *a)...)
		if d.checked {
			rows = append(rows, buttons(button("Record miss", func() { d.editing = true; vm.redraw() })))
		}
	case s.Manual:
		rows = append(rows, vm.guideRows()...)
	default:
		rows = append(rows, warning("Pause crafting. No current protected step."))
		if vm.guideActive() {
			rows = append(rows, hint(d.guide.why))
			rows = append(rows, exampleRows(d.guide.example)...)
		}
		if vm.target.problem != "" {
			rows = append(rows, warning(vm.target.problem))
		}
	}
	rows = append(rows, vm.rehearsalLink()...)
	if len(s.Goals.Keep) > 0 {
		rows = append(rows, heading("Protected modifiers"))
		for _, id := range s.Goals.Keep {
			rows = append(rows, hint(vm.target.mod(id).CurrentText))
		}
	}
	rows = append(rows, buttons(button("Previous steps", func() { d.history = !d.history; vm.redraw() }), button("Alternatives", func() { vm.changePage("Compare") })))
	if d.history {
		rows = append(rows, confirmedSteps(*s)...)
	}
	return rows
}
func confirmedSteps(s project.CraftSession) []formRow {
	var rows []formRow
	if len(s.History) == 0 {
		return []formRow{hint("No confirmed steps yet.")}
	}
	for i, x := range s.History {
		cost := "Unknown"
		if x.Known {
			cost = sessionAmount(x.Cost)
		}
		rows = append(rows, fact(count(i+1)+". "+x.Action, cost), hint(x.Change))
	}
	return rows
}

func exampleRows(x *craft.OutcomeExample) []formRow {
	if x == nil {
		return nil
	}
	rows := []formRow{heading("Example only · do not spend"), hint("Possible opener · " + x.First), hint("Cost and budget are unchecked. Stop after a miss and reassess the changed item.")}
	if x.If != "" && x.Then != "" {
		cond := "If you roll " + x.If
		if lost, ok := strings.CutPrefix(x.If, "Lose "); ok {
			cond = "If you lose " + lost
		}
		rows = append(rows, hint(cond+" → "+x.Then))
	}
	return rows
}
