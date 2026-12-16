package craft

import (
	"slices"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// Model a single player-chosen removal, separately from ordinary rolls.
// The bench weights are unknown. As in the Marks tab, condition the normal
// replacement pool on that exact removal, side and minimum modifier level.
// Do not use the random chance of hitting the chosen slot with a Chaos Orb.
func (p *TargetPlanner) targetMarks(ad *advisor, goals targetSet, remove string, placed []uint) []TargetMark {
	it := p.in.Item
	if it == nil || it.Rarity != parser.RarityRare || !it.Advanced || !equipment(it) || it.ItemLevel <= 0 || len(it.Dropped) != 0 {
		return nil
	}
	if it.FracturedItem || slices.ContainsFunc(p.it.Mods, func(m htc.Placed) bool { return m.Fractured }) {
		return nil
	}
	idx := slices.IndexFunc(p.it.Mods, func(m htc.Placed) bool { return targetID(m.Side, m.Text) == remove })
	if idx < 0 {
		return nil
	}
	target := p.it.Mods[idx]
	if target.Crafted || target.Desecrated || target.Header <= 0 {
		return nil
	}
	if !slices.ContainsFunc(it.Mods, func(m parser.Mod) bool { return m.Header == target.Header && m.Type == parser.ModExplicit }) {
		return nil
	}
	var pool []htc.Outcome
	for _, a := range p.choices {
		if a.step.Currency == "chaos" && a.step.Strength == "" && a.step.Omen == "" {
			pool = a.outcomes
			break
		}
	}
	var marks []TargetMark
	mats, _, _ := materials(p.it.Category, it.ItemLevel)
	for _, mat := range mats {
		var mass, hit float64
		for _, o := range pool {
			if o.Removed != idx || o.Added == nil || o.Added.Side != target.Side || o.Added.ItemLevel < mat.Floor || o.P <= 0 {
				continue
			}
			mass += o.P
			if goals.after(placed, o) == goals.all {
				hit += o.P
			}
		}
		if hit <= 0 || !finite(hit) || !finite(mass) {
			continue
		}
		u := ad.use(mat.Name)
		if u.Known && p.in.BudgetDivine > 0 && u.Each > p.in.BudgetDivine+eps {
			continue
		}
		marks = append(marks, TargetMark{Name: mat.Name, Cost: u.Each, Known: u.Known, Chance: min(1, hit/mass)})
	}
	return marks
}
