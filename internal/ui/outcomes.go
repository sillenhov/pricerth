package ui

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"

	"pricerth/internal/character"
	"pricerth/internal/craft"
	"pricerth/internal/parser"
)

type outcomeView struct {
	open, quality bool
	values        map[string]*string
	budget        string
	checked       craft.OutcomeRequest
	result        *craft.OutcomeReport
	item          *parser.Item
}

func (vm *viewModel) outcomeRequest() (craft.OutcomeRequest, error) {
	v := &vm.desk.flex.outcome
	req := craft.OutcomeRequest{Goals: vm.target.goalsCopy(), Minimum: character.Values{}}
	if v.quality {
		req.Quality = 20
	}
	for k, raw := range v.values {
		if strings.TrimSpace(*raw) == "" {
			continue
		}
		n, e := readAmount(*raw)
		if e != nil || n <= 0 {
			return req, fmt.Errorf("Use a positive minimum for %s.", k)
		}
		req.Minimum[k] = n
	}
	if v.budget != "" {
		n, e := readAmount(v.budget)
		if e != nil {
			return req, e
		}
		req.Budget = n
	}
	return req, nil
}
func (vm *viewModel) outcomeRows() ([]formRow, []formRow) {
	v := &vm.desk.flex.outcome
	p, _ := vm.target.backend.(*craft.TargetPlanner)
	if v.item != vm.item {
		*v = outcomeView{open: true, item: vm.item, values: map[string]*string{}, budget: vm.desk.budget}
	}
	if v.values == nil {
		v.values = map[string]*string{}
	}
	for _, k := range craft.OutcomeStats {
		if v.values[k] == nil {
			v.values[k] = new(string)
		}
	}
	l := []formRow{buttons(button("Back to modifiers", func() { vm.cancelJob(); v.open = false; vm.redraw() })), heading("Minimum totals on this item"), hint("Choose up to eight. Keep, Remove and reserved slots still apply. A blank field leaves that stat unconstrained."), field("Crafting budget · div", &v.budget, "0 means no limit")}
	if vm.item.Quality < 20 {
		l = append(l, buttons(formButton{"Project at 20% quality", func() { v.quality = !v.quality; vm.redraw() }, v.quality}))
	}
	l = append(l, buttons(button("Find combinations", func() {
		req, e := vm.outcomeRequest()
		if e != nil || p == nil || vm.sessions.current != nil {
			vm.desk.problem = "Pause the tracked project and load the modifier catalogue first."
			if e != nil {
				vm.desk.problem = e.Error()
			}
			vm.redraw()
			return
		}
		v.result = nil
		vm.runJob("Checking totals and routes…", func(ctx context.Context) (func(), error) {
			ctx, stop := context.WithTimeout(ctx, 90*time.Second)
			defer stop()
			result, e := p.Outcomes(ctx, req)
			return func() { v.result = &result; v.checked = req }, e
		})
	})))
	for _, k := range craft.OutcomeStats {
		l = append(l, field(k, v.values[k], "No minimum"))
	}
	r := []formRow{heading("Combinations"), hint(fmt.Sprintf("Current quality %d%% · %d sockets. Existing rune effects stay in place. Unselected explicit rolls are left out of the totals.", vm.item.Quality, vm.item.RuneSockets))}
	if v.quality {
		r = append(r, warning("Quality is a separate what-if. Verify eligibility and cost before crafting."))
	}
	if v.result == nil {
		return l, append(r, hint("Enter totals and choose Find combinations. Set reserved slots under Back to modifiers."))
	}
	if req, e := vm.outcomeRequest(); e != nil || !reflect.DeepEqual(req, v.checked) {
		return l, append(r, warning("Inputs changed. Find combinations again."))
	}
	a := v.result
	summary := fmt.Sprintf("%d combinations checked", a.Examined)
	if req := v.checked.Goals.Rules; req.FreePrefixes+req.FreeSuffixes > 0 {
		var slots []string
		for i, n := range []int{req.FreePrefixes, req.FreeSuffixes} {
			if n > 0 {
				label := []string{"prefix", "suffix"}[i]
				if n != 1 {
					label += "es"
				}
				slots = append(slots, count(n)+" "+label)
			}
		}
		summary += " · Leave " + strings.Join(slots, " and ") + " open"
	}
	r = append(r, hint(summary))
	if a.Limited {
		r = append(r, hint("Showing a limited selection. Other combinations may exist."))
	}
	if a.Message != "" {
		r = append(r, warning(a.Message))
	}
	for i, x := range a.Plans {
		title := "Meets the projected minimums"
		if x.Complete {
			title = "Modifier requirements met"
		} else if x.Conditional {
			title = "Depends on the roll"
		}
		r = append(r, heading(count(i+1)+" · "+title))
		for _, k := range craft.OutcomeStats {
			if v.checked.Minimum[k] == 0 {
				continue
			}
			amount := decimal(x.Floor[k])
			if x.High[k] > x.Floor[k] {
				amount += " – " + decimal(x.High[k])
			}
			r = append(r, fact(k, amount))
		}
		for _, g := range x.Goals.Add {
			label := "Add  " + vm.target.mod(g.ID).Label() + " · " + tierName(g.Tier)
			if n := x.Goals.Rules.Minimum[g.ID]; n > 0 {
				label += " · at least " + decimal(n)
			}
			r = append(r, hint(label))
		}
		if !x.Conditional || x.HasThresholds {
			r = append(r, buttons(button("Review goals in Plan", func() {
				if req, e := vm.outcomeRequest(); e != nil || !reflect.DeepEqual(req, v.checked) || vm.sessions.current != nil {
					vm.desk.problem = "Recheck these goals before applying."
					vm.redraw()
					return
				}
				vm.desk.budget = v.budget
				vm.desk.econ.Budget = v.checked.Budget
				vm.target.compareEstimates = false
				vm.target.preferOdds = true
				budget := v.checked.Budget
				vm.loadGoals(x.Goals)
				vm.target.outcomeBudget = budget
				vm.changePage("Plan")
				vm.solve()
			})))
		}
		if example := x.Example; example != nil {
			r = append(r, warning("Example only · costs and budget unchecked"), hint("1. "+example.First))
			if example.If != "" && example.Then != "" {
				condition := "If you roll " + example.If
				if lost, ok := strings.CutPrefix(example.If, "Lose "); ok {
					condition = "If you lose " + lost
				}
				r = append(r, hint(condition+" → "+example.Then))
			}
			if x.Conditional {
				r = append(r, hint("Assumes uniform integer rolls. Separate from the safe plan."))
			}
			r = append(r, fact("Estimated chance in up to 8 actions", targetOdds(example.Chance)))
		}
		for _, id := range x.Goals.Keep {
			r = append(r, hint("Keep  "+vm.target.mod(id).CurrentText))
		}
		for _, id := range x.Goals.Remove {
			r = append(r, hint("Remove  "+vm.target.mod(id).CurrentText))
		}
		if x.First != "" {
			label := "All goals on this copy"
			if x.Estimated {
				label = "Estimated · up to 8 actions"
				r = append(r, warning("Assumes uniform integer rolls. Separate from the safe plan."))
			}
			r = append(r, fact(label, targetOdds(x.Chance)), hint("1. "+x.First), fact("Average spend", vm.targetCost(x.Average)), fact("Reserve", vm.reserveCost(x.Reserve)))
		}
		if x.Reason != "" {
			r = append(r, hint(x.Reason))
		}
	}
	return l, r
}
