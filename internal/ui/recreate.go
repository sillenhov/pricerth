package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

type reversePlan struct {
	input    candidate
	proposal craft.Recreation
	problem  string
}
type reverseView struct {
	usePlan                      bool
	blank                        string
	plans                        []reversePlan
	selected, generation, offset int
	res                          *price.Result
	budget                       float64
	notice                       string
}

func (vm *viewModel) reverseGoals() (craft.GoalSet, error) {
	p := vm.plannerForItem()
	if p == nil {
		return craft.GoalSet{}, fmt.Errorf("The modifier catalogue is unavailable.")
	}
	if vm.desk.reverse.usePlan {
		if vm.target.selectedCount() == 0 {
			return craft.GoalSet{}, fmt.Errorf("Choose goals in Plan first.")
		}
		g := vm.target.goalsCopy()
		return p.Recipe(&g)
	}
	return p.Recipe(nil)
}
func (vm *viewModel) reverseInputs() ([]candidate, int) {
	var inputs []candidate
	omitted := 0
	for _, c := range vm.candidates() {
		if c.item == nil || !strings.EqualFold(c.item.Class, vm.item.Class) {
			omitted++
			continue
		}
		inputs = append(inputs, c)
	}
	return inputs, omitted
}
func (vm *viewModel) recreate() { vm.recreateFrom(nil) }
func (vm *viewModel) recreateFrom(only *candidate) {
	d := &vm.desk.reverse
	p := vm.plannerForItem()
	goals, err := vm.reverseGoals()
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	options, _ := vm.reverseInputs()
	const batch = 8
	start := min(len(options), d.offset)
	options = options[start:min(start+batch, len(options))]
	if only != nil {
		options = []candidate{*only}
	} else if d.blank != "" {
		price, err := vm.readCost(d.blank)
		if err != nil {
			vm.desk.problem = err.Error()
			vm.redraw()
			return
		}
		it := p.Blank()
		if it != nil {
			options = append([]candidate{{name: "Clean " + it.BaseType, item: it, cost: price}}, options...)
		}
	}
	includeCurrent := d.usePlan && only == nil && vm.canSpend() && !vm.desk.items.preview
	if len(options) == 0 && !includeCurrent {
		vm.desk.problem = "Add an item or enter a price for a clean base."
		vm.redraw()
		return
	}
	e, err := vm.limitTrialBudget(vm.desk.econ)
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	gen, res, ownedGoals, ownedItem := vm.target.generation, vm.res, vm.target.goalsCopy(), vm.item
	vm.runJob("Comparing starting items…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		plans, err := compareStarts(ctx, p, goals, options, e)
		if err != nil {
			return nil, err
		}
		if includeCurrent {
			// The owned copy must use its exact Keep locks. A purchased
			// candidate can meet the recipe with different individual rolls.
			base := p.WithBudget(e.Budget)
			r, solveErr := base.SolveGoals(ctx, ownedGoals)
			row := reversePlan{input: candidate{name: "Your current item", item: ownedItem}, proposal: craft.Recreation{Planner: base, Goals: ownedGoals, Result: r}}
			if solveErr != nil {
				row.problem = solveErr.Error()
			} else if !r.Complete {
				policies := r.Policies(craft.Safe, craft.Economics{Budget: e.Budget})
				if len(policies) > 0 {
					row.proposal.Best, row.proposal.Found = policies[0], true
				} else {
					row.problem = "No verified route within budget preserves this item's exact locks."
				}
			}
			plans = append([]reversePlan{row}, plans...)
			rankStarts(plans, e)
		}
		return func() {
			d.res, d.generation, d.plans, d.selected, d.budget, d.notice = res, gen, plans, 0, e.Budget, ""
		}, ctx.Err()
	})
}
func (vm *viewModel) saveRecreation(plan reversePlan) {
	d := &vm.desk.reverse
	s := project.CraftSession{Name: "Recreate " + vm.item.DisplayName(), League: vm.leagueName(), Status: project.Paused, Start: plan.input.item, Current: plan.input.item, Goals: plan.proposal.Goals}
	if d.budget > 0 {
		s.Budget = max(0, d.budget-plan.input.cost)
	}
	if err := vm.sessions.store.Save(&s); err != nil {
		vm.desk.problem = err.Error()
	} else {
		vm.readSessions()
		d.notice = "Saved as paused. Check the starting item to resume. The budget excludes its purchase price."
	}
	vm.redraw()
}
func (vm *viewModel) reverseRows() ([]formRow, []formRow) {
	d := &vm.desk.reverse
	l := []formRow{heading("Recreate the modifiers"), hint("Compare a clean base with items you can buy. Targets use the same affix families and minimum tiers. Exact rolls, sockets, quality and special sources can differ.")}
	if vm.plannerForItem() == nil {
		return append(l, warning(vm.target.problem)), vm.candidateRows()
	}
	choose := func(use bool) func() { return func() { d.usePlan = use; vm.invalidateCandidates(); vm.redraw() } }
	l = append(l, buttons(formButton{"Checked modifiers", choose(false), !d.usePlan}, formButton{"Plan goals", choose(true), d.usePlan}))
	if d.usePlan {
		l = append(l, hint("Your current item counts as one owned copy with exact locks and zero purchase cost. On another base, Keep requests the same tier or better. Remove becomes Avoid."))
	}
	goals, err := vm.reverseGoals()
	if err != nil {
		l = append(l, warning(err.Error()))
	} else {
		for _, g := range goals.Add {
			l = append(l, fact(vm.target.mod(g.ID).Label(), tierName(g.Tier)))
		}
	}
	options, skipped := vm.reverseInputs()
	if d.offset >= len(options) {
		d.offset = 0
	}
	l = append(l, field("Clean base price · div, ex or chaos", &d.blank, "Blank to skip, 0 if owned"), hint("Budget and replacement terms come from Compare. Each candidate price counts toward the budget."), fact("Candidates with usable affix data", count(len(options))))
	if skipped > 0 {
		l = append(l, hint(plural(skipped, "candidate needs", "candidates need")+" an advanced copy or a matching class."))
	}
	if len(options) > 8 {
		l = append(l, hint(fmt.Sprintf("Comparing items %d–%d of %d", d.offset+1, min(len(options), d.offset+8), len(options))), buttons(button("Previous group", func() { d.offset = max(0, d.offset-8); vm.invalidateCandidates(); vm.redraw() }), button("Next group", func() {
			if d.offset+8 < len(options) {
				d.offset += 8
			}
			vm.invalidateCandidates()
			vm.redraw()
		})))
	}
	l = append(l, primary("Compare starting items", vm.recreate))
	l = append(l, vm.candidateRows()...)
	r := []formRow{heading("Buy or craft")}
	if vm.res.Suggestions != nil {
		r = append(r, fact("Comparable finished item", vm.targetCost(vm.res.Suggestions.Fair)))
	}
	if len(d.plans) == 0 || d.res != vm.res || d.generation != vm.target.generation {
		return l, append(r, hint("Run the comparison to see initial cost, remaining steps and your chance of finishing. Incomplete listings require an advanced copy."))
	}
	r = append(r, hint("Last comparison · ranked by completion chance, then maximum first-try cost. Select a starting item."))
	for i, row := range d.plans {
		label := row.input.name
		if row.problem != "" {
			label += " · unavailable"
		} else if row.proposal.Result.Complete {
			label += " · already meets goals"
		} else {
			label += " · " + targetChance(row.proposal.Best.Route.Chance) + " per try"
		}
		r = append(r, buttons(formButton{label, func() { d.selected = i; d.notice = ""; vm.redraw() }, d.selected == i}))
	}
	plan := d.plans[d.selected]
	r = append(r, fact("Starting price", vm.targetCost(plan.input.cost)))
	if plan.problem != "" {
		return l, append(r, warning(plan.problem))
	}
	if plan.proposal.Result.Complete {
		if plan.input.item == vm.item {
			return l, append(r, heading("Keep this item · all goals met"))
		}
		return l, append(r, heading("Buy as is · required modifiers already present"))
	}
	policy := plan.proposal.Best
	route := policy.Route
	r = append(r, fact("Maximum including purchase", vm.reserveCost(route.MaxCost+plan.input.cost)), fact("One-item success", targetOdds(route.Chance)))
	if policy.Risk.BudgetSet {
		r = append(r, fact("Chance within budget", targetOdds(policy.Risk.WithinBudget)))
	}
	if policy.Risk.AllCostsKnown {
		r = append(r, fact("Average to finish", vm.targetCost(policy.Risk.Average)))
	} else {
		r = append(r, hint("Replacement prices are unknown. Only one attempt is budgeted."))
	}
	if plan.input.item == vm.item {
		r = append(r, buttons(button("Continue with this item", func() { vm.changePage("Plan") })))
	} else if vm.sessions.store.Dir != "" {
		r = append(r, buttons(button("Save as paused project", func() { vm.saveRecreation(plan) })))
	}
	if d.notice != "" {
		r = append(r, hint(d.notice))
	}
	r = append(r, heading("Steps · follow the branch for your roll"))
	for i, step := range route.Steps {
		cost := ""
		if i < len(route.StepCosts) {
			cost = vm.targetCost(route.StepCosts[i])
		}
		r = append(r, fact(count(i+1)+". "+step, cost))
	}
	return l, r
}

func compareStarts(ctx context.Context, p *craft.TargetPlanner, goals craft.GoalSet, options []candidate, e craft.Economics) ([]reversePlan, error) {
	var plans []reversePlan
	for _, c := range options {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		costs := e
		costs.Initial = c.cost
		rec, err := p.WithBudget(0).Recreate(ctx, goals, c.item, costs)
		row := reversePlan{input: c, proposal: rec}
		if err != nil {
			row.problem = err.Error()
		} else if !rec.Found && !rec.Result.Complete {
			row.problem = rec.Result.Message
			if row.problem == "" {
				row.problem = "No complete verified route in budget."
			}
		}
		plans = append(plans, row)
	}
	rankStarts(plans, e)
	return plans, ctx.Err()
}
func rankStarts(plans []reversePlan, e craft.Economics) {
	slices.SortStableFunc(plans, func(a, b reversePlan) int {
		if a.problem != "" || b.problem != "" {
			if a.problem == "" {
				return -1
			}
			if b.problem == "" {
				return 1
			}
			return 0
		}
		chance := func(x reversePlan) float64 {
			if x.proposal.Result.Complete {
				return 1
			}
			if e.Budget > 0 {
				return x.proposal.Best.Risk.WithinBudget
			}
			return x.proposal.Best.Route.Chance
		}
		if n := cmp.Compare(chance(b), chance(a)); n != 0 {
			return n
		}
		return cmp.Compare(a.input.cost+a.proposal.Best.Route.MaxCost, b.input.cost+b.proposal.Best.Route.MaxCost)
	})
}
