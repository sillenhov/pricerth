package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"pricerth/internal/craft"
)

type deskPrefs struct {
	Version, Copies int
	Panels          map[string]panelLayout

	Companion     string
	Queue, Quick  bool
	Tags          [4]string
	Dashboard     dashboardPrefs
	Width, Height int
	Large, Dim    bool
	Pages         [3]string
}
type workspace struct {
	nav           navigation
	jobPage       string
	readOnly      bool
	aim           aimView
	roll          rollView
	find          commandSearch
	pendingOpen   bool
	futureDisplay bool

	queue                                        appraisalView
	allPages                                     bool
	inventory                                    inventoryView
	hideHistory                                  bool
	settings                                     settingsView
	trend                                        trendView
	noHistory                                    bool
	editingKey                                   int
	items                                        workbench
	bench                                        progressView
	watches                                      watchView
	risk                                         finishView
	decision                                     decisionView
	tree                                         branchView
	retries                                      retryView
	projects                                     projectsView
	deals                                        opportunities
	hero                                         characterView
	library                                      candidateLibrary
	reverse                                      reverseView
	sim                                          sandboxView
	market                                       marketView
	flex                                         flexibleState
	open, wasPinned                              bool
	page                                         string
	prefs                                        deskPrefs
	objective                                    craft.Objective
	budget, base, replacement, salvage, finished string
	econ                                         craft.Economics
	problem                                      string
	job                                          string
	cancel                                       context.CancelFunc
	serial                                       int
}

func (vm *viewModel) setupWorkspace(o Options) {
	vm.summarize = o.Summarize
	vm.lookup = o.Reprice
	vm.valuer = o.Valuer
	vm.desk.risk.load = o.Crafts
	d := &vm.desk
	d.noHistory = o.NoHistory
	d.prefs = deskPrefs{Version: 1, Width: 1120, Height: 780}
	d.budget = decimal(o.TargetBudget)
	d.econ.Budget = o.TargetBudget
	d.objective = craft.Safe
	if o.ProjectDir == "" {
		return
	}
	if b, err := os.ReadFile(filepath.Join(o.ProjectDir, "display.json")); err == nil {
		var p deskPrefs
		if json.Unmarshal(b, &p) == nil {
			if p.Version > 1 {
				d.futureDisplay = true
				d.problem = "Settings from a newer version. Updates disabled."
				return
			}
			if validSize(p.Width, p.Height) {
				p.Version = 1
				d.prefs = p
				if !d.noHistory && (p.Copies == 3 || p.Copies == 7) {
					startRotation(o.ProjectDir, p.Copies)
				}
			}
		}
	}
}
func (vm *viewModel) saveDisplay() {
	dir := vm.sessions.store.Dir
	if vm.desk.futureDisplay {
		vm.desk.problem = "Settings from a newer version. Changes apply to this window only."
		vm.redraw()
		return
	}
	if dir != "" {
		b, _ := json.Marshal(vm.desk.prefs)
		err := os.MkdirAll(dir, 0700)
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, "display.json"), b, 0600)
		}
		if err != nil {
			vm.desk.problem = "Could not save display settings."
		}
	}
	for other := range vm.links {
		if other != vm && dir != "" && other.sessions.store.Dir == dir {
			other.desk.prefs = vm.desk.prefs
		}
	}
	vm.redraw()
}
func (vm *viewModel) deskPages() []string {
	if vm.home {
		return []string{"Projects", "Items", "Queue", "Watch", "Trends", "Display"}
	}
	pages := itemPages(vm.targets && vm.canCraft())
	if vm.practice {
		pages = []string{"Valuation"}
	}
	for _, p := range itemPanels {
		if vm.panelAvailable(p.panel) {
			pages = append(pages, p.page)
		}
	}
	if vm.practice {
		pages = append(pages, "Plan", "Goals", "Compare", "Sandbox")
	}
	return pages
}
func itemPages(craft bool) []string {
	var pages []string
	if craft {
		pages = append(pages, "Plan", "Progress", "Goals", "Compare")
	}
	pages = append(pages, "Valuation", "Decide", "Evidence")
	if craft {
		pages = append(pages, "Potential", "Sandbox", "Recreate")
	}
	return append(pages, "Character", "Build goals", "Opportunities", "Items", "Queue", "Projects", "Watch", "Trends", "Roll log", "Display")
}
func (vm *viewModel) toggleWorkspace() {
	vm.cancelKeyTest()
	d := &vm.desk
	if vm.res == nil {
		if !vm.Done && vm.item != nil {
			d.pendingOpen = !d.pendingOpen || d.find.active
			d.find = commandSearch{}
			vm.redraw()
		}
		return
	}
	if d.open {
		d.find = commandSearch{}
		d.open = false
		vm.pinned = d.wasPinned
		vm.cancelJob()
		vm.redraw()
		return
	}
	d.wasPinned = vm.pinned
	vm.pinned, d.open = true, true
	pages := vm.deskPages()
	if !slices.Contains(pages, d.page) {
		if d.page == "Filters" && d.items.review != nil {
			d.items.problem = "Search filters unavailable for this check. Showing the unfiltered estimate."
			d.page = "Valuation"
		} else {
			d.page = pages[0]
		}
	}
	if vm.openTargets != nil && vm.targets && vm.canCraft() {
		vm.openTargets()
	}
	vm.redraw()
}
func (vm *viewModel) changePage(name string) {
	if vm.practice && !slices.Contains(vm.deskPages(), name) {
		return
	}
	vm.cancelKeyTest()
	vm.desk.find = commandSearch{}
	vm.remember(vm.currentPanel(), name)
	if name == "Inventory" {
		name = "Items"
		vm.desk.inventory.open = true
	} else if name == "Items" {
		vm.desk.inventory.open = false
	}
	if vm.desk.page != name {
		if !vm.desk.readOnly {
			vm.cancelJob()
		}
		vm.desk.problem = ""
	}
	vm.desk.page = name
	if name == "Crafts" && vm.startAdvice != nil {
		vm.startAdvice()
	}
	if name == "Queue" {
		vm.desk.queue.loaded = false
	}
	vm.desk.settings.confirm = ""
	if name == "Trends" {
		vm.desk.trend.loaded = false
	}
	if name == "Display" {
		vm.desk.settings.loaded = false
	}
	vm.redraw()
}
func (vm *viewModel) deskNav() []formRow {
	if vm.desk.find.active {
		if vm.practice {
			return []formRow{buttons(button("Esc   Back to "+vm.pageTitle(vm.currentPanel()), vm.toggleCommands))}
		}
		return []formRow{buttons(button("Esc   Back to "+vm.pageTitle(vm.currentPanel()), vm.toggleCommands), button("Settings", func() { vm.goPanel("Display") }))}
	}
	if vm.companionOpen() {
		return []formRow{buttons(button("Full workspace", func() { vm.changePage("Progress") }), button("Stop following", func() { vm.desk.prefs.Companion = ""; vm.desk.page = "Progress"; vm.saveDisplay() }))}
	}
	tabs := vm.workspaceTabs()
	if vm.practice {
		return []formRow{buttons(tabs[:min(len(tabs), 5)]...), buttons(append(tabs[min(len(tabs), 5):], button("Back", vm.back), button("F1  Find", vm.toggleCommands))...)}
	}
	var rows []formRow
	if vm.desk.items.preview {
		rows = append(rows, warning("Saved copy · check the actual item before crafting or recording a step."))
	}
	if v := vm.desk.items.problem; v != "" {
		rows = append(rows, warning(v))
	}
	if !vm.home && !vm.desk.prefs.Dashboard.Compact {
		return vm.sectionNav(rows)
	}
	tabs = append(tabs, vm.headerActions()...)
	per := len(tabs)
	if per > 8 || per > 5 && (vm.desk.prefs.Large || vm.desk.prefs.Width < 1050) {
		per = min(7, (per+1)/2)
	}
	for group := range slices.Chunk(tabs, per) {
		rows = append(rows, buttons(group...))
	}
	return rows
}
func (vm *viewModel) planSummary() string {
	s := &vm.target
	switch {
	case !vm.canSpend():
		return "Paused · review this item and your remaining budget"
	case vm.guideActive():
		if vm.sessions.guide.name == "" {
			return "Copilot · pause spending"
		}
		a := vm.sessions.guide
		return "Next · " + a.name + " · " + sessionAmount(a.price) + " now · " + targetOdds(a.chance) + " to finish"
	case s.loading:
		return "Loading available modifiers…"
	case s.solving:
		return "Comparing routes…"
	case s.problem != "":
		return "Paused · " + s.problem
	case s.result.Complete:
		return "All goals met · no more currency needed"
	case len(s.routes()) == 0 && len(s.result.Routes) > 0:
		return s.noSafeMessage()
	case len(s.routes()) == 0 && s.result.Message != "":
		return s.result.Message
	case len(s.routes()) == 0 && (len(s.result.Marks) > 0 || len(s.result.Strategies) > 0):
		return "Only uncertain or permanent options found. Review the league options below."
	case len(s.routes()) == 0 && s.selectedCount() > 0:
		return vm.blockedReason()
	case len(s.routes()) == 0:
		return "Pick a modifier on the right to see your next craft."
	}
	r := s.routes()[0]
	name := "Success per try"
	if s.result.Partial {
		name = "Progress"
	}
	if r.Estimated {
		name = "Estimated " + strings.ToLower(name)
	}
	reserve := "Cost unknown"
	if r.Known {
		reserve = "Up to " + vm.targetCost(r.MaxCost) + " per try"
	}
	first := ""
	if len(r.Steps) > 0 {
		title, _, _ := strings.Cut(r.Steps[0], "\n")
		if title != "" {
			prefix := "Start with "
			if !r.Known || r.Estimated || r.Loss > 0 || s.result.Partial {
				prefix = "Preview only · "
			}
			first = prefix + title + "   ·   "
		}
	}
	return fmt.Sprintf("%s%s %s   ·   %s   ·   %s at most", first, name, targetOdds(r.Chance), reserve, plural(r.Depth, "step", "steps"))
}
func (vm *viewModel) deskRows() (left, right []formRow) {
	d := &vm.desk
	if d.find.active {
		switch d.find.tool {
		case "Layout":
			return vm.layoutRows(), []formRow{heading("Workspace defaults"), hint("These controls apply to " + vm.pageTitle(vm.currentPanel()) + ". Adjust the default size and appearance in Settings."), primary("Open Settings", func() { vm.goPanel("Display") })}
		case "Activity":
			return vm.runningRows(), vm.alertRows()
		}
		return vm.commandRows()
	}
	switch d.page {
	case "Roll log":
		left, right = vm.rollRows()
	case "Filters":
		left, right = vm.filterRows()
	case "Valuation":
		left, right = vm.valuationRows()
	case "Companion":
		left = vm.companionRows()
	case "Trends":
		left, right = vm.trendRows()
	case "Queue":
		left, right = vm.queueRows()
	case "Items":
		if d.inventory.open {
			left, right = vm.inventoryRows()
		} else {
			left, right = vm.itemsRows()
		}
	case "Progress":
		left, right = vm.progressRows()
	case "Watch":
		left, right = vm.watchRows()
	case "Projects":
		if vm.home {
			return vm.homeRows()
		}
		left, right = vm.projectRows()
	case "Opportunities":
		left, right = vm.opportunityRows()
	case "Build goals":
		left, right = vm.aimRows()
	case "Character":
		left, right = vm.characterRows()
	case "Recreate":
		left, right = vm.reverseRows()
	case "Sandbox":
		left, right = vm.sandboxRows()
	case "Decide":
		left, right = vm.decisionRows()
	case "Evidence":
		left, right = vm.evidenceRows()
	case "Potential":
		left, right = vm.potentialRows()
	case "Goals":
		left, right = vm.goalsRows()
	case "Compare":
		left, right = vm.compareRows()
	default:
		p := &d.prefs
		left = []formRow{heading("Workspace size"), hint("Choose a size that leaves room for the game. The window fits within the current monitor.")}
		for _, size := range []deskPrefs{{Width: 940, Height: 640}, {Width: 1120, Height: 780}, {Width: 1360, Height: 920}} {
			left = append(left, buttons(formButton{fmt.Sprintf("%d × %d", size.Width, size.Height), func() { p.Width, p.Height = size.Width, size.Height; vm.saveDisplay() }, p.Width == size.Width}))
		}
		right = []formRow{heading("Readability"), callout("Preview · 96% increased Energy Shield"), buttons(formButton{"Standard text", func() { p.Large = false; vm.saveDisplay() }, !p.Large}, formButton{"Large text", func() { p.Large = true; vm.saveDisplay() }, p.Large}), buttons(formButton{"Opaque", func() { p.Dim = false; vm.saveDisplay() }, !p.Dim}, formButton{"Slightly transparent", func() { p.Dim = true; vm.saveDisplay() }, p.Dim}), hint("Press F3 to switch between this workspace and the price popup. The workspace stays open when you move the cursor away.")}
		left = append(left, hint("Press F1 on any page to resize and place it, or open a separate window."))
		left = append(left, hint("Open Setup & search to test the price shortcut, practice offline or change startup."))
		right = append(right, vm.shortcutRows()...)
		left, right = vm.settingsRows(left, right)
	}
	if d.problem != "" {
		left = append([]formRow{warning(d.problem)}, left...)
	}
	if d.job != "" && d.jobPage == vm.currentPanel() {
		left = append([]formRow{heading(d.job), buttons(button("Cancel", func() { vm.cancelJob(); vm.redraw() }))}, left...)
	}
	return
}
func (vm *viewModel) cancelJob() {
	d := &vm.desk
	if d.cancel != nil {
		d.cancel()
		d.cancel = nil
	}
	d.job, d.jobPage, d.readOnly = "", "", false
	d.serial++
}
func (vm *viewModel) runJob(name string, work func(context.Context) (func(), error)) {
	vm.startJob(name, false, work)
}
func (vm *viewModel) startJob(name string, readOnly bool, work func(context.Context) (func(), error)) {
	vm.cancelJob()
	d := &vm.desk
	d.job, d.problem, d.jobPage, d.readOnly = name, "", vm.currentPanel(), readOnly
	quote := vm.res
	id := d.serial
	ctx, cancel := context.WithCancel(vm.workCtx)
	d.cancel = cancel
	vm.redraw()
	go func() {
		apply, err := work(ctx)
		vm.post(func() {
			if d.serial != id || ctx.Err() != nil {
				return
			}
			vm.cancelJob()
			if readOnly && vm.res != quote {
				vm.redraw()
				return
			}
			if err != nil {
				d.problem = err.Error()
			} else if apply != nil {
				apply()
			}
			vm.redraw()
		})
	}()
}

func rankName(o craft.Objective) string {
	switch o {
	case craft.Safe:
		return "Protect tiers"
	case craft.Potential:
		return "Chance per try"
	}
	return string(o)
}

// A reserve is actionable. Entering the displayed number back into a
// budget must leave enough for the longest branch, even after rounding.
func (vm *viewModel) reserveCost(amount float64) string {
	if amount >= 1e-9 && amount < 1e15 {
		scale := math.Pow10(2 - int(math.Floor(math.Log10(amount))))
		rounded := math.Ceil(math.Nextafter(amount*scale, 0)) / scale
		if amount == math.Trunc(amount) && amount < 100000 {
			rounded = amount
		}
		return vm.targetCost(rounded)
	}
	if amount > 0 && finite(amount) {
		return decimal(amount) + " div"
	}
	return vm.targetCost(amount)
}

func (vm *viewModel) compareRows() ([]formRow, []formRow) {
	d := &vm.desk
	v := &d.retries
	mode := func(recovery bool) func() {
		return func() {
			vm.cancelJob()
			d.problem = ""
			d.tree = branchView{}
			v.visible = recovery
			vm.redraw()
		}
	}
	tree := d.tree.route != nil
	inspect := func() {
		if tree && d.tree.generation == vm.target.generation {
			vm.inspectRoute(*d.tree.route)
			return
		}
		if routes := vm.target.routes(); len(routes) > 0 {
			vm.inspectRoute(routes[0])
		} else {
			vm.inspectRoute(craft.TargetRoute{})
		}
	}
	left := []formRow{buttons(formButton{"Compare routes", mode(false), !v.visible && !tree}, formButton{"Roll tree", inspect, tree && d.tree.trials == nil}, formButton{"Recover from misses", mode(true), v.visible})}
	if tree {
		return vm.branchRows(left)
	}
	left = append(left, heading("Costs in divine · 0 budget means unlimited"), field("Available budget in divine", &d.budget, "0 means no limit"), field("First item cost", &d.base, "0 if already owned"))
	if v.visible {
		if !vm.canSpend() {
			return left, []formRow{warning("Review the project budget and Keep locks before spending.")}
		}
		rows := vm.retryRows()
		if len(rows) == 0 {
			return left, []formRow{hint("Choose your goals in Plan and wait for the calculation to finish."), buttons(button("Open Plan", func() { vm.changePage("Plan") }))}
		}
		return append(left, hint("This search uses one item. The budget includes buying it. No replacement costs or resale proceeds are assumed.")), rows
	}
	left = append(left, field("Replacement item cost", &d.replacement, "Leave blank for one item only"), field("Recovery value after a miss", &d.salvage, "0"), field("Expected resale value", &d.finished, "Unknown"), hint("Protect tiers excludes estimates and matched tier loss. Other rankings can include risks."))
	var opts []formButton
	for _, obj := range []craft.Objective{craft.Safe, craft.Cheapest, craft.Fastest, craft.Budget, craft.Profit, craft.Potential} {
		opts = append(opts, formButton{rankName(obj), func() {
			e := craft.Economics{ReplacementKnown: d.replacement != "", FinishedKnown: d.finished != ""}
			for val, raw := range map[*float64]string{&e.Initial: d.base, &e.Replacement: d.replacement, &e.Budget: d.budget, &e.Salvage: d.salvage, &e.Finished: d.finished} {
				if raw == "" {
					continue
				}
				v, err := readAmount(raw)
				if err != nil {
					d.problem = err.Error()
					vm.redraw()
					return
				}
				*val = v
			}
			if e.ReplacementKnown && e.Salvage > e.Replacement {
				d.problem = "Recovery exceeds the replacement cost. Check both amounts."
				vm.redraw()
				return
			}
			d.objective, d.econ, d.problem = obj, e, ""
			d.flex.checked = false
			vm.redraw()
		}, d.objective == obj})
	}
	for _, b := range opts {
		if b.active {
			left = append(left, buttons(button("Update comparison", b.action)))
		}
	}
	for group := range slices.Chunk(opts, 3) {
		left = append(left, buttons(group...))
	}
	right := []formRow{heading(rankName(d.objective) + " · last applied inputs"), hint("Budgets reserve the maximum for every try. Averages include early stops.")}
	if !d.econ.ReplacementKnown {
		right = append(right, hint("One item only. Enter a replacement cost to compare repeated attempts."))
	}
	if !vm.canSpend() {
		return left, right
	}
	effective, err := vm.limitTrialBudget(d.econ)
	if err != nil {
		return left, append(right, warning(err.Error()))
	}
	if effective.Budget != d.econ.Budget {
		right = append(right, fact("Remaining project limit", vm.targetCost(effective.Budget)))
	}
	ps := vm.target.result.Policies(d.objective, effective)
	if len(ps) == 0 {
		return left, append(right, hint("Select goals in Plan first. Complete, priced routes must fit your budget. Profit also needs a resale price and any replacement cost."))
	}
	for i, p := range ps[:min(len(ps), 8)] {
		r, risk := p.Route, p.Risk
		if len(r.Steps) == 0 {
			continue
		}
		action, detail, _ := strings.Cut(r.Steps[0], "\n")
		right = append(right, heading(fmt.Sprintf("%d. %s", i+1, action)))
		if strings.HasPrefix(detail, "Adds ") {
			right = append(right, hint(detail))
		}
		if r.Estimated {
			right = append(right, warning("Estimated odds"))
		}
		if r.Loss > 0 {
			right = append(right, warning("Matched tier at risk · "+targetChance(r.Loss)))
			if d.econ.ReplacementKnown {
				right = append(right, hint("Comparison assumes a replacement after any miss. Simulation stops at the first lost tier."))
			}
		}
		right = append(right, fact("Success on this item", targetOdds(r.Chance)), fact("Reserve for one attempt", vm.reserveCost(r.MaxCost+d.econ.Initial)))
		if risk.BudgetSet {
			right = append(right, fact("Chance within budget", targetOdds(risk.WithinBudget)))
		}
		if risk.AllCostsKnown {
			right = append(right, fact("Average spend to finish", vm.targetCost(risk.Average)))
		} else {
			right = append(right, fact("Average spend this try", vm.targetCost(d.econ.Initial+r.Cost)))
		}
		if risk.AllCostsKnown && r.Chance < 1 {
			right = append(right, fact("Budget for 50% chance", vm.reserveCost(risk.Median)), fact("Budget for 90% chance", vm.reserveCost(risk.P90)))
		}
		if d.objective == craft.Fastest {
			right = append(right, fact("Actions per success across copies", fmt.Sprintf("%.2f", risk.ExpectedActions)))
		}
		if risk.ProfitKnown {
			right = append(right, fact("Expected margin", fmt.Sprintf("%+.4g div", risk.Profit)))
		}
		right = append(right, buttons(button("View these steps", func() {
			s := &vm.target
			s.startOver()
			s.preferOdds = false
			s.compareEstimates = r.Estimated
			s.allowLoss = r.Loss > 0
			s.chosenRoute = &r
			vm.sessions.browse = vm.sessions.current != nil
			vm.changePage("Plan")
		}), button("Explore this route", func() { vm.inspectRoute(r) })))
		if len(r.Forecast) == len(r.Steps) && len(r.StepCosts) == len(r.Steps) && !vm.target.solving {
			right = append(right, buttons(button("Simulate budget", func() { vm.startTrials(r) })))
		}
	}
	return left, right
}
