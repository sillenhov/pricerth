package craft

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"pricerth/internal/parser"
)

// Recreation holds the candidate's own locks and catalogue. Found means a
// complete, verified, priced route exists. A base already meeting the recipe
// has Result.Complete and needs no route.
type Recreation struct {
	Planner *TargetPlanner
	Goals   GoalSet
	Result  TargetResult
	Best    CraftPolicy
	Found   bool
}

// Recipe copies explicit affix requirements to a new project. A checked
// item's tier is a minimum quality target, not a request for the same random
// numbers, source, sockets, rune effects or fracture status.
func (p *TargetPlanner) Recipe(usePlan *GoalSet) (GoalSet, error) {
	var g GoalSet
	var keep []string
	if usePlan == nil {
		for _, m := range p.it.Mods {
			keep = append(keep, targetID(m.Side, m.Text))
		}
	} else {
		keep = usePlan.Keep
		g.Add = slices.Clone(usePlan.Add)
		g.Rules = usePlan.Rules
		g.Rules.Minimum = maps.Clone(g.Rules.Minimum)
		g.Rules.Any = slices.Clone(g.Rules.Any)
		g.Rules.Prefer = slices.Clone(g.Rules.Prefer)
		g.Rules.Avoid = slices.Clone(g.Rules.Avoid)
		for _, id := range usePlan.Remove {
			if !slices.Contains(g.Rules.Avoid, id) {
				g.Rules.Avoid = append(g.Rules.Avoid, id)
			}
		}
		for id, roll := range usePlan.LockedRolls {
			if roll != "" && (!slices.Contains(keep, id) || p.mods[id].CurrentText != roll) {
				return GoalSet{}, errors.New("a saved Keep roll changed. Check the original plan before copying it")
			}
		}
	}
	for _, id := range keep {
		m := p.mods[id]
		if !m.Current || m.CurrentTier <= 0 {
			return GoalSet{}, errors.New("a checked modifier has no confirmed tier. Select explicit targets in Plan instead")
		}
		if slices.ContainsFunc(g.Add, func(goal Goal) bool { return goal.ID == id }) {
			return GoalSet{}, errors.New("the same modifier occurs twice in the recipe")
		}
		g.Add = append(g.Add, Goal{ID: id, Tier: m.CurrentTier})
	}
	if len(g.Add)+len(g.Rules.Any)+len(g.Rules.Avoid) == 0 && g.Rules.FreePrefixes == 0 && g.Rules.FreeSuffixes == 0 {
		return GoalSet{}, errors.New("choose at least one required modifier, exclusion or open slot")
	}
	return g, nil
}

// Blank is a new Normal item. The original defence totals, enhancements,
// name and ownership data do not describe an unmodified starting base.
func (p *TargetPlanner) Blank() *parser.Item {
	it := p.in.Item
	base := it.BaseType
	if it.Rarity == parser.RarityMagic {
		base = it.MagicBaseType()
	}
	return &parser.Item{Class: it.Class, BaseType: base, ItemLevel: it.ItemLevel, Rarity: parser.RarityNormal, Advanced: true}
}

// matchesRecipe uses the actual first number when present, as SolveGoals
// does. Without an exact reading only a guaranteed floor qualifies.
func (p *TargetPlanner) matchesRecipe(g Goal, minimum map[string]float64) bool {
	m := p.mods[g.ID]
	if !m.Current || g.Tier < 0 || g.Tier > 0 && (m.CurrentTier <= 0 || m.CurrentTier > g.Tier) {
		return false
	}
	n, ok := minimum[g.ID]
	if !ok {
		return true
	}
	if !finite(n) {
		return false
	}
	for _, placed := range p.it.Mods {
		if targetID(placed.Side, placed.Text) != g.ID {
			continue
		}
		for _, line := range p.in.Item.Mods {
			if placed.Header > 0 && line.Header == placed.Header && len(line.Values) > 0 {
				return line.Values[0] >= n
			}
		}
		return guarantees(placed.Ranges, n)
	}
	return false
}

// A matching alternative already satisfies the whole "any one" clause.
// Lock one matching roll so a failed craft cannot destroy it.
func (p *TargetPlanner) lockRecipe(g *GoalSet) error {
	lock := func(id string) {
		if g.LockedRolls == nil {
			g.LockedRolls = map[string]string{}
		}
		g.LockedRolls[id] = p.mods[id].CurrentText
		g.Keep = append(g.Keep, id)
	}
	selected := map[string]bool{}
	for _, x := range slices.Concat(g.Add, g.Rules.Any) {
		if selected[x.ID] || slices.Contains(g.Rules.Avoid, x.ID) || x.Tier < 0 {
			return errors.New("choose distinct, compatible recipe targets and exclusions")
		}
		selected[x.ID] = true
	}
	for id, n := range g.Rules.Minimum {
		if !selected[id] || !finite(n) {
			return errors.New("a minimum requires a selected modifier and a finite number")
		}
	}
	g.Add = slices.DeleteFunc(g.Add, func(x Goal) bool {
		if !p.matchesRecipe(x, g.Rules.Minimum) {
			return false
		}
		lock(x.ID)
		return true
	})
	for _, x := range g.Rules.Any {
		if p.matchesRecipe(x, g.Rules.Minimum) {
			lock(x.ID)
			for _, other := range g.Rules.Any {
				if other.ID != x.ID {
					delete(g.Rules.Minimum, other.ID)
				}
			}
			g.Rules.Any = nil
			break
		}
	}
	return nil
}

// Recreate protects the candidate's existing hits and reserves its purchase
// price before searching. Safe policies compare the chance of finishing
// within the total budget, or the chance in a single attempt without a cap.
func (p *TargetPlanner) Recreate(ctx context.Context, goals GoalSet, it *parser.Item, e Economics) (Recreation, error) {
	if err := ctx.Err(); err != nil {
		return Recreation{}, err
	}
	if !finite(e.Budget) || !finite(e.Initial) || e.Initial < 0 || e.Budget < 0 {
		return Recreation{}, errors.New("enter a valid purchase price and budget")
	}
	g, err := p.Recipe(&goals)
	if err != nil {
		return Recreation{}, err
	}
	q, err := p.ForItem(ctx, it)
	if err != nil {
		return Recreation{}, err
	}
	if err = q.lockRecipe(&g); err != nil {
		return Recreation{}, err
	}
	r := Recreation{Planner: q, Goals: g}
	if e.Budget > 0 && e.Initial > e.Budget+eps {
		r.Result.Message = "The base price exceeds the entire budget."
		return r, nil
	}
	// Zero means unlimited to SolveGoals. Leave a positive cap when the
	// base uses every unit of currency, so an already complete item can
	// still pass without admitting a paid step.
	remaining := 0.0
	if e.Budget > 0 {
		remaining = max(eps, e.Budget-e.Initial)
	}
	r.Planner = q.WithBudget(remaining)
	for _, x := range g.Add {
		if _, ok := q.mods[x.ID]; !ok {
			name := p.mods[x.ID].Label()
			if name == "" {
				name = strings.ReplaceAll(x.ID, "\n", " / ")
			}
			r.Result.Message = fmt.Sprintf("No supported roll for %s on this base at this item level.", name)
			return r, nil
		}
	}
	r.Result, err = r.Planner.SolveGoals(ctx, g)
	if err != nil {
		return Recreation{}, err
	}
	if r.Result.Complete {
		return r, nil
	}
	if policies := r.Result.Policies(Safe, e); len(policies) > 0 {
		r.Best, r.Found = policies[0], true
	} else if r.Result.Partial {
		r.Result.Message = strings.TrimSpace("Only progress toward the recipe is modeled. " + r.Result.Message)
	} else if len(r.Result.Routes) > 0 || r.Result.Message == "" {
		r.Result.Message = strings.TrimSpace("No complete, priced route with verified odds protects the matched rolls within budget. " + r.Result.Message)
	}
	return r, nil
}
