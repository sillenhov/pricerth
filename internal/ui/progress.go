package ui

import (
	"fmt"
	"pricerth/internal/craft"
	"pricerth/internal/project"
	"pricerth/internal/watch"
	"strings"
)

type progressView struct{ target string }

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
		left = append(left, spendingRows(*s)...)
	} else {
		left = append(left, hint("Draft · choose Track this craft in Plan to keep a spending record."))
	}
	if !vm.canSpend() {
		left = append(left, warning("Pause spending. Review the item or budget in Plan."), back)
		if s != nil {
			for _, c := range s.Changes(vm.item) {
				left = append(left, hint(c))
			}
		}
		return left, []formRow{hint("The next step updates after you confirm the result.")}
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
		left = append(left, heading("Next action"))
		for i, step := range r.Steps {
			if i == 1 {
				left = append(left, heading("After the roll · follow only the matching branch"))
			}
			title, detail, _ := strings.Cut(step, "\n")
			label := fmt.Sprintf("%d. %s", i+1, title)
			if r.Known && i < len(r.StepCosts) {
				left = append(left, fact(label, sessionAmount(r.StepCosts[i])))
			} else {
				left = append(left, hint(label))
			}
			if detail != "" {
				left = append(left, hint(detail))
			}
		}
	}
	left = append(left, back)
	if r == nil || t.result.Partial {
		return left, []formRow{heading("Materials"), hint("Choose a full route in Plan to price its materials. Adaptive recoveries depend on your next roll.")}
	}
	return left, vm.materialPlan(*r)
}

func (vm *viewModel) materialPlan(r craft.TargetRoute) []formRow {
	v := &vm.desk.bench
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
		rows = append(rows, fact("Average used per try", sessionAmount(r.Cost)), fact("Most spent on one path", sessionAmount(r.MaxCost)))
	}
	if !r.Safe() {
		return append(rows, warning("Only fully priced routes with verified odds and no risk to matched tiers can create alerts."))
	}
	name := vm.item.DisplayName()
	rule := project.WatchRule{League: vm.leagueName(), Basket: materials, Quantity: 1}
	if s := vm.sessions.current; s != nil {
		rule.ProjectID = s.ID
	}
	rows = append(rows, hint("Watch these quantities hourly via poe.ninja. Changes to the plan need a new watch."),
		field("Whole shopping list · maximum divine", &v.target, "Cost to stock every material"),
		primary("Watch the shopping list", func() {
			target, e := readAmount(v.target)
			if e != nil || target <= 0 {
				vm.desk.problem = "Enter a positive price for the materials."
				vm.redraw()
				return
			}
			w := rule
			w.Target, w.Name = target, "Materials · "+name
			vm.addWatch(w, watch.Quote{})
		}))
	e := vm.desk.econ
	rows = append(rows, heading("Craft or buy?"))
	if !e.FinishedKnown || e.Finished <= 0 || r.Chance < 1 && (!e.ReplacementKnown || e.Replacement <= 0) {
		return append(rows, hint("Enter the finished item's price and the cost of replacing a failed base in Compare."), buttons(button("Set comparison prices", func() { vm.changePage("Compare") })))
	}
	e.Salvage = 0
	risk := r.Risk(e)
	if !risk.AllCostsKnown {
		return rows
	}
	return append(rows, fact("Buy now", sessionAmount(e.Finished)), fact("Average to craft", sessionAmount(risk.Average)),
		hint("Assumes identical replacement bases after misses and no resale credit. Buy and base prices stay fixed. Materials update hourly."),
		primary("Alert when average craft cost beats buying", func() {
			w := rule
			w.Target, w.Name = e.Finished, "Craft vs buy · "+name
			w.Compare = &project.Projection{Chance: r.Chance, Initial: e.Initial, Replacement: e.Replacement}
			vm.addWatch(w, watch.Quote{})
		}))
}
