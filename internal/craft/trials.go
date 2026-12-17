package craft

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
)

const TrialCount = 10000

// TrialSpend is gross currency spent, including the cost of each item
// actually acquired. Recovery credits cannot finance further attempts.
type TrialSpend struct {
	Mean, Median, P90, Peak float64
}

// A run stops for exactly one of five reasons. A miss on a single item is
// distinct from exhausting a replacement budget or reaching a copy limit.
type TrialResult struct {
	Business                                     BusinessResult
	Successes, Misses, Lost, BudgetStops, Capped int
	MeanCopies, MeanSteps, MeanCredit            float64
	All, Finished                                TrialSpend
	Estimated                                    bool
	Seed                                         uint64
}

// Interval is the Wilson 95% interval for Monte Carlo sampling error. It
// does not account for uncertainty in engine weights or prices.
func (s TrialResult) Interval() (float64, float64) {
	const z = 1.96
	p := float64(s.Successes) / TrialCount
	center := p + z*z/(2*TrialCount)
	delta := z * math.Sqrt((p*(1-p)+z*z/(4*TrialCount))/TrialCount)
	scale := 1 + z*z/TrialCount
	return max(0, (center-delta)/scale), min(1, (center+delta)/scale)
}

type trialAttempt struct {
	cost      float64
	steps     int
	won, lost bool
}

func summarizeSpend(costs []float64) TrialSpend {
	if len(costs) == 0 {
		return TrialSpend{}
	}
	slices.Sort(costs)
	var mean float64
	for i, c := range costs {
		mean += (c - mean) / float64(i+1)
	}
	n := len(costs)
	return TrialSpend{Mean: mean, Median: costs[(n-1)/2], P90: costs[(9*n-1)/10], Peak: costs[n-1]}
}

func runTrials(ctx context.Context, e Economics, reserve float64, copies int, seed uint64, draw func(*rand.Rand) trialAttempt) (TrialResult, error) {
	if copies < 1 || copies > 100 || (copies > 1 && !e.ReplacementKnown) {
		return TrialResult{}, errors.New("choose one item or supply a replacement price for up to 100 copies")
	}
	for _, amount := range []float64{e.Budget, e.Initial, e.Replacement, e.Salvage, e.Finished, reserve} {
		if !finite(amount) || amount < 0 {
			return TrialResult{}, errors.New("enter valid costs and budget in divine")
		}
	}
	if copies > 1 && e.Salvage > e.Replacement {
		return TrialResult{}, errors.New("recovery exceeds the replacement item cost")
	}
	if e.Budget > 0 && e.Initial+reserve > e.Budget+eps {
		return TrialResult{}, errors.New("the budget cannot cover the first item and longest branch")
	}
	if !finite(e.Initial + reserve + float64(copies-1)*(e.Replacement+reserve)) {
		return TrialResult{}, errors.New("the total price is too large")
	}
	rng := rand.New(rand.NewPCG(seed, ^seed))
	result := TrialResult{Seed: seed}
	all := make([]float64, TrialCount)
	wins := make([]float64, 0, TrialCount)
	var purchases, actions int
	var profits []float64
	if e.FinishedKnown {
		profits = make([]float64, TrialCount)
		result.Business.Known = true
		result.Business.Capital = e.Initial + reserve + float64(copies-1)*(e.Replacement+reserve)
		if e.Budget > 0 {
			result.Business.Capital = min(e.Budget, result.Business.Capital)
		}
	}
	for i := range all {
		spent := e.Initial
		for attempt := 1; ; attempt++ {
			if err := ctx.Err(); err != nil {
				return TrialResult{}, err
			}
			roll := draw(rng)
			purchases++
			actions += roll.steps
			spent += roll.cost
			if !finite(spent) || roll.cost > reserve+eps || e.Budget > 0 && spent > e.Budget+eps {
				return TrialResult{}, errors.New("the simulated branch exceeded its reserve")
			}
			switch {
			case roll.won:
				result.Successes++
				wins = append(wins, spent)
			case roll.lost:
				result.Lost++
			case copies == 1:
				result.Misses++
			case attempt == copies:
				result.Capped++
			case e.Budget > 0 && spent+e.Replacement+reserve > e.Budget+eps:
				result.BudgetStops++
			default:
				spent += e.Replacement
				continue
			}
			if e.FinishedKnown {
				// Each ordinary miss may be sold for salvage at the end of the run.
				// No sale proceeds are available while deciding whether to buy a copy.
				profit := float64(attempt-1)*e.Salvage - spent
				if roll.won {
					profit += e.Finished
				} else if !roll.lost {
					profit += e.Salvage
				}
				if !finite(profit) {
					return TrialResult{}, errors.New("invalid return")
				}
				profits[i] = profit
				if profit < -eps {
					result.Business.Losses++
				}
			}
			all[i] = spent
			break
		}
	}
	if e.FinishedKnown {
		b := &result.Business
		distribution := summarizeSpend(profits)
		b.Mean, b.Median = distribution.Mean, distribution.Median
		b.P10 = profits[TrialCount/10-1]
		b.Worst = profits[0]
		if b.Capital > 0 {
			b.Return = b.Mean / b.Capital
		}
		if result.Successes > 0 {
			b.BreakEven = max(0, e.Finished-b.Mean*TrialCount/float64(result.Successes))
		}
	}
	result.All, result.Finished = summarizeSpend(all), summarizeSpend(wins)
	result.MeanCopies = float64(purchases) / TrialCount
	result.MeanSteps = float64(actions) / TrialCount
	result.MeanCredit = float64(purchases-TrialCount) / TrialCount * e.Salvage
	return result, ctx.Err()
}

// SimulateRoute follows the complete conditional forecast from step one.
// Only the chosen branch is charged. Losing a tier held at the start ends
// the run, even if the player could afford another copy.
func (t TargetResult) SimulateRoute(ctx context.Context, r TargetRoute, e Economics, copies int, seed uint64) (TrialResult, error) {
	if err := ctx.Err(); err != nil {
		return TrialResult{}, err
	}
	if t.Partial || t.Complete {
		return TrialResult{}, errors.New("select a route that can complete all remaining goals")
	}
	if err := r.checkTrialForecast(); err != nil {
		return TrialResult{}, err
	}
	out, err := runTrials(ctx, e, r.MaxCost, copies, seed, func(rng *rand.Rand) trialAttempt {
		var a trialAttempt
		at := 0
		for at >= 0 {
			f := r.Forecast[at]
			a.steps++
			a.cost += r.StepCosts[at]
			x := rng.Float64()
			if x < f.Finish {
				a.won = true
				return a
			}
			x -= f.Finish
			if x < f.Loss {
				a.lost = true
				return a
			}
			x -= f.Loss
			at = -1
			for _, b := range f.Branches {
				if x < b.Probability {
					at = b.Next - 1
					break
				}
				x -= b.Probability
			}
		}
		return a
	})
	out.Estimated = r.Estimated
	return out, err
}

// Check the same identities used for route ranking. Missing probability
// is a terminal miss. Neither stale totals nor cycles are safe to sample.
func (r TargetRoute) checkTrialForecast() error {
	n := len(r.Steps)
	if !r.Known || n == 0 || len(r.StepCosts) != n || len(r.Forecast) != n {
		return errors.New("this route needs prices and outcome probabilities for every step")
	}
	fail := errors.New("the branch probabilities or prices disagree with the route. Recheck the item")
	prob := func(x float64) bool { return finite(x) && x >= 0 && x <= 1+eps }
	near := func(a, b float64) bool {
		return finite(a) && finite(b) && math.Abs(a-b) <= 1e-9*max(1, math.Abs(a), math.Abs(b))
	}
	totals := make([]struct{ loss, cost, reserve float64 }, n)
	for i := n - 1; i >= 0; i-- {
		f, c := r.Forecast[i], r.StepCosts[i]
		if !prob(f.Finish) || !prob(f.Loss) || !prob(f.Success) || !finite(c) || c <= 0 {
			return fail
		}
		success, mass := f.Finish, f.Finish+f.Loss
		a := &totals[i]
		a.loss, a.cost, a.reserve = f.Loss, c, c
		for _, b := range f.Branches {
			j := b.Next - 1
			if j <= i || j >= n || !prob(b.Probability) || b.Probability == 0 {
				return fail
			}
			mass += b.Probability
			success += b.Probability * r.Forecast[j].Success
			a.loss += b.Probability * totals[j].loss
			a.cost += b.Probability * totals[j].cost
			a.reserve = max(a.reserve, c+totals[j].reserve)
		}
		if !prob(mass) || !near(f.Success, success) {
			return fail
		}
	}
	if r.Chance <= 0 || !prob(r.Chance) || !prob(r.Loss) || !near(r.Forecast[0].Success, r.Chance) || !near(totals[0].loss, r.Loss) || !near(totals[0].cost, r.Cost) || !near(totals[0].reserve, r.MaxCost) {
		return fail
	}
	return nil
}
