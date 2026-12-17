package ui

import (
	"fmt"
	"pricerth/internal/price"
)

// This comparison has no action or project attached. A second corruption
// applies only on the chosen first-miss branch, never to the good outcome.
type finishComparison struct {
	open, omen                                                bool
	current, good, miss, chance, survival, survivor, discount string
	check                                                     *price.Result
	applied                                                   *finishAssumptions
}

type finishAssumptions struct {
	now, good, miss, hit, survive, survivor, discount float64
	first, second                                     bool
}

type finishOutcome struct {
	name                                               string
	reserve, average, destruction, gain, ahead, middle float64
	samples                                            int
}

func (v *finishComparison) inputs(now float64) (*finishAssumptions, error) {
	s := &finishAssumptions{now: now, first: v.good != "" || v.miss != "" || v.chance != "", second: v.survival != "" || v.survivor != ""}
	if s.second && !s.first {
		return nil, fmt.Errorf("Enter the first corruption outcomes before comparing a second one.")
	}
	for _, in := range []struct {
		raw               string
		dst               *float64
		percent, required bool
	}{
		{v.current, &s.now, false, false}, {v.discount, &s.discount, true, false},
		{v.good, &s.good, false, s.first}, {v.miss, &s.miss, false, s.first}, {v.chance, &s.hit, true, s.first},
		{v.survival, &s.survive, true, s.second}, {v.survivor, &s.survivor, false, s.second},
	} {
		if in.raw == "" && !in.required {
			continue
		}
		n, err := readAmount(in.raw)
		if err != nil || n > 1e12 || in.percent && n > 100 {
			return nil, fmt.Errorf("Complete each scenario you started. Use nonnegative prices and percentages from 0 to 100.")
		}
		if in.percent {
			n /= 100
		}
		*in.dst = n
	}
	if !finite(s.now) || s.now <= 0 || s.now > 1e12 {
		return nil, fmt.Errorf("Enter a positive price for selling now.")
	}
	if s.first && s.good <= s.miss {
		return nil, fmt.Errorf("The good outcome must be worth more than a miss.")
	}
	return s, nil
}

func (s finishAssumptions) outcomes(f FinishPrice) []finishOutcome {
	if !f.Known || !finite(f.Cost) || f.Cost < 0 {
		return nil
	}
	if f.Name == "Sanctification" && len(f.Values) > 0 && len(f.Values) == f.Samples {
		o := finishOutcome{name: f.Name, reserve: f.Cost, average: f.Cost, samples: f.Samples}
		sum, wins := 0., 0
		for _, x := range f.Values {
			value := x * (1 - s.discount)
			if !finite(value) || value < 0 {
				return nil
			}
			sum += value
			if value > s.now+f.Cost {
				wins++
			}
		}
		if !finite(sum) {
			return nil
		}
		o.ahead = float64(wins) / float64(o.samples)
		o.gain = sum/float64(o.samples) - f.Cost - s.now
		o.middle = (f.Values[(o.samples-1)/2] + f.Values[o.samples/2]) / 2 * (1 - s.discount)
		return []finishOutcome{o}
	}
	if !s.first || f.Second == "" {
		return nil
	}
	first := finishOutcome{name: "Stop after one corruption", average: f.Cost, reserve: f.Cost, gain: s.hit*s.good + (1-s.hit)*s.miss - f.Cost - s.now}
	options := []finishOutcome{first}
	if !s.second || !f.SecondKnown || !finite(f.SecondCost) || f.SecondCost <= 0 || s.hit == 1 {
		return options
	}
	second := finishOutcome{name: "Double only on a miss", average: first.average + (1-s.hit)*f.SecondCost, reserve: first.reserve + f.SecondCost,
		destruction: (1 - s.hit) * (1 - s.survive), gain: first.gain + (1-s.hit)*(s.survive*s.survivor-s.miss-f.SecondCost)}
	return append(options, second)
}

func (vm *viewModel) compareFinishRows() ([]formRow, []formRow) {
	v := &vm.desk.risk.compare
	r := vm.res
	if v.check != r {
		*v = finishComparison{open: true, check: r}
	}
	left := []formRow{heading("What could the finished item sell for?"), hint("Enter prices in divine. These assumptions stay here.")}
	right := []formRow{heading("Sell now or finish?")}
	if vm.craft.run == craftRunning {
		return left, append(right, hint("Waiting for Crafts…"))
	}
	if vm.craft.run != craftDone || vm.craft.advice.Retry {
		if vm.desk.risk.load != nil {
			left = append(left, primary("Load finishing costs", vm.loadFinishes))
		}
		return left, append(right, hint("Load Crafts to check eligibility and material prices first. This uses your enabled price sources."))
	}
	var first, sanct *FinishPrice
	var omen bool
	for i, f := range vm.craft.advice.Finishes {
		switch f.Name {
		case "Corruption", "Guaranteed change":
			if f.Name == "Guaranteed change" {
				omen = true
			}
			if (f.Name == "Guaranteed change") == v.omen {
				first = &vm.craft.advice.Finishes[i]
			}
		case "Sanctification":
			sanct = &vm.craft.advice.Finishes[i]
		}
	}
	if first == nil && sanct == nil {
		return append(left, hint("No eligible first corruption or sanctification in Crafts. For an already corrupted item, use Risk calculator.")), right
	}
	now := 0.
	prompt := "Required"
	if r != nil && r.Suggestions != nil && r.BoundKind == price.BoundNone && r.Suggestions.Fair > 0 {
		now = r.Suggestions.Fair
		prompt = "Default · " + sessionAmount(now)
	}
	left = append(left, field("Sell now", &v.current, prompt))
	if sanct != nil {
		left = append(left, heading("Sanctification"), field("Discount for losing craftability (%)", &v.discount, "Optional · 0%"))
		right = append(right, hint("Sanctification uses sampled stat values at current prices. The discount reduces each sample."))
	}
	if first != nil {
		left = append(left, heading("1 · First corruption"))
		if omen {
			choose := func(on bool) func() {
				return func() {
					if on != v.omen {
						v.omen = on
						v.good, v.miss, v.chance = "", "", ""
						v.applied = nil
						vm.redraw()
					}
				}
			}
			left = append(left, buttons(formButton{"Vaal Orb", choose(false), !v.omen}, formButton{"With Omen of Corruption", choose(true), v.omen}))
		}
		left = append(left, field("Good result", &v.good, "Sale value"), field("Other result", &v.miss, "Average value on a miss"), field("Chance of a good result (%)", &v.chance, "Your assumption"))
		if first.Second != "" {
			left = append(left, heading("2 · Optional on a miss"), hint("Recheck eligibility for "+first.Second+" after the first corruption. Destruction returns nothing."), field("Survival chance (%)", &v.survival, "Your assumption"), field("Average sale if it survives", &v.survivor, "Include weak results"))
		}
	}
	left = append(left, primary("Compare outcomes", func() {
		s, err := v.inputs(now)
		v.applied = s
		vm.desk.problem = ""
		if err != nil {
			vm.desk.problem = err.Error()
		}
		vm.redraw()
	}))
	right = append(right, warning("Permanent changes may break locks. These estimates never enter your safe route."))
	budget, err := vm.limitTrialBudget(vm.desk.econ)
	limited := err != nil || !vm.canSpend() || len(vm.target.keep) > 0
	if limited {
		right = append(right, warning("Locks or project limits are active. Preview only."))
	}
	s := v.applied
	if s != nil {
		active, err := v.inputs(now)
		if err != nil || *active != *s {
			s = nil
			right = append(right, hint("Inputs changed. Compare again."))
		}
	}
	best, gain := "Sell now", 0.
	shown := 0
	for _, f := range []*FinishPrice{sanct, first} {
		if f == nil {
			continue
		}
		right = append(right, heading(f.Name), hint(f.Materials))
		if !f.Known {
			right = append(right, warning("Missing a material price."))
			continue
		}
		right = append(right, fact("First step", sessionAmount(f.Cost)))
		if f.Name == "Sanctification" && len(f.Values) == 0 {
			right = append(right, hint("No complete sample of roll values for this item."))
			continue
		}
		if f.Second != "" {
			cost := "Unknown cost"
			if f.SecondKnown {
				cost = sessionAmount(f.SecondCost)
			}
			right = append(right, fact("On a miss · "+f.Second, cost))
		}
		if s == nil {
			continue
		}
		for _, o := range s.outcomes(*f) {
			if o.samples == 0 {
				right = append(right, heading(o.name))
			}
			right = append(right, fact("Average gain vs selling now", fmt.Sprintf("%+.4g div", o.gain)), fact("Maximum materials", sessionAmount(o.reserve)))
			if o.samples > 0 {
				right = append(right, fact("Median sale after discount", sessionAmount(o.middle)), fact("Ahead after costs · "+count(o.samples)+" samples", targetOdds(o.ahead)))
			} else if o.reserve > f.Cost {
				right = append(right, fact("Average materials", sessionAmount(o.average)), fact("Chance of destruction overall", targetOdds(o.destruction)), fact("Survivor price to justify step 2", breakEvenSurvivor(s.miss+f.SecondCost, s.survive)))
			}
			if f.Limit > 0 && o.reserve > f.Limit+1e-9 || budget.Budget > 0 && o.reserve > budget.Budget+1e-9 {
				right = append(right, warning("Above the remaining budget."))
				continue
			}
			shown++
			if o.gain > gain {
				best, gain = o.name, o.gain
			}
		}
	}
	if shown > 0 && !limited {
		right = append([]formRow{heading("Highest average at these assumptions"), callout(best + fmt.Sprintf(" · %+.4g div", gain)), fact("Selling now", sessionAmount(s.now))}, right...)
	}
	return left, right
}

func breakEvenSurvivor(value, survival float64) string {
	if survival <= 0 || !finite(value/survival) {
		return "Unreachable"
	}
	return sessionAmount(value / survival)
}
