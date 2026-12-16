package craft

import (
	"fmt"
	"math"

	"pricerth/internal/htc"
)

// Plan is a policy for one removal, followed by either stopping or adding
// a modifier. Cost and Net are means. MaxCost covers every possible path.
type Plan struct {
	First                                                         string
	Cost, MaxCost, Net, Guarded, Ahead, Behind, Unvalued, Assumed float64
	Branches                                                      []Branch
}

type Branch struct {
	Removed, Next string // empty Next means stop
	P, Cost       float64
}

type continuation struct {
	v    *variant
	vals []Valuation
}

var exaltSteps = []htc.Step{
	{Currency: "exalt", Name: "Exalted Orb"},
	{Currency: "exalt", Strength: "greater", Name: "Greater Exalted Orb"},
	{Currency: "exalt", Strength: "perfect", Name: "Perfect Exalted Orb"},
}

// Use the engine on the item left by this particular removal. Its remaining
// affixes determine the legal tiers, open sides and exclusion groups.
func (ad *advisor) continuations(o prepared) ([]continuation, error) {
	it, err := ad.in.Engine.Read(o.hyp)
	if err != nil || it == nil || it.Craftable() != nil {
		return nil, ad.ctx.Err()
	}
	var out []continuation
	for _, s := range exaltSteps {
		if err := ad.ctx.Err(); err != nil {
			return nil, err
		}
		v := &variant{kind: KindExalt, step: s}
		ad.price(v)
		if !v.costKnown || ad.in.BudgetDivine > 0 && v.cost > ad.in.BudgetDivine+eps {
			continue
		}
		d, err := ad.in.Engine.Outcomes(it, s)
		if err != nil || !d.Exclusive || d.AssumedShare > RoughShare+1e-9 {
			continue
		}
		prepare(v, d, o.hyp, it, ad.rules, ad.cache)
		if v.odds != OddsExact {
			continue
		}
		if err := ad.valueVariant(v); err != nil {
			return nil, err
		}
		out = append(out, continuation{v, ad.vals[v]})
	}
	return out, ad.ctx.Err()
}

func (ad *advisor) plan(a *Advice) (opportunity, error) {
	var pick opportunity
	var best *Plan
	cache := map[int][]continuation{}
	for _, g := range ad.groups {
		if g.kind != KindAnnul {
			continue
		}
		for _, v := range g.vars {
			if !couldDecide(v) || len(v.outs) == 0 || len(v.outs) != len(ad.vals[v]) || a.BudgetDivine > 0 && v.cost >= a.BudgetDivine {
				continue
			}
			if len(cache) == 0 {
				report(ad.ctx, ad.in, "Comparing a second craft with stopping…", nil)
			}
			for _, o := range v.outs {
				if _, ok := cache[o.removedIdx]; ok || o.hyp == nil {
					continue
				}
				next, err := ad.continuations(o)
				if err != nil {
					return pick, err
				}
				cache[o.removedIdx] = next
			}
			p, c := ad.route(v, cache)
			if p == nil {
				continue
			}
			// Prefer a route that remains profitable under the conservative model.
			if best == nil || p.robust() && !best.robust() || p.robust() == best.robust() && p.Net > best.Net+eps {
				best, pick = p, c
			}
		}
	}
	a.Plan = best
	if best == nil || !best.robust() || a.Verdict.ID == VBest && display(best.Net) <= display(a.Steps[0].Net) {
		return opportunity{}, nil
	}
	a.Verdict = Verdict{ID: VPlan}
	for _, s := range a.Steps {
		if s.Standing == Best {
			s.Standing = Gains
		}
	}
	return pick, nil
}

func (p *Plan) robust() bool { return display(p.Net) > 0 && display(p.Guarded) > 0 }

// Charge the first cost on every path. A second currency must improve
// the expected net, also under the same downside check as a single step.
func (ad *advisor) route(first *variant, next map[int][]continuation) (*Plan, opportunity) {
	now := ad.v0.Divine
	p := &Plan{First: Title(&Step{Kind: first.kind, Engine: first.step}, ad.base.Class)}
	var pick opportunity
	var mass float64
	extended := false
	for i, o := range first.outs {
		stop := ad.vals[first][i]
		if whyOf(o, stop) != Valued || !(o.p > 0) || o.removed == "" {
			return nil, opportunity{}
		}
		mass += o.p
		branch := Branch{Removed: o.removed, P: o.p, Cost: first.cost}
		best := Step{Net: stop.Divine - now - first.cost, Guarded: PriceGuard*(min(stop.Low, stop.Divine)-now) - first.cost}
		if above(stop.Divine, now+first.cost, now) {
			best.Ahead = 1
		} else if below(stop.Divine, now, now) {
			best.Behind = 1
		}
		stopGuard := best.Guarded
		var chosen *continuation
		for _, c := range next[o.removedIdx] {
			both := *c.v
			both.cost += first.cost
			if ad.in.BudgetDivine > 0 && both.cost > ad.in.BudgetDivine+eps {
				continue
			}
			s := evaluate(&both, c.vals, ad.v0, false)
			if !usable(s) || s.Net <= best.Net+eps || s.Guarded <= stopGuard+eps {
				continue
			}
			best = *s
			chosen = &c
			branch.Next, branch.Cost = c.v.step.Name, both.cost
		}
		if chosen == nil {
			pick.consider(o, stop, o.p, now+first.cost, p.First)
		} else {
			extended = true
			for j, add := range chosen.v.outs {
				add.removed = o.removed
				pick.consider(add, chosen.vals[j], o.p*add.p, now+branch.Cost, p.First+" → "+branch.Next)
			}
		}
		p.Branches = append(p.Branches, branch)
		p.Cost += o.p * branch.Cost
		p.MaxCost = max(p.MaxCost, branch.Cost)
		p.Net += o.p * best.Net
		p.Guarded += o.p * best.Guarded
		p.Ahead += o.p * best.Ahead
		p.Behind += o.p * best.Behind
		p.Unvalued += o.p * best.Unvalued
		p.Assumed += o.p * best.AssumedShare
	}
	if !extended || math.Abs(mass-1) > 1e-9 || !finite(p.Net) {
		return nil, opportunity{}
	}
	return p, pick
}

func (r renderer) planLines() []Line {
	p := r.a.Plan
	var l lineSet
	amount, sign := r.signed(p.Net)
	if !p.robust() || r.a.Verdict.ID == VMarketConflict {
		sign = min(sign, 0)
	}
	label := "Average net after costs"
	if r.a.Verdict.ID == VPlan {
		label = factProfit
	}
	l.fact(label, amount, sign)
	l.fact(factAhead, share(p.Ahead), 0)
	l.fact(factBehind, share(p.Behind), 0)
	l.fact("Average cost", r.value(p.Cost), 0)
	l.fact("Maximum spend", r.value(p.MaxCost), 0)
	if p.Net > 0 && !p.robust() {
		l.detail("This gain disappears under more conservative prices.")
	}
	if p.Assumed > eps {
		l.detail("Estimated weights affect " + share(p.Assumed) + " of outcomes.")
	}
	if p.Unvalued > eps {
		l.detail(share(p.Unvalued) + " of outcomes lack a reliable price.")
	}
	l = append(l, Line{Kind: LineHeading, Text: "After the first roll"})
	if next := commonNext(p.Branches); next != "" {
		l.detail("After any removal, use " + next + ".")
		return l
	}
	for _, b := range p.Branches {
		action := cmpOr(b.Next, "Stop")
		l.detail(fmt.Sprintf("%s · If you lose %s → %s", share(b.P), oneLine(b.Removed), action))
	}
	return l
}
