package profit

import (
	"cmp"
	"math"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"slices"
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
	Next        *Route
}

// A route buys its steps once. Each draw may stop or choose a different
// continuation, including preparing only the items worth finishing.
type Route struct {
	Steps    []Step
	Outcomes []Outcome
}

type Quote struct {
	GoalChance                                                            float64
	Target, MaxCost                                                       float64
	Investment, Cost, Expected, Low, High, Net, Conservative, ROI, MaxBuy float64
	BreakEven, Loss, WorstLoss, Coverage                                  float64
	Sellers                                                               int
	Known, Complete, Strong                                               bool
}

func valid(n float64) bool { return n > 0 && !math.IsInf(n, 0) && !math.IsNaN(n) }

func supported(b price.Benchmark) bool {
	return b.Supported && b.Near >= 3 && valid(b.Low) && valid(b.Fair) && valid(b.High) && b.Low <= b.Fair && b.Fair <= b.High && (b.Confidence == price.ConfidenceHigh || b.Confidence == price.ConfidenceMedium)
}

func cost(steps []Step) (float64, bool) {
	sum := 0.
	for _, s := range steps {
		if !s.Known || !valid(s.Cost) {
			return 0, false
		}
		sum += s.Cost
	}
	return sum, !math.IsInf(sum, 0)
}

func Score(buy float64, steps []Step, dist []Outcome, f Filters) Quote {
	return score(buy, 0, Route{steps, dist}, f)
}

// Every level must sum to one. Unpriced draws count as losses at zero
// recovery and still pay for every step actually taken.
func score(buy, spent float64, route Route, f Filters) Quote {
	q := Quote{Known: valid(buy), Strong: true}
	type limit struct{ at, p float64 }
	var limits []limit
	var walk func(Route, float64, float64) bool
	walk = func(r Route, probability, spent float64) bool {
		amount, ok := cost(r.Steps)
		if !ok {
			q.Known = false
			return false
		}
		spent += amount
		mass := 0.
		for _, o := range r.Outcomes {
			if o.Probability == 0 {
				continue
			}
			if !valid(o.Probability) || o.Probability > 1 {
				return false
			}
			mass += o.Probability
			p := o.Probability * probability
			if o.Next != nil {
				if !walk(*o.Next, p, spent) {
					return false
				}
				continue
			}
			q.Cost += spent * p
			q.MaxCost = max(q.MaxCost, spent)
			invested := buy + spent
			b := o.Market
			if !supported(b) {
				q.Loss += p
				q.WorstLoss = max(q.WorstLoss, invested)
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
			limits = append(limits, limit{b.Fair - spent, p})
			if b.Fair+1e-9 >= invested {
				q.BreakEven += p
			} else {
				q.Loss += p
			}
			hit := reaches(o.Item, f.Finish)
			if hit {
				q.GoalChance += p
			}
			if hit && b.Fair > invested && b.Fair+1e-9 >= max(invested+f.MinProfit, invested*(1+f.MinROI)) {
				q.Target += p
			}
			q.WorstLoss = max(q.WorstLoss, invested-b.Low)
		}
		return math.Abs(mass-1) <= 1e-7
	}
	if !q.Known || !walk(route, 1, spent) {
		return Quote{Known: q.Known}
	}
	q.Complete = true
	q.Investment = buy + q.Cost
	q.Net = q.Expected - q.Investment
	q.Conservative = q.Low - q.Investment
	q.ROI = q.Conservative / q.Investment
	q.MaxBuy = min(q.Low-f.MinProfit, q.Low/(1+f.MinROI)) - q.Cost
	if f.Budget > 0 {
		q.MaxBuy = min(q.MaxBuy, f.Budget-q.MaxCost)
	}
	if f.MaxBuy > 0 {
		q.MaxBuy = min(q.MaxBuy, f.MaxBuy)
	}
	// The highest purchase price where enough branches still break even.
	slices.SortFunc(limits, func(a, b limit) int { return cmp.Compare(b.at, a.at) })
	total, ceiling := 0., 0.
	for _, l := range limits {
		total += l.p
		if total+1e-9 >= max(.5, f.MinChance) {
			ceiling = l.at
			break
		}
	}
	q.MaxBuy = max(0, min(q.MaxBuy, ceiling))
	return q
}
