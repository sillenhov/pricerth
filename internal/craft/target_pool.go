package craft

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// Draw weights are independent of occupied slots. Get the underlying
// distributions from the same engine, at the same level with the same
// runes. Later states condition them on free families and open sides.
// This avoids parsing every permutation of the exact same item.
func (p *TargetPlanner) unoccupied(ctx context.Context) ([]targetAction, error) {
	h := *p.in.Item
	if h.Rarity == parser.RarityMagic {
		h.BaseType = h.MagicBaseType()
	}
	h.Advanced, h.Note = true, nil
	h.Mods = slices.DeleteFunc(slices.Clone(h.Mods), func(m parser.Mod) bool { return m.Affix == parser.AffixPrefix || m.Affix == parser.AffixSuffix })
	var out []targetAction
	if p.it.Rarity == "normal" {
		out = append(out, p.choices...)
	}
	for _, rarity := range []parser.Rarity{parser.RarityMagic, parser.RarityRare} {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if rarity == parser.RarityMagic && p.it.Rarity == "rare" {
			continue
		}
		h.Rarity = rarity
		it, err := p.in.Engine.Read(&h)
		if err != nil || it == nil || it.BaseID != p.it.BaseID || len(it.Mods) != 0 || it.Craftable() != nil {
			return nil, ctx.Err()
		}
		opts, err := p.actions(ctx, it)
		if err != nil {
			return nil, err
		}
		for _, opt := range opts {
			switch opt.step.Currency {
			case "augment", "regal", "essence", "exalt", "perfect-essence":
				if opt.step.Omen == "" {
					out = append(out, opt)
				}
			}
		}
	}
	return out, nil
}

// A group holds an entire modifier family. The chance of meeting its tier
// threshold is the sum of the eligible tiers, divided by the total mass of
// ALL available rolls, including worse tiers and unwanted modifiers.
type poolGroup struct {
	mod       htc.Placed
	mass, hit float64
	goal      uint
}
type routePool struct {
	instruction string
	step        htc.Step
	groups      []poolGroup
	assumed     bool
	fixed       bool
}

func (s targetSet) compile(a targetAction) routePool {
	pool := routePool{instruction: a.instruction(), step: a.step, assumed: a.assumed, fixed: a.step.Currency == "essence" || a.step.Currency == "perfect-essence"}
	idx := map[string]int{}
	for _, o := range a.outcomes {
		r := o.Added
		if r == nil || o.P <= 0 {
			continue
		}
		n, ok := idx[r.ModID]
		if !ok {
			n = len(pool.groups)
			idx[r.ModID] = n
			m := htc.Placed{ModID: r.ModID, Groups: r.Groups, Side: r.Side, Source: r.Source, Text: r.Text, Crafted: pool.fixed, ItemLevel: r.ItemLevel, Tier: r.Tier}
			pool.groups = append(pool.groups, poolGroup{mod: m})
		}
		g := &pool.groups[n]
		g.mass += o.P
		if g.hit == 0 && g.mod.ItemLevel > r.ItemLevel {
			g.mod.ItemLevel = r.ItemLevel
		}
		bit := s.matchRoll(r)
		fraction := 1.
		ranges := r.Ranges
		if bit == 0 && s.rules != nil && s.rules.fractional {
			id := targetID(r.Side, r.Text)
			if floor, ok := s.rules.minimum[id]; ok {
				if x, ok := rollShare(r.Ranges, floor); ok && x > 0 {
					bit = s.match(id, r.Tier)
					fraction = x
					ranges = slices.Clone(r.Ranges)
					ranges[0] = [2]float64{floor, max(ranges[0][0], ranges[0][1])}
				}
			}
		}
		if bit == 0 {
			continue
		}
		if g.hit == 0 || g.mod.ItemLevel > r.ItemLevel {
			g.mod.ItemLevel = r.ItemLevel
			g.mod.Tier = r.Tier
			g.mod.Ranges = ranges
		}
		g.hit += o.P * fraction
		g.goal = bit
	}
	return pool
}

type routeItem struct {
	rarity string
	mods   []htc.Placed
	// A positive header is an original roll. Zero means a goal that
	// was added. A negative header is a temporary rarity-upgrade roll.
	mask                    uint
	prefix, suffix, crafted int
}

func (s targetSet) item(rarity string, mods []htc.Placed) routeItem {
	it := routeItem{rarity: rarity, mods: mods}
	for _, m := range mods {
		it.mask |= s.matchPlaced(m)
		if m.Side == "prefix" {
			it.prefix++
		} else {
			it.suffix++
		}
		if m.Crafted {
			it.crafted++
		}
	}
	it.mask ^= s.remove
	return it
}
func (it routeItem) key() string {
	// The same set of new rolls can arrive in any order. Keep the original
	// modifiers distinguishable from new rolls for removal and Keep checks.
	names := make([]string, 0, len(it.mods))
	for _, m := range it.mods {
		id := m.ModID
		if m.Header > 0 {
			id = "*" + id
		} else {
			// Different grades admit different minimum modifier levels.
			// The minimum can change which Whittling steps are safe.
			lower := 0
			for _, original := range it.mods {
				if original.Header > 0 && original.ItemLevel < m.ItemLevel {
					lower++
				}
			}
			id += ":" + strconv.Itoa(lower)
			if m.Header < 0 {
				id = "?" + id
			}
		}
		names = append(names, id)
	}
	slices.Sort(names)
	return it.rarity + "|" + strings.Join(names, "|")
}
func (it routeItem) excludes(m htc.Placed) bool {
	for _, other := range it.mods {
		if m.ModID == other.ModID {
			return true
		}
		for _, g := range m.Groups {
			if slices.Contains(other.Groups, g) {
				return true
			}
		}
	}
	return false
}

type possibleRoll struct {
	group *poolGroup
	p     float64
	setup bool
}

// draw includes the probability of missing the tier threshold. Its
// returned total can be less than one because misses end the attempt.
func (p *TargetPlanner) draw(it routeItem, pool *routePool, side string, want, remove uint, setup *targetSet, rules *finishRules) ([]possibleRoll, float64) {
	pre, suf := p.Limits()
	switch pool.step.Currency {
	case "transmute", "augment":
		pre, suf = 1, 1
	}
	var mass, banned float64
	var hits []possibleRoll
	for i := range pool.groups {
		g := &pool.groups[i]
		m := g.mod
		if (side != "" && m.Side != side) || (m.Side == "prefix" && it.prefix >= pre) || (m.Side == "suffix" && it.suffix >= suf) || it.excludes(m) {
			continue
		}
		mass += g.mass
		if g.goal != 0 && g.goal&want != 0 {
			hits = append(hits, possibleRoll{group: g, p: g.hit})
		} else if setup != nil && setup.masks[targetID(m.Side, m.Text)] == 0 {
			// Accept a temporary modifier when the upgrade itself is
			// useful. Keep its exact family, side, and chance.
			hits = append(hits, possibleRoll{group: g, p: g.mass, setup: true})
		}
		if rules != nil && (g.goal&rules.banned != 0 || !rules.fitsRoll(it, m.Side)) {
			banned += g.mass
		} else if g.goal&remove != 0 {
			banned += g.hit
		}
	}
	if mass <= 0 {
		return nil, -1
	}
	for i := range hits {
		hits[i].p /= mass
	}
	return hits, 1 - banned/mass
}
