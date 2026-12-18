package ui

import (
	"fmt"
	"pricerth/internal/craft"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"slices"
	"strings"
)

func (a nextAction) preview() *project.Recipe {
	if a.name == "" {
		return nil
	}
	p := &project.Recipe{Patch: craft.RulesPatch, Chance: a.chance, Reserve: a.reserve, Limited: a.limited}
	if r := a.route; r != nil && len(r.Steps) == len(r.StepCosts) && len(r.Steps) <= 256 {
		if len(r.Forecast) > 0 {
			finish := r.Forecast[0].Finish
			p.Finish = &finish
		}
		for i, name := range r.Steps {
			step := project.RecipeStep{Action: name, Cost: r.StepCosts[i]}
			if i < len(r.Choices) {
				for _, c := range r.Choices[i] {
					if c.Next > i+1 && c.Next <= len(r.Steps) {
						step.Choices = append(step.Choices, c)
					}
				}
			}
			p.Steps = append(p.Steps, step)
		}
	} else {
		p.Follow = slices.Clone(a.follow[:min(len(a.follow), 128)])
		if len(a.follow) > len(p.Follow) {
			p.Limited = true
		}
	}
	return p
}

func recipeRows(s project.CraftSession) []formRow {
	p := s.Recipe
	if p == nil || s.Next == "" {
		return nil
	}
	rows := []formRow{heading("Saved route · verify before spending"), fact("Chance to finish", targetOdds(p.Chance)), fact("Maximum cost", sessionAmount(p.Reserve))}
	if p.Limited {
		rows = append(rows, hint("The search hit a limit. Better paths may exist."))
	}
	if len(p.Steps) > 0 {
		for i, x := range p.Steps {
			name, detail, _ := strings.Cut(x.Action, "\n")
			rows = append(rows, fact(count(i+1)+". "+name, sessionAmount(x.Cost)))
			if detail != "" {
				rows = append(rows, hint(detail))
			}
			for _, c := range x.Choices {
				when := "Continue"
				if c.When != "" {
					when = "If you " + c.When
				}
				rows = append(rows, hint(when+" → step "+count(c.Next)))
			}
		}
	} else {
		rows = append(rows, fact("1. "+s.Next, sessionAmount(s.NextCost)))
		if len(p.Follow) > 0 {
			rows = append(rows, heading("After this roll · examples"))
		}
		for _, f := range p.Follow {
			next, _, _ := strings.Cut(f.Action, "\n")
			rows = append(rows, hint(f.Example), fact(next, sessionAmount(f.Cost)))
		}
	}
	return append(rows, hint("Follow only the matching branch. Check the actual item again after every roll."))
}

func (vm *viewModel) copilotControls(s project.CraftSession) []formRow {
	if s.Manual || vm.sessions.review || vm.sessions.stale || vm.sessions.editing || vm.desk.items.preview {
		return nil
	}
	v := &vm.desk.bench
	if v.project != s.ID || v.revision != s.Revision {
		v.project, v.revision, v.steps, v.sell = s.ID, s.Revision, s.Horizon(), ""
		if s.SellAt > 0 {
			v.sell = decimal(s.SellAt)
		}
	}
	var choices []formButton
	for _, n := range []int{6, 12, 24, 48, 96} {
		choices = append(choices, formButton{count(n), func() { v.steps = n; vm.redraw() }, v.steps == n})
	}
	return []formRow{heading("Recovery limit · actions"), buttons(choices...), hint("Longer searches can take more time. Keep locks, protected tiers and the remaining budget still apply."),
		field("Consider selling at · div, ex or chaos", &v.sell, "Optional low asking price"),
		buttons(button("Update copilot", func() {
			n := 0.
			var err error
			if v.sell != "" {
				n, err = vm.readCost(v.sell)
			}
			if err != nil {
				vm.desk.problem = err.Error()
				vm.redraw()
				return
			}
			next := s
			next.SellAt, next.RecoverySteps = n, v.steps
			next.Recipe, next.Next, next.NextCost, next.NextKnown = nil, "", 0, false
			if vm.storeSession(next) {
				vm.desk.problem = ""
				vm.solve()
			}
		}))}
}

// A stop suggestion is only justified by a supported conservative asking
// price. Nothing in this decision is a confirmed sale or an automatic action.
func (vm *viewModel) craftDecision(s project.CraftSession, a nextAction) []formRow {
	if a.name == "" {
		return nil
	}
	if r := vm.res; r != nil && !vm.desk.items.preview && r.BoundKind == price.BoundNone && r.Suggestions != nil && r.Suggestions.Sellers >= 3 && len(r.Cautions) == 0 && r.Confidence != price.ConfidenceLow && r.Confidence != "" {
		low := r.Suggestions.Quick
		if s.SellAt > 0 && low >= s.SellAt {
			return []formRow{callout("Consider selling now"), fact("Low asking estimate", sessionAmount(low)), hint("Your " + sessionAmount(s.SellAt) + " target is covered. A sale is uncertain. Continue only if you still want the remaining goals.")}
		}
		if e := vm.desk.econ; e.FinishedKnown && e.Finished > 0 && low > 0 && low+a.price >= e.Finished {
			return []formRow{warning("Consider stopping here"), hint("The low ask plus the next step reaches the finished item's price. Check your budget before spending.")}
		}
	}
	if n := len(s.History); n > 0 && s.History[n-1].Action != a.name {
		return []formRow{callout("Change strategy · " + a.name), hint("Recalculated after " + s.History[n-1].Action + " with your remaining budget.")}
	}
	return []formRow{callout(fmt.Sprintf("Continue · up to %d recovery actions", s.Horizon()))}
}
