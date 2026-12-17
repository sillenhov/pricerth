package ui

import (
	"context"
	"fmt"
	"slices"
	"time"

	"pricerth/internal/price"
)

// FinishPrice keeps the advisor's eligibility and costs. No probabilities
// are inferred from the presence of a valid action.
type FinishPrice struct {
	Name, Summary, Materials string
	Cost                     float64
	Known                    bool
	Samples                  int
	Low, High, Limit         float64
	Second                   string
	SecondCost               float64
	SecondKnown              bool
	Values                   []float64
}
type finishView struct {
	load                         CraftsFunc
	active                       bool
	compare                      finishComparison
	current, success, miss, odds string
	scenario                     *finishScenario
}
type finishScenario struct {
	check                  *price.Result
	current, success, miss float64
	odds                   *float64
}

func (vm *viewModel) decisionRows() ([]formRow, []formRow) {
	if !vm.canCraft() {
		return vm.saleRows()
	}
	v := &vm.desk.risk
	mode := func(on bool) func() {
		return func() { vm.cancelJob(); vm.desk.problem = ""; v.active = on; v.compare.open = false; vm.redraw() }
	}
	nav := buttons(formButton{"Sell or improve", mode(false), !v.active && !v.compare.open}, formButton{"Risk calculator", mode(true), v.active && !v.compare.open}, formButton{"Compare finishes", func() { vm.cancelJob(); vm.desk.problem = ""; v.compare.open = true; vm.redraw() }, v.compare.open})
	var left, right []formRow
	if v.compare.open {
		left, right = vm.compareFinishRows()
	} else if v.active {
		left, right = vm.finishRows()
	} else {
		left, right = vm.saleRows()
	}
	return append([]formRow{nav}, left...), right
}

func (vm *viewModel) loadFinishes() {
	load, r := vm.desk.risk.load, vm.res
	if load == nil || r == nil || vm.craft.run == craftRunning {
		return
	}
	vm.runJob("Checking available finishing crafts…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		a := load(ctx, r, func(CraftStatus) {})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if a.Retry {
			return nil, fmt.Errorf("Craft advice was unavailable. Check the item and try again.")
		}
		return func() {
			if vm.res == r && vm.craft.run != craftRunning {
				vm.craft = craftState{run: craftDone, advice: cloneAdvice(a)}
			}
		}, nil
	})
}

func (vm *viewModel) applyScenario() {
	v := &vm.desk.risk
	s := finishScenario{check: vm.res}
	v.scenario = nil
	vm.desk.problem = ""
	defer vm.redraw()
	if p := vm.res.Suggestions; p != nil && vm.res.BoundKind == price.BoundNone {
		s.current = p.Fair
	}
	for _, f := range []struct {
		text  string
		value *float64
	}{{v.current, &s.current}, {v.success, &s.success}, {v.miss, &s.miss}} {
		if f.text != "" {
			n, err := readAmount(f.text)
			if err != nil {
				vm.desk.problem = err.Error()
				return
			}
			*f.value = n
		}
	}
	if s.current <= 0 || s.success <= s.miss || s.miss > s.current {
		vm.desk.problem = "Enter a positive current price. Success must be worth more than a miss. A miss cannot exceed the current price."
		return
	}
	if v.odds != "" {
		p, err := readAmount(v.odds)
		if err != nil || p > 100 {
			vm.desk.problem = "Enter an assumed chance from 0 to 100 percent, or leave it blank."
			return
		}
		p /= 100
		s.odds = &p
	}
	v.scenario = &s
}

// Divide the total at risk by the extra value of success over a miss.
// Values above one mean even a perfect outcome would lose money.
func (s finishScenario) required(cost float64) float64 {
	return (s.current + cost - s.miss) / (s.success - s.miss)
}

func (vm *viewModel) threshold(s *finishScenario, cost float64, known bool) []formRow {
	if !known {
		return []formRow{hint("Material cost unknown. No break-even estimate.")}
	}
	r := []formRow{fact("Materials", sessionAmount(cost))}
	if s == nil {
		return r
	}
	r = append(r, fact("Loss on a miss", sessionAmount(s.current+cost-s.miss)))
	if s.odds != nil {
		net := (*s.odds)*(s.success-s.miss) - (s.current + cost - s.miss)
		if finite(net) {
			r = append(r, fact("Average gain at your assumed odds", fmt.Sprintf("%+.4g div", net)))
		}
	}
	p := s.required(cost)
	if !finite(p) || p > 1 {
		return append(r, warning("Even success would lose money at these values."))
	}
	return append(r, fact("Success needed to break even", targetOdds(p)))
}

func (vm *viewModel) finishRows() ([]formRow, []formRow) {
	v, r := &vm.desk.risk, vm.res
	left := []formRow{heading("Is the risk worth taking?"), hint("Use your own sale values in divine. The break-even chance tells you how often a good result would need to happen to cover the item and materials.")}
	if r.Suggestions != nil && r.BoundKind == price.BoundNone {
		left = append(left, fact("Default current value", sessionAmount(r.Suggestions.Fair)))
	}
	left = append(left, field("Value before crafting", &v.current, "Current market estimate if available"), field("Value on success", &v.success, "Expected sale value of the improved item"), field("Average value after a miss", &v.miss, "0 for complete loss"), field("Your assumed chance of success (%)", &v.odds, "Optional · leave blank if unknown"), hint("Use the chance of the final result, including survival. This assumption affects only this preview."), primary("Calculate break-even odds", vm.applyScenario))
	if vm.craft.run == craftRunning {
		left = append(left, hint("Waiting for Crafts…"))
	} else if vm.craft.run != craftDone || vm.craft.advice.Retry {
		if v.load != nil {
			left = append(left, buttons(button("Load finishing costs", vm.loadFinishes)), hint("Runs the same on-demand check as Crafts, including any enabled market checks."))
		}
	}
	left = append(left, warning("For comparison only. Permanent changes can prevent future crafts or break locks. None enter the safe ranking."))
	if len(vm.target.keep) > 0 || !vm.canSpend() {
		left = append(left, warning("Keep locks or project limits are active. This calculation does not authorize spending."))
	}
	right := []formRow{heading("Last applied assumptions")}
	s := v.scenario
	if s != nil && s.check == r {
		if s.odds != nil {
			right = append(right, warning("Your assumption · "+targetOdds(*s.odds)+" success. Apply it only to the outcome you priced."))
		}
		right = append(right, fact("Now", sessionAmount(s.current)), fact("Success", sessionAmount(s.success)), fact("Miss", sessionAmount(s.miss)), hint("Use the same success and miss values only for comparable outcomes. Actual odds can be unknown."))
	} else {
		s = nil
		right = append(right, hint("Enter sale values and calculate to see each threshold."))
	}
	if !vm.target.solving && vm.canSpend() {
		a := vm.target.result
		if len(a.Marks) > 0 {
			right = append(right, heading("Chosen Forgemark target"), hint(a.MarkTarget), warning("The replacement is permanent. Bench weights are estimates."))
			for _, m := range a.Marks {
				right = append(right, heading(m.Name), fact("Estimated chance of your goals", targetOdds(m.Chance)))
				right = append(right, vm.threshold(s, m.Cost, m.Known)...)
			}
		}
		for _, x := range slices.Concat(a.Strategies, a.Recovery) {
			if x.Evidence == "Reported" || x.Evidence == "Unsupported" {
				left = append(left, heading(x.Evidence+" · "+x.Title), hint(x.Detail))
				for _, step := range x.Steps {
					left = append(left, hint(step))
				}
				continue
			}
			right = append(right, heading(x.Title), hint(x.Detail))
			if x.OddsKnown {
				right = append(right, fact("Estimated chance of your goals", targetOdds(x.Chance)))
			}
			right = append(right, vm.threshold(s, x.Cost, x.Known)...)
		}
	}
	for _, f := range vm.craft.advice.Finishes {
		right = append(right, heading(f.Name), hint(f.Summary))
		if f.Materials != "" && f.Name != f.Materials {
			right = append(right, hint(f.Materials))
		}
		if f.Samples > 0 {
			right = append(right, fact(fmt.Sprintf("Middle 80%% · %d samples", f.Samples), sessionAmount(f.Low)+" – "+sessionAmount(f.High)))
		}
		right = append(right, vm.threshold(s, f.Cost, f.Known)...)
	}
	if vm.craft.run == craftDone && len(vm.craft.advice.Finishes) == 0 && !vm.craft.advice.Retry {
		right = append(right, hint("Crafts found no finishing options for this item within the configured budget."))
	}
	return left, right
}
