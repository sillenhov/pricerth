package ui

import (
	"fmt"
	"pricerth/internal/craft"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"strings"
)

type progressView struct {
	show          bool
	project, sell string
	steps         int
	revision      uint64
}

func spendingRows(s project.CraftSession) []formRow {
	paid, known := s.Spent()
	label := sessionAmount(paid)
	if !known {
		label += " + unknown"
	}
	rows := []formRow{fact("Confirmed spend", label)}
	if s.InitialEstimate > 0 {
		rows = append(rows, fact("Original average per try", sessionAmount(s.InitialEstimate)))
		if known && paid > s.InitialEstimate {
			rows = append(rows, warning(sessionAmount(paid-s.InitialEstimate)+" over the initial average."))
		}
	}
	if s.Budget > 0 && known {
		rows = append(rows, fact("Remaining budget", sessionAmount(max(0, s.Budget-paid))))
	}
	return rows
}

func (vm *viewModel) progressRows() ([]formRow, []formRow) {
	s, t := vm.sessions.current, &vm.target
	left := []formRow{heading("Craft progress")}
	back := buttons(button("Review in Plan", func() { vm.changePage("Plan") }))
	if s != nil {
		if !vm.desk.items.preview && !vm.sessions.stale {
			left = append(left, buttons(button("Pin craft companion", func() { vm.followCraft(s.ID) })))
		}
		left = append(left, spendingRows(*s)...)
		if !vm.canSpend() || t.solving || t.loading {
			left = append(left, latestConfirmed(s)...)
		}
		left = append(left, vm.copilotControls(*s)...)
		if s.Recipe != nil && !vm.sessions.review && !vm.sessions.stale {
			left = append(left, buttons(button("Saved branches", func() { vm.desk.bench.show = !vm.desk.bench.show; vm.redraw() })))
			if vm.desk.bench.show {
				left = append(left, recipeRows(*s)...)
			}
		}
		if paid, known := s.Spent(); known && !vm.sessions.review && !vm.sessions.stale && len(s.History) > 0 && vm.res != nil && vm.res.Suggestions != nil && vm.res.Basis == price.BasisSimilar && vm.res.BoundKind == price.BoundNone && vm.res.Suggestions.Sellers >= 3 {
			left = append(left, vm.stopRows(vm.res.Suggestions.Quick, paid)...)
		}
	} else {
		if vm.sessions.store.Dir == "" {
			left = append(left, hint("Preview only · spending history unavailable."))
		} else {
			left = append(left, hint("Draft · choose Track this craft in Plan to keep a spending record."))
		}
	}
	if !vm.canSpend() {
		left = append(left, warning("Pause spending. Review the item or budget in Plan."), back)
		if s != nil {
			for _, c := range s.Changes(vm.item) {
				left = append(left, hint(c))
			}
		}
		return left, vm.sessionRows()
	}
	if t.result.Complete {
		left = append(left, callout("All goals met · stop here."))
	} else if t.solving || t.loading {
		return append(left, hint("Planning…")), []formRow{back}
	}
	if s != nil && len(s.History) > 0 {
		left = append(left, heading("Completed"))
		for i, step := range s.History {
			cost := "Cost unknown"
			if step.Known {
				cost = sessionAmount(step.Cost)
			}
			left = append(left, fact(count(i+1)+". "+step.Action, cost), hint(step.Change))

		}
	}
	var r *craft.TargetRoute
	if vm.guideActive() {
		left = append(left, vm.guideRows()...)
		r = vm.sessions.guide.route
	} else if rs := t.routes(); len(rs) > 0 && !t.result.Complete {
		r = &rs[0]
		label := "Next action"
		if !r.Known || r.Estimated || r.Loss > 0 || t.result.Partial {
			label = "Preview only · review cost and risk in Compare"
		}
		left = append(left, heading(label))
		offset := 0
		if s != nil {
			offset = len(s.History)
		}
		for _, step := range t.steps(*r) {
			if step.condition != "" {
				left = append(left, hint(step.condition))
			}
			title, detail, _ := strings.Cut(step.text, "\n")
			line := fmt.Sprintf("%d. %s", offset+step.number, title)
			if r.Known && step.index < len(r.StepCosts) {
				left = append(left, fact(line, vm.targetCost(r.StepCosts[step.index])))
			} else {
				left = append(left, hint(line))
			}
			if detail != "" {
				left = append(left, hint(detail))
			}
			if step.choiceTotal > 0 {
				left = append(left, hint("The next action depends on the roll. Rehearse a branch before spending."))
			}
		}
	}
	left = append(left, vm.rehearsalLink()...)
	left = append(left, back)
	if r == nil || t.result.Partial {
		return left, []formRow{heading("Materials"), hint("Choose a full route in Plan to price its materials. Adaptive recoveries depend on your next roll.")}
	}
	return left, vm.materialPlan(*r)
}

func (vm *viewModel) materialPlan(r craft.TargetRoute) []formRow {
	materials := r.Materials()
	rows := []formRow{heading("Shopping list · one attempt")}
	if len(materials) == 0 {
		return append(rows, hint("This route has no complete material list."))
	}
	rows = append(rows, hint("Stock for any branch. You may have some left after the roll."))
	for _, m := range materials {
		rows = append(rows, fact(m.Name, fmt.Sprintf("× %d", m.Quantity)))
	}
	if r.Known {
		rows = append(rows, fact("Average used per try", vm.targetCost(r.Cost)), fact("Most spent on one path", vm.reserveCost(r.MaxCost)))
	}
	return rows
}

func (vm *viewModel) stopRows(low, spent float64) []formRow {
	if low <= 0 {
		return nil
	}
	e := vm.desk.econ
	rows := []formRow{fact("Low asking estimate now", sessionAmount(low))}
	if vm.desk.base != "" {
		rows = append(rows, fact("After base and materials", sessionAmount(low-e.Initial-spent)))
	}
	if e.FinishedKnown && e.Finished > 0 && low >= e.Finished {
		rows = append(rows, callout("Consider stopping here"), hint("The low asking estimate already covers your finished-item price. Recheck this roll before risking it. A sale is uncertain."))
	}
	return rows
}
