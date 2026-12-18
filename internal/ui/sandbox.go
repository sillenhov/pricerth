package ui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/price"
)

type simulationFrame struct {
	destroyed        bool
	state            craft.CraftState
	planner          *craft.TargetPlanner
	parent, depth    int
	action, note     string
	paid, price, low float64
	unknown          int
	next             craft.TargetResult
}

func (f simulationFrame) slots(side string) (used, limit int) {
	limit = f.state.Prefixes
	if side == "suffix" {
		limit = f.state.Suffixes
	}
	for _, m := range f.state.Affixes {
		if m.Side == side {
			used++
		}
	}
	return used, limit
}

type sandboxView struct {
	recommended                            *craft.CraftAction
	finish                                 string
	edit                                   *modEditor
	frames                                 []simulationFrame
	current                                int
	locks                                  []string
	actions                                []craft.CraftAction
	selected                               *craft.CraftAction
	query, search, seed                    string
	offset                                 int
	tree, picker, custom, inspect, details bool
	level, group, omen                     string
}

func (s *sandboxView) jump(index int) {
	s.edit = nil
	s.finish = ""
	s.recommended = nil
	s.current = index
	s.actions = nil
	s.omen = ""
	s.inspect = false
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
	vm.beginBench(p, false)
}
func (vm *viewModel) beginBench(p *craft.TargetPlanner, custom bool) {
	s := &vm.desk.sim
	*s = sandboxView{seed: "1", custom: custom, group: "Orbs"}
	if !custom {
		s.locks = slices.Clone(vm.target.keep)
	}
	s.add(simulationFrame{planner: p, state: p.State(), parent: -1, action: "Original item"})
	vm.loadSimulationActions()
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
	if s.custom {
		val = nil
	}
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
		return func() { s.add(f); s.seed = strconv.FormatUint(seed+1, 10); vm.loadSimulationActions() }, ctx.Err()
	})
}
func (vm *viewModel) loadSimulationActions() {
	s := &vm.desk.sim
	f := s.frames[s.current]
	if f.planner == nil {
		return
	}
	locks := slices.Clone(s.locks)
	vm.runJob("Checking legal steps…", func(ctx context.Context) (func(), error) {
		var actions []craft.CraftAction
		var err error
		if len(f.state.Pending) == 0 {
			actions, err = f.planner.SimulationActions(ctx, locks)
			if err != nil {
				return nil, err
			}
		}
		marks, err := f.planner.MarkActions(ctx, f.state, locks)
		if err != nil {
			return nil, err
		}
		actions = append(actions, marks...)
		return func() { s.actions = append([]craft.CraftAction{}, actions...); s.offset = 0; vm.prepareSuggestion() }, nil
	})
}
func (vm *viewModel) simulatedPlan() {
	s := &vm.desk.sim
	idx := s.current
	p := s.frames[idx].planner
	budget := vm.desk.econ.Budget
	if vm.target.outcomeBudget > 0 {
		budget = vm.target.outcomeBudget
	}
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
		return func() {
			s.frames[idx].next = r
			if choices := r.Policies(craft.Safe, craft.Economics{}); len(choices) > 0 && !r.Partial {
				s.recommend(choices[0].Route)
			}
		}, err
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
	var l, r []formRow
	if s.picker {
		l = vm.baseRows()
	}
	if len(s.frames) == 0 {
		if !s.picker {
			if vm.plannerForItem() != nil {
				l = append(l, primary("Start simulation", vm.startSimulation))
			} else if vm.target.problem != "" {
				l = append(l, warning(vm.target.problem))
			} else {
				l = append(l, hint("Preparing the checked item…"))
			}
			l = append(l, buttons(button("Choose a base", vm.pickBase)))
		}
		r = append(r, heading("Practice on a copy"), hint("Choose a base and item level, or start with a checked item. Currency is unlimited. Your project stays unchanged."))
		if vm.item != nil {
			r = append(r, itemTile(vm.item, "Checked item", nil))
		}
		return l, r
	}
	frame := s.frames[s.current]
	spend := vm.targetCost(frame.paid)
	if frame.unknown > 0 {
		spend += " + " + plural(frame.unknown, "unpriced step", "unpriced steps")
	}
	if frame.destroyed {
		undo := func() { s.jump(frame.parent); vm.redraw() }
		if !s.picker {
			l = []formRow{buttons(button("Change base", vm.pickBase), button("Undo", undo))}
		}
		return l, []formRow{warning("Item destroyed · example"), hint("The copy and all its modifiers are gone. Undo to explore another branch."), fact("Simulated spend", spend)}
	}
	detail := "Simulated copy"
	switch {
	case frame.state.Item.Sanctified:
		detail = "Sanctified · estimated rolls"
	case frame.state.Item.TwiceCorrupted:
		detail = "Double corruption · survival example"
	case frame.state.Item.Corrupted:
		detail = "Corrupted · unchanged example"
	}
	var press func()
	if a := s.selected; a != nil && !s.picker {
		detail = "Apply " + a.Step.Name
		if a.Step.Currency == "forgemark" || a.Offers > 1 || a.Step.Currency == "desecrate" || a.Step.Currency == "reforge" {
			detail = "Choose outcome · " + a.Step.Name
		}
		press = vm.useCurrency
	}
	r = []formRow{itemTile(frame.state.Item, detail, press), fact("Spent · "+plural(frame.depth, "step", "steps"), spend)}
	if stats := benchStats(frame.state.Item); stats != "" {
		r = append(r, hint(stats))
	}
	if frame.price > 0 {
		r = append(r, fact("Projected asking price", vm.targetCost(frame.price)))
		if frame.unknown == 0 && frame.low > 0 {
			r = append(r, vm.stopRows(frame.low, frame.paid)...)
		}
	}
	jump := func(n int) func() {
		return func() { vm.cancelJob(); vm.desk.problem = ""; s.jump(n); vm.loadSimulationActions(); vm.redraw() }
	}
	var controls []formButton
	if frame.parent >= 0 {
		controls = append(controls, button("Undo", jump(frame.parent)))
	}
	if kids := s.children(s.current); len(kids) > 0 {
		controls = append(controls, button("Redo", jump(kids[len(kids)-1])))
	}
	if s.current > 0 {
		controls = append(controls, button("Reset", jump(0)))
	}
	if len(s.frames) > 1 {
		controls = append(controls, button("Branches", func() { s.tree = !s.tree; vm.redraw() }))
	}
	if len(controls) > 0 {
		r = append(r, buttons(controls...))
	}
	if frame.parent >= 0 {
		r = append(r, callout(frame.action))
	}
	if s.tree && frame.note != "" {
		r = append(r, hint(frame.note))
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
	editable := frame.planner != nil && len(frame.state.Pending) == 0
	for _, side := range []string{"prefix", "suffix"} {
		used, limit := frame.slots(side)
		if used == 0 && limit > 0 && editable && !s.picker && s.edit == nil && s.finish == "" && s.selected == nil && !s.tree {
			r = append(r, buttons(button("Add "+side+" · free", func() { vm.openModEditor(side, 0) })))
			continue
		}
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
			if frame.parent >= 0 && !slices.ContainsFunc(s.frames[frame.parent].state.Affixes, func(old htc.Placed) bool {
				return old.Header == m.Header && old.Tier == m.Tier && old.Text == m.Text && slices.Equal(old.Lines, m.Lines)
			}) {
				status += " · New"
			}
			r = append(r, fact(label, strings.TrimPrefix(status, " · ")))
		}
		for _, m := range frame.state.Pending {
			if m.Side == side {
				r = append(r, fact(m.Name, "Pending"))
			}
		}
	}
	if !s.custom && frame.planner != nil && len(frame.state.Pending) == 0 && vm.target.selectedCount() > 0 {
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
	if s.picker {
		return l, r
	}
	if s.finish != "" {
		return vm.finishingRows(frame), r
	}
	if s.edit != nil {
		return vm.editorRows(), r
	}
	bar := []formButton{button("Change base", vm.pickBase)}
	if editable {
		bar = append(bar, button("Edit mods", func() { vm.openModEditor("", 0) }))
	}
	bar = append(bar, formButton{"Options", func() { s.details = !s.details; vm.redraw() }, s.details})
	l = []formRow{buttons(bar...)}
	if !s.custom && !slices.Equal(s.locks, vm.target.keep) {
		l = append(l, warning("Keep locks changed. This copy still uses the original locks."), buttons(button("Restart with current locks", vm.startSimulation)))
	}
	if s.details {
		l = append(l, hint("Currency is unlimited. Your saved item and spending stay unchanged."), field("Random seed", &s.seed, "Whole number"))
		if vm.plannerForItem() != nil {
			l = append(l, buttons(button("Restart from checked item", vm.startSimulation)))
		}
	}
	if frame.planner == nil {
		if frame.state.Item.Corrupted && !frame.state.Item.TwiceCorrupted {
			return append(l, heading("Double corruption · Architect’s Orb"), warning("A second corruption can destroy the item. These branches have no assigned probability."), hint("The survival example retains the existing modifiers. New corruption enchantments are not modeled."), buttons(button("Preview survival", func() { vm.previewFinish("Architect's Orb", false) }), button("Preview destruction", func() { vm.previewFinish("Architect's Orb", true) }))), r
		}
		return append(l, warning("No further modeled steps. Undo to try a different outcome.")), r
	}
	if s.actions == nil {
		if vm.desk.job == "" {
			l = append(l, buttons(button("Load currency", vm.loadSimulationActions)))
		}
		return l, r
	}
	if a := s.selected; a != nil {
		back := func() { s.selected = nil; s.inspect = false; s.clearSearch(); vm.redraw() }
		if s.inspect {
			l = append(l, heading(a.Step.Name), buttons(button("Back to currency", back)))
			if a.Step.Currency == "forgemark" {
				l = append(l, hint("Choose the exact modifier to mark. Locked modifiers are excluded."))
				for _, m := range s.actions {
					if m.Step.Name == a.Step.Name && m.Step.Currency == "forgemark" {
						l = append(l, buttons(button(strings.TrimSuffix(m.Name, " · "+m.Step.Name), func() { vm.simulate(m, -1) })))
					}
				}
				return l, r
			}
			if a.Step.Currency == "reforge" {
				return append(l, warning("Estimated weights. A real reforge would permanently fracture these slots."), primary("Simulate reforge", func() { vm.simulate(*a, -1) })), r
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
		label := a.Name + " · " + a.Evidence
		if a == s.recommended {
			label = "Plan suggests " + a.Name
		}
		if a.Known {
			label += " · " + vm.targetCost(a.Cost)
		} else {
			label += " · Cost unknown"
		}
		l = append(l, callout(label))
		controls := []formButton{button("Apply to copy", vm.useCurrency), button("Cancel", back)}
		if len(a.Outcomes) > 0 && a.Offers == 1 && a.Step.Currency != "desecrate" {
			controls = append(controls, button("Pick result", func() { s.inspect = true; vm.redraw() }))
		}
		l = append(l, buttons(controls...))
	} else {
		l = append(l, hint("Drag currency to the item or select it and press Enter."))
	}
	l = append(l, vm.stash()...)
	if len(frame.state.Pending) == 0 {
		l = append(l, buttons(button("Irreversible finishes…", func() { s.finish = "choose"; s.selected = nil; s.omen = ""; vm.redraw() })))
	}
	return l, r
}

type simulationOption struct {
	label, caption string
	selectOption   func()
}

func (vm *viewModel) simulationOptions(opts []simulationOption, title string) []formRow {
	s := &vm.desk.sim
	rows := vm.benchSearch(title)
	if s.search != "" {
		opts = slices.DeleteFunc(opts, func(o simulationOption) bool {
			if s.edit != nil {
				return targetScore(craft.TargetMod{Text: o.label}, targetTerms(s.search)) == 0
			}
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
		rows = append(rows, buttons(button(o.label+" · "+o.caption, o.selectOption)))
	}
	return rows
}
