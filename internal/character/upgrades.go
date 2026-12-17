package character

import (
	"cmp"
	"context"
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

// Upgrades compares all single changes and distinct pairs in this batch.
// Keep already-met goals and never count the same offer or slot twice.
func (p Profile) Upgrades(ctx context.Context, options []Option, budget float64) ([]Upgrade, error) {
	if len(p.Goals) == 0 {
		return nil, nil
	}
	now, base := p.Totals(), p.Score()
	var best []Upgrade
	score := func(after Profile, swaps []Swap, cost float64) {
		v := after.Totals()
		for k, n := range p.Goals {
			if now[k] >= n && v[k] < n {
				return
			}
		}
		gain := after.Score() - base
		if gain <= 1e-8 {
			return
		}
		best = append(best, Upgrade{swaps, cost, gain, v})
	}
	valid := func(c float64) bool { return c >= 0 && !math.IsInf(c, 0) && (budget == 0 || c <= budget+1e-9) }
	for i, a := range options {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !valid(a.Cost) {
			continue
		}
		for _, slot := range a.Slots {
			if !ValidSlot(slot) {
				continue
			}
			one := p.Swap(slot, a.Gear)
			first := Swap{a.Key, slot}
			score(one, []Swap{first}, a.Cost)
			for _, b := range options[i+1:] {
				if a.Key == b.Key || !valid(b.Cost) || !valid(a.Cost+b.Cost) {
					continue
				}
				for _, slot2 := range b.Slots {
					if slot == slot2 || !ValidSlot(slot2) {
						continue
					}
					score(one.Swap(slot2, b.Gear), []Swap{first, {b.Key, slot2}}, a.Cost+b.Cost)
				}
			}
		}
	}
	slices.SortStableFunc(best, func(a, b Upgrade) int {
		if diff := cmp.Compare(b.Gain, a.Gain); diff != 0 {
			return diff
		}
		if diff := cmp.Compare(a.Cost, b.Cost); diff != 0 {
			return diff
		}
		return cmp.Compare(len(a.Swaps), len(b.Swaps))
	})
	// Discard redundant pairs and more expensive options with the same gain.
	var result []Upgrade
	for _, x := range best {
		if len(result) == 0 || x.Cost < result[len(result)-1].Cost-1e-8 {
			result = append(result, x)
		}
	}
	return result, nil
}
