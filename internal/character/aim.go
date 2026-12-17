package character

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
)

type GoalMode int

const (
	AtLeast GoalMode = iota
	Increase
	Maintain
)

type BuildGoal struct {
	Mode  GoalMode
	Value float64
}
type BuildGoals map[string]BuildGoal
type GoalProgress struct {
	Metric                string
	Before, After, Target float64
}
type Progress struct {
	Changes  []GoalProgress
	Complete bool
	Gain     float64
}

// Already met thresholds and explicit protections are hard constraints.
// For unmet targets score the fraction of the original gap closed.
func (goals BuildGoals) Measure(p Performance) (Progress, bool) {
	report := Progress{Complete: true}
	if p.Partial || len(goals) == 0 {
		return Progress{}, false
	}
	need := 0
	for _, label := range slices.Sorted(maps.Keys(goals)) {
		g := goals[label]
		stat, ok := p.Shared[label]
		if !ok || math.IsNaN(stat.Before+stat.After) || math.IsInf(stat.Before+stat.After, 0) {
			return Progress{}, false
		}
		want := g.Value
		switch g.Mode {
		case Increase:
			if stat.Before <= 0 || g.Value < 0 {
				return Progress{}, false
			}
			want = stat.Before * (1 + g.Value/100)
		case Maintain:
			want = stat.Before
		}
		if math.IsNaN(want) || math.IsInf(want, 0) {
			return Progress{}, false
		}
		if stat.Before+1e-8 >= want {
			if stat.After+1e-8 < want {
				return Progress{}, false
			}
		} else {
			need++
			report.Gain += min(1, (stat.After-stat.Before)/(want-stat.Before))
			report.Complete = report.Complete && stat.After+1e-8 >= want
		}
		report.Changes = append(report.Changes, GoalProgress{label, stat.Before, stat.After, want})
	}
	if need > 0 {
		report.Gain /= float64(need)
	}
	return report, true
}

type AimOption struct {
	Option
	Craft  bool
	Chance float64
}
type Loadout struct {
	Swaps                            []Swap
	Cost, Probability, ExpectedSpend float64
	Craft                            bool
	Progress
}

func (x Loadout) Benefit() float64 { return x.Probability * x.Gain }
func (x Loadout) Efficiency() float64 {
	if x.ExpectedSpend == 0 {
		return math.Inf(1)
	}
	return x.Benefit() / x.ExpectedSpend
}
func RankLoadouts(a, b Loadout) int {
	// A reliable complete solution wins. Among partial options compare
	// probability weighted progress, then the expected currency committed.
	if a.Complete != b.Complete && a.Probability == 1 && b.Probability == 1 {
		if a.Complete {
			return -1
		}
		return 1
	}
	if v := cmp.Compare(b.Benefit(), a.Benefit()); v != 0 {
		return v
	}
	if v := cmp.Compare(a.ExpectedSpend, b.ExpectedSpend); v != 0 {
		return v
	}
	return cmp.Compare(len(a.Swaps), len(b.Swaps))
}

type Loadouts struct {
	Picks     []Loadout
	Evaluated int
	Limited   bool
}

// Equipment totals are an exact objective in equipment mode. In build
// mode they only order the shortlist for subsequent local PoB2 checks.
// Retain candidates of different sizes, including complementary changes.
func (p Profile) Aim(ctx context.Context, opts []AimOption, goals BuildGoals, held map[string]bool, budget float64, build bool) (Loadouts, error) {
	var result Loadouts
	var buckets [MaxReplacements][3][]Loadout
	before := p.Totals()
	nodes := 0
	var swaps []Swap
	var walk func(int, int, Profile, float64, bool, float64, float64) error
	walk = func(start, left int, current Profile, cost float64, craft bool, chance, craftCost float64) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if left == 0 {
			result.Evaluated++
			if result.Evaluated > 65000 {
				result.Limited = true
				return nil
			}
			after := current.Totals()
			perf := Performance{Shared: map[string]Change{}}
			for label := range goals {
				perf.Shared[label] = Change{label, before[label], after[label]}
			}
			measured, ok := goals.Measure(perf)
			if !build && (!ok || measured.Gain <= 0) {
				return nil
			}
			if !ok {
				measured = Progress{Gain: -1}
			}
			item := Loadout{Swaps: slices.Clone(swaps), Cost: cost, Probability: chance, Craft: craft, ExpectedSpend: craftCost + chance*max(0, cost-craftCost), Progress: measured}
			kind := 0
			if craft {
				kind = 1
				if chance < 1 {
					kind = 2
				}
			}
			list := &buckets[len(swaps)-1][kind]
			*list = append(*list, item)
			if len(*list) >= 100 {
				slices.SortStableFunc(*list, RankLoadouts)
				*list = (*list)[:32]
			}
			return nil
		}
		for i := start; i <= len(opts)-left && !result.Limited; i++ {
			nodes++
			if nodes > 600000 {
				result.Limited = true
				break
			}
			o := opts[i]
			paid := cost + o.Cost
			if o.Cost < 0 || math.IsNaN(paid) || math.IsInf(paid, 0) || budget > 0 && paid > budget+1e-9 || o.Craft && (craft || !(o.Chance > 0 && o.Chance <= 1)) {
				continue
			}
			prob, base := chance, craftCost
			if o.Craft {
				prob, base = o.Chance, o.Cost
			}
			for _, slot := range o.Slots {
				if !ValidSlot(slot) || held[slot] || slices.ContainsFunc(swaps, func(s Swap) bool { return s.Slot == slot || s.Key == o.Key }) {
					continue
				}
				swaps = append(swaps, Swap{o.Key, slot})
				err := walk(i+1, left-1, current.Swap(slot, o.Gear), paid, craft || o.Craft, prob, base)
				swaps = swaps[:len(swaps)-1]
				if err != nil {
					return err
				}
			}
		}
		return nil
	}
	for size := 1; size <= MaxReplacements && !result.Limited; size++ {
		if e := walk(0, size, p, 0, false, 1, 0); e != nil {
			return result, e
		}
	}
	for i := range buckets {
		for _, group := range buckets[i] {
			slices.SortStableFunc(group, RankLoadouts)
		}
	}
	for n := range 32 {
		for i := range buckets {
			for _, group := range buckets[i] {
				if n < len(group) {
					result.Picks = append(result.Picks, group[n])
				}
			}
		}
	}
	if !build {
		slices.SortStableFunc(result.Picks, RankLoadouts)
	}
	return result, nil
}
