package craft

import (
	"cmp"
	"context"
	"errors"
	"math"
	"math/bits"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/htc"
)

// RetryPlan compares policies for this copy only. A branch without a
// continuation consumes its cost and contributes no further success mass.
type RecoveryPoint struct {
	Actions                  int
	First                    string
	Chance, Average, Reserve float64
}
type RetryPlan struct {
	Resumed          int
	Progress         []RecoveryPoint
	Alternatives     []Strategy
	Steps, States    int
	Budget           float64
	Limited, Rounded bool
	Ordinary, Bench  *RetryOption
	Message          string
}
type RecoveryCase struct {
	Roll, Next                         string
	Probability, Cost, Chance, Reserve float64
}
type RetryOption struct {
	Cases                                           []RecoveryCase
	Action                                          string
	Cost, Chance, Average, Reserve, Immediate, Stop float64
	Follow                                          []RetryFollow
	Trials                                          *TrialResult // optional, crafting spend on this copy
}
type RetryFollow struct {
	Example, Action string
	Chance, Cost    float64
}

type retrySearch struct {
	journal                  *SearchJournal
	g                        *craftGraph
	states                   []retryNode
	index                    map[string]int
	now, steps, cells, edges int
	budget                   float64
	limited, rounded         bool
	trace, ignorePrices      bool
}
type retryNode struct {
	it              routeItem
	depth, priority int
	done            bool
	moves           []retryMove
}
type retryMove struct {
	name      string
	cost, hit float64
	units     int
	bench     bool
	edges     []retryEdge
}
type retryEdge struct {
	id    int
	p     float64
	label string
}

// Explore evaluates bounded same-copy recovery, including returning to
// an earlier item. Each pass consumes one action. No cyclic probability
// is counted without also charging for the action that produced it.
func (p *TargetPlanner) Explore(ctx context.Context, goals GoalSet, budget float64, steps int) (RetryPlan, error) {
	return p.explore(ctx, goals, budget, steps, retryMode{})
}

type retryMode struct {
	journal                         *SearchJournal
	trace, fractional, ignorePrices bool
}

func (p *TargetPlanner) explore(ctx context.Context, goals GoalSet, budget float64, steps int, mode retryMode) (RetryPlan, error) {
	var out RetryPlan
	if !finite(budget) || budget < 0 || steps < 1 || steps > 96 {
		return out, errors.New("use a nonnegative budget and 1 to 96 actions")
	}
	if len(goals.Rules.Any) > 8 || len(goals.Rules.Avoid) > 12 {
		return out, errors.New("too many alternatives or exclusions")
	}
	for id, roll := range goals.LockedRolls {
		if roll != "" && (!slices.Contains(goals.Keep, id) || p.mods[id].CurrentText != roll) {
			return out, errors.New("a locked roll changed")
		}
	}
	s, _, _, msg := p.requirements(goals)
	if msg != "" {
		return out, errors.New(msg)
	}
	if b := p.in.BudgetDivine; b > 0 && (budget == 0 || b < budget) {
		budget = b
	}
	if mode.ignorePrices {
		// Feasibility previews have no budget and never enter spending trials.
		budget = 0
	}
	out.Budget, out.Steps = budget, steps
	if mode.fractional && s.rules != nil {
		s.rules.fractional = true
	}
	start := s.item(p.it.Rarity, p.it.Mods)
	if s.finished(start) {
		out.Message = "All required goals are met."
		return out, nil
	}
	select {
	case <-ctx.Done():
		return out, ctx.Err()
	case p.lock <- struct{}{}:
	}
	defer func() { <-p.lock }()
	ad := &advisor{ctx: ctx, in: Inputs{CurrencyCost: p.in.CurrencyCost}, costs: p.quotes}
	g := &craftGraph{p: p, s: s, ad: ad}
	search := &retrySearch{g: g, index: make(map[string]int), steps: steps, budget: budget, trace: mode.trace, journal: mode.journal, ignorePrices: mode.ignorePrices}
	g.retry = search
	if budget > 0 {
		search.cells = 60
	}
	for _, a := range p.pools {
		if a.assumed {
			continue
		}
		pool := s.compile(a)
		if len(pool.groups) > 0 && (!pool.fixed || len(pool.groups) == 1) {
			g.pools = append(g.pools, pool)
		}
	}
	search.state(start, 0)
	stateLimit, edgeLimit := 400, 90000
	if steps > 24 {
		stateLimit, edgeLimit = 640, 130000
	}
	if steps > 48 {
		stateLimit, edgeLimit = 880, 175000
	}
	for out.States < stateLimit && search.edges < edgeLimit {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		i := -1
		for j := range search.states {
			n := &search.states[j]
			if !n.done && n.depth < steps && (i < 0 || n.priority < search.states[i].priority) {
				i = j
			}
		}
		if i < 0 {
			break
		}
		search.now = i
		search.states[i].done = true
		g.expand(search.states[i].it, nil)
		if i == 0 && !mode.ignorePrices {
			search.bench(start)
		}
		out.States++
	}
	for _, n := range search.states {
		if !n.done && n.depth < steps {
			search.limited = true
			break
		}
	}
	search.budgetGrid()
	if err := search.evaluate(ctx, &out); err != nil {
		return RetryPlan{}, err
	}
	out.Limited, out.Rounded = search.limited, search.rounded
	if out.Ordinary == nil {
		out.Message = "No priced ordinary completion found within these limits."
	}
	return out, nil
}

// Preserve the identity of a missed tier and the permanent nature of a
// bench roll, even when both belong to the same modifier family as a hit.
func (r *retrySearch) state(it routeItem, depth int) int {
	var temp int
	var fractured string
	for _, m := range it.mods {
		if m.Header < 0 && !m.Fractured {
			temp++
		}
		if m.Fractured && m.Header <= 0 {
			fractured = m.ModID
		}
	}
	if temp > 3 || temp > 2 && r.steps <= 48 || temp > 1 && r.steps <= 24 {
		r.limited = true
		return -1
	}
	key := it.key() + "/" + strconv.FormatUint(uint64(it.mask), 16) + "/" + fractured
	if i, ok := r.index[key]; ok {
		if depth < r.states[i].depth {
			r.states[i].depth = depth
		}
		return i
	}
	if len(r.states) >= 2400 && (r.steps <= 24 || len(r.states) >= 4800) {
		r.limited = true
		return -1
	}
	id := len(r.states)
	r.index[key] = id
	score := 4*bits.OnesCount(r.g.s.all^it.mask) + temp*6 + depth
	if temp == 2 {
		score += 18
	}
	r.states = append(r.states, retryNode{it: it, depth: depth, priority: score})
	return id
}

func (r *retrySearch) bench(it routeItem) {
	p := r.g.p
	if it.rarity != "rare" || p.in.Item == nil || r.g.s.remove == 0 {
		return
	}
	start := p.State()
	if start.Fractured() || len(start.Pending) > 0 {
		return
	}
	mats, _, _ := slotGrades(markSlot(start.Item), start.Item.ItemLevel)
	for idx, m := range it.mods {
		id := targetID(m.Side, m.Text)
		if r.g.s.masks[id]&r.g.s.remove == 0 || r.g.s.keep[id] {
			continue
		}
		for _, mat := range mats {
			if _, err := start.Mark(m.Header, mat.Name, nil); err != nil {
				continue
			}
			for _, a := range p.pools {
				if a.step.Currency != "exalt" || a.step.Strength != "" || a.step.Omen != "" {
					continue
				}
				b := targetAction{}
				for _, o := range a.outcomes {
					if o.Added != nil && o.Added.ItemLevel >= mat.Floor {
						b.outcomes = append(b.outcomes, o)
					}
				}
				pool := r.g.s.compile(b)
				r.generate(it, &pool, htc.Step{Name: mat.Name}, m.Side, it.rarity, []int{idx}, true)
				break
			}
		}
	}
}

func (r *retrySearch) generate(it routeItem, pool *routePool, step htc.Step, side, rarity string, indices []int, bench bool) {
	g := r.g
	if g.ad.ctx.Err() != nil {
		return
	}
	name := targetStepName(step)
	if r.now == 0 && !bench {
		// The actual first step must also be present in the engine's catalogue.
		found := false
		for _, a := range g.p.choices {
			if !a.assumed && targetStepName(a.step) == name && g.s.safe(it.mods, a) {
				found = true
				break
			}
		}
		if !found {
			return
		}
	}
	v := variant{step: step}
	if !r.ignorePrices {
		g.ad.price(&v)
		if !v.costKnown || v.cost <= 0 || !finite(v.cost) || r.budget > 0 && v.cost > r.budget+eps {
			return
		}
	}
	m := retryMove{name: name, cost: v.cost, bench: bench}
	if pool != nil && pool.fixed {
		m.name += strings.TrimPrefix(pool.instruction, pool.step.Name)
	}
	if len(indices) == 0 {
		indices = []int{-1}
	}
	for _, idx := range indices {
		a := it
		lost := ""
		if idx >= 0 {
			old := it.mods[idx]
			id := targetID(old.Side, old.Text)
			if g.s.keep[id] || old.Fractured {
				return
			}
			a = g.s.item(it.rarity, slices.Delete(slices.Clone(it.mods), idx, idx+1))
			if a.mask&g.s.held != g.s.held {
				return
			}
			if r.now == 0 {
				lost = "Lose " + g.p.mods[id].CurrentText
				if bench {
					m.name = step.Name + " on " + g.p.mods[id].CurrentText + ", then reforge"
				}
			}
		}
		prob := 1 / float64(len(indices))
		if pool == nil {
			r.link(&m, a, prob, lost)
			continue
		}
		pre, suf := g.p.Limits()
		if rarity == "magic" {
			pre, suf = 1, 1
		}
		eligible := func(mod htc.Placed) bool {
			return (side == "" || mod.Side == side) && (mod.Side != "prefix" || a.prefix < pre) && (mod.Side != "suffix" || a.suffix < suf) && !a.excludes(mod)
		}
		mass := 0.0
		for j := range pool.groups {
			b := &pool.groups[j]
			if eligible(b.mod) {
				mass += b.mass
			}
		}
		if mass <= 0 {
			return
		}
		for j := range pool.groups {
			b := &pool.groups[j]
			if !eligible(b.mod) {
				continue
			}
			for _, passed := range []bool{true, false} {
				w := b.hit
				mod := b.mod
				mod.Fractured = bench
				if !passed {
					w = b.mass - b.hit
					// The failed band must never satisfy a tier or numeric floor.
					mod.Tier, mod.ItemLevel, mod.Ranges = 0, 0, nil
				}
				if w <= 0 {
					continue
				}
				if !passed || b.goal&g.s.want == 0 {
					mod.Header = -1
				}
				label := ""
				if r.now == 0 {
					label = g.p.mods[targetID(mod.Side, mod.Text)].Label()
					if !passed && g.s.masks[targetID(mod.Side, mod.Text)]&g.s.want != 0 {
						label += " below target"
					} else if passed && b.goal&g.s.want != 0 {
						label += " at target"
					}
					if lost != "" {
						label = lost + " · " + label
					}
				}
				after := g.s.item(rarity, append(slices.Clone(a.mods), mod))
				r.link(&m, after, prob*w/mass, label)
			}
		}
	}
	if m.hit > 0 || len(m.edges) > 0 {
		r.states[r.now].moves = append(r.states[r.now].moves, m)
	}
}

func (r *retrySearch) link(m *retryMove, it routeItem, p float64, label string) {
	if r.g.s.finished(it) {
		m.hit += p
		return
	}
	depth := r.states[r.now].depth + 1
	if depth >= r.steps {
		return
	}
	if i := r.state(it, depth); i >= 0 {
		m.edges = append(m.edges, retryEdge{id: i, p: p, label: label})
		r.edges++
	}
}

type retryValue struct {
	move              *retryMove
	chance, mean, max float64
}

// Two layers suffice even for loops. An option with no successful
// continuation is the stop action, with zero additional expense.
func (r *retrySearch) evaluate(ctx context.Context, out *RetryPlan) error {
	stride := r.cells + 1
	prev := make([]retryValue, len(r.states)*stride)
	next := make([]retryValue, len(prev))
	var ordinary, bench retryValue
	var replay retryTrace
	var graph [32]byte
	if r.journal != nil {
		graph = r.fingerprint()
		replay = r.unpack(r.journal.Saved, graph, prev, next, out)
		out.Resumed = len(replay)
	}
	for turn := len(replay) + 1; turn <= r.steps; turn++ {
		clear(next)
		for i, node := range r.states {
			if err := ctx.Err(); err != nil {
				if r.journal != nil && r.journal.Save != nil && len(replay) > out.Resumed {
					if saveErr := r.journal.Save(r.pack(replay, graph)); saveErr != nil {
						return saveErr
					}
				}
				return err
			}
			if !node.done || turn == r.steps && i != 0 {
				continue
			}
			for j := range node.moves {
				m := &node.moves[j]
				if m.bench && turn != r.steps {
					continue
				}
				for b := m.units; b <= r.cells; b++ {
					if turn == r.steps && b != r.cells {
						continue
					}
					v := r.scoreMove(m, b, prev)
					if v.chance <= 0 || r.budget > 0 && v.max > r.budget+eps {
						continue
					}
					best := &next[i*stride+b]
					if m.bench {
						best = &bench
					}
					tie := math.Abs(v.chance-best.chance) <= 1e-12*max(v.chance, best.chance)
					if !tie && v.chance > best.chance || tie && v.mean < best.mean {
						*best = v
					}
				}
			}
		}
		out.recordDepth(turn, next[r.cells])
		if turn < r.steps {
			if r.trace {
				replay.remember(r, next)
				if r.journal != nil && r.journal.OnLayer != nil {
					r.journal.OnLayer(turn)
				}
			}
			prev, next = next, prev
		}
	}
	ordinary = next[r.cells]
	option := func(v retryValue) *RetryOption {
		if v.move == nil {
			return nil
		}
		m := v.move
		a := &RetryOption{Action: m.name, Cost: m.cost, Chance: v.chance, Average: v.mean, Reserve: v.max, Immediate: min(m.hit, 1)}
		more := 0.0
		for _, e := range m.edges {
			c := prev[e.id*stride+r.cells-m.units]
			if c.move == nil {
				continue
			}
			if r.trace && e.label != "" {
				a.Cases = append(a.Cases, RecoveryCase{e.label, c.move.name, e.p, c.move.cost, c.chance, c.max})
			}
			more += e.p
			j := slices.IndexFunc(a.Follow, func(x RetryFollow) bool { return x.Action == c.move.name })
			if j < 0 {
				j = len(a.Follow)
				a.Follow = append(a.Follow, RetryFollow{Action: c.move.name, Example: e.label, Cost: c.move.cost})
			}
			a.Follow[j].Chance += e.p
		}
		a.Stop = max(0, 1-a.Immediate-more)
		slices.SortStableFunc(a.Cases, func(x, y RecoveryCase) int { return cmp.Compare(y.Probability, x.Probability) })
		slices.SortStableFunc(a.Follow, func(x, y RetryFollow) int { return cmp.Compare(y.Chance, x.Chance) })
		return a
	}
	out.Ordinary, out.Bench = option(ordinary), option(bench)
	if r.trace {
		if err := replay.sample(ctx, r, ordinary.move, out.Ordinary); err != nil {
			return err
		}
		return replay.sample(ctx, r, bench.move, out.Bench)
	}
	return nil
}

// When prices share a small exact grid (e.g. seven half-divine attempts),
// rounding each step on a fixed grid can lose a whole affordable attempt.
// Choose the smallest exact subdivision, or a conservative bounded grid.
// Evaluate still verifies the actual maximum spend on every branch.
func (r *retrySearch) budgetGrid() {
	if r.budget <= 0 {
		return
	}
	prices := map[float64]bool{}
	for _, node := range r.states {
		for _, m := range node.moves {
			prices[m.cost] = true
		}
	}
	limit := 60
	if r.steps > 24 {
		limit = 120
	}
	r.cells = limit
	for cells := 1; cells <= limit; cells++ {
		exact := true
		for cost := range prices {
			n := float64(cells) * cost / r.budget
			if n < .5 || math.Abs(n-math.Round(n)) > 1e-10 {
				exact = false
				break
			}
		}
		if exact {
			r.cells = cells
			break
		}
	}
	for i := range r.states {
		for j := range r.states[i].moves {
			m := &r.states[i].moves[j]
			n := float64(r.cells) * m.cost / r.budget
			m.units = max(1, int(math.Ceil(n-1e-10)))
			if math.Abs(n-float64(m.units)) > 1e-9 {
				r.rounded = true
			}
		}
	}
}
