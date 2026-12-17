package craft

import (
	"math"
	"testing"
)

// Reconstruct both totals from only the information the player can see.
func checkForecast(t *testing.T, r TargetRoute) {
	t.Helper()
	if len(r.Forecast) != len(r.Steps) {
		t.Fatalf("missing forecast for %v", r.Steps)
	}
	costs := make([]float64, len(r.Steps))
	for i := len(r.Steps) - 1; i >= 0; i-- {
		f := r.Forecast[i]
		prob, total := f.Finish, f.Finish
		if r.Known {
			costs[i] = r.StepCosts[i]
		}
		for _, b := range f.Branches {
			if b.Next <= i+1 || b.Next > len(r.Steps) || b.Probability <= 0 {
				t.Fatalf("invalid branch %+v", b)
			}
			total += b.Probability
			prob += b.Probability * r.Forecast[b.Next-1].Success
			costs[i] += b.Probability * costs[b.Next-1]
		}
		if total > 1+eps || math.Abs(prob-f.Success) > eps {
			t.Fatalf("probabilities don't add up at %d: %+v", i, f)
		}
	}
	if math.Abs(r.Chance-r.Forecast[0].Success) > eps || r.Known && math.Abs(costs[0]-r.Cost) > eps {
		t.Fatal("wrong overall forecast", r)
	}
}
