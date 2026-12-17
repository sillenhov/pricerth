package craft

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"math/bits"
	"slices"
	"strings"

	"pricerth/internal/htc"
)

// Each goal occupies one bit. This distinguishes retaining several existing
// matches from merely rolling one of the requested affixes.
type targetSet struct {
	rules  *finishRules
	goals  []Goal
	masks  map[string]uint
	held   uint            // positive goals already met on the original item
	keep   map[string]bool // hard locks, even if a roll could replace one with a better copy
	remove uint            // these bits are satisfied only by the absence of the modifier
	want   uint            // all unsatisfied positive goals
	all    uint
}

func (s targetSet) match(id string, tier int) uint {
	bit := s.masks[id]
	if bit == 0 {
		return 0
	}
	if r := s.rules; r != nil {
		if bit == r.banned {
			return bit
		}
		if bit == r.either {
			for _, g := range r.any {
				if g.ID == id && (g.Tier == 0 || tier > 0 && tier <= g.Tier) {
					return bit
				}
			}
			return 0
		}
	}
	minTier := s.goals[bits.TrailingZeros(bit)].Tier
	if minTier == 0 || tier > 0 && tier <= minTier {
		return bit
	}
	return 0
}

func (s targetSet) placements(mods []htc.Placed) []uint {
	found := make([]uint, len(mods))
	for i, m := range mods {
		found[i] = s.matchPlaced(m)
	}
	return found
}

func (s targetSet) after(placed []uint, o htc.Outcome) uint {
	var mask uint
	for i, b := range placed {
		if i != o.Removed {
			mask |= b
		}
	}
	if r := o.Added; r != nil {
		mask |= s.matchRoll(r)
	}
	// A replacement that rolls the same modifier again has not removed it.
	return mask ^ s.remove
}

// Losing a locked roll at any point is disallowed, even if that branch
// would miss the player's other goals or roll the same stat again.
func (s targetSet) safe(mods []htc.Placed, action targetAction) bool {
	if len(s.keep) == 0 {
		return true
	}
	locked := make([]bool, len(mods))
	for i, m := range mods {
		locked[i] = s.keep[targetID(m.Side, m.Text)]
	}
	for _, o := range action.outcomes {
		if o.Removed >= 0 && (o.Removed >= len(locked) || locked[o.Removed]) {
			return false
		}
	}
	return true
}

func (p *TargetPlanner) selectGoals(goals []Goal) (targetSet, string) {
	return p.selectWith(goals, nil, nil)
}

func (p *TargetPlanner) selectWith(goals []Goal, keepIDs, removeIDs []string) (targetSet, string) {
	set := targetSet{goals: slices.Clone(goals), masks: map[string]uint{}, keep: map[string]bool{}}
	for _, id := range keepIDs {
		if !p.mods[id].Current {
			return set, "Only existing modifiers can be locked."
		}
		set.keep[id] = true
		set.goals = append(set.goals, Goal{ID: id})
	}
	pref, suff := p.Limits()
	if len(set.goals) == 0 && len(removeIDs) == 0 {
		return set, "Select a prefix or suffix to start."
	}
	occupied := map[string]string{}
	for i, g := range set.goals {
		m, ok := p.mods[g.ID]
		if !ok || g.Tier < 0 || g.Tier > 0 && !slices.Contains(m.Tiers, g.Tier) {
			return set, "That modifier or tier is unavailable on this item."
		}
		if set.masks[g.ID] != 0 {
			return set, "Select each modifier only once."
		}
		if m.Side == "prefix" {
			pref--
		} else {
			suff--
		}
		if pref < 0 || suff < 0 {
			return set, "Too many modifiers selected on one side."
		}
		for _, group := range p.requiredGroups[g.ID] {
			if other := occupied[group]; other != "" && other != g.ID {
				return set, fmt.Sprintf("These modifiers exclude each other. Choose either %s or %s.", p.mods[other].Text, m.Text)
			}
			occupied[group] = g.ID
		}
		set.masks[g.ID] = 1 << i
	}
	for _, m := range p.it.Mods {
		if !m.Fractured || set.masks[targetID(m.Side, m.Text)] != 0 {
			continue
		}
		if m.Side == "prefix" {
			pref--
		} else {
			suff--
		}
		if pref < 0 || suff < 0 {
			return set, "An unselected fractured modifier still occupies a " + m.Side + " slot."
		}
	}
	for _, b := range set.placements(p.it.Mods) {
		set.held |= b
	}
	for _, g := range set.goals {
		if m := p.mods[g.ID]; m.Fractured && set.masks[g.ID]&set.held == 0 {
			return set, "A fractured modifier cannot be upgraded."
		}
	}
	set.want = (uint(1)<<len(set.goals) - 1) &^ set.held
	// Removed modifiers do not consume a final slot. A fractured one
	// cannot be removed by any of these currencies.
	for _, id := range removeIDs {
		m := p.mods[id]
		if !m.Current {
			return set, "Only existing modifiers can be removed."
		}
		if m.Fractured {
			return set, "A fractured modifier cannot be removed."
		}
		if set.masks[id] != 0 {
			return set, "Choose only one action per modifier."
		}
		bit := uint(1) << len(set.goals)
		set.masks[id] = bit
		set.remove |= bit
		set.goals = append(set.goals, Goal{ID: id})
	}
	set.all = (uint(1) << len(set.goals)) - 1
	return set, ""
}

// Solve compares costs per completed item. Every attempted roll costs
// its full price. Follow-ups are charged only on the branches taking them.
func (p *TargetPlanner) Solve(ctx context.Context, goals []Goal) (TargetResult, error) {
	return p.SolveWith(ctx, goals, nil, nil)
}

// SolveWith adds exact locks and desired removals. Each ID must occur in
// exactly one list. A lock excludes risky actions altogether. A removal
// succeeds only when no copy of that modifier remains on its original side.
func (p *TargetPlanner) SolveWith(ctx context.Context, goals []Goal, keepIDs, removeIDs []string) (TargetResult, error) {
	if err := ctx.Err(); err != nil {
		return TargetResult{}, err
	}
	set, msg := p.selectWith(goals, keepIDs, removeIDs)
	if msg != "" {
		return TargetResult{Message: msg}, nil
	}
	return p.solveSet(ctx, set, removeIDs)
}

func (p *TargetPlanner) solveSet(ctx context.Context, set targetSet, removeIDs []string) (TargetResult, error) {
	if set.finished(set.item(p.it.Rarity, p.it.Mods)) {
		return TargetResult{Message: "These modifiers already meet your goals.", Complete: true}, nil
	}
	select {
	case <-ctx.Done():
		return TargetResult{}, ctx.Err()
	case p.lock <- struct{}{}:
	}
	defer func() { <-p.lock }()
	// Cost requests are independent of any price or market model.
	ad := advisor{ctx: ctx, in: Inputs{CurrencyCost: p.in.CurrencyCost}, costs: maps.Clone(p.quotes)}
	// Direct and two-step alternatives use the original engine tables.
	// Keep progress-only odds separate until full paths are compared.
	out := TargetResult{Partial: bits.OnesCount(set.want) > 2 || len(removeIDs) > 2}
	over, unknown := false, false
	add := func(r TargetRoute) {
		if r.Chance <= 0 || !finite(r.Chance) {
			return
		}
		if r.MaxCost > p.in.BudgetDivine+eps && p.in.BudgetDivine > 0 {
			over = true
			return
		}
		if r.Depth == 0 {
			r.Depth = len(r.Steps)
		}
		if !r.Known {
			unknown = true
			r.Cost, r.MaxCost = 0, 0
			r.StepCosts = nil
		}
		out.Routes = append(out.Routes, r)
	}
	placed := set.placements(p.it.Mods)
	for _, a := range p.choices {
		if err := ctx.Err(); err != nil {
			return TargetResult{}, err
		}
		if !set.safe(p.it.Mods, a) {
			continue
		}
		var hit, loss float64
		// Several tiers of a first hit may lead to exactly the same choices.
		var groups []targetArm
		grouped := map[transition]int{}
		for _, o := range a.outcomes {
			mask := set.after(placed, o)
			if mask&set.held != set.held {
				loss += o.P
				continue
			}
			gained := mask &^ set.held
			if mask == set.all && set.fitsAfter(p.it.Mods, o, a.step) || out.Partial && gained != 0 {
				hit += o.P
				continue
			}
			// Step two can add at most one modifier and remove at most
			// one. Branch on a selected addition or a useful annulment.
			// Avoid enumerating every possible unwanted replacement.
			if out.Partial || bits.OnesCount(set.want&^mask) > 1 || bits.OnesCount(set.remove&^mask) > 1 {
				continue
			}
			if o.Added != nil && gained&set.want == 0 {
				continue
			}
			if o.Added == nil && set.remove != 0 && gained&set.remove == 0 {
				continue
			}
			gained &= set.want
			k := transition{removed: o.Removed}
			if o.Added != nil {
				k.added = o.Added.ModID
			}
			if i, ok := grouped[k]; ok {
				groups[i].o.P += o.P
				continue
			}
			grouped[k] = len(groups)
			groups = append(groups, targetArm{o: o, gained: gained})
		}
		if hit <= 0 && len(groups) == 0 {
			continue
		}
		first := variant{step: a.step}
		ad.price(&first)
		if hit > 0 {
			r := TargetRoute{Supplies: []Supply{supply(a.step)}, Steps: []string{a.instruction()}, StepCosts: []float64{first.cost}, Cost: first.cost, MaxCost: first.cost, Known: first.costKnown, Chance: min(1, hit)}
			r.Forecast = []StepForecast{{Finish: r.Chance, Success: r.Chance, Loss: min(1, loss)}}
			r.risks(loss, a.assumed)
			add(r)
		}
		if len(groups) > 0 {
			routes, err := p.pairs(ctx, set, &ad, a, &first, hit, loss, groups)
			if err != nil {
				return TargetResult{}, err
			}
			for _, r := range routes {
				add(r)
			}
		}
	}
	if len(p.pools) > 0 {
		g, root, err := p.graph(ctx, set, &ad)
		if err != nil {
			return TargetResult{}, err
		}
		for _, safe := range []bool{false, true} {
			policy, likely, err := g.optimize(ctx, safe)
			if err != nil {
				return TargetResult{}, err
			}
			if policy == nil {
				if !safe && p.in.BudgetDivine > 0 && len(root.moves) > 0 {
					over = true
					out.Partial = false
					out.Routes = nil
				}
				break
			}
			if out.Partial {
				out.Partial = false
				out.Routes = nil
				over, unknown = false, false
			}
			for _, candidate := range []*craftPolicy{policy, likely} {
				if !slices.ContainsFunc(out.Routes, func(r TargetRoute) bool {
					return samePolicy(r, candidate)
				}) {
					add(g.instructions(candidate))
				}
			}
			if policy.loss == 0 && likely.loss == 0 {
				break
			}
		}
		// An inexpensive route with inferred weights must not displace
		// the best verified plan before the player sees either option.
		if !out.Partial && slices.ContainsFunc(out.Routes, func(r TargetRoute) bool { return r.Estimated }) {
			safe, err := (craftObjective{budget: p.in.BudgetDivine, safe: true, verified: true, priced: true}).pass(ctx, g.order)
			if err != nil {
				return TargetResult{}, err
			}
			if safe != nil && !slices.ContainsFunc(out.Routes, func(r TargetRoute) bool { return samePolicy(r, safe) }) {
				add(g.instructions(safe))
			}
		}
	}
	if set.rules == nil && !out.Partial && len(removeIDs) == 1 && bits.OnesCount(set.want) <= 1 {
		out.Marks = p.targetMarks(&ad, set, removeIDs[0], placed)
		if len(out.Marks) > 0 {
			out.MarkTarget = p.mods[removeIDs[0]].CurrentText
		}
	}
	if set.rules == nil {
		out.Strategies = p.markStrategies(&ad, set)
		out.Recovery = p.recovery(&ad, set)
		if len(removeIDs) == 0 && len(set.keep) > 0 {
			if opt, ok := p.fractureComparison(&ad, set); ok {
				out.Strategies = append(out.Strategies, opt)
			}
		}
	} else if out.Partial {
		out.Routes = nil
		out.Partial = false
	}
	if err := ctx.Err(); err != nil {
		return TargetResult{}, err
	}
	p.quotes = ad.costs
	slices.SortStableFunc(out.Routes, compareTargetRoutes)
	// Retain the single-copy alternative even when eight cheaper but
	// less likely plans come first. Repeat for the protected view.
	var kept []TargetRoute
	protected := 0
	high, highSafe, verified, cheapestVerified := -1, -1, -1, -1
	for i, r := range out.Routes {
		if r.Safe() {
			if cheapestVerified < 0 {
				cheapestVerified = i
			}
			if verified < 0 || r.Chance > out.Routes[verified].Chance {
				verified = i
			}
		}
		if high < 0 || r.Known == out.Routes[high].Known && r.Chance > out.Routes[high].Chance {
			high = i
		}
		if r.Loss == 0 && (highSafe < 0 || r.Known == out.Routes[highSafe].Known && r.Chance > out.Routes[highSafe].Chance) {
			highSafe = i
		}
	}
	for i, r := range out.Routes {
		if i < 8 || r.Loss == 0 && protected < 8 || i == high || i == highSafe || i == verified || i == cheapestVerified {
			kept = append(kept, r)
		}
		if r.Loss == 0 {
			protected++
		}
	}
	out.Routes = kept
	switch {
	case len(out.Routes) == 0 && len(out.Marks) > 0:
		out.Message = "The bench can target the selected modifier directly."
	case len(out.Routes) == 0 && over:
		out.Message = "The available routes exceed your craft budget."
	case len(out.Routes) == 0 && len(set.keep) > 0:
		out.Message = "No complete route found for these locked modifiers in the modeled crafts. Other methods may work."
	case len(out.Routes) == 0:
		out.Message = "No complete route found among the modeled crafts. Other methods may work."
	case out.Partial:
		out.Message = "No complete route found in the modeled crafts. These odds cover a single improvement. Recheck after the roll."
	case !out.Routes[0].Known:
		out.Message = "Missing currency prices. Routes are sorted by success chance."
	case unknown:
		out.Message = "Only fully priced routes are compared on cost."
	}
	return out, nil
}

func samePolicy(r TargetRoute, p *craftPolicy) bool {
	if r.Estimated != p.assumed || r.Known != p.known || r.Loss != p.loss || len(r.Steps) == 0 {
		return false
	}
	depth := r.Depth
	equal := func(a, b float64) bool { return math.Abs(a-b) <= 1e-12*max(a, b) }
	action, _, _ := strings.Cut(r.Steps[0], "\n")
	start, _, _ := strings.Cut(p.move.instruction, "\n")
	return action == start && p.depth == depth && equal(r.Chance, p.chance) && (!p.known || equal(r.Cost, p.cost) && equal(r.MaxCost, p.maxCost))
}

func compareTargetRoutes(a, b TargetRoute) int {
	if a.Known != b.Known {
		if a.Known {
			return -1
		}
		return 1
	}
	if a.Known {
		if d := cmp.Compare(a.Cost/a.Chance, b.Cost/b.Chance); d != 0 {
			return d
		}
	}
	if d := cmp.Compare(b.Chance, a.Chance); d != 0 {
		return d
	}
	if d := cmp.Compare(a.Depth, b.Depth); d != 0 {
		return d
	}
	return slices.Compare(a.Steps, b.Steps)
}

func (r *TargetRoute) risks(loss float64, assumed bool) {
	r.Estimated = assumed
	r.Loss = min(1, loss)
	if loss > 0 {
		r.Notes = append(r.Notes, share(min(1, loss))+" chance of losing a selected modifier you already have.")
	}
	if assumed {
		r.Notes = append(r.Notes, "Some roll weights are estimated.")
	}
	if !r.Known {
		r.Notes = append(r.Notes, "A currency price is missing.")
	}
}

type targetArm struct {
	o      htc.Outcome
	gained uint
}

type targetFollow struct {
	step   htc.Step
	gained uint
}

type targetPair struct {
	instruction          string
	hit, loss, continueP float64
	removed              []int
	assumed              bool
}

func (p *TargetPlanner) pairs(ctx context.Context, set targetSet, ad *advisor, a targetAction, first *variant, direct, loss float64, arms []targetArm) ([]TargetRoute, error) {
	pairs := map[targetFollow]*targetPair{}
	for _, arm := range arms {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		state, err := p.continuation(ctx, a.step, arm.o, bits.OnesCount(set.remove) == 2 && set.want != 0)
		if err != nil {
			return nil, err
		}
		if state == nil {
			continue
		}
		placed := set.placements(state.mods)
		// The added modifier is appended to the item. Its actual tier passed
		// the player's threshold, even if a cached representative tier did not.
		if arm.gained != 0 {
			if len(placed) == 0 || state.mods[len(placed)-1].ModID != arm.o.Added.ModID {
				continue
			}
			placed[len(placed)-1] = arm.gained
		}
		for _, b := range state.actions {
			if !set.safe(state.mods, b) {
				continue
			}
			var hit, risk float64
			for _, o := range b.outcomes {
				mask := set.after(placed, o)
				if mask == set.all && set.fitsAfter(state.mods, o, a.step, b.step) {
					hit += o.P
				}
				if mask&set.held != set.held {
					risk += o.P
				}
			}
			if hit <= 0 {
				continue
			}
			k := targetFollow{b.step, arm.gained}
			if pairs[k] == nil {
				pairs[k] = &targetPair{instruction: b.instruction()}
			}
			pair := pairs[k]
			pair.hit += arm.o.P * hit
			pair.continueP += arm.o.P
			pair.loss += arm.o.P * risk
			pair.assumed = pair.assumed || b.assumed
			if arm.o.Removed >= 0 && !slices.Contains(pair.removed, arm.o.Removed) {
				pair.removed = append(pair.removed, arm.o.Removed)
			}
		}
	}
	// Both orders can work for the same pair of currencies. If the
	// removal condition is identical, the player may continue on either
	// qualifying first hit. Those outcomes are mutually exclusive.
	if bits.OnesCount(set.want) == 2 {
		missing := set.want
		for k, pair := range pairs {
			if bits.OnesCount(k.gained) != 1 {
				continue
			}
			other := pairs[targetFollow{k.step, missing ^ k.gained}]
			if other == nil {
				continue
			}
			slices.Sort(pair.removed)
			slices.Sort(other.removed)
			if !slices.Equal(pair.removed, other.removed) {
				continue
			}
			pairs[targetFollow{k.step, missing}] = &targetPair{
				instruction: pair.instruction, hit: pair.hit + other.hit, loss: pair.loss + other.loss, continueP: pair.continueP + other.continueP,
				removed: pair.removed, assumed: pair.assumed || other.assumed,
			}
		}
	}
	var routes []TargetRoute
	for k, pair := range pairs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		second := variant{step: k.step}
		ad.price(&second)
		pair.continueP = min(1, pair.continueP)
		r := TargetRoute{Supplies: []Supply{supply(a.step), supply(k.step)}, Steps: []string{a.instruction(), pair.instruction}, StepCosts: []float64{first.cost, second.cost}, Cost: first.cost + pair.continueP*second.cost, MaxCost: first.cost + second.cost, Known: first.costKnown && second.costKnown, Chance: min(1, direct+pair.hit)}
		condition := ""
		if pair.continueP < 1-eps {
			var conditions []string
			if bits.OnesCount(k.gained) == 2 {
				conditions = append(conditions, "you hit either new target")
			} else if k.gained != 0 {
				g := set.goals[bits.TrailingZeros(k.gained)]
				label := p.mods[g.ID].Label()
				if g.Tier > 0 {
					label += fmt.Sprintf(" at T%d or better", g.Tier)
				}
				if set.rules != nil && k.gained == set.rules.either {
					label = set.rules.label
				}
				conditions = append(conditions, "you roll "+label)
			}
			if len(pair.removed) > 0 {
				conditions = append(conditions, p.removalCondition(pair.removed))
			}
			condition = "Continue only if " + strings.Join(conditions, " and ")
			r.Steps[1] = condition + ".\n" + pair.instruction
			r.Notes = append(r.Notes, share(pair.continueP)+" chance of reaching step 2.")
		}
		follow := min(1, pair.hit/pair.continueP)
		r.Forecast = []StepForecast{
			{Finish: direct, Success: r.Chance, Loss: min(1, loss), Branches: []RollBranch{{condition, pair.continueP, 2}}},
			{Finish: follow, Success: follow, Loss: min(1, pair.loss/pair.continueP)},
		}
		r.MeanActions = 1 + pair.continueP
		r.risks(loss+pair.loss, a.assumed || pair.assumed)
		routes = append(routes, r)
	}
	return routes, nil
}

func (p *TargetPlanner) removalCondition(removed []int) string {
	var names, kept []string
	var prefix, suffix int
	for i, m := range p.it.Mods {
		text := strings.Join(m.Lines, " / ")
		if slices.Contains(removed, i) {
			names = append(names, text)
			if m.Side == "prefix" {
				prefix++
			} else {
				suffix++
			}
		} else if !m.Fractured {
			kept = append(kept, text)
		}
	}
	switch {
	case prefix == 0 && suffix == len(p.it.Suffixes()):
		return "a suffix is removed"
	case suffix == 0 && prefix == len(p.it.Prefixes()):
		return "a prefix is removed"
	case len(kept) == 0:
		return "a modifier is removed"
	case len(kept) < len(names):
		return "you keep " + strings.Join(kept, " and ")
	case len(names) == 2:
		return "you lose either " + strings.Join(names, " or ")
	default:
		return "you lose " + strings.Join(names, " or ")
	}
}
