package craft

import (
	"fmt"
	"math"
	"strings"
)

// Compare combinations of trials that restore the same slot on every miss.
// Round each quote up, never the wallet. The homogeneous alternatives are
// evaluated at full precision even when the grid cannot resolve small costs.
func mixedRetries(all []retryTrial, budget float64, method string, baseline float64) (Strategy, bool) {
	if budget <= 0 || !finite(budget) {
		return Strategy{}, false
	}
	var options []retryTrial
	for _, t := range all {
		if t.method == method && t.first == t.repeat && t.known && t.first > 0 && t.first <= budget && t.hit > 0 && t.hit < 1 {
			if len(options) > 0 && t.slot != options[0].slot {
				return Strategy{}, false
			}
			options = append(options, t)
		}
	}
	if len(options) < 2 {
		return Strategy{}, false
	}
	const cells = 8192
	type cell struct {
		score, cost  float64
		option, prev int
	}
	dp := make([]cell, cells+1)
	for i := 1; i <= cells; i++ {
		dp[i] = dp[i-1]
		for j, t := range options {
			n := max(1, int(math.Ceil(t.repeat/budget*cells-1e-10)))
			if n > i {
				continue
			}
			old := dp[i-n]
			score := old.score - math.Log1p(-t.hit)
			cost := old.cost + t.repeat
			if score > dp[i].score && cost <= budget+eps {
				dp[i] = cell{score, cost, j, i - n}
			}
		}
	}
	prob := min(math.Nextafter(1, 0), -math.Expm1(-dp[cells].score))
	if prob <= baseline+eps {
		return Strategy{}, false
	}
	counts := make([]int, len(options))
	for i := cells; dp[i].score > 0; i = dp[i].prev {
		counts[dp[i].option]++
	}
	s := Strategy{Title: method + " · mixed grades", Evidence: "Estimated", Known: true, OddsKnown: true, Cost: dp[cells].cost, Chance: prob, Detail: "Stop on the first match. Costs round up during the budget search. Recheck if the available slot changes."}
	for i, n := range counts {
		if n == 0 {
			continue
		}
		t := options[i]
		actions := t.steps
		if len(actions) > 1 {
			actions = actions[:len(actions)-1]
		}
		s.Steps = append(s.Steps, fmt.Sprintf("Up to %d times · %s", n, strings.Join(actions, " ")))
	}
	if len(s.Steps) < 2 {
		return Strategy{}, false
	}
	goal := options[0].steps
	if len(goal) > 1 {
		s.Detail += " " + goal[len(goal)-1]
	}
	return s, true
}
