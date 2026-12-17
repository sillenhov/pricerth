package ui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

type simulationFrame struct {
	impact           *scenarioReport
	state            craft.CraftState
	planner          *craft.TargetPlanner
	parent, depth    int
	action, note     string
	paid, price, low float64
	unknown          int
	next             craft.TargetResult
}
type sandboxView struct {
	frames              []simulationFrame
	current             int
	locks               []string
	actions             []craft.CraftAction
	selected            *craft.CraftAction
	query, search, seed string
	offset              int
	tree                bool
}

func (s *sandboxView) jump(index int) {
	s.current = index
	s.actions = nil
	s.selected = nil
	s.query, s.search = "", ""
	s.offset = 0
}
func (s *sandboxView) add(f simulationFrame) {
	s.frames = append(s.frames, f)
	s.jump(len(s.frames) - 1)
}
func (s *sandboxView) children(index int) []int {
	var list []int
	for i, f := range s.frames {
		if f.parent == index {
			list = append(list, i)
		}
	}
	return list
}
func (vm *viewModel) startSimulation() {
	p := vm.plannerForItem()
	if p == nil {
		return
	}
	s := &vm.desk.sim
	*s = sandboxView{seed: "1", locks: slices.Clone(vm.target.keep)}
	s.add(simulationFrame{planner: p, state: p.State(), parent: -1, action: "Original item"})
	vm.redraw()
}
func (vm *viewModel) simulate(a craft.CraftAction, choice int) {
	s := &vm.desk.sim
	seed, err := strconv.ParseUint(strings.TrimSpace(s.seed), 10, 64)
	if err != nil {
		vm.desk.problem = "Enter a whole number for the seed."
		vm.redraw()
		return
	}
	parent := s.current
	frame := s.frames[parent]
	locks, check, val := slices.Clone(s.locks), vm.res, vm.valuer
	vm.runJob("Simulating this step…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		p := frame.planner
		next, err := p.Simulate(ctx, frame.state, locks, a, choice, seed)
		if err != nil {
			return nil, err
		}
		f := simulationFrame{state: next, planner: p, parent: parent, depth: frame.depth + 1, action: a.Name, paid: frame.paid, unknown: frame.unknown}
		if a.Known {
			f.paid += a.Cost
		} else {
			f.unknown++
		}
		if choice >= 0 {
			f.note = "Chosen outcome · " + a.Evidence
		} else {
			f.note = fmt.Sprintf("%s · seed %d", a.Evidence, seed)
		}
		if len(next.Pending) == 0 {
			f.planner, err = p.ForItem(ctx, next.Item)
			if err != nil {
				f.note += " · No further actions on this result."
			}
			if val != nil && check != nil && check.Basis == price.BasisSimilar && check.BoundKind == price.BoundNone {
				if v, _ := val(ctx, check); v != nil {
					q := v.Value(next.Item)
					if q.Unpriced == craft.Valued && q.Divine > 0 {
						f.price = q.Divine
						if q.Confidence >= craft.Medium && q.Listings >= 3 {
							f.low = q.Low
						}
					}
				}
			}
		}
		return func() { s.add(f); s.seed = strconv.FormatUint(seed+1, 10) }, ctx.Err()
	})
}
func (vm *viewModel) loadSimulationActions() {
	s := &vm.desk.sim
	f := s.frames[s.current]
	locks := slices.Clone(s.locks)
	vm.runJob("Checking legal steps…", func(ctx context.Context) (func(), error) {
		var actions []craft.CraftAction
		var err error
		if len(f.state.Pending) == 0 {
			actions, err = f.planner.Actions(ctx, locks)
			if err != nil {
				return nil, err
			}
		}
		marks, err := f.planner.MarkActions(ctx, f.state, locks)
		if err != nil {
			return nil, err
		}
		actions = append(actions, marks...)
		if len(actions) == 0 {
			return nil, fmt.Errorf("No modeled steps are available with these locks.")
		}
		return func() { s.actions = actions; s.offset = 0 }, nil
	})
}
func (vm *viewModel) simulatedPlan() {
	s := &vm.desk.sim
	idx := s.current
	p := s.frames[idx].planner
	budget := vm.desk.econ.Budget
	if project := vm.sessions.current; project != nil && project.Budget > 0 {
		paid, known := project.Spent()
		if !known || paid >= project.Budget {
			vm.desk.problem = "The active project has no confirmed budget left."
			vm.redraw()
			return
		}
		budget = project.Budget - paid
	}
	if budget > 0 {
		if s.frames[idx].unknown > 0 || s.frames[idx].paid >= budget {
			vm.desk.problem = "No confirmed budget remains after these simulated steps."
			vm.redraw()
			return
		}
		p = p.WithBudget(budget - s.frames[idx].paid)
	}
	g := vm.target.goalsCopy()
	if !slices.Equal(s.locks, g.Keep) {
		vm.desk.problem = "Keep locks changed in Plan. Restart the simulation to use the new locks."
		vm.redraw()
		return
	}
	vm.runJob("Planning from the simulated item…", func(ctx context.Context) (func(), error) {
		g = remainingGoals(p, g)
		if len(g.Add)+len(g.Keep)+len(g.Remove)+ruleCount(g.Rules) == 0 {
			return func() { s.frames[idx].next = craft.TargetResult{Complete: true} }, nil
		}
		r, err := p.SolveGoals(ctx, g)
		return func() { s.frames[idx].next = r }, err
	})
}
func remainingGoals(p *craft.TargetPlanner, g craft.GoalSet) craft.GoalSet {
	present := map[string]bool{}
	for _, m := range p.Mods() {
		present[m.ID] = m.Current
	}
	g.Remove = slices.DeleteFunc(slices.Clone(g.Remove), func(id string) bool { return !present[id] })
	return g
}
func (vm *viewModel) sandboxRows() ([]formRow, []formRow) {
	s := &vm.desk.sim
	l := []formRow{heading("Craft on a copy"), hint("Simulated steps spend no currency and never change your tracked project. Keep locks are copied at the start.")}
	if len(s.frames) == 0 {
		if vm.plannerForItem() == nil {
			return append(l, hint("Waiting for a supported item and modifier data."), warning(vm.target.problem)), nil
		}
		return append(l, buttons(button("Start simulation", vm.startSimulation))), []formRow{heading("Starting item"), hint(vm.item.DisplayName()), hint("Choose a roll to inspect it, or use a seed to draw a repeatable result. New modifiers use representative values within their tier.")}
	}
	frame := s.frames[s.current]
	spend := vm.targetCost(frame.paid)
	if frame.unknown > 0 {
		spend += " + unknown"
	}
	r := []formRow{heading("Simulation · " + plural(frame.depth, "step", "steps")), fact("Simulated spend", spend)}
	if frame.price > 0 {
		r = append(r, fact("Projected asking price", vm.targetCost(frame.price)))
		if frame.unknown == 0 && frame.low > 0 {
			r = append(r, vm.stopRows(frame.low, frame.paid)...)
		}
	}
	jump := func(n int) func() { return func() { vm.cancelJob(); vm.desk.problem = ""; s.jump(n); vm.redraw() } }
	var controls []formButton
	if frame.parent >= 0 {
		controls = append(controls, button("Undo", jump(frame.parent)))
	}
	if kids := s.children(s.current); len(kids) > 0 {
		controls = append(controls, button("Redo", jump(kids[len(kids)-1])))
	}
	controls = append(controls, button("Branches", func() { s.tree = !s.tree; vm.redraw() }))
	r = append(r, buttons(controls...), hint(frame.action))
	if frame.note != "" {
		r = append(r, hint(frame.note))
	}
	if frame.depth > 0 && len(frame.state.Pending) == 0 {
		r = append(r, vm.scenarioRows(frame)...)
	}
	if s.tree {
		for i, f := range s.frames {
			name := fmt.Sprintf("%d. %s", i, f.action)
			if f.parent >= 0 {
				name = fmt.Sprintf("%d → %d", f.parent, i)
			}
			r = append(r, hint(f.action), buttons(formButton{name, jump(i), s.current == i}))
		}
	}
	for _, side := range []string{"prefix", "suffix"} {
		title := "Prefixes"
		if side == "suffix" {
			title = "Suffixes"
		}
		r = append(r, heading(title))
		for _, m := range frame.state.Affixes {
			if m.Side != side {
				continue
			}
			label := strings.Join(m.Lines, " / ")
			if label == "" {
				label = m.Text
			}
			status := ""
			if m.Tier > 0 {
				status = "T" + count(m.Tier)
			}
			if m.Fractured {
				status += " · fractured"
			} else if slices.Contains(s.locks, m.Side+"|"+m.Text) {
				status += " · Keep"
			}
			r = append(r, fact(label, status))
		}
		for _, m := range frame.state.Pending {
			if m.Side == side {
				r = append(r, fact(m.Name, "Pending"))
			}
		}
	}
	if frame.planner != nil && len(frame.state.Pending) == 0 && vm.target.selectedCount() > 0 {
		r = append(r, buttons(button("Replan from this copy", vm.simulatedPlan)))
		if frame.next.Complete {
			r = append(r, heading("All goals met"))
		} else if routes := frame.next.Policies(craft.Safe, craft.Economics{}); len(routes) > 0 {
			best := routes[0].Route
			r = append(r, fact("Chance from here", targetOdds(best.Chance)), fact("Additional reserve", vm.targetCost(best.MaxCost)))
			if len(best.Steps) > 0 {
				r = append(r, hint(best.Steps[0]))
			}
		} else if frame.next.Message != "" {
			r = append(r, hint(frame.next.Message))
		}
	}
	if frame.planner == nil {
		return append(l, warning("No further modeled steps. Undo to try a different outcome.")), r
	}
	l = append(l, field("Random seed", &s.seed, "Whole number"))
	if len(s.actions) == 0 {
		return append(l, buttons(button("Show available steps", vm.loadSimulationActions), button("Restart", func() { vm.cancelJob(); vm.startSimulation() }))), r
	}
	if a := s.selected; a != nil {
		l = append(l, heading(a.Name), hint(a.Evidence+" · simulated"))
		l = append(l, buttons(button("Back to steps", func() { s.selected = nil; s.search = ""; s.query = ""; s.offset = 0; vm.redraw() })))
		if a.Offers <= 1 && a.Step.Currency != "desecrate" {
			label := "Draw a roll"
			if a.Step.Currency == "forgemark" {
				label = "Place this simulated mark"
			}
			if a.Step.Currency == "reforge" {
				label = "Simulate all replacements"
				l = append(l, warning("Estimated bench weights. The real craft would fracture these slots."))
			}
			l = append(l, buttons(button(label, func() { vm.simulate(*a, -1) })))
		} else {
			l = append(l, hint("Select a possible offer manually. Listed chances are per draw."))
		}
		if len(a.Outcomes) > 0 {
			l = append(l, heading("Choose an outcome"), hint("These selections let you test a branch regardless of its odds."))
			var offers []simulationOption
			for i, o := range a.Outcomes {
				if o.P <= 0 {
					continue
				}
				offers = append(offers, simulationOption{frame.planner.OutcomeLabel(*a, i), targetChance(o.P), func() { vm.simulate(*a, i) }})
			}
			l = append(l, vm.simulationOptions(offers, "Search outcomes")...)
		}
		return l, r
	}
	var opts []simulationOption
	for _, a := range s.actions {
		cost := "Unknown"
		if a.Known {
			cost = vm.targetCost(a.Cost)
		}
		opts = append(opts, simulationOption{a.Name, a.Evidence + " · " + cost, func() { s.selected = &a; s.offset = 0; s.search = ""; s.query = ""; vm.redraw() }})
	}
	l = append(l, vm.simulationOptions(opts, "Search steps")...)
	return l, r
}

type simulationOption struct {
	label, caption string
	selectOption   func()
}

func (vm *viewModel) simulationOptions(opts []simulationOption, title string) []formRow {
	s := &vm.desk.sim
	rows := []formRow{field(title, &s.query, "Type part of the name"), buttons(button("Find", func() { s.search = s.query; s.offset = 0; vm.redraw() }))}
	if s.search != "" {
		opts = slices.DeleteFunc(opts, func(o simulationOption) bool {
			return !strings.Contains(strings.ToLower(o.label), strings.ToLower(s.search))
		})
	}
	if len(opts) == 0 {
		return append(rows, hint("No matching options."))
	}
	const per = 8
	start := min(s.offset, len(opts)-1)
	end := min(start+per, len(opts))
	if len(opts) > per {
		rows = append(rows, hint(fmt.Sprintf("%d–%d of %d", start+1, end, len(opts))))
		var nav []formButton
		if start > 0 {
			nav = append(nav, button("Previous", func() { s.offset = max(0, start-per); vm.redraw() }))
		}
		if end < len(opts) {
			nav = append(nav, button("Next", func() { s.offset = end; vm.redraw() }))
		}
		rows = append(rows, buttons(nav...))
	}
	for _, o := range opts[start:end] {
		rows = append(rows, hint(o.label), buttons(button("Select · "+o.caption, o.selectOption)))
	}
	return rows
}
