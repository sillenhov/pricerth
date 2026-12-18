package profit

import (
	"math"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

type Step struct {
	Name, Material    string
	Count             int
	Cost              float64
	Known, UpperBound bool
}
type Outcome struct {
	Probability float64
	Item        *parser.Item
	Market      price.Benchmark
}
type Quote struct {
	Investment, Cost, Expected, Low, High, Net, Conservative, ROI, MaxBuy float64
	BreakEven, Loss, WorstLoss, Coverage                                  float64
	Sellers                                                               int
	Known, Complete, Strong                                               bool
}

func valid(n float64) bool { return n > 0 && !math.IsInf(n, 0) && !math.IsNaN(n) }

// Score accounts for every draw, including draws for which resale is
// unproven. Keep their probability and conservatively assume zero recovery.
func Score(buy float64, steps []Step, dist []Outcome, f Filters) Quote {
	q := Quote{Known: valid(buy), Strong: true}
	for _, s := range steps {
		if !s.Known || !valid(s.Cost) {
			q.Known = false
			continue
		}
		q.Cost += s.Cost
	}
	if !q.Known {
		return q
	}
	q.Investment = buy + q.Cost
	mass := 0.
	for _, o := range dist {
		p, b := o.Probability, o.Market
		if p == 0 {
			continue
		}
		if !valid(p) || p > 1 {
			return Quote{}
		}
		mass += p
		if !b.Supported || b.Near < 3 || !valid(b.Low) || !valid(b.Fair) || !valid(b.High) || b.Low > b.Fair || b.High < b.Fair || b.Confidence != price.ConfidenceHigh && b.Confidence != price.ConfidenceMedium {
			q.Loss += p
			q.WorstLoss = q.Investment
			continue
		}
		if b.Confidence != price.ConfidenceHigh {
			q.Strong = false
		}
		if q.Sellers == 0 || b.Near < q.Sellers {
			q.Sellers = b.Near
		}
		q.Coverage += p
		q.Low += p * b.Low
		q.Expected += p * b.Fair
		q.High += p * b.High
		if b.Fair >= q.Investment {
			q.BreakEven += p
		} else {
			q.Loss += p
		}
		q.WorstLoss = max(q.WorstLoss, q.Investment-b.Low)
	}
	if math.Abs(mass-1) > 1e-7 {
		return Quote{Known: true, Cost: q.Cost, Investment: q.Investment}
	}
	q.Complete = true
	q.Net = q.Expected - q.Investment
	q.Conservative = q.Low - q.Investment
	q.ROI = q.Conservative / q.Investment
	q.MaxBuy = min(q.Low-f.MinProfit, q.Low/(1+f.MinROI)) - q.Cost
	if f.Budget > 0 {
		q.MaxBuy = min(q.MaxBuy, f.Budget-q.Cost)
	}
	if f.MaxBuy > 0 {
		q.MaxBuy = min(q.MaxBuy, f.MaxBuy)
	}
	q.MaxBuy = max(0, q.MaxBuy)
	return q
}
