package craft

import (
	"math"
	"pricerth/internal/htc"
)

type Supply struct{ Currency, Omen string }

func supply(s htc.Step) Supply { return Supply{s.Name, s.OmenName} }

type RouteMaterial struct {
	Name     string
	Quantity int
	Mean     float64
}

// Materials returns the stock needed to cover any single path and the
// probability-weighted usage per attempt. Branches may reconverge. Counting
// the displayed steps would charge for mutually exclusive actions.
func (r TargetRoute) Materials() []RouteMaterial {
	n := len(r.Steps)
	if n == 0 || len(r.Supplies) != n || n > 1 && len(r.Forecast) != n {
		return nil
	}
	reach := make([]float64, n)
	reach[0] = 1
	stock := make([]map[string]int, n)
	stock[0] = map[string]int{}
	var out []RouteMaterial
	seen := map[string]int{}
	for i, s := range r.Supplies {
		if s.Currency == "" || reach[i] <= 0 || reach[i] > 1+1e-6 {
			return nil
		}
		for _, name := range []string{s.Currency, s.Omen} {
			if name == "" {
				continue
			}
			idx, ok := seen[name]
			if !ok {
				idx = len(out)
				seen[name] = idx
				out = append(out, RouteMaterial{Name: name})
			}
			stock[i][name]++
			out[idx].Quantity = max(out[idx].Quantity, stock[i][name])
			out[idx].Mean += reach[i]
		}
		if i >= len(r.Forecast) {
			continue
		}
		var prob float64
		for _, b := range r.Forecast[i].Branches {
			j := b.Next - 1
			prob += b.Probability
			if j <= i || j >= n || b.Probability <= 0 || math.IsNaN(prob) || prob > 1+1e-6 {
				return nil
			}
			reach[j] += reach[i] * b.Probability
			if stock[j] == nil {
				stock[j] = map[string]int{}
			}
			for k, v := range stock[i] {
				stock[j][k] = max(stock[j][k], v)
			}
		}
	}
	return out
}
