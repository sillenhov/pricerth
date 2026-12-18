package craft

import (
	"context"
	"errors"
	"fmt"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"slices"
	"strings"
)

// A CraftAction has a distribution over one draw. Offers > 1 is a choice
// between multiple draws, never a set of mutually exclusive final results.
type CraftAction struct {
	Name, Evidence string
	Step           htc.Step
	Offers         int
	Known          bool
	Cost           float64
	Outcomes       []htc.Outcome
	Uses           []Use
}

func (p *TargetPlanner) State() CraftState { return Inspect(p.in.Item, p.it) }

// Actions also serves interactive previews. Apply locks to every possible
// removal, not just to the outcome a player wants to inspect.
func (p *TargetPlanner) Actions(ctx context.Context, keep []string) ([]CraftAction, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case p.lock <- struct{}{}:
	}
	defer func() { <-p.lock }()
	set, msg := p.selectWith(nil, keep, nil)
	if len(keep) > 0 && msg != "" {
		return nil, errors.New(msg)
	}
	ad := advisor{ctx: ctx, in: p.in, costs: p.quotes}
	if ad.costs == nil {
		ad.costs = make(map[string]Use)
		p.quotes = ad.costs
	}
	var result []CraftAction
	add := func(a targetAction, offers int) {
		if len(a.outcomes) == 0 || !set.safe(p.it.Mods, a) {
			return
		}
		v := variant{step: a.step}
		ad.price(&v)
		level := "Verified"
		if a.assumed || offers > 1 {
			level = "Estimated"
		}
		result = append(result, CraftAction{Name: a.instruction(), Step: a.step, Offers: offers, Evidence: level, Cost: v.cost, Known: v.costKnown, Uses: v.uses, Outcomes: a.outcomes})
	}
	for _, a := range p.choices {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		add(a, 1)
	}
	if p.it.Rarity == "rare" {
		listed, err := p.in.Engine.Steps(p.it)
		if err != nil {
			return nil, err
		}
		groups, _, _ := catalogue(p.it, listed, nil)
		for _, g := range groups {
			if g.kind == KindDesecrate {
				for _, v := range g.vars {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					d, err := p.in.Engine.Outcomes(p.it, v.step)
					if err == nil && d != nil && !d.Exclusive {
						add(targetAction{v.step, d.Outcomes, true}, d.Offers)
					}
				}
			}
		}
	}
	return result, ctx.Err()
}

// Preview keeps the exact current rolls and uses representative midpoints
// only for the rolled tier. The simulator never changes the checked item.
func (p *TargetPlanner) Preview(a CraftAction, index int) (*parser.Item, error) {
	return p.previewValues(a, index, middle)
}
func (p *TargetPlanner) previewValues(a CraftAction, index int, pick rollValue) (*parser.Item, error) {
	if index < 0 || index >= len(a.Outcomes) {
		return nil, errors.New("select an outcome")
	}
	o := a.Outcomes[index]
	if o.Removed >= len(p.it.Mods) || o.Removed >= 0 && p.it.Mods[o.Removed].Fractured {
		return nil, errors.New("invalid or locked target")
	}
	kind, _ := kindOf(a.Step)
	if a.Step.Currency == "essence" {
		kind = KindEssence
	}
	item, _, _, ok := hypotheticalValues(nil, p.in.Item, p.it, kind, o, pick)
	if !ok {
		return nil, errors.New("this result cannot be reconstructed")
	}
	item.Raw, item.Note, item.Advanced = "", nil, true
	switch a.Step.Currency {
	case "transmute":
		item.Rarity = parser.RarityMagic
	case "regal", "essence":
		if item.Rarity == parser.RarityMagic {
			item.BaseType = htc.BaseName(p.in.Item)
		}
		item.Rarity = parser.RarityRare
	}
	return item, nil
}

// Reforge resolves every ordinary mark together. The callback chooses a
// roll from each conditional pool, allowing deterministic replay of a run.
func (p *TargetPlanner) Reforge(s CraftState, pick func([]htc.Outcome) int) (CraftState, error) {
	return p.reforgeValues(s, pick, middle)
}
func (p *TargetPlanner) reforgeValues(s CraftState, pick func([]htc.Outcome) int, draw rollValue) (CraftState, error) {
	fail := errors.New("cannot establish the replacement pool for every mark")
	if s.Item == nil || len(s.Pending) == 0 || s.Fractured() || pick == nil {
		return s, fail
	}
	var pool []htc.Outcome
	for _, a := range p.pools {
		if a.step.Currency == "exalt" && a.step.Strength == "" && a.step.Omen == "" {
			pool = a.outcomes
			break
		}
	}
	item := *s.Item
	item.Mods = slices.DeleteFunc(slices.Clone(item.Mods), func(m parser.Mod) bool {
		return slices.ContainsFunc(s.Pending, func(mark PendingMark) bool { return m.Header == mark.Header })
	})
	mods := slices.Clone(s.Affixes)
	for _, mark := range s.Pending {
		if mark.Header <= 0 || mark.Name == "Bloodmark" || mark.Name == "Upgrading Forgemark" {
			return s, fail
		}
		var candidates []htc.Outcome
		var mass float64
		for _, o := range pool {
			r := o.Added
			if r == nil || r.Side != mark.Side || r.ItemLevel < mark.Floor || o.P <= 0 || (routeItem{mods: mods}).excludes(htc.Placed{ModID: r.ModID, Groups: r.Groups}) {
				continue
			}
			candidates = append(candidates, o)
			mass += o.P
		}
		if mass <= 0 {
			return s, fail
		}
		for i := range candidates {
			candidates[i].P /= mass
		}
		choice := pick(candidates)
		if choice < 0 || choice >= len(candidates) {
			return s, fail
		}
		r := candidates[choice].Added
		a := parseWithValues(&item, KindExalt, r, draw)
		if !a.ok {
			return s, fail
		}
		for _, m := range a.mods {
			m.Header = mark.Header
			m.Type = parser.ModFractured
			item.Mods = append(item.Mods, m)
		}
		mods = append(mods, htc.Placed{Header: mark.Header, Fractured: true, ModID: r.ModID, Side: r.Side, Groups: r.Groups, Tier: r.Tier, ItemLevel: r.ItemLevel, Text: r.Text, Lines: strings.Split(a.text, "\n"), Ranges: r.Ranges, Source: r.Source, TierName: r.TierName, Family: r.Family})
	}
	item.FracturedItem = true
	it, err := p.in.Engine.Read(&item)
	if err != nil || it == nil || it.Craftable() != nil || len(it.Mods) != len(mods) {
		return s, fmt.Errorf("could not validate the simulated fractures")
	}
	return Inspect(&item, it), nil
}
