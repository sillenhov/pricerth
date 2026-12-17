package craft

import (
	"context"
	"slices"
	"strings"

	"pricerth/internal/htc"
)

// One node per distinct remaining item. Each accepted continuation
// either advances rarity, removes a starting roll, or adds a missing
// goal. The graph is therefore acyclic without a step-count limit.
type craftNode struct {
	moves []*craftMove
}
type craftMove struct {
	need, remove   uint
	setup          map[string][]string
	supply         Supply
	instruction    string
	cost           float64
	known, assumed bool
	hit, loss      float64
	arms           []craftArm
}
type craftArm struct {
	p                    float64
	removed              string
	setupSide, setupName string
	added                uint
	next                 *craftNode
}
type craftGraph struct {
	retry *retrySearch
	p     *TargetPlanner
	s     targetSet
	ad    *advisor
	pools []routePool
	nodes map[string]*craftNode
	order []*craftNode // successors before predecessors
}

func (g *craftGraph) node(it routeItem) *craftNode {
	if g.ad.ctx.Err() != nil {
		return nil
	}
	key := it.key()
	if n := g.nodes[key]; n != nil {
		return n
	}
	n := new(craftNode)
	g.nodes[key] = n
	g.expand(it, n)
	g.order = append(g.order, n)
	return n
}

func (g *craftGraph) expand(it routeItem, n *craftNode) {
	// A removal's denominator always includes every eligible modifier,
	// including those we would rather keep. Hard locks reject the whole
	// action before any of its successful outcomes are considered.
	var removals []removal
	if it.rarity != "normal" {
		removals = g.removals(it)
		for _, rem := range removals {
			if rem.whittle {
				continue
			}
			step := htc.Step{Currency: "annul", Name: "Orb of Annulment"}
			if rem.light {
				step = lightStep
			} else {
				rem.omen(&step, "Annulment")
			}
			g.replace(n, it, nil, rem, step)
		}
	}
	need := it.mask&g.s.want != g.s.want
	if need || it.rarity == "rare" {
		for i := range g.pools {
			pool := &g.pools[i]
			switch pool.step.Currency {
			case "transmute":
				if it.rarity == "normal" {
					g.add(n, it, pool, "", "magic", false)
				}
			case "augment", "regal", "essence":
				if it.rarity != "magic" || pool.fixed && it.crafted >= g.p.it.MaxCrafted {
					continue
				}
				rarity := "rare"
				if pool.step.Currency == "augment" {
					rarity = "magic"
				}
				g.add(n, it, pool, "", rarity, rarity == "rare" && g.p.it.Rarity == "magic")
			case "exalt", "perfect-essence":
				if it.rarity != "rare" {
					continue
				}
				if pool.fixed {
					// Even an unrequested fixed roll can be the cheapest way
					// to get rid of the final unwanted modifier. The replacement
					// must fit after every possible removal and keep all locks.
					if g.retry == nil && need && pool.groups[0].goal&g.s.want == 0 {
						continue
					}
					if it.crafted >= g.p.it.MaxCrafted || it.excludes(pool.groups[0].mod) {
						continue
					}
					if len(it.mods) == 0 {
						g.add(n, it, pool, "", "rare", false)
						continue
					}
				} else if need {
					g.add(n, it, pool, "", "rare", false)
					if it.prefix < g.p.it.MaxPrefixes && it.suffix < g.p.it.MaxSuffixes {
						g.add(n, it, pool, "prefix", "rare", false)
						g.add(n, it, pool, "suffix", "rare", false)
					}
				}
				for _, rem := range removals {
					if rem.light || rem.whittle && pool.fixed {
						continue
					}
					step := pool.step
					if pool.fixed {
						rem.omen(&step, "Crystallisation")
					} else {
						step.Currency = "chaos"
						step.Name = strings.Replace(step.Name, "Exalted Orb", "Chaos Orb", 1)
						if rem.whittle {
							step.Omen = omenWhittling
							step.OmenName = "Omen of Whittling"
						} else {
							rem.omen(&step, "Erasure")
						}
					}
					g.replace(n, it, pool, rem, step)
				}
			}
		}
	}
	// A Normal base may need a temporary roll before it can take a
	// specific essence. Likewise some targets only become available on
	// a Rare. A temporary roll cannot cause a cycle as rarity increases.
	if g.retry == nil && len(n.moves) == 0 && need && g.p.it.Rarity == "normal" {
		for i := range g.pools {
			pool := &g.pools[i]
			if it.rarity == "normal" && pool.step.Currency == "transmute" {
				g.add(n, it, pool, "", "magic", true)
			}
			if it.rarity == "magic" && pool.step.Currency == "regal" {
				g.add(n, it, pool, "", "rare", true)
			}
		}
	}
}

func (g *craftGraph) record(n *craftNode, m *craftMove, step htc.Step) {
	if m.hit <= 0 && len(m.arms) == 0 || g.ad.ctx.Err() != nil {
		return
	}
	v := variant{step: step}
	g.ad.price(&v)
	m.known, m.cost = v.costKnown, v.cost
	n.moves = append(n.moves, m)
}

func (g *craftGraph) follow(m *craftMove, it routeItem, prob float64, removed string, added uint) {
	if prob <= 0 {
		return
	}
	if g.s.finished(it) {
		m.hit += prob
		return
	}
	child := g.node(it)
	if child != nil && len(child.moves) > 0 {
		m.arms = append(m.arms, craftArm{p: prob, next: child, removed: removed, added: added})
	}
}

func (g *craftGraph) add(n *craftNode, it routeItem, pool *routePool, side, rarity string, allowSetup bool) {
	if g.retry != nil {
		step := pool.step
		removal{side: side}.omen(&step, "Exaltation")
		g.retry.generate(it, pool, step, side, rarity, nil, false)
		return
	}
	var setup *targetSet
	if allowSetup {
		setup = &g.s
	}
	hits, _ := g.p.draw(it, pool, side, g.s.want&^it.mask, g.s.remove, setup, g.s.rules)
	if len(hits) == 0 {
		return
	}
	step := pool.step
	removal{side: side}.omen(&step, "Exaltation")
	m := &craftMove{supply: supply(step), need: g.s.want &^ it.mask, instruction: targetStepName(step), assumed: pool.assumed}
	if pool.fixed {
		m.instruction = pool.instruction
	}
	for _, h := range hits {
		mod := h.group.mod
		if h.setup {
			mod.Header = -1
			label := g.p.mods[targetID(mod.Side, mod.Text)].Label()
			mod.Lines = []string{label}
			if pool.fixed {
				after := g.s.item(rarity, append(slices.Clone(it.mods), mod))
				g.follow(m, after, h.p, "", 0)
				continue
			}
			if g.p.it.Rarity == "magic" {
				mod.Lines = []string{"the extra " + mod.Side + " from the Regal"}
			}
			if m.setup == nil {
				m.setup = map[string][]string{}
			}
			m.setup[mod.Side] = append(m.setup[mod.Side], label)
			after := g.s.item(rarity, append(slices.Clone(it.mods), mod))
			child := g.node(after)
			if child != nil && len(child.moves) > 0 {
				m.arms = append(m.arms, craftArm{p: h.p, next: child, setupSide: mod.Side, setupName: label})
			}
			continue
		}
		after := g.s.item(rarity, append(slices.Clone(it.mods), mod))
		g.follow(m, after, h.p, "", h.group.goal)
	}
	g.record(n, m, step)
}

type removal struct {
	side           string
	whittle, light bool
	indices        []int
}

func (r removal) omen(step *htc.Step, kind string) {
	if r.side == "" {
		return
	}
	dir := "Sinistral"
	if r.side == "suffix" {
		dir = "Dextral"
	}
	step.OmenName = "Omen of " + dir + " " + kind
	step.Omen = strings.ReplaceAll(step.OmenName, " ", "")
}

func (g *craftGraph) removals(it routeItem) []removal {
	var out []removal
	for _, side := range []string{"", "prefix", "suffix"} {
		rem := removal{side: side}
		for i, m := range it.mods {
			if m.Fractured || side != "" && m.Side != side {
				continue
			}
			if g.s.keep[targetID(m.Side, m.Text)] {
				rem.indices = nil
				break
			}
			rem.indices = append(rem.indices, i)
		}
		if len(rem.indices) > 0 {
			out = append(out, rem)
		}
	}
	// Each newly rolled band stores its lowest possible modifier level.
	// Whittling can therefore single out an original only when it remains
	// uniquely lowest even against the bottom of every accepted band.
	if it.rarity == "rare" {
		if _, ok := whittling(it.mods); ok {
			idx := 0
			for i, m := range it.mods {
				if m.ItemLevel < it.mods[idx].ItemLevel {
					idx = i
				}
			}
			m := it.mods[idx]
			if m.Header > 0 && !g.s.keep[targetID(m.Side, m.Text)] {
				out = append(out, removal{whittle: true, indices: []int{idx}})
			}
		}
		if i := factsOf(&htc.Item{Mods: it.mods}).desecratedIdx; i >= 0 {
			m := it.mods[i]
			if !m.Fractured && !g.s.keep[targetID(m.Side, m.Text)] {
				out = append(out, removal{light: true, indices: []int{i}})
			}
		}
	}
	return out
}

func (g *craftGraph) replace(n *craftNode, it routeItem, pool *routePool, rem removal, step htc.Step) {
	if g.retry != nil {
		g.retry.generate(it, pool, step, "", it.rarity, rem.indices, false)
		return
	}
	m := &craftMove{supply: supply(step), need: g.s.want &^ it.mask, remove: g.s.remove &^ it.mask, instruction: targetStepName(step)}
	if pool != nil {
		m.assumed = pool.assumed
		if pool.fixed {
			m.instruction += strings.TrimPrefix(pool.instruction, pool.step.Name)
		}
	}
	prob := 1 / float64(len(rem.indices))
	for _, idx := range rem.indices {
		lost := it.mods[idx]
		after := g.s.item(it.rarity, slices.Delete(slices.Clone(it.mods), idx, idx+1))
		label := strings.Join(lost.Lines, " / ")
		// A fixed roll that cannot fit on even one possible removal gives
		// an incomplete outcome table. Never renormalize away that branch.
		if pool != nil && pool.fixed {
			side := pool.groups[0].mod.Side
			if side == "prefix" && after.prefix >= g.p.it.MaxPrefixes || side == "suffix" && after.suffix >= g.p.it.MaxSuffixes {
				return
			}
		}
		if after.mask&g.s.held != g.s.held {
			m.loss += prob
			continue
		}
		// A newly acquired target lost on a later step is a failed attempt.
		if lost.Header == 0 {
			continue
		}
		if pool == nil {
			g.follow(m, after, prob, label, 0)
			continue
		}
		hits, avoid := g.p.draw(after, pool, "", g.s.want&^after.mask, g.s.remove, nil, g.s.rules)
		if avoid < 0 {
			return
		}
		if after.mask == g.s.all {
			m.hit += prob * avoid
			continue
		}
		for _, h := range hits {
			result := g.s.item(after.rarity, append(slices.Clone(after.mods), h.group.mod))
			g.follow(m, result, prob*h.p, label, h.group.goal)
		}
	}
	g.record(n, m, step)
}

func (p *TargetPlanner) graph(ctx context.Context, s targetSet, ad *advisor) (*craftGraph, *craftNode, error) {
	g := &craftGraph{p: p, s: s, ad: ad, nodes: map[string]*craftNode{}}
	for _, a := range p.pools {
		t := s.compile(a)
		if t.fixed && len(t.groups) != 1 {
			continue
		}
		g.pools = append(g.pools, t)
	}
	root := g.node(s.item(p.it.Rarity, p.it.Mods))
	return g, root, ctx.Err()
}
