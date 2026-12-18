package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/project"
)

type retryView struct {
	query, find string
	visible     bool
	checkpoint  string
	partial     *craft.RetryOption
	steps       int
	generation  int
	cost        craft.Economics
	result      *craft.RetryPlan
}

func (vm *viewModel) retryRows() []formRow {
	d := &vm.desk
	t := &vm.target
	v := &d.retries
	p := vm.plannerForItem()
	if p == nil || !vm.canSpend() || t.selectedCount() == 0 || t.result.Complete || t.solving {
		return nil
	}
	if v.steps == 0 {
		v.steps = 12
	}
	rows := []formRow{heading("Recover from misses"), hint("Try again on this item. Preserve Keep locks and matched tiers. An omen and its currency count as one action.")}
	var choices []formButton
	for _, n := range []int{6, 12, 24, 48, 96} {
		choices = append(choices, formButton{count(n) + " actions", func() { vm.cancelJob(); v.steps = n; v.result = nil; vm.redraw() }, v.steps == n})
	}
	costs := func() (craft.Economics, error) {
		var e craft.Economics
		for x, raw := range map[*float64]string{&e.Initial: d.base, &e.Budget: d.budget} {
			if raw != "" {
				n, err := vm.readCost(raw)
				if err != nil {
					return e, err
				}
				*x = n
			}
		}
		return vm.limitTrialBudget(e)
	}
	rows = append(rows, buttons(choices...), hint("48 actions allows two temporary misses at once. 96 allows three. Search limits may omit routes."))
	search := func(resume bool) {
		e, err := costs()
		if err != nil {
			d.problem = err.Error()
			vm.redraw()
			return
		}
		g, id, steps := t.goalsCopy(), t.generation, v.steps
		budget := e.Budget
		if budget > 0 {
			budget -= e.Initial
			if budget <= 0 {
				d.problem = "No budget left after buying the item."
				vm.redraw()
				return
			}
		}
		if resume {
			n, err := vm.sessions.store.NextHorizon(project.RecoveryKey(vm.leagueName(), vm.item, g, e))
			if err != nil {
				d.problem = err.Error()
				vm.redraw()
				return
			}
			steps = n
			v.steps = n
		}
		v.result, v.partial, v.checkpoint = nil, nil, ""
		store := vm.sessions.store
		persist := !d.noHistory && !d.hideHistory && store.Dir != ""
		key := project.RecoveryKey(vm.leagueName(), vm.item, g, e)
		vm.runJob("Comparing retries and temporary rolls…", func(ctx context.Context) (func(), error) {
			outer := ctx
			ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
			defer cancel()

			var journal *craft.SearchJournal
			if persist {
				journal = store.SearchJournal(key, steps)
			}
			if !resume && (journal == nil || len(journal.Saved.Layers) == 0) {
				for _, n := range []int{12, 24, 48} {
					if n >= steps {
						break
					}
					plan, err := p.Explore(ctx, g, budget, n)
					if err != nil {
						return nil, err
					}

					vm.post(func() {
						if outer.Err() == nil && id == t.generation {
							v.result = &plan
							v.cost = e
							v.generation = id
							d.job = fmt.Sprintf("Checked %d actions · searching up to %d…", n, steps)
							vm.redraw()
						}
					})
				}
			}
			plan, err := p.ContinueTrials(ctx, g, budget, steps, journal)
			var partial *craft.RetryOption
			if err == nil && len(g.Rules.Minimum) > 0 {
				if est, e := p.EstimateRolls(ctx, g, budget, min(24, steps)); e == nil {
					partial = est.Ordinary
				}
			}
			return func() { v.result = &plan; v.cost = e; v.generation = id; v.partial = partial; v.checkpoint = "" }, err
		})
	}
	rows = append(rows, buttons(button("Search recovery routes", func() { search(false) }), button("Resume checkpoint", func() { search(true) })))
	if !d.noHistory && !d.hideHistory && vm.sessions.store.Dir != "" {
		rows = append(rows, hint("Cancel during route evaluation to keep completed decisions. Search again at the same depth to resume. A new interruption replaces the previous save."))
	}
	if v.result == nil || v.generation != t.generation {
		return rows
	}
	if e, err := costs(); err != nil || v.cost != e {
		return append(rows, warning("Costs changed. Search again to update the result."))
	}
	result := v.result
	if result.Resumed > 0 {
		rows = append(rows, hint("Resumed "+count(result.Resumed)+" completed layers after checking prices and actions."))
	}
	if result.Steps < 96 && d.job == "" {
		rows = append(rows, buttons(button("Save checkpoint", func() {
			key := project.RecoveryKey(vm.leagueName(), vm.item, t.goalsCopy(), v.cost)
			if err := vm.sessions.store.SaveCheckpoint(project.Checkpoint{Key: key, Steps: result.Steps}); err != nil {
				d.problem = err.Error()
			} else {
				v.checkpoint = "Saved. Resume recalculates at the next depth with current prices."
			}
			vm.redraw()
		})))
		if v.checkpoint != "" {
			rows = append(rows, hint(v.checkpoint))
		}
	}
	if a := v.partial; a != nil {
		rows = append(rows, heading("Partial tiers · separate estimate"), warning("Assumes uniform integer rolls for the first stat. Excluded from the ordinary route."), fact("Up to "+count(min(24, result.Steps))+" actions", targetOdds(a.Chance)), hint("First  "+a.Action), fact("Reserve", vm.reserveCost(a.Reserve)))
	}
	rows = append(rows, hint(fmt.Sprintf("%d item states · up to %d actions · required goals only", result.States, result.Steps)))
	if result.Budget > 0 {
		rows = append(rows, fact("Available for crafting", vm.targetCost(result.Budget)))
	}
	if result.Message != "" {
		rows = append(rows, hint(result.Message))
	}
	if result.Limited {
		rows = append(rows, hint("Conservative estimate. Skipped branches count as misses."))
	}
	if result.Rounded {
		rows = append(rows, hint("Budgeted costs round up for the search."))
	}
	if len(result.Progress) > 1 {
		rows = append(rows, heading("When to stop retrying"), hint("Ordinary routes · each row replans from scratch at a different limit."))
		for _, pt := range result.Progress {
			first, _, _ := strings.Cut(pt.First, "\n")
			rows = append(rows, fact(plural(pt.Actions, "action", "actions")+" · "+targetOdds(pt.Chance), "Avg. "+vm.targetCost(pt.Average)), hint("Start with "+first))
		}
	}
	for _, opt := range []*craft.RetryOption{result.Ordinary, result.Bench} {
		if opt == nil {
			continue
		}
		if opt == result.Bench {
			rows = append(rows, warning("Separate estimate · permanent reforge even on a miss. Bench weights are unknown."))
		} else {
			rows = append(rows, heading("Ordinary route"))
		}
		first, details, _ := strings.Cut(opt.Action, "\n")
		rows = append(rows, fact(first, vm.targetCost(opt.Cost)))
		if details != "" {
			rows = append(rows, hint(details))
		}
		rows = append(rows, fact("All goals on this copy", targetOdds(opt.Chance)), fact("Average spend", vm.targetCost(opt.Average)), fact("Reserve at most", vm.reserveCost(opt.Reserve)), fact("Finish on first action", targetOdds(opt.Immediate)))
		if opt.Stop > 1e-8 {
			rows = append(rows, fact("First roll ends attempt without success", targetOdds(opt.Stop)))
		}
		if opt.Trials != nil {
			rows = append(rows, heading("10,000 runs on one copy"), hint("Follows the chosen recovery after each roll. Spending includes the first item and runs that stop early."))
			rows = append(rows, vm.sampleRows(*opt.Trials, v.cost.Initial)...)
		}
		if opt == result.Ordinary && len(opt.Cases) > 0 {
			rows = append(rows, heading("What if I miss?"), field("First roll or removed modifier", &v.find, "e.g. resistance"), buttons(button("Find follow-up", func() { v.query = strings.ToLower(strings.TrimSpace(v.find)); vm.redraw() })))
			shown := 0
			for _, c := range opt.Cases {
				if !strings.Contains(strings.ToLower(c.Roll), v.query) {
					continue
				}
				rows = append(rows, heading(c.Roll), fact(c.Next, vm.targetCost(c.Cost)), fact("Chance to finish from here", targetOdds(c.Chance)), fact("Further reserve", vm.reserveCost(c.Reserve)))
				shown++
				if shown >= 4 {
					break
				}
			}
			if shown == 0 {
				rows = append(rows, hint("No matching continuation found. Recheck the item in Plan."))
			}
			rows = append(rows, hint("Shows up to four common outcomes with a continuation. Recheck actual tiers before spending."))
		} else if len(opt.Follow) > 0 {
			rows = append(rows, heading("Possible follow-ups"), hint("Each row shows one example. Check the actual item again before spending."))
			for _, f := range opt.Follow[:min(4, len(opt.Follow))] {
				rows = append(rows, hint(f.Example), fact("Then "+f.Action, vm.targetCost(f.Cost)))
			}
		}
	}
	if len(result.Alternatives) > 0 {
		rows = append(rows, heading("Separate estimates · Abyss options"))
		for _, step := range result.Alternatives[:min(4, len(result.Alternatives))] {
			rows = append(rows, heading(step.Title), fact("Estimated success", targetOdds(step.Chance)), fact("Reserve", vm.reserveCost(step.Cost)))
			for i, instruction := range step.Steps {
				rows = append(rows, hint(count(i+1)+". "+instruction))
			}
			rows = append(rows, warning(step.Detail))
		}
	}
	return rows
}
