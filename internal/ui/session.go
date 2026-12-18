package ui

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/craft"
	"pricerth/internal/project"
)

type sessionState struct {
	checked                               bool
	checkRevision                         map[string]uint64
	guide                                 *nextAction
	browse, stale                         bool
	attached                              craft.GoalSet
	store                                 project.Store
	list                                  []project.CraftSession
	current                               *project.CraftSession
	budget, action, cost, problem, notice string
	review, history, editing              bool
}

func (vm *viewModel) setupSessions(o Options) {
	vm.setupWorkspace(o)
	if o.ProjectDir == "" {
		return
	}
	vm.sessions.store.Dir = o.ProjectDir
	vm.sessions.budget = decimal(o.TargetBudget)
	vm.readSessions()
	// A check may confirm the version that was on disk when it opened.
	// Saving a new version or looking at a simulated copy is not a recheck.
	vm.sessions.checkRevision = map[string]uint64{}
	for _, s := range vm.sessions.list {
		if s.Status == project.Active {
			vm.sessions.checkRevision[s.ID] = s.Revision
		}
	}
}
func sessionAmount(n float64) string { return fmt.Sprintf("%.6g div", n) }
func decimal(n float64) string       { return strconv.FormatFloat(n, 'f', -1, 64) }
func readAmount(raw string) (float64, error) {
	v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || !finite(v) || v < 0 {
		return 0, fmt.Errorf("Enter a nonnegative amount in divine.")
	}
	return v, nil
}
func (vm *viewModel) readSessions() {
	d := &vm.sessions
	list, err := d.store.List()
	if err != nil {
		d.problem = err.Error()
		return
	}
	d.list = list
	vm.syncWindows(list)
}
func (vm *viewModel) autoPlan() bool {
	if vm.live != nil || vm.snapshot || !vm.targets || !vm.canCraft() {
		return false
	}
	for _, s := range vm.sessions.list {
		if s.Status == project.Active && s.Compatible(vm.item, vm.leagueName()) {
			return true
		}
	}
	return false
}
func (vm *viewModel) restoreSession() {
	defer vm.restoreDraft()
	if vm.desk.items.preview {
		return
	}
	list := vm.sessions.list
	if id := vm.desk.prefs.Companion; id != "" {
		if i := slices.IndexFunc(list, func(s project.CraftSession) bool { return s.ID == id }); i > 0 {
			list = slices.Clone(list)
			list[0], list[i] = list[i], list[0]
		}
	}
	for _, s := range list {
		if s.Status == project.Active && s.Compatible(vm.item, vm.leagueName()) {
			vm.attachSession(s)
			revision, seen := vm.sessions.checkRevision[s.ID]
			vm.sessions.checked = seen && revision == s.Revision
			if vm.desk.prefs.Companion != "" && s.ID == vm.desk.prefs.Companion {
				vm.desk.open, vm.pinned, vm.desk.page = true, true, "Companion"
			}
			return
		}
	}
}
func (vm *viewModel) attachSession(s project.CraftSession) {
	d := &vm.sessions
	d.current = &s
	d.checked = false
	d.guide, d.browse, d.stale = nil, false, false
	d.review = len(s.Changes(vm.item)) > 0
	d.editing = false
	d.problem = ""
	d.action = s.Next
	d.cost = ""
	if s.NextKnown {
		d.cost = decimal(s.NextCost)
	}
	d.budget = decimal(s.Budget)
	vm.loadGoals(s.Goals)
	// Once a removal succeeds, prevent a later roll from putting it back.
	for _, id := range s.Goals.Remove {
		if m := vm.target.mod(id); m.ID != "" && !m.Current && !slices.Contains(vm.target.rules.Avoid, id) {
			vm.target.rules.Avoid = append(vm.target.rules.Avoid, id)
		}
	}
	d.attached = vm.target.goalsCopy()
}
func (vm *viewModel) loadGoals(g craft.GoalSet) {
	t := &vm.target
	t.outcomeBudget = 0
	t.rules = cloneRules(g.Rules)
	vm.desk.flex = flexibleState{}
	t.keep = slices.Clone(g.Keep)
	t.goals = slices.Clone(g.Add)
	t.remove = nil
	for _, id := range g.Remove {
		if t.mod(id).Current {
			t.remove = append(t.remove, id)
		}
	}
	t.startOver()
}
func (t *targetState) goalsCopy() craft.GoalSet {
	g := craft.GoalSet{Rules: cloneRules(t.rules), Keep: slices.Clone(t.keep), Add: slices.Clone(t.goals), Remove: slices.Clone(t.remove), LockedRolls: map[string]string{}}
	for _, id := range g.Keep {
		g.LockedRolls[id] = t.mod(id).CurrentText
	}
	return g
}
func (vm *viewModel) canSpend() bool {
	d := &vm.sessions
	if d.current == nil {
		return true
	}
	if d.review || d.stale {
		return false
	}
	for _, id := range d.current.Goals.Keep {
		m := vm.target.mod(id)
		old := d.current.Goals.LockedRolls[id]
		if (!m.Current || old != "" && old != m.CurrentText) && slices.Contains(vm.target.keep, id) {
			return false
		}
	}
	spent, known := d.current.Spent()
	return d.current.Budget <= 0 || known && spent < d.current.Budget
}
func (vm *viewModel) sessionPlanner() TargetBackend {
	if p := vm.plannerForItem(); p != nil {
		if s := vm.sessions.current; s != nil && !s.Manual && reflect.DeepEqual(vm.target.goalsCopy(), vm.sessions.attached) {
			spent, _ := s.Spent()
			return &copilotBackend{TargetPlanner: p, steps: s.Horizon(), goals: vm.target.goalsCopy(), revision: s.Revision, project: s.ID, budget: max(0, s.Budget-spent)}
		}
		if ruleCount(vm.target.rules) > 0 {
			return rulesBackend{p, vm.target.goalsCopy()}
		}
		return p
	}
	return vm.target.backend
}
func (vm *viewModel) storeSession(s project.CraftSession) bool {
	d := &vm.sessions
	if err := d.store.Save(&s); err != nil {
		d.problem = err.Error()
		vm.refresh()
		return false
	}
	d.problem = ""
	d.current = nil
	if s.Status == project.Active {
		vm.attachSession(s)
	}
	// Other windows can offer to focus this revision during their redraw.
	vm.readSessions()
	return true
}
func (vm *viewModel) savePlan() {
	if vm.desk.items.preview {
		vm.sessions.problem = "Draft saved locally. Check the real item to start tracking."
		vm.refresh()
		return
	}
	d := &vm.sessions
	budget, err := vm.readCost(d.budget)
	if err != nil {
		d.problem = err.Error()
		vm.refresh()
		return
	}
	s := project.CraftSession{Name: vm.item.BaseType, League: vm.leagueName(), Status: project.Active, Start: vm.item, Current: vm.item}
	if d.current != nil {
		s = *d.current
	}
	if d.browse {
		s.Manual = true
	}
	s.Goals = vm.target.goalsCopy()
	if d.current != nil {
		for _, id := range s.Goals.Keep {
			if old := d.current.Goals.LockedRolls[id]; old != "" && s.Goals.LockedRolls[id] != old {
				d.problem = "A locked roll changed. Release the lock explicitly or pause this session."
				vm.refresh()
				return
			}
		}
	}
	s.Budget = budget
	s.Recipe = nil
	s.Next, s.NextKnown, s.NextCost = "", false, 0
	notice := "Saved. Check the item again after crafting."
	if rs := vm.target.routes(); len(rs) > 0 && len(rs[0].Steps) > 0 {
		r := rs[0]
		if d.current == nil && r.Safe() && !vm.target.result.Partial {
			s.InitialEstimate = r.Cost
		}
		paid, known := s.Spent()
		reserve := r.MaxCost
		if len(r.StepCosts) > 0 {
			reserve = max(reserve, r.StepCosts[0])
		}
		if budget > 0 && (!known || !r.Known || paid >= budget || paid+reserve > budget+1e-10) {
			notice = "Saved goals. Review the new budget before saving a next step."
		} else {
			s.Next, _, _ = strings.Cut(r.Steps[0], "\n")
			if len(r.StepCosts) > 0 && r.Known {
				s.NextCost, s.NextKnown = r.StepCosts[0], true
				if r.Safe() && !vm.target.result.Partial {
					s.Recipe = (nextAction{name: s.Next, route: &r, reserve: r.MaxCost, chance: r.Chance}).preview()
				}
			}
		}
	}
	if !s.Manual {
		if _, ok := vm.target.backend.(*craft.TargetPlanner); ok {
			// A just-edited budget or goal can invalidate the displayed route.
			// Let the copilot price the exact saved setup before proposing a step.
			s.Next, s.NextKnown, s.NextCost = "", false, 0
			s.Recipe = nil
			notice = "Project saved. Confirm each roll on the next check."
		}
	}
	if vm.storeSession(s) {
		d.notice = notice
		vm.solve()
	}
}
func (vm *viewModel) confirmStep() {
	if vm.desk.items.preview {
		vm.sessions.problem = "Check the real item before confirming a step."
		vm.refresh()
		return
	}
	d := &vm.sessions
	if d.current == nil || !d.current.Compatible(vm.item, vm.leagueName()) {
		return
	}
	if !d.checked || d.stale || !(d.review || d.editing) || vm.practice {
		d.problem = "Check the real item again before recording a step."
		vm.refresh()
		return
	}
	s := *d.current
	var cost float64
	if d.cost != "" {
		var err error
		cost, err = vm.readCost(d.cost)
		if err != nil {
			d.problem = err.Error()
			vm.refresh()
			return
		}
	}
	if err := s.Confirm(vm.item, d.action, cost, d.cost != ""); err != nil {
		d.problem = err.Error()
		vm.refresh()
		return
	}
	action := d.action
	if vm.storeSession(s) {
		d.notice = "Confirmed · " + action
		vm.solve()
	}
}
func (vm *viewModel) sessionRows() []formRow {
	d := &vm.sessions
	rows := vm.ruleRows()
	if vm.target.loading {
		return rows
	}
	if !vm.companionOpen() {
		rows = append(rows, vm.rehearsalLink()...)
	}
	if d.store.Dir == "" {
		return rows
	}
	if d.problem != "" {
		rows = append(rows, warning(d.problem))
	}
	if d.notice != "" {
		rows = append(rows, hint(d.notice))
	}
	s := d.current
	if s == nil {
		if vm.target.selectedCount() > 0 && !vm.target.solving && !vm.target.result.Complete {
			if !d.editing {
				rows = append(rows, buttons(button("Track this craft", func() { d.editing = true; vm.refresh() })))
			} else {
				rows = append(rows, field("Session budget · div, ex or chaos", &d.budget, "0 means no limit"), buttons(button("Save and start", vm.savePlan), button("Cancel", func() { d.editing = false; vm.refresh() })))
			}
		}
		for _, old := range d.list {
			if old.Status != project.Paused || !old.Compatible(vm.item, vm.leagueName()) {
				continue
			}
			rows = append(rows, buttons(button("Resume "+old.Name, func() {
				s := old
				s.Status = project.Active
				if vm.storeSession(s) {
					vm.solve()
				}
			})))
			break
		}
		return rows
	}
	if !d.history || d.review || d.editing || d.stale {
		rows = append(rows, latestConfirmed(s)...)
	}
	if d.stale {
		rows = append(rows, warning("This project changed in another window. Stop here and use the newer plan."))
		if latest := vm.currentProjectWindow(); latest != nil {
			return append(rows, primary("Show updated plan", latest))
		}
		return append(rows, hint("Check the item again to see the latest saved step."))
	}
	if !vm.companionOpen() && !vm.desk.items.preview {
		rows = append(rows, buttons(button("Pin craft companion", func() { vm.followCraft(s.ID) })))
	}
	if vm.canSpend() {
		rows = append(rows, vm.guideRows()...)
	}
	status := func(state string) func() {
		return func() {
			copy := *s
			copy.Status = state
			if vm.storeSession(copy) {
				d.notice = "Project " + state + "."
				d.editing = false
				vm.solve()
			}
		}
	}
	paid, known := s.Spent()
	spent := sessionAmount(paid)
	if !known {
		spent += " + unknown"
	}
	rows = append(rows, fact("Confirmed spend · "+plural(len(s.History), "step", "steps"), spent))
	if s.Budget > 0 {
		if known {
			rows = append(rows, fact("Remaining budget", sessionAmount(max(0, s.Budget-paid))))
		} else {
			rows = append(rows, warning("Budget paused until all step costs are known."))
		}
	}
	if (d.review || d.editing) && d.checked {
		if d.review {
			rows = append(rows, heading("Update after craft"), hint("Confirm this is the same item before recording any cost."))
			for _, line := range s.Changes(vm.item) {
				rows = append(rows, hint(line))
			}
		} else {
			rows = append(rows, heading("Record a roll with no visible change"))
		}
		if s.NextKnown {
			rows = append(rows, fact("Expected · "+s.Next, sessionAmount(s.NextCost)))
		}
		confirm := func() {
			if d.current == s && !d.stale && (d.review || d.editing) {
				vm.confirmStep()
			}
		}
		rows = append(rows, field("Action performed", &d.action, "Currency or step"), field("Actual cost · div, ex or chaos", &d.cost, "Blank if unknown"), buttons(button("Confirm step", confirm), button("Different item", vm.differentCopy)))
		if !d.review {
			rows = append(rows, buttons(button("Cancel", func() { d.editing = false; vm.refresh() })))
		}
		return rows
	}
	if !vm.canSpend() {
		for _, id := range s.Goals.Keep {
			m := vm.target.mod(id)
			if (!m.Current || s.Goals.LockedRolls[id] != "" && m.CurrentText != s.Goals.LockedRolls[id]) && slices.Contains(vm.target.keep, id) {
				rows = append(rows, warning("Lost lock · "+s.Goals.LockedRolls[id]), buttons(button("Release lost lock", func() {
					vm.target.keep = slices.DeleteFunc(vm.target.keep, func(key string) bool { return key == id })
					vm.savePlan()
				})))
			}
		}
		rows = append(rows, warning("Planning stopped. Check the remaining budget and any lost Keep locks."))
	}
	history := button("History", func() { d.history = !d.history; vm.refresh() })
	if !d.checked && !vm.target.result.Complete {
		rows = append(rows, hint("After crafting, check the item again to confirm a step or record a miss."))
	}
	if vm.guideActive() {
		if d.guide.name != "" && d.checked {
			rows = append(rows, buttons(button("Record miss", func() { d.editing = true; vm.refresh() }), history))
		} else {
			rows = append(rows, buttons(history))
		}
	} else if vm.canSpend() && !vm.target.result.Complete {
		actions := []formButton{button("Save next step", vm.savePlan)}
		if d.checked {
			actions = append(actions, button("Record miss", func() { d.editing = true; vm.refresh() }))
		}
		rows = append(rows, buttons(append(actions, history)...))
	} else {
		rows = append(rows, buttons(history))
	}
	if d.history {
		for i, step := range s.History {
			v := "Unknown"
			if step.Known {
				v = sessionAmount(step.Cost)
			}
			rows = append(rows, fact(count(i+1)+". "+step.Action, v), hint(step.Change))
			if !step.Known {
				rows = append(rows, field("Step "+count(i+1)+" cost · div, ex or chaos", &d.cost, "Actual amount"), buttons(button("Set cost", func() {
					cost, err := vm.readCost(d.cost)
					if err != nil {
						d.problem = err.Error()
						vm.refresh()
						return
					}
					copy := *s
					copy.History = slices.Clone(s.History)
					copy.History[i].Cost = cost
					copy.History[i].Known = true
					if vm.storeSession(copy) {
						vm.solve()
					}
				})))
				break
			}
		}
		rows = append(rows, field("Session budget · div, ex or chaos", &d.budget, "0 means no limit"), buttons(button("Update budget", func() { d.browse = false; vm.savePlan() })))
	}
	return append(rows, buttons(button("Pause", status(project.Paused)), button("Finish", status(project.Finished))))
}
