package craft

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

type PotentialRoll struct {
	Name          string
	Chance, Value float64
}

// Low, Average and High are the weighted 10th percentile, mean and 90th
// percentile among priced results. Ahead and Behind retain the original
// probability mass. Unknown can move either comparison, so Net is available
// only with full coverage. Upside and Downside are nonnegative magnitudes.
type PotentialResult struct {
	Before, Cost, Low, High, Average, Net, Upside, Downside  float64
	Ahead, Behind, Unknown                                   float64
	BeforeKnown, CostKnown, ValuesKnown, NetKnown, OddsKnown bool
	Top                                                      []PotentialRoll
	Detail                                                   string
}

func (p *TargetPlanner) potentialName(o htc.Outcome) string {
	var parts []string
	if o.Removed >= 0 {
		parts = append(parts, "Lose "+strings.Join(p.it.Mods[o.Removed].Lines, " / "))
	}
	if r := o.Added; r != nil {
		name, ok := rangeText(r.Text, r.Ranges)
		if !ok {
			name = r.Text
		}
		if r.Tier > 0 {
			name = fmt.Sprintf("T%d %s", r.Tier, name)
		}
		parts = append(parts, strings.ReplaceAll(name, "\n", " / "))
	}
	return strings.Join(parts, " → ")
}

// Potential values one exclusive action on the checked item. The callback
// reads the original item and each successful preview without modifying them.
func (p *TargetPlanner) Potential(ctx context.Context, keep []string, a CraftAction, value func(*parser.Item) Valuation) (PotentialResult, error) {
	if err := ctx.Err(); err != nil {
		return PotentialResult{}, err
	}
	set, msg := p.selectWith(nil, keep, nil)
	if len(keep) > 0 && msg != "" {
		return PotentialResult{}, errors.New(msg)
	}
	if !set.safe(p.it.Mods, targetAction{outcomes: a.Outcomes}) {
		return PotentialResult{}, errors.New("this action can remove a locked modifier")
	}
	out := PotentialResult{Unknown: 1}
	if a.Known && finite(a.Cost) && a.Cost > 0 {
		out.CostKnown, out.Cost = true, a.Cost
	}
	if a.Offers != 1 || a.Step.Currency == "desecrate" {
		out.Detail = "This craft offers a choice. Single-draw weights cannot price the final selection."
		return out, nil
	}
	if len(a.Outcomes) == 0 || !slices.ContainsFunc(p.choices, func(x targetAction) bool {
		return x.step == a.Step && reflect.DeepEqual(x.outcomes, a.Outcomes)
	}) {
		return PotentialResult{}, errors.New("select an action from this item's current craft list")
	}
	if value == nil || p.in.PriceBound != BoundNone {
		out.Detail = "A comparable sale estimate is required. A price bound cannot establish a gain."
		return out, nil
	}
	before := value(p.in.Item)
	if nowValued(before) {
		out.BeforeKnown, out.Before = true, before.Divine
	}
	ref := out.Before + out.Cost
	compare := out.BeforeKnown && out.CostKnown && finite(ref)
	var rows []PotentialRoll
	var total, known, unknown float64
	weak := before.Confidence == Low
	for i, o := range a.Outcomes {
		if err := ctx.Err(); err != nil {
			return PotentialResult{}, err
		}
		if o.P < 0 || !finite(o.P) || o.Removed < -1 || o.Removed >= len(p.it.Mods) || o.Removed >= 0 && p.it.Mods[o.Removed].Fractured {
			return PotentialResult{}, errors.New("invalid craft outcome table")
		}
		if o.P == 0 {
			continue
		}
		total += o.P
		item, err := p.Preview(a, i)
		if err != nil {
			unknown += o.P
			continue
		}
		v := value(item)
		if !nowValued(v) {
			unknown += o.P
			continue
		}
		weak = weak || v.Confidence == Low
		known += o.P
		out.Average += (v.Divine - out.Average) * (o.P / known)
		if compare {
			if above(v.Divine, ref, out.Before) {
				out.Ahead += o.P
			}
			if below(v.Divine, ref, out.Before) {
				out.Behind += o.P
			}
			out.Upside = max(out.Upside, v.Divine-ref)
			out.Downside = max(out.Downside, ref-v.Divine)
		}
		rows = append(rows, PotentialRoll{Name: p.potentialName(o), Value: v.Divine, Chance: o.P})
	}
	if err := ctx.Err(); err != nil {
		return PotentialResult{}, err
	}
	if !finite(total) || total > 1+eps {
		return PotentialResult{}, errors.New("craft outcome probabilities exceed one")
	}
	if known == 0 {
		out.Detail = "No projected result has a supported price. The chance of beating a sale is unknown."
		return out, nil
	}
	if total < 1-eps {
		unknown += 1 - total
	}
	out.Unknown = min(1, unknown)
	out.Ahead, out.Behind = min(1, out.Ahead), min(1, out.Behind)
	out.ValuesKnown, out.OddsKnown = true, compare
	out.NetKnown = compare && out.Unknown == 0
	if out.NetKnown {
		out.Net = out.Average - ref
	}
	slices.SortStableFunc(rows, func(a, b PotentialRoll) int {
		if n := cmp.Compare(b.Value, a.Value); n != 0 {
			return n
		}
		return cmp.Compare(b.Chance, a.Chance)
	})
	quantile := func(q float64) float64 {
		var cumulative float64
		for i := len(rows) - 1; i >= 0; i-- {
			cumulative += rows[i].Chance
			if cumulative >= q*known || math.Abs(cumulative-q*known) <= eps*known {
				return rows[i].Value
			}
		}
		return rows[0].Value
	}
	out.Low, out.High = quantile(.1), quantile(.9)
	out.Top = slices.Clone(rows[:min(3, len(rows))])
	out.Detail = "Projected prices use representative tier rolls. Actual sale prices may differ."
	if a.Evidence != "Verified" {
		out.Detail += " Some roll weights are estimated."
	}
	if weak {
		out.Detail += " Some prices have low confidence."
	}
	if out.Unknown > 0 {
		out.Detail += " The range and average cover priced results only."
		if compare {
			out.Detail += " Gain and loss chances are lower bounds. Net is unknown."
		}
	}
	if !compare {
		out.Detail += " A missing starting price or material cost prevents a net comparison."
	}
	return out, nil
}

// OutcomeLabel identifies a hypothetical tier without applying it.
func (p *TargetPlanner) OutcomeLabel(a CraftAction, i int) string {
	if i < 0 || i >= len(a.Outcomes) || a.Outcomes[i].Removed >= len(p.it.Mods) {
		return "Unavailable outcome"
	}
	return p.potentialName(a.Outcomes[i])
}
