//go:build !windows

package ui

import (
	"fmt"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"pricerth/internal/craft"
)

// Keep the editable widget alive across searches, selections and async
// completions so the cursor and input method stay with the player.
type targetWidgets struct {
	preview   *gtk.ScrolledWindow
	showMarks bool
	summary   *gtk.Label
	search    *gtk.Entry
	routes    *gtk.ScrolledWindow
	sides     [2]*gtk.ScrolledWindow
	titles    [2]*gtk.Label
}

func (o *overlay) targetsWidth() int {
	const wanted = 940
	if o.place.haveArea {
		return min(wanted, max(overlayWideWidth, o.place.area.W-2*screenMargin))
	}
	return wanted
}

func targetButton(text, style string, action func()) *gtk.Button {
	b := gtk.NewButton()
	b.SetFocusable(false)
	b.AddCSSClass("target-button")
	b.AddCSSClass(style)
	l := label(text, "target-button-label")
	l.SetXAlign(.5)
	b.SetChild(l)
	b.ConnectClicked(action)
	return b
}

func targetScroll(height int) *gtk.ScrolledWindow {
	sw := gtk.NewScrolledWindow()
	sw.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	sw.SetMinContentHeight(height)
	sw.SetMaxContentHeight(height)
	sw.SetVExpand(true)
	return sw
}

func (o *overlay) targetsPanel(limit int) gtk.Widgetter {
	return o.planPanel(limit, false)
}

func (o *overlay) planPanel(limit int, narrow bool) gtk.Widgetter {
	v := &targetWidgets{search: gtk.NewEntry()}
	o.targetView = v
	s := &o.vm.target
	grid := gtk.NewBox(gtk.OrientationHorizontal, 0)
	if narrow {
		grid = gtk.NewBox(gtk.OrientationVertical, 2)
		limit = (limit - 6) / 2
	}
	grid.AddCSSClass("target-panel")
	grid.SetHomogeneous(true)
	left := gtk.NewBox(gtk.OrientationVertical, 8)
	left.AddCSSClass("target-left")
	lhead := gtk.NewBox(gtk.OrientationHorizontal, 8)
	title := label("Craft steps and cost", "target-title")
	title.SetHExpand(true)
	lhead.Append(title)
	if o.opts.TargetBudget > 0 && o.vm.sessions.current == nil {
		lhead.Append(label("Budget "+o.vm.targetCost(o.opts.TargetBudget), "target-caption"))
	}
	left.Append(lhead)
	offset := 50
	if o.vm.desk.open && (!narrow || limit >= 260) {
		v.summary = wrapped(o.vm.planSummary(), "target-head")
		left.Append(v.summary)
		offset += 36
	}
	v.routes = targetScroll(max(82, limit-offset))
	left.Append(v.routes)
	right := gtk.NewBox(gtk.OrientationVertical, 7)
	right.AddCSSClass("target-right")
	if narrow {
		grid.Append(right)
		grid.Append(left)
	} else {
		grid.Append(left)
		grid.Append(right)
	}
	if o.vm.desk.open {
		o.form(right, []formRow{o.vm.planTabs()})
		if s.previewTab != "" {
			v.preview = targetScroll(max(82, limit-75))
			right.Append(v.preview)
			o.refreshTargets(true)
			if o.deskScroll != nil {
				o.restoreScroll(v.routes, &o.deskScroll[0])
			}
			return grid
		}
		limit -= 40
	}
	bar := gtk.NewBox(gtk.OrientationHorizontal, 6)
	if s.searchSide != "" {
		v.search.SetPlaceholderText("Search " + s.searchSide + " · type to filter")
		bar.Append(targetButton("Both sides", "target-reset", func() { s.searchSide = ""; o.vm.redraw() }))
	} else {
		v.search.SetPlaceholderText("Search modifiers · fire res, es, dex")
	}
	v.search.SetMaxLength(100)
	v.search.SetHExpand(true)
	v.search.AddCSSClass("target-search")
	v.search.SetText(s.query)
	v.search.SetPosition(-1)
	v.search.ConnectChanged(func() {
		if o.targetView != v || o.closed.Load() {
			return
		}
		s.query = v.search.Text()
		s.editing = ""
		o.refreshGoalLists()
	})
	bar.Append(v.search)
	bar.Append(targetButton("Reset", "target-reset", func() {
		s.reset()
		v.search.SetText("")
		o.solveGoals()
		o.vm.redraw()
	}))
	right.Append(bar)
	var sides *gtk.Box
	if narrow {
		sides = gtk.NewBox(gtk.OrientationHorizontal, 12)
		sides.SetHomogeneous(true)
		right.Append(sides)
	}
	for i, name := range []string{"Prefixes", "Suffixes"} {
		pane := right
		size := max(30, (limit-130)/2)
		if narrow {
			pane = gtk.NewBox(gtk.OrientationVertical, 4)
			sides.Append(pane)
			size = max(32, limit-96)
		}
		v.titles[i] = label(name, "target-side")
		pane.Append(v.titles[i])
		v.sides[i] = targetScroll(size)
		pane.Append(v.sides[i])
	}
	o.refreshTargets(true)
	if o.vm.desk.open && o.deskScroll != nil {
		for i, s := range []*gtk.ScrolledWindow{v.routes, v.sides[0], v.sides[1]} {
			o.restoreScroll(s, &o.deskScroll[i])
		}
	}
	return grid
}

func (o *overlay) refreshTargets(lists bool) {
	if o.vm.desk.open && o.vm.renderPage() != "Plan" {
		o.render()
		return
	}
	v := o.targetView
	if v == nil {
		return
	}
	if v.summary != nil {
		v.summary.SetText(o.vm.planSummary())
	}
	if v.preview != nil {
		out := gtk.NewBox(gtk.OrientationVertical, 10)
		out.AddCSSClass("workspace-pane")
		o.form(out, o.vm.previewRows())
		v.preview.SetChild(out)
	} else if lists {
		o.refreshGoalLists()
	}
	v.routes.SetChild(o.routeList(0))
	v.routes.VAdjustment().SetValue(0)
}

func (o *overlay) refreshGoalLists() {
	v := o.targetView
	if v == nil {
		return
	}
	if v.preview != nil {
		return
	}
	s := &o.vm.target
	for i, side := range []string{"prefix", "suffix"} {
		used, limit := s.slots(side)
		matches := s.matches(side)
		name := []string{"Prefixes", "Suffixes"}[i]
		if limit > 0 {
			name += fmt.Sprintf("   %d / %d planned", used, limit)
			removed := 0
			for _, id := range s.remove {
				if s.mod(id).Side == side {
					removed++
				}
			}
			if removed > 0 {
				name += fmt.Sprintf("    ·    %d to remove", removed)
			}
		}
		v.titles[i].SetText(name)
		content := gtk.NewBox(gtk.OrientationVertical, 3)
		draw := func(m craft.TargetMod) {
			tier, added := s.chosen(m.ID)
			content.Append(o.targetChoice(m, added, tier))
			if s.editing == m.ID && s.canTier(m) {
				content.Append(o.tierButtons(m, tier, added))
			}
		}
		// Keep the tier buttons in view when changing a lower row.
		if m := s.mod(s.editing); m.Side == side {
			draw(m)
		}
		for _, m := range s.mods {
			if m.Side == side && m.ID != s.editing && s.intent(m.ID) != "" {
				draw(m)
			}
		}
		switch {
		case s.searchSide != "" && side != s.searchSide:
			content.Append(wrapped("Select Both sides to search here.", "target-caption"))
		case s.loading:
			content.Append(wrapped("Reading the modifier pool…", "target-caption"))
		case s.backend == nil:
			content.Append(wrapped("Unavailable for this item.", "target-caption"))
		default:
			for _, m := range matches {
				if m.ID != s.editing && (m.Current || used < limit) {
					draw(m)
				}
			}
			if used >= limit {
				content.Append(wrapped("All "+side+" slots are assigned.", "target-caption"))
			} else if len(matches) == 0 {
				content.Append(wrapped("No other matching "+side+".", "target-caption"))
			}
		}
		v.sides[i].SetChild(content)
		v.sides[i].VAdjustment().SetValue(0)
	}
}

func (o *overlay) targetChoice(m craft.TargetMod, added bool, tier int) gtk.Widgetter {
	s := &o.vm.target
	intent := s.intent(m.ID)
	name := targetLabel(m, tier, added)
	if m.Current && !added && m.CurrentTier > 0 {
		name = fmt.Sprintf("T%d  %s", m.CurrentTier, name)
	}
	if added && len(m.Tiers) == 0 {
		name += " · No tier data"
	}
	text := wrapped(name, "target-text")
	text.SetHExpand(true)
	// Give long hybrid stats the full row. On narrow screens the three
	// actions for an existing roll can otherwise leave only a few letters.
	orientation := gtk.OrientationHorizontal
	if !m.Fractured && (o.targetsWidth() < 780 || strings.Contains(name, " · ")) {
		orientation = gtk.OrientationVertical
	}
	row := gtk.NewBox(orientation, 5)
	row.AddCSSClass("target-choice")
	if intent != "" {
		row.AddCSSClass("target-picked")
	}
	row.Append(text)
	if m.Fractured {
		row.Append(label("Locked", "target-current"))
		return row
	}
	actions := row
	if orientation == gtk.OrientationVertical {
		actions = gtk.NewBox(gtk.OrientationHorizontal, 5)
		actions.SetHAlign(gtk.AlignEnd)
		row.Append(actions)
	}
	used, limit := s.slots(m.Side)
	if s.canTier(m) {
		text := tierButtonName(tier)
		if added && tier == 0 {
			text = tierName(0)
		}
		actions.Append(o.tierButton(m, text))
	}
	options := []string{"Add"}
	if m.Current && !added {
		options = []string{"Keep", "Remove"}
	}
	for _, action := range options {
		if action == "Keep" && intent != "Keep" && used >= limit {
			continue
		}
		word := action
		if intent == action {
			switch action {
			case "Keep":
				word = "✓ Keep"
			case "Remove":
				word = "✓ Remove"
			case "Add":
				word = "Added ×"
			}
		}
		b := targetButton(word, "target-intent", func() {
			if s.setIntent(m.ID, action) {
				o.solveGoals()
			}
		})
		b.SetVAlign(gtk.AlignCenter)
		if intent == action {
			b.AddCSSClass("intent-" + strings.ToLower(action))
		}
		actions.Append(b)
	}
	return row
}

func (o *overlay) tierButton(m craft.TargetMod, text string) *gtk.Button {
	s := &o.vm.target
	if s.editing == m.ID {
		text += " ▴"
	} else {
		text += " ▾"
	}
	b := targetButton(text, "target-tier", func() {
		s.toggleTier(m)
		o.refreshGoalLists()
	})
	b.SetVAlign(gtk.AlignCenter)
	return b
}

func (o *overlay) tierButtons(m craft.TargetMod, current int, added bool) gtk.Widgetter {
	g := gtk.NewBox(gtk.OrientationVertical, 4)
	g.AddCSSClass("target-facts")
	g.Append(wrapped("Choose a minimum tier", "target-head"))
	g.Append(wrapped(tierHelp, "target-caption"))
	if m.Current {
		g.Append(wrapped("A tier goal can reroll this modifier. Keep protects the exact roll.", "target-warning"))
	}
	for _, t := range tierOptions(m) {
		b := targetButton("", "target-grade", func() {
			if o.vm.target.setTier(m.ID, t) {
				o.solveGoals()
			}
		})
		row := gtk.NewBox(gtk.OrientationHorizontal, 8)
		tier := label(tierName(t), "target-button-label")
		tier.SetSizeRequest(65, -1)
		row.Append(tier)
		row.Append(wrapped(tierRange(m, t), "target-text"))
		b.SetChild(row)
		if added && current == t {
			b.AddCSSClass("active")
		}
		g.Append(b)
	}
	return g
}

func targetFact(title, value string) *gtk.Box {
	row := gtk.NewBox(gtk.OrientationHorizontal, 12)
	t := wrapped(title, "target-caption")
	t.SetHExpand(true)
	row.Append(t)
	row.Append(label(value, "target-amount"))
	return row
}

// Keep the roll the player just chose in view when the history grows.
// Wait for GTK to wrap the instructions before measuring their position.
func (o *overlay) focusPlanStep(out, row *gtk.Box) {
	v := o.targetView
	row.AddTickCallback(func(gtk.Widgetter, frameClocker) bool {
		if o.closed.Load() || o.targetView != v {
			return false
		}
		if row.Width() == 0 {
			return true
		}
		if b, ok := row.ComputeBounds(out); ok {
			adj := v.routes.VAdjustment()
			adj.SetValue(max(0, float64(b.Y())-adj.PageSize()/6))
		}
		return false
	})
}

func (o *overlay) routeChoices(out *gtk.Box, r craft.TargetRoute, step shownStep) {
	s := &o.vm.target
	refresh := func(number int) {
		if v := o.targetView; v != nil {
			v.routes.SetChild(o.routeList(number))
		}
	}
	if len(s.path) > 0 {
		bar := gtk.NewBox(gtk.OrientationHorizontal, 6)
		bar.Append(targetButton("← Back", "target-grade", func() {
			s.back()
			refresh(len(s.steps(r)))
		}))
		bar.Append(targetButton("Start over", "target-grade", func() {
			s.startOver()
			o.refreshTargets(false)
		}))
		out.Append(bar)
	}
	if len(step.choices) == 0 {
		return
	}
	out.Append(wrapped("Choose a result to see the next steps", "target-head"))
	if step.choiceTotal > len(step.choices) {
		bar := gtk.NewBox(gtk.OrientationHorizontal, 6)
		end := step.choiceStart + len(step.choices)
		if step.choiceStart > 0 {
			bar.Append(targetButton("← Previous", "target-grade", func() {
				s.pageChoices(-1)
				refresh(step.number)
			}))
		}
		bar.Append(label(fmt.Sprintf("%d–%d of %d", step.choiceStart+1, end, step.choiceTotal), "target-caption"))
		if end < step.choiceTotal {
			bar.Append(targetButton("Next →", "target-grade", func() {
				s.pageChoices(1)
				refresh(step.number)
			}))
		}
		out.Append(bar)
	}
	for i, c := range step.choices {
		b := targetButton("", "target-grade", func() {
			s.choose(i)
			refresh(step.number)
		})
		b.SetChild(wrapped(choiceText(c), "target-button-label"))
		out.Append(b)
	}
}

func (o *overlay) routeList(focusStep int) gtk.Widgetter {
	vm := o.vm
	s := &vm.target
	out := gtk.NewBox(gtk.OrientationVertical, 5)
	out.AddCSSClass("target-body")
	note := func(t string) { out.Append(wrapped(t, "target-caption")) }
	heading := func(t string) { out.Append(wrapped(t, "target-head")) }
	o.form(out, vm.sessionRows())
	if !vm.canSpend() || vm.guideActive() || vm.sessions.editing && vm.sessions.current != nil {
		return out
	}
	routes := s.routes()
	if s.selectedCount() > 0 {
		note(fmt.Sprintf("Keep %d    ·    Remove %d    ·    Add %d", len(s.keep), len(s.remove), len(s.goals)))
	}
	if s.protectable() {
		toggle := gtk.NewBox(gtk.OrientationHorizontal, 6)
		for i, word := range []string{"Protect matched tiers", "Allow tier loss"} {
			b := targetButton(word, "target-grade", func() { s.allowLoss = i == 1; s.startOver(); o.refreshTargets(false) })
			b.SetHExpand(true)
			if s.allowLoss == (i == 1) {
				b.AddCSSClass("active")
			}
			toggle.Append(b)
		}
		out.Append(toggle)
	}
	switch {
	case s.loading:
		heading("Finding modifiers for this base…")
		note("You can start typing while the list loads.")
		return out
	case s.problem != "":
		if !vm.planHeaderVisible() {
			heading("No route available")
			note(s.problem)
		}
		return out
	case s.selectedCount() == 0:
		o.form(out, vm.planStartRows())
		return out
	case s.solving:
		heading("Comparing routes…")
		note("Checking the selected modifiers together, including the cost of unsuccessful attempts.")
		return out
	case s.result.Complete:
		heading("No changes needed")
		note(s.result.Message)
		out.Append(targetFact("No craft needed", vm.targetCost(0)))
		return out
	case len(s.result.Routes) == 0 && len(s.result.Marks) == 0 && len(s.result.Strategies) == 0:
		if !vm.planHeaderVisible() {
			note(vm.blockedReason())
		}
		return out
	}
	if s.hasEstimates() {
		text := "Compare estimated rolls"
		if s.compareEstimates {
			text = "Show verified rolls only"
		}
		out.Append(targetButton(text, "target-grade", func() { s.compareEstimates = !s.compareEstimates; s.startOver(); o.refreshTargets(false) }))
	}
	for _, seq := range s.result.Recovery {
		heading(seq.Title + " · " + seq.Evidence)
		for _, line := range seq.Steps {
			note(line)
		}
		note(seq.Detail)
		if seq.Known {
			out.Append(targetFact("Spending limit", vm.targetCost(seq.Cost)))
		}
		if seq.OddsKnown {
			out.Append(targetFact("Chance before limit", targetOdds(seq.Chance)))
		}
	}
	if len(s.result.Marks)+len(s.result.Strategies) > 0 {
		if len(routes) > 0 {
			switcher := gtk.NewBox(gtk.OrientationHorizontal, 6)
			for i, word := range []string{"Ordinary crafts", "League options"} {
				b := targetButton(word, "target-grade", func() { o.targetView.showMarks = i == 1; o.refreshTargets(false) })
				b.SetHExpand(true)
				if o.targetView.showMarks == (i == 1) {
					b.AddCSSClass("active")
				}
				switcher.Append(b)
			}
			out.Append(switcher)
		}
		if len(routes) == 0 || o.targetView.showMarks {
			if len(routes) == 0 {
				note("No ordinary route meets these constraints.")
			}
			for _, g := range s.result.Strategies {
				heading(g.Title + " · " + g.Evidence)
				for i, step := range g.Steps {
					note(fmt.Sprintf("%d. %s", i+1, step))
				}
				if g.Known {
					out.Append(targetFact("Materials", vm.targetCost(g.Cost)))
				} else {
					note("Total cost unknown")
				}
				if g.OddsKnown {
					out.Append(targetFact("Estimated chance", targetOdds(g.Chance)))
				}
				out.Append(wrapped(g.Detail, "target-warning"))
			}
			if len(s.result.Marks) == 0 {
				return out
			}
			heading("Permanent replacement · Forgemark")
			note("1. Use one material below to mark " + s.result.MarkTarget + ".")
			note("2. Use the Reforging Bench. Only the marked modifier changes.")
			out.Append(wrapped("The replacement is fractured even if you miss your target.", "target-warning"))
			if len(s.goals) == 0 {
				note("Removal succeeds if the unwanted modifier stays off the item.")
			}
			out.Append(targetFact("Material", "Rough chance   ·   Cost per use"))
			for _, m := range s.result.Marks {
				cost := "Unknown"
				if m.Known {
					cost = vm.targetCost(m.Cost)
				}
				out.Append(targetFact(m.Name, targetChance(m.Chance)+"    ·    "+cost))
			}
			note("Estimated from ordinary rolls on the same side. The bench weights are unknown.")
			return out
		}
	}
	if len(routes) == 0 {
		if !vm.planHeaderVisible() {
			note(s.noSafeMessage())
		}
		return out
	}
	r := routes[0]
	title := "Highest chance on one item"
	if r.Estimated {
		heading("Estimated rolls · comparison only")
	}
	chance := "All goals in one try"
	if !r.Known {
		title = "Highest chance · cost unknown"
	}
	if s.result.Partial {
		title = "First step toward your goals"
		chance = "Chance of progress"
	}
	if s.chosenRoute != nil {
		heading("Selected in Compare")
		out.Append(targetButton("Return to recommended route", "target-grade", func() {
			s.startOver()
			s.preferOdds = true
			s.allowLoss = false
			s.compareEstimates = false
			o.refreshTargets(false)
		}))
	} else if bestOdds(s.availableRoutes()) != 0 && !s.result.Partial {
		bar := gtk.NewBox(gtk.OrientationHorizontal, 6)
		for i, word := range priorities {
			b := targetButton(word, "target-grade", func() { s.preferOdds = i == 1; s.startOver(); o.refreshTargets(false) })
			b.SetHExpand(true)
			if s.preferOdds == (i == 1) {
				b.AddCSSClass("active")
			}
			bar.Append(b)
		}
		out.Append(bar)
	} else {
		heading(title)
	}
	if s.result.Partial {
		note(s.result.Message)
	}
	facts := gtk.NewBox(gtk.OrientationVertical, 5)
	facts.AddCSSClass("target-facts")
	if !vm.desk.open {
		facts.Append(targetFact(chance, targetOdds(r.Chance)))
	}
	if r.Known {
		facts.Append(targetFact("Average per try", vm.targetCost(r.Cost)))
		if !vm.desk.open && r.MaxCost > r.Cost+1e-8 {
			facts.Append(targetFact("Maximum per try", vm.targetCost(r.MaxCost)))
		}
		if r.Chance > 0 && r.Chance < 1 {
			label := "Average across identical copies"
			if s.result.Partial {
				label = "Currency per improvement"
			}
			facts.Append(targetFact(label, vm.targetCost(r.Cost/r.Chance)))
		}
	}
	showCosts := func() {
		out.Append(facts)
		if rows := vm.riskFacts(r); len(rows) > 0 && !s.result.Partial {
			word := "Show 50% and 90% budgets"
			if s.showRisk {
				word = "Hide retry budgets"
			}
			out.Append(targetButton(word, "target-grade", func() { s.showRisk = !s.showRisk; o.refreshTargets(false) }))
			if s.showRisk {
				for _, row := range rows {
					out.Append(targetFact(row[0], row[1]))
				}
				note(riskNote)
			}
		}
		if guide := targetGuide(r); guide != "" {
			note(guide)
		}
	}
	if !vm.desk.open {
		showCosts()
	}
	if r.Known {
		out.Append(targetFact("Next step", "Step cost"))
	}
	steps := s.steps(r)
	for _, step := range steps {
		row := gtk.NewBox(gtk.OrientationHorizontal, 9)
		row.AddCSSClass("target-step")
		n := label(count(step.number), "target-index")
		n.SetXAlign(.5)
		n.SetVAlign(gtk.AlignStart)
		row.Append(n)
		words := wrapped(step.text, "target-step-text")
		words.SetHExpand(true)
		row.Append(words)
		if r.Known && step.index < len(r.StepCosts) {
			c := label(vm.targetCost(r.StepCosts[step.index]), "target-amount")
			c.SetVAlign(gtk.AlignStart)
			row.Append(c)
		}
		out.Append(row)
		if step.number == focusStep {
			o.focusPlanStep(out, row)
		}
		if step.condition != "" {
			style := "target-caption"
			if step.selected {
				style = "target-warning"
			}
			condition := wrapped(step.condition, style)
			condition.SetMarginStart(31)
			out.Append(condition)
		}
	}
	if sum, ok := stepsCost(r, steps); ok && len(steps) > 1 {
		out.Append(targetFact("Cost of steps shown", vm.targetCost(sum)))
	}
	if interactiveRoute(r) && len(steps) > 0 {
		o.routeChoices(out, r, steps[len(steps)-1])
	}
	if vm.desk.open {
		showCosts()
	}
	for _, line := range r.Notes {
		out.Append(wrapped(line, "target-warning"))
	}
	if r.Known && r.Chance < 1 {
		note("A miss can change the item. Each try assumes an identical starting item. Replacements cost extra.")
	}
	if s.result.Message != "" && !s.result.Partial {
		note(s.result.Message)
	}
	if len(routes) > 1 && vm.desk.open && !s.result.Partial {
		out.Append(targetButton("Compare routes", "target-grade", func() { vm.changePage("Compare") }))
		return out
	}
	if len(routes) > 1 {
		if s.result.Partial {
			heading("Other routes · chance of progress")
		} else {
			heading("Other routes · chance of success")
		}
		for _, alt := range routes[1:] {
			detail := "Cost unknown"
			if alt.Known && alt.Chance > 0 {
				label := " per success"
				if s.result.Partial {
					label = " per improvement"
				}
				detail = vm.targetCost(alt.Cost) + " per try"
				if alt.Chance < 1 {
					detail += "  ·  " + vm.targetCost(alt.Cost/alt.Chance) + label
				}
			}
			var text string
			if interactiveRoute(alt) {
				text, _, _ = strings.Cut(alt.Steps[0], "\n")
				text += " · up to " + count(alt.Depth) + " steps"
			} else if alt.Depth > 1 {
				var numbered []string
				for _, step := range s.steps(alt) {
					numbered = append(numbered, count(step.number)+". "+step.text)
					if step.condition != "" {
						numbered = append(numbered, step.condition)
					}
				}
				text = strings.Join(numbered, "\n")
			} else {
				text = strings.Join(alt.Steps, " → ")
			}
			out.Append(targetFact(text, targetOdds(alt.Chance)))
			note(detail)
		}
	}
	return out
}
