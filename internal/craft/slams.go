package craft

import (
	"context"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// SlamPlan only describes immediate additions on the supplied item. Search
// can skip the empty-base pools and destructive steps used in longer plans.
type SlamPlan struct {
	Capacity price.CraftCapacity
	Actions  []CraftAction
	Preview  func(CraftAction, int) (*parser.Item, error)
}

func CheckSlams(ctx context.Context, in Inputs) (SlamPlan, error) {
	p, err := startPlanner(ctx, in)
	if err != nil {
		return SlamPlan{}, err
	}
	if fast, ok := in.Engine.(interface {
		Exaltations(*htc.Item) ([]htc.Distribution, error)
	}); ok && in.Item.Rarity == parser.RarityRare {
		dist, err := fast.Exaltations(p.it)
		if err != nil {
			return SlamPlan{}, err
		}
		listed := make([]htc.Step, 0, len(dist))
		tables := make(map[htc.Step]htc.Distribution, len(dist))
		for _, d := range dist {
			if d.Exclusive && !d.Assumed && d.AssumedShare == 0 && len(d.Outcomes) > 0 {
				listed = append(listed, d.Step)
				tables[d.Step] = d
			}
		}
		groups, _, _ := catalogue(p.it, listed, nil)
		for _, g := range groups {
			for _, v := range g.vars {
				if d, ok := tables[v.step]; ok {
					p.choices = append(p.choices, targetAction{step: d.Step, outcomes: d.Outcomes})
				}
			}
		}
	} else {
		p.choices, err = p.actions(ctx, p.it)
		if err != nil {
			return SlamPlan{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return SlamPlan{}, err
	}
	return SlamPlan{p.Capacity(), p.additions(ctx), p.Preview}, ctx.Err()
}

// Slams lists only additive single-draw actions with published weights.
// An omen is armed before the orb, including in the bill of materials.
func (p *TargetPlanner) Slams(ctx context.Context) []CraftAction {
	if p.in.Item.Rarity != parser.RarityRare {
		return nil
	}
	return p.additions(ctx)
}

// Only additions preserve every existing roll on every branch. A magic
// item pays for its transition to rare even when the new stat is fixed.
func (p *TargetPlanner) additions(ctx context.Context) []CraftAction {
	var out []CraftAction
	for _, a := range p.choices {
		allowed := a.step.Currency == "exalt"
		if p.in.Item.Rarity == parser.RarityMagic {
			allowed = (a.step.Currency == "regal" || a.step.Currency == "essence") && a.step.Omen == ""
		}
		if !allowed || a.assumed || len(a.outcomes) == 0 {
			continue
		}
		switch a.step.OmenName {
		case "", "Omen of Sinistral Exaltation", "Omen of Dextral Exaltation":
		default:
			continue
		}
		if a.step.Omen != "" && a.step.OmenName == "" {
			continue
		}
		valid := true
		for _, o := range a.outcomes {
			if o.Removed >= 0 || o.Added == nil || o.P < 0 || !finite(o.P) {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		v := CraftAction{Step: a.step, Name: a.instruction(), Known: true, Offers: 1, Evidence: "Verified", Outcomes: a.outcomes}
		for _, name := range []string{a.step.OmenName, a.step.Name} {
			if name == "" {
				continue
			}
			var cost float64
			var ok bool
			if p.in.CurrencyCost != nil {
				cost, ok = p.in.CurrencyCost(ctx, name)
			}
			v.Uses = append(v.Uses, Use{Name: name, Each: cost, Known: ok})
			v.Cost += cost
			v.Known = v.Known && ok
		}
		out = append(out, v)
	}
	return out
}
