package craft

import (
	"context"
	"fmt"
	"math"
	"pricerth/internal/price"
)

// PrepQuote compares the same starting equipment at two actual stages.
// Cost is an upper bound when quality gain depends on item level.
type PrepQuote struct {
	Preparation
	Current, After price.Benchmark
	Cost           float64
	Known          bool
}

func (q PrepQuote) Net() float64    { return q.After.Fair - q.Current.Fair - q.Cost }
func (q PrepQuote) Supported() bool { return q.Known && q.Current.Supported && q.After.Supported }

func CheckPreparation(ctx context.Context, r *price.Result, deps price.Deps, cost func(context.Context, string) (float64, bool)) []PrepQuote {
	if r == nil || r.Item == nil || r.Mine == nil || r.Item.Rarity != "Rare" || r.Mine.Fixed || r.Mine.Corrupted {
		return nil
	}
	var out []PrepQuote
	base := price.Listing{Item: r.Mine}
	start, _ := r.StageBenchmark(ctx, base, r.Mine)
	for _, step := range Preparations(r.Item, price.Capacity(r.Mine)) {
		if ctx.Err() != nil {
			break
		}
		q := PrepQuote{Preparation: step, Current: start}
		if cost != nil {
			unit, ok := cost(ctx, step.Material)
			q.Cost = unit * float64(step.Count)
			q.Known = ok && q.Cost > 0 && !math.IsInf(q.Cost, 0)
		}
		q.After, _ = r.StageBenchmark(ctx, base, price.CandidateSummary(step.Item, deps))
		out = append(out, q)
	}
	return out
}
func (r renderer) preparation(lines []Line) []Line {
	a := r.a
	if len(a.Preparation) == 0 {
		return lines
	}
	best := -1
	net := 0.
	if a.Verdict.ID == VBest && len(a.Steps) > 0 {
		net = a.Steps[0].Net
	}
	var detail []Line
	for i, q := range a.Preparation {
		if q.Supported() && q.Net() > net && q.After.Low > q.Current.High+q.Cost && (a.BudgetDivine <= 0 || q.Cost <= a.BudgetDivine) {
			best, net = i, q.Net()
		}
		label := fmt.Sprintf("%d × %s", q.Count, q.Material)
		if q.UpperBound {
			label = "Up to " + label
		}
		cost := "Cost unknown"
		if q.Known {
			cost = r.value(q.Cost)
		}
		detail = append(detail, Line{Kind: LineDetail, Text: label, Right: cost})
		if !q.Supported() {
			if q.Known {
				detail = append(detail, Line{Kind: LineNote, Text: "Too few comparable sellers before and after to price the change."})
			}
		} else {
			detail = append(detail, Line{Kind: LineDetail, Text: "Comparable asks " + r.value(q.Current.Fair) + " → " + r.value(q.After.Fair), Right: "Net " + r.value(q.Net())})
		}
	}
	if best >= 0 {
		q := a.Preparation[best]
		lines = append([]Line{{Kind: LineVerdict, Text: q.Action}, {Kind: LineDetail, Text: "Estimated gain after materials", Right: r.value(q.Net())}, {Kind: LineNote, Text: "Based on asking prices. Recheck before another step."}, {Kind: LineHeading, Text: "Other crafting options"}}, lines...)
	}
	lines = append(lines, Line{Kind: LineHeading, Text: "Quality and sockets · material cost"})
	return append(lines, detail...)
}
