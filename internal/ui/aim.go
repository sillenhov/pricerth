package ui

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"pricerth/internal/character"
	"pricerth/internal/craft"
	"slices"
	"strings"
)

type aimView struct {
	transfer                  int
	build, include, efficient bool
	budget, editing, value    string
	mode                      character.GoalMode
	goals                     character.BuildGoals
	result                    *aimReport
}
type aimReport struct {
	paths aimPaths
	scanReport
	key                       [32]byte
	build                     bool
	checked, skipped, actions int
	picks                     []character.Loadout
	rolls                     map[int]aimRoll
	note                      string
}
type aimRoll struct {
	candidate
	probability float64
	action      craft.CraftAction
	index       int
}

func (vm *viewModel) aimKey() [32]byte {
	v, h := &vm.desk.aim, vm.characterView()
	var sim any
	if c := vm.desk.deals.scenario; c != nil {
		sim = []any{c.item, c.cost}
	}
	blob, _ := json.Marshal([]any{h.profile, h.held, h.limits.minimum, h.scenarioKey(), v.build, v.include, v.goals, v.budget, vm.target.goalsCopy(), vm.currentRoute(), vm.sessions.current, sim})
	return sha256.Sum256(blob)
}
func (vm *viewModel) aimInput() (*aimReport, character.BuildGoals, error) {
	v, h := &vm.desk.aim, vm.characterView()
	budget, err := readAmount(v.budget)
	if v.budget == "" {
		budget = 0
		err = nil
	}
	if err != nil {
		return nil, nil, err
	}
	goals := maps.Clone(v.goals)
	if v.build {
		if h.imported == "" || !character.EngineAvailable() {
			return nil, nil, fmt.Errorf("Import a local build and set up PoB2 first. Equipment mode works without it.")
		}
	} else {
		goals = character.BuildGoals{}
		for label, x := range h.profile.Goals {
			if x > 0 {
				goals[label] = character.BuildGoal{Value: x}
			}
		}
	}
	if len(goals) == 0 {
		return nil, nil, fmt.Errorf("Set at least one goal first.")
	}
	r := &aimReport{build: v.build, key: vm.aimKey(), rolls: map[int]aimRoll{}}
	r.profile, r.held, r.source, r.budget = h.profile.Clone(), maps.Clone(h.held), vm.candidateSource(), budget
	if r.source == nil || r.source.Item == nil {
		return nil, nil, fmt.Errorf("Check an item first.")
	}
	r.entries = vm.candidates()
	if c := vm.desk.deals.scenario; c != nil && c.item != nil {
		r.paths.samples = append(r.paths.samples, aimSample{kind: "Sandbox", item: *c})
	}
	return r, goals, nil
}
func aimProxy(g character.BuildGoals, build bool) character.BuildGoals {
	if !build {
		return g
	}
	out := character.BuildGoals{}
	for k, v := range g {
		for _, s := range character.Stats {
			if strings.EqualFold(s, k) || k == "Evasion" && s == "Evasion Rating" {
				out[s] = v
			}
		}
	}
	return out
}
func (r *aimReport) craftOptions(ctx context.Context, p *craft.TargetPlanner, keep []string, goals character.BuildGoals, cap float64) error {
	actions, err := p.Actions(ctx, keep)
	if err != nil {
		return err
	}
	vm := &viewModel{item: r.source.Item}
	type choice struct {
		roll aimRoll
		gain float64
	}
	var options []choice
	proxy := aimProxy(goals, r.build)
	// Never add a proxy for a blocked action, a chosen offer or a permanent
	// change. Each candidate describes one mutually exclusive tier outcome.
	labels := slices.Sorted(maps.Keys(proxy))
	for _, a := range actions {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !a.Known || a.Cost <= 0 || !finite(a.Cost) || cap > 0 && a.Cost > cap+1e-9 || a.Evidence != "Verified" || a.Offers != 1 {
			continue
		}
		switch a.Step.Currency {
		case "exalt", "augment", "regal", "transmute", "essence":
		default:
			continue
		}
		var best []choice
		for i, o := range a.Outcomes {
			if i%64 == 0 && ctx.Err() != nil {
				return ctx.Err()
			}
			if o.Added == nil || o.Removed >= 0 || !(o.P > 0 && o.P <= 1) {
				continue
			}
			it, e := p.Preview(a, i)
			if e != nil {
				continue
			}
			c, e := vm.scenarioCandidate(simulationFrame{state: craft.CraftState{Item: it}, depth: 1, paid: a.Cost})
			if e != nil || r.build && swapText(c) == "" {
				continue
			}
			action, _, _ := strings.Cut(a.Name, "\n")
			c.name = "Craft · " + action
			g := character.Equipped(c.item)
			score := 0.
			for _, slot := range character.Slots(c.item.Class) {
				if r.held[slot] {
					continue
				}
				base := r.profile.Items[slot].Stats
				delta := 0.
				for _, label := range labels {
					target := proxy[label]
					delta += (g.Stats[label] - base[label]) / max(1, target.Value)
				}
				score = max(score, delta)
			}
			if len(proxy) == 0 {
				score = 1
			}
			best = append(best, choice{aimRoll{c, o.P, a, i}, score * o.P})
		}
		slices.SortStableFunc(best, func(a, b choice) int { return cmp.Compare(b.gain, a.gain) })
		if len(best) > 0 {
			r.actions++
		}
		options = append(options, best[:min(2, len(best))]...)
	}
	slices.SortStableFunc(options, func(a, b choice) int { return cmp.Compare(b.gain/b.roll.cost, a.gain/a.roll.cost) })
	if len(options) > 18 {
		r.limited = true
	}
	for _, opt := range options[:min(18, len(options))] {
		r.rolls[len(r.entries)] = opt.roll
		r.entries = append(r.entries, opt.roll.candidate)
	}
	return nil
}
func (r *aimReport) solve(ctx context.Context, goals character.BuildGoals, builds []string, limits buildLimits, calc func(context.Context, string, []character.Replacement) (character.Performance, error)) error {
	if err := r.checkSamples(ctx, goals, builds, limits, calc); err != nil {
		return err
	}
	var opts []character.AimOption
	for i, c := range r.entries {
		if r.build && swapText(c) == "" {
			r.skipped++
			continue
		}
		o := gearFor(c, r.source.Item.Class)
		o.Key = i
		if len(o.Slots) == 0 || r.budget > 0 && o.Cost > r.budget+1e-9 {
			continue
		}
		prob := r.rolls[i].probability
		if r.paths.path != nil && r.paths.index == i {
			prob = r.paths.path.Probability
		}
		opts = append(opts, character.AimOption{Option: o, Craft: c.crafted, Chance: prob})
	}
	out, e := r.profile.Aim(ctx, opts, aimProxy(goals, r.build), r.held, r.budget, r.build)
	if e != nil {
		return e
	}
	r.evaluated, r.limited = out.Evaluated, r.limited || out.Limited
	if path := r.paths.path; path != nil {
		for i, x := range out.Picks {
			if slices.ContainsFunc(x.Swaps, func(s character.Swap) bool { return s.Key == r.paths.index }) {
				out.Picks[i].ExpectedSpend = path.Mean + path.Probability*max(0, x.Cost-r.paths.reserve)
			}
		}
		if !r.build {
			slices.SortStableFunc(out.Picks, character.RankLoadouts)
		}
	}
	if !r.build {
		r.picks = out.Picks
		return nil
	}
	if len(builds) == 0 {
		return fmt.Errorf("Missing build.")
	}
	const limit = 18
	r.limited = r.limited || len(out.Picks) > limit
next:
	for _, x := range out.Picks[:min(limit, len(out.Picks))] {
		items := r.replacements(character.Upgrade{Swaps: x.Swaps})
		if len(items) == 0 {
			r.skipped++
			continue
		}
		r.checked++
		for j, build := range builds {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			perf, e := calc(ctx, build, items)
			if e != nil || perf.Partial || len(limits.problems(perf)) != 0 {
				r.skipped++
				if e != nil && r.note == "" {
					r.note = e.Error()
				}
				continue next
			}
			m, ok := goals.Measure(perf)
			if !ok || m.Gain <= 0 {
				r.skipped++
				continue next
			}
			if j == 0 || m.Gain < x.Gain {
				x.Progress = m
			}
		}
		r.picks = append(r.picks, x)
	}
	slices.SortStableFunc(r.picks, character.RankLoadouts)
	return ctx.Err()
}
func (vm *viewModel) runAim() {
	v, h := &vm.desk.aim, vm.characterView()
	v.result = nil
	v.transfer = 0
	r, goals, e := vm.aimInput()
	if e != nil {
		vm.desk.problem = e.Error()
		vm.redraw()
		return
	}
	var p *craft.TargetPlanner
	keep := slices.Clone(vm.target.keep)
	cap := r.budget
	if v.include {
		if !vm.canSpend() || vm.desk.items.preview {
			vm.desk.problem = "Review the live item and project before comparing crafts."
			vm.redraw()
			return
		}
		p = vm.plannerForItem()
		if p == nil {
			vm.desk.problem = "Open Plan on a craftable item and wait for the modifiers."
			vm.redraw()
			return
		}
		if s := vm.sessions.current; s != nil && s.Budget > 0 {
			paid, known := s.Spent()
			if !known || paid >= s.Budget {
				vm.desk.problem = "Check confirmed costs and remaining project budget."
				vm.redraw()
				return
			}
			if cap == 0 || s.Budget-paid < cap {
				cap = s.Budget - paid
			}
		}
	}
	builds := []string{h.imported}
	if h.alternate != "" {
		builds = append(builds, h.alternate)
	}
	limits := buildLimits{minimum: maps.Clone(h.limits.minimum)}
	route, plan := vm.currentRoute(), vm.target.goalsCopy()
	if vm.target.result.Partial {
		route = nil
	}
	vm.startJob("Comparing upgrades within budget…", true, func(ctx context.Context) (func(), error) {
		if p != nil {
			if route != nil && len(route.Steps) > 1 {
				if err := r.addRoute(ctx, p, plan, *route, cap); err != nil {
					return nil, err
				}
			}
			if err := r.craftOptions(ctx, p, keep, goals, cap); err != nil {
				return nil, err
			}
		}
		if err := r.solve(ctx, goals, builds, limits, character.CalculateLoadout); err != nil {
			return nil, err
		}
		return func() {
			if r.key == vm.aimKey() && r.source == vm.candidateSource() {
				v.result = r
			}
		}, ctx.Err()
	})
}
func (vm *viewModel) aimPreview(o aimRoll) {
	vm.changePage("Sandbox")
	s := &vm.desk.sim
	if len(s.frames) == 0 {
		vm.startSimulation()
	} else if slices.Equal(s.locks, vm.target.keep) {
		s.jump(0)
	} else {
		vm.desk.problem = "Your sandbox uses different Keep rolls. Review the locks and restart the sandbox before previewing."
		vm.redraw()
		return
	}
	if len(s.frames) > 0 {
		vm.simulate(o.action, o.index)
	}
}
