package craft

import (
	"context"
	"fmt"
	"slices"
	"time"

	"pricerth/internal/parser"
)

// MarketChecker can obtain new comparisons without training on them.
type MarketChecker interface {
	OutcomeAsks(context.Context, *parser.Item, func(time.Duration)) ([]float64, error)
}

type OutcomeCheck struct {
	Title, Change     string
	Predicted, Median float64
	Count             int
	Failed, Conflict  bool
}

type opportunity struct {
	item                 *parser.Item
	change, title        string
	predicted, influence float64
}

func (c *opportunity) consider(o prepared, v Valuation, p, breakeven float64, title string) {
	weight := p * (v.Divine - breakeven)
	if whyOf(o, v) != Valued || weight <= c.influence || !finite(weight) || o.added == "" && o.removed == "" {
		return
	}
	label := (&candidate{added: o.added, removed: o.removed}).label()
	*c = opportunity{item: o.hyp, change: label, title: title, predicted: v.Divine, influence: weight}
}

func (ad *advisor) finish() (*Advice, error) {
	a := ad.build(ad.v0, false)
	if err := ad.ctx.Err(); err != nil {
		return nil, err
	}
	var pick opportunity
	if ad.in.Plan && a.PriceBound == BoundNone {
		var err error
		if err = ad.specialOffers(a); err != nil {
			return nil, err
		}
		pick, err = ad.plan(a)
		if err != nil {
			return nil, err
		}
	}
	checker, ok := ad.in.Value.(MarketChecker)
	if !ok || !ad.in.CheckMarket || a.PriceBound != BoundNone {
		return a, nil
	}
	// Prefer the recommended step, then the first profitable alternative.
	for _, s := range a.Steps {
		if a.Verdict.ID == VPlan || s.Standing != Best && s.Standing != Gains {
			break
		}
		for _, g := range ad.groups {
			for _, v := range g.vars {
				if v.step != s.Engine || v.kind != s.Kind || len(v.outs) != len(ad.vals[v]) {
					continue
				}
				for i, o := range v.outs {
					pick.consider(o, ad.vals[v][i], o.p, a.Now.Divine+s.Cost, Title(s, a.Class))
				}
			}
		}
		if pick.item != nil || s.Standing == Best {
			break
		}
	}
	if pick.item == nil {
		return a, nil
	}
	report(ad.ctx, ad.in, "Checking a possible outcome against trade listings…", nil)
	asks, err := checker.OutcomeAsks(ad.ctx, pick.item, ad.wait)
	if cerr := ad.ctx.Err(); cerr != nil {
		return nil, cerr
	}
	m := &OutcomeCheck{Title: pick.title, Change: pick.change, Predicted: pick.predicted, Failed: err != nil}
	a.Market = m
	if err == nil {
		asks = slices.DeleteFunc(slices.Clone(asks), func(v float64) bool { return !finite(v) || v <= 0 })
		slices.Sort(asks)
		if n := len(asks); n > 0 {
			m.Count = n
			m.Median = (asks[(n-1)/2] + asks[n/2]) / 2
			m.Conflict = n >= 3 && m.Median < m.Predicted/2
		}
	}
	a.Searches = append(a.Searches, fmt.Sprintf("outcome check for %s: %d new sellers, failed=%t", m.Title, m.Count, m.Failed))
	if m.Conflict {
		a.Verdict = Verdict{ID: VMarketConflict}
		for _, s := range a.Steps {
			if s.Standing == Best {
				s.Standing = Gains
			}
		}
	}
	return a, nil
}

func (r renderer) marketLines() []Line {
	m := r.a.Market
	if m == nil {
		return nil
	}
	lines := []Line{{Kind: LineHeading, Text: "One possible outcome · " + m.Title}, {Kind: LineDetail, Text: m.Change}}
	lines = append(lines, Line{Kind: LineFact, Text: "Estimated item value", Right: r.value(m.Predicted)})
	if m.Count > 0 {
		label := fmt.Sprintf("Median ask · %d sellers", m.Count)
		if m.Count == 1 {
			label = "Asking price · 1 seller"
		}
		lines = append(lines, Line{Kind: LineFact, Text: label, Right: r.value(m.Median)})
	}
	var note string
	switch {
	case m.Failed:
		note = "Trade check unavailable. Profit is based on the model alone."
	case m.Count == 0:
		note = "No new comparable listings. Profit is based on the model alone."
	case m.Count < 3:
		note = "Too few sellers to check this estimate."
	case m.Conflict:
		note = "The median ask is less than half the estimate. Treat the profit as unreliable."
	case m.Median > 2*m.Predicted:
		note = "Asking prices are more than double the estimate. The value is uncertain."
	default:
		note = "These are asking prices for this outcome. Actual sale prices may differ."
	}
	return append(lines, Line{Kind: LineDetail, Text: note})
}
