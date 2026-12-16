//go:build !windows

package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"pricerth/internal/craft"
)

// Keep the editable widget alive across searches, selections and async
// completions so the cursor and input method stay with the player.
type targetWidgets struct {
	showMarks bool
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
	v := &targetWidgets{search: gtk.NewEntry()}
	o.targetView = v
	s := &o.vm.target
	grid := gtk.NewBox(gtk.OrientationHorizontal, 0)
	grid.AddCSSClass("target-panel")
	grid.SetHomogeneous(true)
	left := gtk.NewBox(gtk.OrientationVertical, 8)
	left.AddCSSClass("target-left")
	lhead := gtk.NewBox(gtk.OrientationHorizontal, 8)
	title := label("Craft steps and cost", "target-title")
	title.SetHExpand(true)
	lhead.Append(title)
	if o.opts.TargetBudget > 0 {
		lhead.Append(label("Budget "+o.vm.targetCost(o.opts.TargetBudget), "target-caption"))
	}
	left.Append(lhead)
	v.routes = targetScroll(max(82, limit-50))
	left.Append(v.routes)
	grid.Append(left)

	right := gtk.NewBox(gtk.OrientationVertical, 7)
	right.AddCSSClass("target-right")
	bar := gtk.NewBox(gtk.OrientationHorizontal, 6)
	v.search.SetPlaceholderText("Search modifiers · fire res, es, dex")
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
		v.search.GrabFocus()
	}))
	right.Append(bar)
	for i, name := range []string{"Prefixes", "Suffixes"} {
		v.titles[i] = label(name, "target-side")
		right.Append(v.titles[i])
		v.sides[i] = targetScroll(max(30, (limit-130)/2))
		right.Append(v.sides[i])
	}
	grid.Append(right)
	o.refreshTargets(true)
	return grid
}

func (o *overlay) refreshTargets(lists bool) {
	v := o.targetView
	if v == nil {
		return
	}
	if lists {
		o.refreshGoalLists()
	}
	v.routes.SetChild(o.routeList())
	v.routes.VAdjustment().SetValue(0)
}

func (o *overlay) refreshGoalLists() {
	v := o.targetView
	if v == nil {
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
			if s.editing == m.ID {
				content.Append(o.tierButtons(m, tier))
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
	row := gtk.NewBox(gtk.OrientationHorizontal, 5)
	row.AddCSSClass("target-choice")
	intent := s.intent(m.ID)
	if intent != "" {
		row.AddCSSClass("target-picked")
	}
	name := targetLabel(m, tier, added)
	if m.Current && !added && m.CurrentTier > 0 {
		name = fmt.Sprintf("T%d  %s", m.CurrentTier, name)
	}
	text := wrapped(name, "target-text")
	text.SetHExpand(true)
	row.Append(text)
	if m.Fractured {
		row.Append(label("Locked", "target-current"))
		return row
	}
	used, limit := s.slots(m.Side)
	if added {
		if len(m.Tiers) > 0 {
			row.Append(o.tierButton(m, tierName(tier)))
		}
	} else if used < limit && m.Current && m.CurrentTier > 1 && slices.ContainsFunc(m.Tiers, func(t int) bool { return t < m.CurrentTier }) && intent == "" {
		row.Append(o.tierButton(m, "Tier"))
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
		row.Append(b)
	}
	return row
}

func (o *overlay) tierButton(m craft.TargetMod, text string) *gtk.Button {
	s := &o.vm.target
	b := targetButton(text+" ▾", "target-tier", func() {
		if s.editing == m.ID {
			s.editing = ""
		} else {
			s.editing = m.ID
		}
		o.refreshGoalLists()
	})
	b.SetVAlign(gtk.AlignCenter)
	return b
}

func (o *overlay) tierButtons(m craft.TargetMod, current int) gtk.Widgetter {
	g := gtk.NewGrid()
	g.SetRowSpacing(4)
	g.SetColumnSpacing(4)
	for i, t := range append([]int{0}, m.Tiers...) {
		b := targetButton(tierName(t), "target-grade", func() {
			if o.vm.target.setTier(m.ID, t) {
				o.solveGoals()
			}
		})
		if current == t {
			b.AddCSSClass("active")
		}
		g.Attach(b, i%5, i/5, 1, 1)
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

func (o *overlay) routeList() gtk.Widgetter {
	vm := o.vm
	s := &vm.target
	out := gtk.NewBox(gtk.OrientationVertical, 5)
	out.AddCSSClass("target-body")
	note := func(t string) { out.Append(wrapped(t, "target-caption")) }
	heading := func(t string) { out.Append(wrapped(t, "target-head")) }
	routes := s.routes()
	if s.selectedCount() > 0 {
		note(fmt.Sprintf("Keep %d    ·    Remove %d    ·    Add %d", len(s.keep), len(s.remove), len(s.goals)))
	}
	if s.protectable() {
		toggle := gtk.NewBox(gtk.OrientationHorizontal, 6)
		for i, word := range []string{"Protect matched tiers", "Allow tier loss"} {
			b := targetButton(word, "target-grade", func() { s.allowLoss = i == 1; s.path = nil; o.refreshTargets(false) })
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
		heading("No route available")
		note(s.problem)
		return out
	case s.selectedCount() == 0:
		heading("Choose what should change")
		note("Keep   Protect this exact modifier on every step.")
		note("Remove   Require this modifier to be gone at the end.")
		note("Add   Search for a new modifier, then choose its minimum tier. T2+ accepts T2 or T1.")
		note("Unmarked modifiers can change. Fractured modifiers are locked automatically.")
		note("Scroll each list for more. Esc clears the search.")
		heading("What the plan compares")
		note("The cheapest priced route per success appears first. Costs and chances update as you choose.")
		note("A failed roll can change the item. Recheck it before trying again.")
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
	case len(s.result.Routes) == 0 && len(s.result.Marks) == 0:
		heading("No route found")
		note(s.result.Message)
		return out
	}
	if len(s.result.Marks) > 0 {
		if len(routes) > 0 {
			switcher := gtk.NewBox(gtk.OrientationHorizontal, 6)
			for i, word := range []string{"Ordinary crafts", "Forgemark · permanent"} {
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
			heading("Permanent replacement · Forgemark")
			note("1. Use one material below to mark " + s.result.MarkTarget + ".")
			note("2. Reforge at the bench. Only the marked modifier changes.")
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
		heading("No safe route found")
		note("Every route could lose a tier you already have. Choose Allow tier loss to see those routes. Keep locks always apply.")
		return out
	}
	r := routes[0]
	title := "Suggested route · lowest cost per success"
	chance := "All goals in one try"
	if !r.Known {
		title = "Highest chance · cost unknown"
	}
	if s.result.Partial {
		title = "First step toward your goals"
		chance = "Chance of progress"
	}
	if bestOdds(s.availableRoutes()) != 0 && !s.result.Partial {
		bar := gtk.NewBox(gtk.OrientationHorizontal, 6)
		for i, word := range priorities {
			b := targetButton(word, "target-grade", func() { s.preferOdds = i == 1; s.path = nil; o.refreshTargets(false) })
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
	facts.Append(targetFact(chance, targetOdds(r.Chance)))
	if r.Known {
		facts.Append(targetFact("Average per try", vm.targetCost(r.Cost)))
		if r.MaxCost > r.Cost+1e-8 {
			facts.Append(targetFact("Maximum per try", vm.targetCost(r.MaxCost)))
		}
		if r.Chance > 0 && r.Chance < 1 {
			label := "Currency per success"
			if s.result.Partial {
				label = "Currency per improvement"
			}
			facts.Append(targetFact(label, vm.targetCost(r.Cost/r.Chance)))
		}
	}
	out.Append(facts)
	if guide := targetGuide(r); guide != "" {
		note(guide)
	}
	if interactiveRoute(r) && len(s.path) > 0 {
		out.Append(targetButton("← Previous step", "target-grade", func() { s.back(); o.refreshTargets(false) }))
	}
	if r.Known {
		out.Append(targetFact("What to use", "Step cost"))
	}
	for _, step := range s.steps(r) {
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
		for _, c := range step.choices {
			b := targetButton("", "target-grade", func() { s.path = append(s.path, c.Next-1); o.refreshTargets(false) })
			b.SetChild(wrapped(choiceText(c), "target-button-label"))
			out.Append(b)
		}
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
			text := strings.Join(alt.Steps, " → ")
			if interactiveRoute(alt) {
				text, _, _ = strings.Cut(alt.Steps[0], "\n")
				text += " · up to " + count(alt.Depth) + " steps"
			} else if alt.Depth > 1 {
				var numbered []string
				for i, step := range alt.Steps {
					numbered = append(numbered, count(i+1)+". "+step)
				}
				text = strings.Join(numbered, "\n")
			}
			out.Append(targetFact(text, targetOdds(alt.Chance)))
			note(detail)
		}
	}
	return out
}
