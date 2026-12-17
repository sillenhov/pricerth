package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"pricerth/internal/character"
	"pricerth/internal/parser"
)

type characterView struct {
	alternate                                       string
	held                                            map[string]bool
	limits                                          buildLimits
	shopping                                        *shopReport
	imported, secondBuild, comparedSlot, comparison string
	result                                          *character.Performance
	profile                                         character.Profile
	league, input, copy, goal, minimum, notice      string
	second                                          bool
}

func (vm *viewModel) characterView() *characterView {
	d := &vm.desk.hero
	if d.profile.Items == nil || d.league != vm.leagueName() {
		d.league = vm.leagueName()
		var err error
		d.profile, err = vm.sessions.store.LoadProfile(d.league)
		if err != nil {
			d.notice = err.Error()
		}
	}
	return d
}
func (d *characterView) slot(it *parser.Item) string {
	if it == nil {
		return ""
	}
	slots := character.Slots(it.Class)
	if len(slots) == 0 {
		return ""
	}
	if len(slots) > 1 && d.second {
		return slots[1]
	}
	return slots[0]
}
func (vm *viewModel) equip(it *parser.Item) {
	d := vm.characterView()
	slot := d.slot(it)
	if slot == "" || it.Unidentified {
		vm.desk.problem = "Choose identified equipment in a supported slot."
	} else {
		d.profile = d.profile.Swap(slot, character.Equipped(it))
		vm.desk.deals.report = nil
		d.notice = "Equipped in " + slot + ". Save to keep the change."
		vm.desk.problem = ""
	}
	vm.redraw()
}
func (vm *viewModel) importBuild() {
	d := vm.characterView()
	input := d.input
	vm.runJob("Reading the local build…", func(ctx context.Context) (func(), error) {
		raw, err := localInput(input, character.MaxBuild)
		if err != nil {
			return nil, err
		}
		p, err := character.Import(raw)
		if err != nil {
			return nil, err
		}
		return func() {
			p.Goals = maps.Clone(d.profile.Goals)
			d.profile = p
			vm.desk.deals.report = nil
			d.limits = buildLimits{}
			d.held = nil
			d.shopping = nil
			d.imported, d.secondBuild, d.result = raw, "", nil
			d.alternate = ""
			d.input = ""
			d.notice = "Imported " + plural(len(p.Items), "item", "items") + ". Existing goals retained. Save to keep this profile."
		}, nil
	})
}
func (vm *viewModel) characterGoals() {
	d := vm.characterView()
	if d.goal == "" {
		return
	}
	n, err := readAmount(d.minimum)
	if err != nil || n > 1e7 {
		vm.desk.problem = "Use a target between 0 and 10,000,000."
	} else {
		if n == 0 {
			delete(d.profile.Goals, d.goal)
		} else {
			d.profile.Goals[d.goal] = n
		}
		d.goal, d.minimum = "", ""
		vm.desk.deals.report = nil
		d.notice = "Targets updated. Save to keep them."
		vm.desk.problem = ""
	}
	vm.redraw()
}
func (vm *viewModel) characterWeights() {
	d := vm.characterView()
	totals := d.profile.Totals()
	n := 0
	for i, row := range vm.filters.rows {
		if row.LockOnly {
			continue
		}
		for k, goal := range d.profile.Goals {
			if totals[k] < goal && strings.Contains(strings.ToLower(row.Label), strings.ToLower(k)) {
				vm.filters.draft[i].Weight = max(2, vm.filters.draft[i].Weight)
				n++
				break
			}
		}
	}
	d.notice = "Raised the draft weight for " + plural(n, "stat", "stats") + ". Review Filters in the popup before applying."
	vm.redraw()
}
func statShort(k string) string {
	switch k {
	case "Evasion Rating":
		return "Evasion"
	case "Energy Shield":
		return "Energy shield"
	case "Movement Speed":
		return "Move speed"
	}
	return strings.ReplaceAll(k, " Resistance", " res")
}
func (vm *viewModel) characterRows() ([]formRow, []formRow) {
	d := vm.characterView()
	p := d.profile
	title := "My equipment"
	if p.Label != "" {
		title = p.Label
	}
	l := []formRow{heading(title), buttons(button("Find upgrades by goal", func() { vm.changePage("Build goals") }), button("Upgrade roadmap", vm.openRoad)), hint("Changes stay in this window until you save. Import replaces equipped items and retains your targets.")}
	if d.notice != "" {
		l = append(l, hint(d.notice))
	}
	if vm.sessions.store.Dir != "" {
		l = append(l, buttons(button("Save profile", func() {
			if err := vm.sessions.store.SaveProfile(d.league, d.profile); err != nil {
				vm.desk.problem = err.Error()
			} else {
				vm.desk.problem = ""
				d.notice = "Saved locally for " + d.league + "."
			}
			vm.redraw()
		}), button("Reload saved", func() { vm.cancelJob(); vm.desk.deals.report = nil; *d = characterView{}; vm.redraw() })))
	}
	l = append(l, field("Path of Building 2 XML file or export code", &d.input, "Local file or pasted code"), primary("Import build", vm.importBuild))
	if d.imported != "" {
		l = append(l, heading("Character impact"), hint("Uses the build as imported, before any manual equipment edits here."))
		if slot := d.slot(vm.item); slot != "" {
			if character.EngineAvailable() && vm.item.Raw != "" && !vm.item.Unidentified {
				l = append(l, buttons(button("Calculate swap · "+slot, func() { vm.performance(false) })))
			} else {
				l = append(l, hint("Use two exports, or set up local PoB2 and check an identified item for automatic swaps."))
			}
			if character.EngineAvailable() {
				l = append(l, buttons(button("Rank offers by gain per divine", func() {
					vm.desk.deals.pob, vm.desk.deals.gear, vm.desk.deals.crafting = true, false, false
					vm.changePage("Opportunities")
				})))
			}
			l = append(l, field("After swap · PoB2 export or file", &d.secondBuild, "Only change "+slot), buttons(button("Compare exports", func() { vm.performance(true) })))
		}
		if d.alternate == "" {
			l = append(l, buttons(button("Use second export as craft scenario", vm.alternateScenario)))
		} else {
			l = append(l, hint("A second PoB2 scenario is loaded for Sandbox."), buttons(button("Clear second scenario", func() { d.alternate = ""; vm.redraw() })))
		}
		l = append(l, buttons(button("Forget build data", func() {
			vm.cancelJob()
			d.shopping = nil
			d.limits = buildLimits{}
			vm.desk.deals.report = nil
			d.imported, d.secondBuild, d.result = "", "", nil
			d.alternate = ""
			vm.redraw()
		})))
	}
	l = append(l, heading("Manual equipment"))
	l = append(l, hint("Slot for ring comparisons and imports"), buttons(formButton{"Ring 1", func() { d.second = false; vm.redraw() }, !d.second}, formButton{"Ring 2", func() { d.second = true; vm.redraw() }, d.second}))
	if slot := d.slot(vm.item); slot != "" {
		l = append(l, buttons(button("Equip checked item · "+slot, func() { vm.equip(vm.item) })))
	}
	l = append(l, field("Another item or local text file", &d.copy, "Advanced item text or path"), buttons(button("Equip this copy", func() {
		it, err := importedItem(d.copy)
		if err != nil {
			vm.desk.problem = err.Error()
			vm.redraw()
			return
		}
		vm.equip(it)
	})))
	for _, slot := range slices.Sorted(maps.Keys(p.Items)) {
		g := p.Items[slot]
		l = append(l, fact(g.Name, slot), buttons(button("Unequip "+slot, func() {
			delete(d.profile.Items, slot)
			delete(d.held, slot)
			vm.desk.deals.report = nil
			d.notice = "Equipment changed. Save to keep it."
			vm.redraw()
		})))
	}
	r := []formRow{heading("Equipment targets"), hint("Choose a stat and enter the total you want from gear. Only supported direct bonuses and displayed defences count. Passives, conditions, caps and skill effects are excluded.")}
	if d.result != nil && d.comparedSlot == d.slot(vm.item) {
		r = append(performanceRows(d), r...)
	}
	var choices []formButton
	for _, k := range character.Stats {
		choices = append(choices, formButton{statShort(k), func() {
			d.goal = k
			d.minimum = ""
			if n := p.Goals[k]; n > 0 {
				d.minimum = decimal(n)
			}
			vm.redraw()
		}, d.goal == k})
	}
	for group := range slices.Chunk(choices, 3) {
		r = append(r, buttons(group...))
	}
	if d.goal != "" {
		r = append(r, field(d.goal+" target", &d.minimum, "0 removes this goal"), buttons(button("Set target", vm.characterGoals)))
	}
	if len(p.Goals) > 0 && len(vm.filters.rows) > 0 && !vm.filters.pending {
		r = append(r, buttons(button("Emphasize missing stats in Filters", vm.characterWeights)))
	}
	slot := d.slot(vm.item)
	now, after := p.Totals(), p.Totals()
	if slot != "" {
		after = p.Swap(slot, character.Equipped(vm.item)).Totals()
		r = append(r, heading("Checked item in "+slot), hint("Current gear → after swap · target when set"))
	} else {
		r = append(r, heading("Current equipment totals"))
	}
	for _, k := range character.Stats {
		if p.Goals[k] == 0 && now[k] == 0 && after[k] == 0 {
			continue
		}
		text := decimal(now[k])
		if slot != "" {
			text += " → " + decimal(after[k])
		}
		if n := p.Goals[k]; n > 0 {
			text += " / " + decimal(n)
		}
		r = append(r, fact(k, text))
		if n := p.Goals[k]; n > 0 && after[k] < n {
			r = append(r, warning(fmt.Sprintf("Still short by %g", n-after[k])))
		}
	}
	if len(p.Build) > 0 {
		r = append(r, heading("Original PoB2 totals"), hint("Snapshot at import. Gear changes above do not recalculate these totals."))
		for _, key := range slices.Sorted(maps.Keys(p.Build)) {
			r = append(r, fact(key, decimal(p.Build[key])))
		}
	}
	return l, r
}

func (vm *viewModel) performance(exports bool) {
	d := vm.characterView()
	slot, source, other, raw := d.slot(vm.item), d.imported, d.secondBuild, vm.item.Raw
	label := "PoB2 · " + vm.item.DisplayName()
	if exports {
		label = "Export comparison · " + slot
	}
	d.result = nil
	vm.runJob("Calculating character impact…", func(ctx context.Context) (func(), error) {
		var result character.Performance
		var err error
		if exports {
			text, e := localInput(other, character.MaxBuild)
			if e != nil {
				return nil, e
			}
			a, e := character.Import(source)
			if e != nil {
				return nil, e
			}
			b, e := character.Import(text)
			if e != nil {
				return nil, e
			}
			result, err = character.CompareExports(a, b, slot)
		} else {
			result, err = character.CalculateSwap(ctx, source, slot, raw)
		}
		if err != nil {
			return nil, err
		}
		return func() {
			d.result, d.comparedSlot, d.comparison = &result, slot, label
			if exports {
				d.secondBuild = ""
			}
		}, nil
	})
}

func performanceRows(d *characterView) []formRow {
	rows := []formRow{heading(d.comparison), hint("Imported build → after swap in " + d.comparedSlot + ". Compare the same skills, buffs and settings. Check requirements in PoB2.")}
	if d.result.Partial {
		rows = append(rows, warning("PoB2 could not read every modifier. These totals may be incomplete."))
	}
	format := func(v float64) string {
		return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.2f", v), "0"), ".0")
	}
	for _, c := range d.result.Changes {
		delta := c.After - c.Before
		diff := format(delta)
		if delta > 0 {
			diff = "+" + diff
		}
		if c.Before > 0 {
			diff += fmt.Sprintf(" · %+.1f%%", 100*delta/c.Before)
		}
		rows = append(rows, fact(c.Label, format(c.Before)+" → "+format(c.After)+"  ("+diff+")"))
	}
	if len(d.result.Changes) == 0 {
		rows = append(rows, hint("No changes among shared supported metrics."))
	}
	return rows
}
