package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

type projectsView struct {
	loaded                                      bool
	library                                     project.Library
	page, notice, confirm, selected, name, code string
	hours                                       string
	ask, paid, received                         string
}

func (vm *viewModel) libraryResult(err error, note string) {
	vm.desk.problem = ""
	d := &vm.desk.projects
	d.notice, d.confirm = note, ""
	if err != nil {
		d.notice = ""
		vm.desk.problem = err.Error()
	}
	vm.redraw()
}
func (vm *viewModel) updateLibrary(lib project.Library, note string) {
	err := vm.sessions.store.SaveLibrary(&lib)
	if err == nil {
		vm.desk.projects.library = lib
	}
	vm.libraryResult(err, note)
}
func (vm *viewModel) savePreset() {
	d := &vm.desk.projects
	name := strings.TrimSpace(d.name)
	if name == "" {
		vm.libraryResult(fmt.Errorf("Enter a preset name."), "")
		return
	}
	base := vm.item.BaseType
	if vm.item.Rarity == parser.RarityMagic {
		base = vm.item.MagicBaseType()
	}
	p := project.Preset{Name: name, League: vm.leagueName(), Patch: craft.RulesPatch, Class: vm.item.Class, Base: base, Goals: vm.target.goalsCopy(), Costs: vm.desk.econ, CreatedAt: time.Now().UTC()}
	p.Goals.LockedRolls = nil
	for _, c := range vm.filters.draft {
		if customized(c) {
			p.Filters = append(p.Filters, c)
		}
	}
	if len(p.Filters) == 0 && vm.target.selectedCount() == 0 {
		vm.libraryResult(fmt.Errorf("Choose crafting goals or customize a filter first."), "")
		return
	}
	lib := d.library
	lib.Presets = append(slices.Clone(lib.Presets), p)
	vm.updateLibrary(lib, "Preset saved. Keep will bind to the current copy when applied.")
}
func (vm *viewModel) importPreset() {
	d := &vm.desk.projects
	text, err := localInput(d.code, 64<<10)
	if err != nil {
		vm.libraryResult(err, "")
		return
	}
	p, err := project.ImportPreset(strings.TrimSpace(text))
	if err != nil {
		vm.libraryResult(err, "")
		return
	}
	lib := d.library
	lib.Presets = append(slices.Clone(lib.Presets), p)
	vm.updateLibrary(lib, "Imported "+p.Name+". Review its requirements before applying.")
}
func goalsSize(g craft.GoalSet) int {
	return len(g.Add) + len(g.Keep) + len(g.Remove) + ruleCount(g.Rules)
}
func (vm *viewModel) applyPreset(p project.Preset) error {
	if err := vm.stagePreset(p); err != nil {
		return err
	}
	if goalsSize(p.Goals) > 0 {
		vm.solve()
	}
	return nil
}
func (vm *viewModel) stagePreset(p project.Preset) error {
	if p.Class != vm.item.Class {
		return fmt.Errorf("Use this preset on %s.", p.Class)
	}
	if vm.filters.pending {
		return fmt.Errorf("Wait for the current search to finish.")
	}
	goals := p.Goals
	t := &vm.target
	if goalsSize(goals) > 0 {
		if t.backend == nil {
			return fmt.Errorf("The current item has no loaded modifier catalogue.")
		}
		if vm.sessions.current != nil {
			return fmt.Errorf("Pause your tracked project before replacing its goals.")
		}
		for _, id := range slices.Concat(goals.Keep, goals.Remove) {
			if !t.mod(id).Current {
				return fmt.Errorf("Missing a required current modifier. No changes applied.")
			}
		}
		for _, g := range slices.Concat(goals.Add, goals.Rules.Any, goals.Rules.Prefer) {
			m := t.mod(g.ID)
			if m.ID == "" || g.Tier != 0 && !slices.Contains(m.Tiers, g.Tier) {
				return fmt.Errorf("A required modifier or tier is unavailable on this base.")
			}
		}
		for _, id := range goals.Rules.Avoid {
			if t.mod(id).ID == "" {
				return fmt.Errorf("An excluded modifier is unavailable on this base.")
			}
		}
	}
	f := vm.filters
	if len(p.Filters) > 0 {
		f.reset()
		for _, choice := range p.Filters {
			if choice.Weight == 0 {
				choice.Weight = 1
			}
			i := slices.IndexFunc(f.rows, func(row price.FilterRow) bool { return row.ID == choice.ID })
			if i < 0 || f.rows[i].LockOnly && choice.Weight != 1 {
				return fmt.Errorf("A saved search stat or weight cannot be used on this item. No changes applied.")
			}
			f.draft[i] = choice
		}
	}
	vm.filters = f
	d, e := &vm.desk, p.Costs
	d.econ = e
	d.budget, d.base, d.salvage = decimal(e.Budget), decimal(e.Initial), decimal(e.Salvage)
	d.replacement, d.finished = "", ""
	if e.ReplacementKnown {
		d.replacement = decimal(e.Replacement)
	}
	if e.FinishedKnown {
		d.finished = decimal(e.Finished)
	}
	if goalsSize(goals) > 0 {
		t.reset()
		t.compareEstimates, t.preferOdds = false, true
		vm.loadGoals(goals)
	}
	return nil
}
func (vm *viewModel) projectList() ([]formRow, []formRow) {
	d := &vm.desk.projects
	left := []formRow{heading("Craft projects"), hint("Start tracking in Plan or save a starting item in Recreate. Select a project to inspect its history.")}
	var selected *project.CraftSession
	for _, x := range vm.sessions.list {
		if x.League != vm.leagueName() {
			continue
		}
		if d.selected == "" {
			d.selected = x.ID
		}
		if d.selected == x.ID || selected == nil {
			selected = &x
		}
		left = append(left, buttons(formButton{x.Name + " · " + x.Status, func() { d.selected = x.ID; d.name = ""; d.confirm = ""; vm.redraw() }, selected.ID == x.ID && d.selected == x.ID}))
	}
	if selected == nil {
		return left, []formRow{hint("No projects saved for this league yet.")}
	}
	s := *selected
	paid, known := s.Spent()
	cost := sessionAmount(paid)
	if !known {
		cost += " + unknown"
	}
	right := []formRow{heading(s.Name), hint(s.Current.DisplayName() + " · " + s.Status), fact("Confirmed spend", cost)}
	if s.Budget > 0 {
		right = append(right, fact("Budget", sessionAmount(s.Budget)))
	}
	if s.Next != "" {
		right = append(right, hint("Saved next step · "+s.Next))
		right = append(right, recipeRows(s)...)
	}
	action := func(status string) func() {
		return func() {
			next := s
			next.Status = status
			if status == project.Active {
				if vm.target.backend == nil || !s.Compatible(vm.item, vm.leagueName()) {
					vm.libraryResult(fmt.Errorf("Check this project's item before resuming."), "")
					return
				}
				if !vm.storeSession(next) {
					vm.libraryResult(fmt.Errorf("%s", vm.sessions.problem), "")
					return
				}
				vm.changePage("Plan")
				vm.solve()
				return
			}
			err := vm.sessions.store.Save(&next)
			if err == nil {
				vm.readSessions()
				if current := vm.sessions.current; current != nil && current.ID == s.ID {
					vm.sessions.current = nil
					vm.sessions.review = false
					vm.solve()
				}
			}
			vm.libraryResult(err, "Updated "+s.Name)
		}
	}
	if s.Status == project.Active {
		right = append(right, buttons(button("Pause", action(project.Paused)), button("Finish", action(project.Finished))))
	} else if s.Compatible(vm.item, vm.leagueName()) && vm.target.backend != nil {
		right = append(right, buttons(button("Resume on checked item", action(project.Active))))
	} else {
		right = append(right, hint("Check the original item to resume."))
	}
	right = append(right, field("New project name", &d.name, s.Name), buttons(button("Rename", func() {
		name := strings.TrimSpace(d.name)
		if name == "" || len(name) > 160 {
			vm.libraryResult(fmt.Errorf("Use a name between 1 and 160 bytes."), "")
			return
		}
		next := s
		next.Name = name
		err := vm.sessions.store.Save(&next)
		if err == nil {
			vm.readSessions()
			d.name = ""
			if current := vm.sessions.current; current != nil && current.ID == s.ID {
				current.Name = name
				current.Revision = next.Revision
			}
		}
		vm.libraryResult(err, "Renamed project.")
	})))
	if s.Status != project.Active {
		right = append(right, buttons(button("Export full project", func() { path, e := vm.sessions.store.ExportProject(s); vm.libraryResult(e, "Saved locally in "+path) })))
		right = append(right, vm.deleteRow("project "+s.ID, func() {
			err := vm.sessions.store.DeleteRevision(s.ID, s.Revision)
			if err == nil {
				vm.readSessions()
				d.selected = ""
			}
			vm.libraryResult(err, "Project deleted.")
		}))
	}
	right = append(right, heading("Confirmed history"))
	for i, step := range s.History {
		phase := "Cost unknown"
		if step.Known {
			phase = sessionAmount(step.Cost)
		}
		right = append(right, fact(count(i+1)+". "+step.Action, phase), hint(step.Change))
	}
	return left, right
}
func (vm *viewModel) deleteRow(key string, remove func()) formRow {
	d := &vm.desk.projects
	if d.confirm == key {
		return buttons(button("Confirm deletion", remove), button("Cancel", func() { d.confirm = ""; vm.redraw() }))
	}
	return buttons(button("Delete", func() { d.confirm = key; vm.redraw() }))
}
func (vm *viewModel) presetPreview(p project.Preset) []formRow {
	var rows []formRow
	g := p.Goals
	describe := func(action, id, tier string) {
		m := vm.target.mod(id)
		if m.Text == "" {
			_, text, ok := strings.Cut(id, "|")
			if !ok {
				text = id
			}
			m.Text = strings.ReplaceAll(text, "\n", " · ")
		}
		if n, ok := g.Rules.Minimum[id]; ok {
			tier = strings.TrimPrefix(tier+fmt.Sprintf(" · ≥ %g", n), " · ")
		}
		rows = append(rows, fact(action+" · "+m.Label(), tier))
	}
	for _, id := range g.Keep {
		describe("Keep", id, "")
	}
	for _, id := range g.Remove {
		describe("Remove", id, "")
	}
	for _, group := range []struct {
		action string
		goals  []craft.Goal
	}{{"Add", g.Add}, {"One of", g.Rules.Any}, {"Prefer", g.Rules.Prefer}} {
		for _, x := range group.goals {
			describe(group.action, x.ID, tierName(x.Tier))
		}
	}
	for _, id := range g.Rules.Avoid {
		describe("Avoid", id, "")
	}
	if g.Rules.FreePrefixes+g.Rules.FreeSuffixes > 0 {
		rows = append(rows, fact("Leave open", plural(g.Rules.FreePrefixes, "prefix", "prefixes")+" · "+plural(g.Rules.FreeSuffixes, "suffix", "suffixes")))
	}
	for _, choice := range p.Filters {
		label := "Stat missing on this item"
		for _, r := range vm.filters.rows {
			if r.ID == choice.ID && r.Label != "" {
				label = r.Label
				break
			}
		}
		var details []string
		if choice.Required {
			details = append(details, "Required")
		}
		if choice.Weight != 0 && choice.Weight != 1 {
			details = append(details, fmt.Sprintf("%g×", choice.Weight))
		}
		rows = append(rows, fact("Filter · "+label, strings.Join(details, " · ")))
	}
	if p.Costs.Budget > 0 {
		rows = append(rows, fact("Compare budget", sessionAmount(p.Costs.Budget)))
	}
	return rows
}

func (vm *viewModel) presetRows() ([]formRow, []formRow) {
	d := &vm.desk.projects
	left := []formRow{heading("Save a reusable setup"), hint("Includes current Plan goals, draft Filters and applied Compare costs. Keep binds to the matching rolls on the next item."), field("Preset name", &d.name, "Example · ES helmet"), buttons(button("Save preset", vm.savePreset)), heading("Import"), field("Local preset file or code", &d.code, "PR1-…"), buttons(button("Import preset", vm.importPreset))}
	right := []formRow{heading("Saved presets"), hint("Apply loads goals, draft filters and Compare costs. Review Filters before searching.")}
	for i, p := range d.library.Presets {
		right = append(right, heading(p.Name), hint(p.Base+" · "+p.Class+" · "+p.League+" · "+p.Patch))
		right = append(right, vm.presetPreview(p)...)
		right = append(right, buttons(button("Apply to this item", func() { vm.libraryResult(vm.applyPreset(p), "Loaded. Review Plan, Compare and the Filters draft.") }), button("Export file", func() { path, err := vm.sessions.store.WritePreset(p); vm.libraryResult(err, "Saved locally in "+path) })), vm.deleteRow("preset "+count(i), func() {
			lib := d.library
			lib.Presets = slices.Delete(slices.Clone(lib.Presets), i, i+1)
			vm.updateLibrary(lib, "Preset deleted.")
		}))
	}
	return left, right
}
func (vm *viewModel) recordSale() {
	d := &vm.desk.projects
	var sale project.Sale
	sale.Name, sale.Class, sale.League, sale.At = vm.item.DisplayName(), vm.item.Class, vm.leagueName(), time.Now().UTC()
	for key, input := range map[*float64]string{&sale.Hours: d.hours, &sale.Asking: d.ask, &sale.Received: d.received, &sale.Spent: d.paid} {
		if input == "" {
			continue
		}
		n, err := readAmount(input)
		if err != nil {
			vm.libraryResult(err, "")
			return
		}
		*key = n
	}
	if d.hours != "" && (sale.Hours <= 0 || sale.Hours > 8760) {
		vm.libraryResult(fmt.Errorf("Enter hours from first listing until sale, up to 8,760."), "")
		return
	}
	if sale.Received <= 0 {
		vm.libraryResult(fmt.Errorf("Enter the actual sale amount in divine."), "")
		return
	}
	sale.SpentKnown = d.paid != ""
	if r := vm.res; r.BoundKind == price.BoundNone && r.Basis != price.BasisAbove && r.Basis != price.BasisBelow {
		if r.Mine != nil {
			sale.Base, sale.Rarity, sale.Corrupted = r.Mine.BaseType, r.Mine.Rarity, r.Mine.Corrupted
		}
		if n, ok := r.Rates.ToDivine(r.Headline); ok && n > 0 {
			sale.Estimated = n
			if p := r.Suggestions; p != nil && r.Basis == price.BasisSimilar {
				sale.Estimated, sale.Quick, sale.Patient = p.Fair, p.Quick, p.Patient
			}
		}
	}
	lib := d.library
	sale.CaptureEstimate(vm.res)
	lib.Sales = append(slices.Clone(lib.Sales), sale)
	vm.updateLibrary(lib, "Recorded a confirmed sale.")
	if vm.desk.problem == "" {
		d.ask, d.paid, d.received, d.hours = "", "", "", ""
		vm.redraw()
	}
}
func (vm *viewModel) salesRows() ([]formRow, []formRow) {
	d := &vm.desk.projects
	left := []formRow{heading("Record a completed sale"), hint("For the checked item only. All amounts in divine. Include the purchase price and materials in total cost."), field("Original asking price", &d.ask, "Optional"), field("Amount actually received", &d.received, "Required"), field("Total cost", &d.paid, "Leave blank if unknown"), field("Hours until sale", &d.hours, "Optional · 0.5 for 30 minutes"), buttons(button("Record sale", vm.recordSale))}
	if s := vm.sessions.current; s != nil {
		if paid, ok := s.Spent(); ok {
			left = append(left, buttons(button("Use confirmed craft spend", func() { d.paid = decimal(paid); vm.redraw() })))
		}
	}
	right := []formRow{heading("Confirmed sales · " + vm.leagueName()), buttons(button("Pricing diagnostics", func() { vm.openAudit("Category") }))}
	var ratios []float64
	for i := len(d.library.Sales) - 1; i >= 0; i-- {
		sale := d.library.Sales[i]
		if sale.League != vm.leagueName() {
			continue
		}
		right = append(right, heading(sale.Name), fact(sale.At.Local().Format("2 Jan 15:04"), sessionAmount(sale.Received)))
		if sale.Estimated > 0 {
			right = append(right, fact("Estimate at check", sessionAmount(sale.Estimated)))
			ratios = append(ratios, sale.Received/sale.Estimated)
		}
		if sale.Hours > 0 {
			right = append(right, fact("Time to sell", saleTime(sale.Hours)))
		}
		if sale.Asking > 0 {
			right = append(right, fact("Listed for", sessionAmount(sale.Asking)))
		}
		if sale.SpentKnown {
			right = append(right, fact("After costs", fmt.Sprintf("%+.4g div", sale.Received-sale.Spent)))
		}
		index := i
		right = append(right, vm.deleteRow("sale "+count(i), func() {
			lib := d.library
			lib.Sales = slices.Delete(slices.Clone(lib.Sales), index, index+1)
			vm.updateLibrary(lib, "Sale removed.")
		}))
	}
	if len(ratios) > 0 {
		slices.Sort(ratios)
		median := (ratios[len(ratios)/2] + ratios[(len(ratios)-1)/2]) / 2
		left = append(left, heading("Your sales with price estimates"), fact("Median received vs estimate", fmt.Sprintf("%.0f%%", median*100)), hint(plural(len(ratios), "sale", "sales")+" · see Evidence for a personal ask after five comparable sales."))
	}
	left = append(left, accuracyRows(d.library.PersonalAsk(vm.leagueName(), vm.res, time.Now()))...)
	return left, right
}
func (vm *viewModel) projectRows() ([]formRow, []formRow) {
	d := &vm.desk.projects
	if vm.sessions.store.Dir == "" {
		return []formRow{hint("Local projects are disabled in this preview.")}, nil
	}
	if err := vm.loadLibrary(); err != nil {
		return []formRow{warning(err.Error())}, nil
	}
	var tabs []formButton
	for _, name := range []string{"Sessions", "Presets", "Sales"} {
		tabs = append(tabs, formButton{name, func() { d.page = name; d.confirm, d.name, d.notice = "", "", ""; vm.desk.problem = ""; vm.redraw() }, d.page == name})
	}
	left := []formRow{buttons(tabs...), buttons(button("Import full project", vm.openTransfer)), buttons(button("Reload", func() { vm.readSessions(); d.loaded = false; vm.libraryResult(nil, "Reloaded.") }), button("Export league history", func() {
		path, err := vm.sessions.store.ExportHistory(vm.leagueName())
		vm.libraryResult(err, "Exported to "+path)
	}))}
	if d.notice != "" {
		left = append(left, hint(d.notice))
	}
	var a, b []formRow
	switch d.page {
	case "Presets":
		a, b = vm.presetRows()
	case "Sales":
		a, b = vm.salesRows()
	default:
		a, b = vm.projectList()
	}
	return append(left, a...), b
}

func (vm *viewModel) loadLibrary() error {
	d := &vm.desk.projects
	if !d.loaded {
		lib, err := vm.sessions.store.LoadLibrary()
		if err != nil {
			return err
		}
		d.library, d.loaded = lib, true
		if d.page == "" {
			d.page = "Sessions"
		}
	}
	return nil
}
