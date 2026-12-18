package craft

import (
	"context"
	"fmt"
	"math/bits"
	"slices"
	"strings"

	"pricerth/internal/htc"
)

// Alternatives share one success bit. A forbidden roll gets a separate
// bit outside the completion mask and therefore cannot finish a route.
type finishRules struct {
	fractional                 bool
	minimum, current           map[string]float64
	either, banned             uint
	any                        []Goal
	label, rarity              string
	pre, suf, freePre, freeSuf int
}

func (s targetSet) matchRoll(m *htc.Roll) uint {
	id := targetID(m.Side, m.Text)
	if r := s.rules; r != nil {
		if floor, ok := r.minimum[id]; ok && !guarantees(m.Ranges, floor) {
			return 0
		}
	}
	return s.match(id, m.Tier)
}

func guarantees(ranges [][2]float64, floor float64) bool {
	return len(ranges) > 0 && min(ranges[0][0], ranges[0][1]) >= floor
}

func (s targetSet) matchPlaced(m htc.Placed) uint {
	id := targetID(m.Side, m.Text)
	if r := s.rules; r != nil {
		if floor, ok := r.minimum[id]; ok {
			if n, known := r.current[id]; m.Header > 0 && known {
				if n < floor {
					return 0
				}
			} else if !guarantees(m.Ranges, floor) {
				return 0
			}
		}
	}
	return s.match(id, m.Tier)
}

func (r *finishRules) fits(it routeItem) bool {
	if r == nil || r.freePre == 0 && r.freeSuf == 0 {
		return true
	}
	pre, suf := r.pre, r.suf
	switch it.rarity {
	case "magic":
		pre, suf = 1, 1
	case "normal":
		pre, suf = 0, 0
	}
	return it.prefix+r.freePre <= pre && it.suffix+r.freeSuf <= suf
}

func (r *finishRules) fitsRoll(it routeItem, side string) bool {
	if side == "prefix" {
		it.prefix++
	} else {
		it.suffix++
	}
	return r.fits(it)
}

func (s targetSet) finished(it routeItem) bool {
	return it.mask == s.all && s.rules.fits(it)
}

// Count slots on the actual outcome. Reserving a slot must not narrow
// the roll distribution or inflate the chance of hitting the other side.
func (s targetSet) fitsAfter(mods []htc.Placed, o htc.Outcome, steps ...htc.Step) bool {
	r := s.rules
	if r == nil || r.freePre == 0 && r.freeSuf == 0 {
		return true
	}
	it := routeItem{rarity: r.rarity}
	for _, step := range steps {
		switch step.Currency {
		case "transmute":
			it.rarity = "magic"
		case "regal", "essence":
			it.rarity = "rare"
		}
	}
	for i, m := range mods {
		if i == o.Removed {
			continue
		}
		if m.Side == "prefix" {
			it.prefix++
		} else {
			it.suffix++
		}
	}
	if o.Added != nil {
		return r.fitsRoll(it, o.Added.Side)
	}
	return r.fits(it)
}

func (p *TargetPlanner) flexibleLabel(g Goal, min map[string]float64) string {
	label := p.mods[g.ID].Label()
	if g.Tier == 1 {
		label = "T1 " + label
	} else if g.Tier > 1 {
		label = fmt.Sprintf("T%d+ %s", g.Tier, label)
	}
	if n, ok := min[g.ID]; ok {
		label += fmt.Sprintf(" (first stat ≥ %g)", n)
	}
	return label
}

// GoalsMet checks a copy without requesting prices or solving a new route.
// This also recognizes success on the roll that exhausted a budget.
func (p *TargetPlanner) GoalsMet(g GoalSet) bool {
	for id, roll := range g.LockedRolls {
		if roll != "" && (!slices.Contains(g.Keep, id) || p.mods[id].CurrentText != roll) {
			return false
		}
	}
	set, _, _, msg := p.requirements(g)
	return msg == "" && set.finished(set.item(p.it.Rarity, p.it.Mods))
}

func (p *TargetPlanner) solveFlexible(ctx context.Context, g GoalSet) (TargetResult, error) {
	if err := ctx.Err(); err != nil {
		return TargetResult{}, err
	}
	for id, roll := range g.LockedRolls {
		if roll != "" && (!slices.Contains(g.Keep, id) || p.mods[id].CurrentText != roll) {
			return TargetResult{Message: "A saved Keep roll changed. Check the lock before crafting."}, nil
		}
	}
	c := g.Rules
	if len(c.Any) > 8 || len(c.Prefer) > 3 || len(c.Avoid) > 12 {
		return TargetResult{Message: "Compare up to 8 alternatives, 3 preferences and 12 exclusions at once."}, nil
	}
	if len(c.Prefer) == 0 {
		return p.required(ctx, g)
	}
	// Each optional comparison includes every mandatory goal. Keep their
	// probabilities separate from the chance of meeting just the requirements.
	g.Rules.Prefer = nil
	base, err := p.required(ctx, g)
	if err != nil {
		return TargetResult{}, err
	}
	if base.Partial {
		return TargetResult{Message: "No complete route found for these requirements. Preferences were not compared."}, nil
	}
	var notes []string
	for _, bonus := range c.Prefer {
		if _, ok := p.mods[bonus.ID]; !ok {
			notes = append(notes, "A preferred modifier is unavailable on this base.")
			continue
		}
		extra := g
		extra.Add = append(slices.Clone(g.Add), bonus)
		option, err := p.required(ctx, extra)
		if err != nil {
			return TargetResult{}, err
		}
		name := p.flexibleLabel(bonus, c.Minimum)
		switch {
		case option.Complete:
			notes = append(notes, "Preference already met · "+name)
		case option.Partial || len(option.Routes) == 0:
			notes = append(notes, "No complete route with the preference · "+name)
		default:
			route := option.Routes[0]
			route.Notes = append(route.Notes, "Optional goal included · "+name)
			if !base.Complete {
				base.Routes = append(base.Routes, route)
			}
			notes = append(notes, fmt.Sprintf("Including %s gives %s per try.", name, share(route.Chance)))
		}
	}
	if len(g.Add)+len(g.Keep)+len(g.Remove)+len(c.Any)+len(c.Avoid) == 0 && c.FreePrefixes == 0 && c.FreeSuffixes == 0 {
		base.Message = "Only optional goals are selected."
	}
	base.Message = strings.TrimSpace(base.Message + " " + strings.Join(notes, " "))
	return base, nil
}

func (p *TargetPlanner) required(ctx context.Context, g GoalSet) (TargetResult, error) {
	set, remove, notes, msg := p.requirements(g)
	if msg != "" {
		return TargetResult{Message: msg}, nil
	}
	if set.rules == nil {
		return p.solveSet(ctx, set, remove)
	}
	result, err := p.solveSet(ctx, set, remove)
	if err != nil {
		return TargetResult{}, err
	}
	for i := range result.Routes {
		result.Routes[i].Notes = append(result.Routes[i].Notes, notes...)
	}
	if !result.Complete {
		result.Message = strings.TrimSpace(result.Message + " Only ordinary routes are checked against these requirements.")
	}
	if len(result.Routes) == 0 {
		result.Message = strings.TrimSpace(result.Message + " " + strings.Join(notes, " "))
	}
	return result, nil
}

func (p *TargetPlanner) requirements(g GoalSet) (targetSet, []string, []string, string) {
	c := g.Rules
	if len(c.Minimum)+len(c.Any)+len(c.Avoid) == 0 && c.FreePrefixes == 0 && c.FreeSuffixes == 0 {
		set, msg := p.selectWith(g.Add, g.Keep, g.Remove)
		return set, g.Remove, nil, msg
	}
	r := &finishRules{minimum: c.Minimum, current: map[string]float64{}, any: c.Any, rarity: p.it.Rarity, freePre: c.FreePrefixes, freeSuf: c.FreeSuffixes}
	r.pre, r.suf = p.Limits()
	if r.freePre < 0 || r.freePre > r.pre || r.freeSuf < 0 || r.freeSuf > r.suf {
		return targetSet{}, nil, nil, "Reserved slots exceed the limits of this base."
	}
	remove := slices.Clone(g.Remove)
	for _, id := range c.Avoid {
		m, ok := p.mods[id]
		if !ok {
			return targetSet{}, nil, nil, "An excluded modifier is unavailable on this base."
		}
		if m.Current && !slices.Contains(remove, id) {
			remove = append(remove, id)
		}
	}
	set := targetSet{masks: map[string]uint{}, keep: map[string]bool{}}
	if len(g.Add)+len(g.Keep)+len(remove) > 0 {
		var msg string
		set, msg = p.selectWith(g.Add, g.Keep, remove)
		if msg != "" {
			return targetSet{}, nil, nil, msg
		}
	}
	set.rules = r
	var notes []string
	if len(c.Any) > 0 {
		r.either = uint(1) << len(set.goals)
		var labels []string
		for _, alt := range c.Any {
			m, ok := p.mods[alt.ID]
			if !ok || alt.Tier < 0 || alt.Tier > 0 && !slices.Contains(m.Tiers, alt.Tier) || set.masks[alt.ID] != 0 {
				return targetSet{}, nil, nil, "Choose distinct available modifiers and tiers for the alternatives."
			}
			set.masks[alt.ID] = r.either
			labels = append(labels, p.flexibleLabel(alt, c.Minimum))
		}
		r.label = strings.Join(labels, " or ")
		set.goals = append(set.goals, c.Any[0])
		set.all |= r.either
		notes = append(notes, "Require one of "+r.label+".")
	}
	r.banned = uint(1) << len(set.goals)
	for _, id := range c.Avoid {
		if set.masks[id]&set.remove != 0 {
			continue
		}
		if set.masks[id] != 0 && set.masks[id] != r.banned {
			return targetSet{}, nil, nil, "A required modifier cannot also be excluded."
		}
		set.masks[id] = r.banned
	}
	if len(c.Minimum) > 0 {
		for id, n := range c.Minimum {
			if !finite(n) || set.masks[id]&set.all&^set.remove == 0 {
				return targetSet{}, nil, nil, "A minimum needs a selected modifier and a finite number."
			}
			if p.in.Item != nil {
				for _, placed := range p.it.Mods {
					if placed.Header <= 0 || targetID(placed.Side, placed.Text) != id {
						continue
					}
					for _, m := range p.in.Item.Mods {
						if m.Header == placed.Header && len(m.Values) > 0 {
							r.current[id] = m.Values[0]
							break
						}
					}
				}
			}
		}
		notes = append(notes, "For new rolls only tiers whose entire first-stat range meets the minimum count. Partial tiers are excluded.")
	}
	set.held = 0
	for _, b := range set.placements(p.it.Mods) {
		set.held |= b &^ set.remove
	}
	set.want = set.all &^ set.remove &^ set.held
	for id := range set.keep {
		if set.masks[id]&set.held == 0 {
			return targetSet{}, nil, nil, "A minimum cannot be met without replacing a Keep lock."
		}
	}
	if bits.OnesCount(set.all) > 16 {
		return targetSet{}, nil, nil, "Too many simultaneous requirements for this item."
	}
	if r.freePre > 0 || r.freeSuf > 0 {
		notes = append(notes, fmt.Sprintf("Required open slots · %d prefix, %d suffix.", r.freePre, r.freeSuf))
	}
	return set, remove, notes, ""
}
