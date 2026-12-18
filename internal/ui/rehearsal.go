package ui

import (
	"fmt"
	"strings"

	"pricerth/internal/craft"
	"pricerth/internal/project"
)

func latestConfirmed(s *project.CraftSession) []formRow {
	if s == nil || len(s.History) == 0 {
		return nil
	}
	x := s.History[len(s.History)-1]
	cost := "Cost unknown"
	if x.Known {
		cost = sessionAmount(x.Cost)
	}
	return []formRow{fact(fmt.Sprintf("Confirmed %d · %s", len(s.History), x.Action), cost), hint(x.Change)}
}

// A recovery policy can have a different first action from the draft.
// Never substitute the first ordinary route for that policy.
func (vm *viewModel) currentRoute() *craft.TargetRoute {
	t := &vm.target
	if !vm.canSpend() || t.solving || t.loading || t.result.Complete || vm.sessions.editing || t.problem != "" {
		return nil
	}
	if vm.guideActive() {
		return vm.sessions.guide.route
	}
	rs := t.routes()
	if len(rs) == 0 {
		return nil
	}
	return &rs[0]
}

func (vm *viewModel) rehearsalLink() []formRow {
	t := &vm.target
	if !vm.desk.open || t.solving || t.loading || vm.sessions.review || vm.sessions.editing || !vm.canSpend() || t.result.Complete {
		return nil
	}
	r := vm.currentRoute()
	if r != nil && !t.result.Partial && len(r.Forecast) > 0 && len(r.Forecast) == len(r.Steps) {
		actions := []formButton{button("Rehearse hit or miss", func() { vm.inspectRoute(*r) })}
		if r.Safe() && vm.plannerForItem() != nil && vm.renderPage() == "Plan" && vm.target.previewTab != "Target" {
			actions = append(actions, vm.tryPlanButton().buttons[0])
		}
		return []formRow{buttons(actions...)}
	}
	if t.selectedCount() == 0 || vm.guideActive() && vm.sessions.guide.name != "" {
		return nil
	}
	if r != nil && r.Known && !t.result.Partial {
		return nil
	}
	return vm.blockedRows()
}

// In the expanded planner the fixed heading owns the stop reason. Keep
// recovery actions in the scrollable body and show the reason inline on
// other screens and in the compact planner.
func (vm *viewModel) planHeaderVisible() bool {
	return vm.desk.open && vm.renderPage() == "Plan"
}

func (vm *viewModel) blockedRows() []formRow {
	t := &vm.target
	var rows []formRow
	if !vm.planHeaderVisible() || len(t.routes()) > 0 {
		rows = append(rows, warning(vm.blockedReason()))
	}
	if len(t.keep) > 0 {
		rows = append(rows, hint("Keep protects your exact rolls. You can compare other options without unlocking them."))
	}
	if vm.plannerForItem() != nil {
		bs := []formButton{button("Explore recovery", func() { vm.openRecovery(); vm.changePage("Compare") })}
		if len(t.goals) > 0 {
			bs = append(bs, button("Find a cheaper tier", vm.reviewSavings))
		}
		rows = append(rows, buttons(bs...))
	}
	if !vm.practice && vm.res != nil && vm.res.OfferRule() != nil {
		rows = append(rows, buttons(button("Watch comparable gear…", func() { vm.desk.watches.gear = true; vm.changePage("Watch") })))
	}
	return rows
}
func (vm *viewModel) blockedReason() string {
	t := &vm.target
	if t.problem != "" {
		return "Paused · " + t.problem
	}
	if t.result.Partial {
		return "Only progress is modelled. The remaining steps and cost are unknown."
	}
	if vm.guideActive() && vm.sessions.guide.limited {
		return "Search limit reached. More routes may exist."
	}
	unknown, risk, estimate := false, false, false
	for _, r := range t.result.Routes {
		switch {
		case r.Estimated:
			estimate = true
		case r.Loss > 0:
			risk = true
		case !r.Known:
			unknown = true
		default:
			if s := vm.sessions.current; s != nil && s.Budget > 0 {
				if spent, ok := s.Spent(); ok && r.MaxCost > s.Budget-spent {
					return "The full route costs more than your remaining budget."
				}
			}
		}
	}
	switch {
	case unknown:
		return "Missing material prices. There is no verified spending limit."
	case risk:
		return "Available routes risk losing a matched tier."
	case estimate:
		return "Only estimated odds are available."
	case len(t.result.Marks)+len(t.result.Strategies) > 0:
		return "Only permanent or unverified options found. Review them separately."
	case len(t.result.Routes) == 0 && t.result.Message != "":
		return t.result.Message
	case len(t.keep) > 0:
		return "No protected route found under the current locks and search limits."
	default:
		return "No complete route found with these goals and available rules."
	}
}

func (vm *viewModel) rehearseEnd(outcome string, spent float64, known bool) []formRow {
	v := &vm.desk.tree
	rows := []formRow{heading("Rehearsal only · " + outcome), hint("No spend or item changes recorded.")}
	if known {
		rows = append(rows, fact("Simulated spend", vm.targetCost(spent)))
		if s := vm.sessions.current; s != nil && s.Budget > 0 {
			if paid, ok := s.Spent(); ok {
				left := s.Budget - paid - spent
				if left < 0 {
					rows = append(rows, warning("This would exceed the remaining budget."))
				} else {
					rows = append(rows, fact("Would remain", sessionAmount(left)))
				}
			}
		}
	}
	if outcome == "Hit" {
		rows = append(rows, callout("All goals met. Stop here."))
	} else {
		rows = append(rows, warning("Stop and recheck the actual item. The next action depends on the new rolls."), hint("Explore recovery starts from the checked item. Use Simulate to try a specific changed roll."))
		rows = append(rows, buttons(button("Try in Simulate", vm.openCurrencyBench), button("Explore recovery", func() { vm.openRecovery(); vm.changePage("Compare") })))
	}
	return append(rows, primary("Try a different outcome", func() { v.end = ""; vm.redraw() }))
}

func (vm *viewModel) guideStep(s project.CraftSession, a nextAction) []formRow {
	rows := vm.craftDecision(s, a)
	rows = append(rows, heading(fmt.Sprintf("Next · step %d", len(s.History)+1)))
	if a.route != nil && len(a.route.Supplies) > 0 {
		use := a.route.Supplies[0]
		rows = append(rows, formRow{tiles: []benchTile{{gear: true, icon: use.Currency, title: a.name, caption: "Recheck after this step", tip: a.name}}})
	} else {
		rows = append(rows, callout(a.name))
	}
	rows = append(rows, fact("Cost now", sessionAmount(a.price)), fact("Chance to finish on this item", targetOdds(a.chance)), fact("Maximum route cost", sessionAmount(a.reserve)))
	if a.detail != "" {
		rows = append(rows, hint(a.detail))
	}
	if a.limited {
		rows = append(rows, hint("Search limited. Other routes may exist."))
	}
	if len(a.follow) > 0 {
		rows = append(rows, heading("After this roll · preview"))
		for _, f := range a.follow[:min(2, len(a.follow))] {
			name, _, _ := strings.Cut(f.Action, "\n")
			rows = append(rows, hint(f.Example), fact(name, sessionAmount(f.Cost)))
		}
	}
	return append(rows, hint("Recheck after this step. Confirm the change and cost. Use Record miss if nothing changed."))
}
