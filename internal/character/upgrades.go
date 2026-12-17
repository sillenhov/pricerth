package character

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
)

type Option struct {
	Key   int
	Slots []string
	Gear  Gear
	Cost  float64
}
type Swap struct {
	Key  int
	Slot string
}
type Upgrade struct {
	Swaps      []Swap
	Cost, Gain float64
	Totals     Values
}

const MaxReplacements = 4
const searchLimit = 500_000

type UpgradePlan struct {
	Choices, BySlot []Upgrade
	Evaluated       int
	Limited         bool
}

// MoreEfficient compares goal progress per divine. An owned, free improvement
// comes first. Equal returns favour the larger improvement.
func MoreEfficient(a, b Upgrade) int {
	if d := cmp.Compare(b.Gain*a.Cost, a.Gain*b.Cost); d != 0 {
		return d
	}
	return compareGain(a, b)
}

func compareGain(a, b Upgrade) int {
	if d := cmp.Compare(b.Gain, a.Gain); d != 0 {
		return d
	}
	if d := cmp.Compare(a.Cost, b.Cost); d != 0 {
		return d
	}
	return cmp.Compare(len(a.Swaps), len(b.Swaps))
}

func (p Profile) Upgrades(ctx context.Context, options []Option, budget float64) ([]Upgrade, error) {
	plan, err := p.PlanUpgrades(ctx, options, budget)
	return plan.Choices, err
}

type change struct {
	gear  Gear
	swap  Swap
	cost  float64
	delta []float64
}

// PlanUpgrades enumerates smaller sets first. Only the completed combination
// must preserve met targets. A ring that loses Dexterity can therefore be
// paired with boots that restore it, even if neither helps on its own.
func (p Profile) PlanUpgrades(ctx context.Context, options []Option, budget float64) (UpgradePlan, error) {
	var plan UpgradePlan
	if err := ctx.Err(); err != nil {
		return plan, err
	}
	if len(p.Goals) == 0 {
		return plan, nil
	}
	now, base := p.Totals(), p.Score()
	var keys []string
	var start, targets []float64
	for _, k := range Stats {
		if n := p.Goals[k]; n > 0 {
			keys = append(keys, k)
			start = append(start, now[k])
			targets = append(targets, n)
		}
	}
	within := func(cost float64) bool {
		return cost >= 0 && !math.IsInf(cost, 0) && (budget == 0 || cost <= budget+1e-9)
	}
	var slots []string
	groups := map[string][]change{}
	for _, o := range options {
		if err := ctx.Err(); err != nil {
			return UpgradePlan{}, err
		}
		if !within(o.Cost) {
			continue
		}
		for i, slot := range o.Slots {
			if !ValidSlot(slot) || slices.Contains(o.Slots[:i], slot) {
				continue
			}
			var positive bool
			d := make([]float64, len(keys))
			for j, k := range keys {
				d[j] = o.Gear.Stats[k] - p.Items[slot].Stats[k]
				positive = positive || d[j] > 0
			}
			if !positive {
				continue
			}
			if len(groups[slot]) == 0 {
				slots = append(slots, slot)
			}
			groups[slot] = append(groups[slot], change{o.Gear, Swap{o.Key, slot}, o.Cost, d})
		}
	}
	for _, slot := range slots {
		slices.SortStableFunc(groups[slot], func(a, b change) int { return cmp.Compare(a.cost, b.cost) })
	}
	var path [MaxReplacements]change
	var sums [MaxReplacements + 1][]float64
	sums[0] = start
	for i := 1; i < len(sums); i++ {
		sums[i] = make([]float64, len(start))
	}
	best := map[string]Upgrade{}
	record := func(size int, cost float64) {
		plan.Evaluated++
		sum := 0.
		for i, n := range targets {
			value := sums[size][i]
			if start[i] >= n && value+1e-8 < n {
				return
			}
			sum += min(1, value/n)
		}
		gain := sum - base
		if !(gain > 1e-8) {
			return
		}
		u := Upgrade{Cost: cost, Gain: gain}
		slot := path[0].swap.Slot
		previous, exists := best[slot]
		solo := size == 1 && (!exists || MoreEfficient(u, Upgrade{Cost: previous.Cost, Gain: previous.Gain}) < 0)
		dominated := false
		for _, x := range plan.Choices {
			if x.Gain >= gain-1e-9 && x.Cost <= cost+1e-9 {
				dominated = true
				break
			}
		}
		if dominated && !solo {
			return
		}
		// Retain full totals, including stats outside the selected targets.
		u.Totals = maps.Clone(now)
		for _, c := range path[:size] {
			u.Swaps = append(u.Swaps, c.swap)
			for k, v := range p.Items[c.swap.Slot].Stats {
				u.Totals[k] -= v
			}
			for k, v := range c.gear.Stats {
				u.Totals[k] += v
			}
		}
		if solo {
			best[slot] = u
		}
		if dominated {
			return
		}
		plan.Choices = slices.DeleteFunc(plan.Choices, func(x Upgrade) bool { return x.Gain <= gain+1e-9 && x.Cost >= cost-1e-9 })
		plan.Choices = append(plan.Choices, u)
	}
	nodes := 0
	var walk func(int, int, int, float64)
	walk = func(first, depth, size int, cost float64) {
		for i := first; i <= len(slots)-(size-depth); i++ {
		candidates:
			for _, c := range groups[slots[i]] {
				nodes++
				if nodes > searchLimit {
					plan.Limited = true
					return
				}
				if nodes%512 == 0 && ctx.Err() != nil {
					return
				}
				if !within(cost + c.cost) {
					break
				}
				for _, x := range path[:depth] {
					if x.swap.Key == c.swap.Key {
						continue candidates
					}
				}
				path[depth] = c
				for j, v := range c.delta {
					sums[depth+1][j] = sums[depth][j] + v
				}
				if depth+1 == size {
					record(size, cost+c.cost)
				} else {
					walk(i+1, depth+1, size, cost+c.cost)
					if plan.Limited || ctx.Err() != nil {
						return
					}
				}
			}
		}
	}
	for size := 1; size <= min(MaxReplacements, len(slots)) && !plan.Limited; size++ {
		walk(0, 0, size, 0)
	}
	if err := ctx.Err(); err != nil {
		return UpgradePlan{}, err
	}
	for _, slot := range slots {
		if u, ok := best[slot]; ok {
			plan.BySlot = append(plan.BySlot, u)
		}
	}
	slices.SortStableFunc(plan.Choices, compareGain)
	slices.SortStableFunc(plan.BySlot, MoreEfficient)
	return plan, nil
}

// EquipOrder returns an order preserving already-met equipment goals at
// every step. An empty order means only the combined change was acceptable.
func (p Profile) EquipOrder(u Upgrade, gear map[int]Gear) []Swap {
	if len(u.Swaps) > MaxReplacements {
		return nil
	}
	before := p.Totals()
	var order []Swap
	var walk func(Profile) bool
	walk = func(state Profile) bool {
		if len(order) == len(u.Swaps) {
			return true
		}
	next:
		for _, swap := range u.Swaps {
			g, ok := gear[swap.Key]
			if !ok || slices.Contains(order, swap) {
				continue
			}
			q := state.Swap(swap.Slot, g)
			totals := q.Totals()
			for k, n := range p.Goals {
				if before[k] >= n && totals[k]+1e-8 < n {
					continue next
				}
			}
			order = append(order, swap)
			if walk(q) {
				return true
			}
			order = order[:len(order)-1]
		}
		return false
	}
	if walk(p) {
		return order
	}
	return nil
}
