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
	guide            *offerGuide
	destroyed        bool
	state            craft.CraftState
	planner          *craft.TargetPlanner
	parent, depth    int
	action, note     string
	uses             []craft.Use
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
	caution                                string
	recommended                            *craft.CraftAction
	limit                                  *float64
	budgetInput                            string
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
	itemOnly                               bool
	level, group, omen                     string
}

func (s *sandboxView) jump(index int) {
	s.caution = ""
	s.itemOnly = false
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
	s.budgetInput = decimal(vm.practiceBudget().limit)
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
	guide := frame.guide
	if parent == 0 {
		guide = vm.offerGuide
	}
	if s.custom || vm.target.selectedCount() != 0 || s.limit != nil || len(s.locks) > 0 {
		guide = nil
	}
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
		f.charge(a.Uses)
		if choice >= 0 {
			f.note = "Chosen outcome · " + a.Evidence
		} else {
			f.note = fmt.Sprintf("%s · seed %d", a.Evidence, seed)
		}
		if len(next.Pending) == 0 {
			f.guide = guide.follow(ctx, f)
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
	f := &s.frames[idx]
	p := f.planner
	if p == nil || s.custom || len(f.state.Pending) > 0 || !slices.Equal(s.locks, vm.target.keep) {
		return
	}
	g := remainingGoals(p, vm.target.goalsCopy())
	if s.selected == s.recommended {
		s.selected = nil
		s.omen = ""
	}
	s.recommended = nil
	s.caution = ""
	f.next = craft.TargetResult{}
	if p.GoalsMet(g) || len(g.Add)+len(g.Keep)+len(g.Remove)+ruleCount(g.Rules) == 0 {
		f.next.Complete = true
		vm.redraw()
		return
	}
	b := vm.practiceBudget()
	if b.unavailable != "" || b.limit > 0 && (f.unknown > 0 || f.paid >= b.limit-1e-10) {
		f.next.Message = "Recommendations paused. Check the practice budget or undo a step."
		vm.redraw()
		return
	}
	p = p.WithBudget(max(0, b.limit-f.paid))
	vm.runJob("Planning from the simulated item…", func(ctx context.Context) (func(), error) {
		r, err := p.SolveGoals(ctx, g)
		return func() {
			s.frames[idx].next = r
			s.caution = ""
			if choices := r.Policies(craft.Safe, craft.Economics{}); len(choices) > 0 && !r.Partial && s.selected == nil {
				s.recommend(choices[0].Route)
			} else if !r.Complete && len(r.Routes) > 0 {
				s.caution = "No verified route protects your goals at known prices. Choose a step manually or undo."
			}
		}, err
	})
}

func remainingGoals(p *craft.TargetPlanner, g craft.GoalSet) craft.GoalSet {
	present := map[string]bool{}
	for _, m := range p.Mods() {
		present[m.ID] = m.Current
	}
	// A satisfied removal remains a final-state exclusion on later rolls.
	g.Rules.Avoid = slices.Clone(g.Rules.Avoid)
	g.Remove = slices.DeleteFunc(slices.Clone(g.Remove), func(id string) bool {
		current, available := present[id]
		if !current && available && !slices.Contains(g.Rules.Avoid, id) {
			g.Rules.Avoid = append(g.Rules.Avoid, id)
		}
		return !current
	})
	return g
}

func (vm *viewModel) jumpFrame(n int) func() {
	return func() {
		vm.cancelJob()
		vm.desk.problem = ""
		vm.desk.sim.jump(n)
		vm.loadSimulationActions()
		vm.redraw()
	}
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
		undo := vm.jumpFrame(frame.parent)
		if !s.picker {
			l = []formRow{buttons(button("Change base", vm.pickBase), button("Undo", undo))}
		}
		r = []formRow{warning("Item destroyed · example"), hint("The copy and all its modifiers are gone. Undo to explore another branch."), fact("Simulated spend", spend)}
		r = append(r, vm.balanceRows()...)
		return l, append(r, s.consumption(vm.targetCost)...)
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
		if s.inspect || a.Step.Currency == "forgemark" || a.Offers > 1 || a.Step.Currency == "desecrate" || a.Step.Currency == "reforge" {
			detail = "Choose outcome · " + a.Step.Name
		}
		if !s.inspect {
			press = vm.useCurrency
		}
	}
	r = []formRow{itemTile(frame.state.Item, detail, press), fact("Spent · "+plural(frame.depth, "step", "steps"), spend)}
	if stats := benchStats(frame.state.Item); stats != "" && len(frame.state.Pending) == 0 {
		r = append(r, hint(stats))
	}
	if frame.price > 0 {
		r = append(r, fact("Projected asking price", vm.targetCost(frame.price)))
		if frame.unknown == 0 && frame.low > 0 {
			r = append(r, vm.stopRows(frame.low, frame.paid)...)
		}
	}
	var controls []formButton
	if frame.parent >= 0 {
		controls = append(controls, button("Undo", vm.jumpFrame(frame.parent)))
	}
	if kids := s.children(s.current); len(kids) > 0 {
		controls = append(controls, button("Redo", vm.jumpFrame(kids[len(kids)-1])))
	}
	if s.current > 0 {
		controls = append(controls, button("Reset", vm.jumpFrame(0)))
	}
	if len(s.frames) > 1 {
		controls = append(controls, button("Branches", func() { s.tree = !s.tree; vm.redraw() }))
	}
	if len(controls) > 0 {
		r = append(r, buttons(controls...))
	}
	r = append(r, vm.balanceRows()...)
	if frame.parent >= 0 {
		r = append(r, callout("Last step · "+frame.action))
		r = append(r, frame.removed(s.frames[frame.parent])...)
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
			r = append(r, hint(f.action), buttons(formButton{name, vm.jumpFrame(i), s.current == i}))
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
			if frame.parent >= 0 {
				if change := frame.change(m, s.frames[frame.parent]); change != "" {
					status += " · " + change
				}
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
		if !frame.next.Complete && vm.desk.job == "" && slices.Equal(s.locks, vm.target.keep) {
			r = append(r, buttons(button("Replan from this copy", vm.simulatedPlan)))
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
		l = append(l, hint("Currency is unlimited. This budget only guides practice."), field("Practice budget · div, ex or chaos", &s.budgetInput, "0 for unlimited"), buttons(button("Set practice budget", vm.applyPracticeBudget)), field("Random seed", &s.seed, "Whole number"))
		l = append(l, s.consumption(vm.targetCost)...)
		l = append(l, heading("Currency availability"), hint(s.limitsHint()))
		l = append(l, hint("Numeric rolls use an even distribution across each supported range. The true distribution may differ. Unreadable rolls are unavailable."))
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
	if s.caution != "" && s.selected == nil {
		l = append(l, warning(s.caution))
	}
	if a := s.selected; a != nil {
		back := func() { s.selected = nil; s.inspect = false; s.clearSearch(); vm.redraw() }
		if s.inspect {
			l = append(l, heading(a.Step.Name), buttons(button("Back to currency", back)))
			if a.Offers > 1 {
				l = append(l, hint(fmt.Sprintf("Choose one of %d offers in game. Estimates here are for one draw.", a.Offers)))
			}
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
				var requested, offers []simulationOption
				for i, o := range a.Outcomes {
					if o.P <= 0 {
						continue
					}
					option := simulationOption{frame.planner.OutcomeLabel(*a, i), targetChance(o.P), func() { vm.simulate(*a, i) }}
					if m := o.Added; !s.custom && m != nil {
						if tier, chosen := vm.target.chosen(m.Side + "|" + m.Text); chosen && (tier == 0 || m.Tier > 0 && m.Tier <= tier) {
							option.label = "Requested · " + option.label
							requested = append(requested, option)
							continue
						}
					}
					offers = append(offers, option)
				}
				l = append(l, vm.simulationOptions(append(requested, offers...), "Search outcomes")...)
			}
			return l, r
		}
		label := a.Name + " · " + a.Evidence
		if a == s.recommended {
			label = "Plan suggests " + a.Name
			if vm.offerGuide != nil && vm.target.selectedCount() == 0 {
				label = "Profit Maker · " + a.Name
			}
		}
		label += " · "
		if a.Step.OmenName != "" {
			label += "Total "
		}
		label += vm.stepCaption(*a)
		l = append(l, callout(label))
		if a.Step.Currency == "prepare" {
			if len(a.Uses) > 1 && a.Known {
				l = append(l, hint("Each costs "+vm.unitCaption(*a, a.Step.Name)+". The estimate allows one per quality point."))
			}
		} else {
			l = append(l, hint(currencyEffect(*a)))
		}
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
