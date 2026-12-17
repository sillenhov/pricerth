package ui

import (
	"fmt"
	"pricerth/internal/character"
	"pricerth/internal/craft"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"pricerth/internal/watch"
	"strings"
)

type progressView struct {
	missing                          string
	linking                          bool
	purchase, strategy, linkKey      string
	valueOpen                        bool
	target, shortfall, project, sell string
	revision                         uint64
	steps                            int
	show                             bool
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
		if !vm.desk.noHistory && !vm.sessions.stale && !vm.sessions.review && !vm.desk.items.preview {
			left = append(left, vm.correctMissingCost(*s)...)
			left = append(left, vm.investmentControls(*s)...)
		}
		if !vm.desk.noHistory && len(s.History) > 0 {
			left = append(left, buttons(button("Log last roll", func() { vm.openRollLog(&s.History[len(s.History)-1]) })))
		}

		if len(s.History) > 0 && !vm.sessions.review && !vm.sessions.stale && !vm.desk.items.preview && !vm.desk.noHistory {
			left = append(left, buttons(formButton{"Explain value change", func() { vm.desk.bench.valueOpen = !vm.desk.bench.valueOpen; vm.redraw() }, vm.desk.bench.valueOpen}))
			if vm.desk.bench.valueOpen {
				left = append(left, vm.changeInValue(*s)...)
			}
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
	if h := vm.characterView(); len(h.profile.Goals) > 0 && vm.item != nil && !vm.item.Unidentified {
		for _, slot := range character.Slots(vm.item.Class) {
			old, ok := h.profile.Items[slot]
			if !ok {
				continue
			}
			proposed := h.profile.Swap(slot, character.Equipped(vm.item))
			left = append(left, fact("Equip over "+old.Name, fmt.Sprintf("%+.2f goal points", proposed.Score()-h.profile.Score())))
			before, after := h.profile.Totals(), proposed.Totals()
			for _, k := range character.Stats {
				if cap := h.profile.Goals[k]; cap > 0 && before[k] >= cap && after[k] < cap {
					left = append(left, warning("Would drop "+k+" below your target."))
				}
			}
		}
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
			if !vm.desk.noHistory {
				left = append(left, buttons(button("Log outcome · "+count(i+1), func() { vm.openRollLog(&step) })))
			}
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
	v := &vm.desk.bench
	materials := r.Materials()
	rows := []formRow{heading("Shopping list · one attempt")}
	if len(materials) == 0 {
		return append(rows, hint("This route has no complete material list."))
	}
	rows = append(rows, hint("Stock for any branch. You may have some left after the roll."))
	lib, stockErr := vm.sessions.store.LoadLibrary()
	var missing []craft.RouteMaterial
	var owned bool
	for _, m := range materials {
		q := lib.Stock(vm.leagueName(), m.Name)
		if q > 0 {
			owned = true
		}
		remaining := max(0, m.Quantity-q)
		label := fmt.Sprintf("× %d", m.Quantity)
		if q > 0 {
			label = fmt.Sprintf("%d owned · need %d more", q, remaining)
		}
		rows = append(rows, fact(m.Name, label))
		if remaining > 0 {
			m.Quantity, m.Mean = remaining, float64(remaining)
			missing = append(missing, m)
		}
	}
	if stockErr != nil && vm.sessions.store.Dir != "" {
		rows = append(rows, warning("Inventory unavailable. Showing full quantities."))
	}
	if owned {
		rows = append(rows, hint("Route costs include the value of materials already owned. Stock stays unchanged until you update it."))
	}
	rows = append(rows, buttons(button("Inventory & wealth", func() { vm.openInventory(project.Holding{}) })))
	if r.Known {
		rows = append(rows, fact("Average used per try", vm.targetCost(r.Cost)), fact("Most spent on one path", vm.reserveCost(r.MaxCost)))
	}
	if !r.Safe() {
		return append(rows, warning("Only fully priced routes with verified odds and no risk to matched tiers can create alerts."))
	}
	name := vm.item.DisplayName()
	rule := project.WatchRule{League: vm.leagueName(), Basket: materials, Quantity: 1}
	if s := vm.sessions.current; s != nil {
		rule.ProjectID = s.ID
	}
	if owned && len(missing) == 0 {
		rows = append(rows, callout("All materials are in stock."))
	}
	if owned && len(missing) > 0 {
		rows = append(rows, field("Budget for missing stock in divine", &v.shortfall, "Current shortfall only"), buttons(button("Watch missing materials", func() {
			n, err := readAmount(v.shortfall)
			if err != nil || n <= 0 {
				vm.desk.problem = "Enter a positive budget for missing materials."
				vm.redraw()
				return
			}
			w := rule
			w.Basket = missing
			w.Target = n
			w.Name = "Missing stock · " + name
			vm.addWatch(w, watch.Quote{})
		})), hint("Watches the quantities missing now. Replace this watch after changing stock."))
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

// Compare an intermediate with the player's own purchase and finish
// assumptions. A projected ask is never booked as cash or a confirmed sale.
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
