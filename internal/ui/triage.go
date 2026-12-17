package ui

import (
	"fmt"
	"slices"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/project"
)

type appraisalView struct {
	rows                                         []project.Appraisal
	loaded, clear                                bool
	current, selected, feedback, filter, problem string
	compare                                      []string
	editing, limit                               int
}

func (vm *viewModel) queueCheck(r *price.Result) {
	d := &vm.desk
	if !d.prefs.Queue || d.noHistory || d.hideHistory || !d.items.enabled || d.items.preview || vm.home || vm.item == nil || vm.leagueName() == "" {
		return
	}
	q := project.Appraisal{League: vm.leagueName(), Item: vm.item, Price: r.Headline, Confidence: r.Confidence, Bound: r.BoundKind, Basis: r.Basis, Checked: time.Now().UTC(), EstimatedAt: r.EstimatedAt, Warn: len(r.Cautions) > 0 || r.FilterError != ""}
	list, err := vm.sessions.store.Appraise(q)
	if err != nil {
		d.queue.feedback = "Queue · " + err.Error()
		return
	}
	d.queue.current = project.WorkKey(q.League, q.Item)
	d.queue.loaded = false
	for _, a := range list {
		if a.ID == d.queue.current && a.Tag != "" {
			d.queue.feedback = "Tagged · " + a.Tag
		}
	}
	for w := range vm.links {
		w.desk.queue.loaded = false
	}
}
func (p deskPrefs) tag(i int) string {
	if p.Tags[i] != "" {
		return p.Tags[i]
	}
	return project.Tags[i]
}
func (vm *viewModel) appraisalKey(i int) bool {
	d := &vm.desk
	if i < 0 || i >= 4 || !d.prefs.Queue || d.noHistory || d.hideHistory || d.open && d.page != "Queue" {
		return false
	}
	id := d.queue.current
	if d.open {
		id = d.queue.selected
	}
	t := d.prefs.tag(i)
	if id == "" || !slices.Contains(project.Tags[:], t) {
		return false
	}
	vm.assignTag(id, t)
	return true
}
func (vm *viewModel) assignTag(id, tag string) {
	list, e := vm.sessions.store.TagAppraisal(id, tag)
	v := &vm.desk.queue
	if e != nil {
		v.problem = e.Error()
		v.feedback = v.problem
	} else {
		v.problem = ""
		v.rows = list
		v.loaded = true
		if id == v.current {
			v.feedback = ""
			if tag != "" {
				v.feedback = "Tagged · " + tag
			}
		}
		for w := range vm.links {
			if w != vm {
				w.desk.queue.loaded = false
			}
		}
	}
	vm.redraw()
}
func appraisalPrice(a project.Appraisal) string {
	if a.Price.IsZero() {
		return "No estimate"
	}
	prefix := ""
	switch a.Basis {
	case price.BasisBelow:
		prefix = "Under "
	case price.BasisAbove:
		prefix = "Over "
	default:
		if a.Bound != price.BoundNone {
			prefix = "Bound · "
		}
	}
	if a.Warn {
		prefix = "Review · " + prefix
	}
	return prefix + a.Price.String()
}
func (vm *viewModel) queueSettings() []formRow {
	d := &vm.desk
	v := &d.queue
	queue := "Off"
	if d.prefs.Queue {
		queue = "On"
	}
	compact := "Off"
	if d.prefs.Quick {
		compact = "On"
	}
	rows := []formRow{heading("Rapid appraisal"), buttons(formButton{"Save recent checks · " + queue, func() { d.prefs.Queue = !d.prefs.Queue; vm.saveDisplay() }, d.prefs.Queue}),
		hint("Keeps up to 100 distinct item copies locally. Requires price history and saved items. Rechecking refreshes the quote and preserves your tag."),
		buttons(formButton{"Compact price popup · " + compact, func() { d.prefs.Quick = !d.prefs.Quick; vm.saveDisplay() }, d.prefs.Quick}), hint("Hides price tables and secondary comparisons. Confidence and warnings remain visible."), heading("Tag keys"), hint("Choose a key and an action. Keys apply to the current popup or the selected queue row while Pricerth has focus.")}
	for i := 0; i < 4; i++ {
		rows = append(rows, buttons(formButton{fmt.Sprintf("F%d · %s", 7+i, d.prefs.tag(i)), func() { v.editing = i + 1; vm.redraw() }, v.editing == i+1}))
		if v.editing == i+1 {
			for names := range slices.Chunk(append(slices.Clone(project.Tags[:]), "Off"), 3) {
				var buttonsFor []formButton
				for _, tag := range names {
					buttonsFor = append(buttonsFor, button(tag, func() { d.prefs.Tags[i] = tag; v.editing = 0; vm.saveDisplay() }))
				}
				rows = append(rows, buttons(buttonsFor...))
			}
		}
	}
	return append(rows, buttons(button("Open queue", func() { vm.changePage("Queue") })))
}
func (vm *viewModel) queueRows() ([]formRow, []formRow) {
	v := &vm.desk.queue
	if vm.desk.noHistory {
		return []formRow{hint("Queue disabled for this check.")}, []formRow{hint("Open Home to view saved appraisals.")}
	}
	if !v.loaded {
		v.loaded = true
		var err error
		v.rows, err = vm.sessions.store.Appraisals()
		v.problem = ""
		if err != nil {
			v.problem = err.Error()
		}
	}
	if v.limit < 1 {
		v.limit = 20
	}
	left := []formRow{buttons(button("Reload queue", func() { v.loaded = false; vm.redraw() }), button("Queue settings", func() {
		vm.desk.settings = settingsView{tab: "Data", tools: dataTools{tab: "Queue"}}
		vm.changePage("Display")
	}))}
	if v.problem != "" {
		left = append(left, warning(v.problem))
	}
	if !vm.desk.prefs.Queue {
		left = append(left, hint("Recent checks are off. Enable them in Queue settings to collect new items."))
	}
	var available []project.Appraisal
	for _, a := range v.rows {
		if v.filter == "" || v.filter == a.Tag || v.filter == "Untagged" && a.Tag == "" {
			available = append(available, a)
		}
	}
	for group := range slices.Chunk([]string{"All", "Untagged", "Sell", "Craft", "Keep", "Discard"}, 3) {
		var bs []formButton
		for _, name := range group {
			key := name
			if name == "All" {
				key = ""
			}
			bs = append(bs, formButton{name, func() { v.filter = key; v.limit = 20; v.selected = ""; vm.redraw() }, v.filter == key})
		}
		left = append(left, buttons(bs...))
	}
	var selected *project.Appraisal
	if len(available) > 0 {
		i := slices.IndexFunc(available, func(a project.Appraisal) bool { return v.selected == a.ID })
		if i < 0 {
			i = 0
		}
		selected = &available[i]
		v.selected = selected.ID
	} else {
		v.selected = ""
	}
	left = append(left, heading(plural(len(available), "check", "checks")))
	for _, a := range available[:min(v.limit, len(available))] {
		tag := a.Tag
		if tag != "" {
			tag += " · "
		}
		left = append(left, buttons(formButton{tag + a.Item.DisplayName(), func() { v.selected = a.ID; vm.redraw() }, v.selected == a.ID}), fact(a.Checked.Local().Format("2 Jan 15:04")+" · "+a.League, appraisalPrice(a)))
	}
	if v.limit < len(available) {
		left = append(left, buttons(button("Show more", func() { v.limit += 20; vm.redraw() })))
	}
	if len(v.rows) > 0 {
		if v.clear {
			left = append(left, warning("Clear all appraisal copies and tags across leagues? Saved drafts and price history stay."), buttons(button("Confirm clear queue", func() {
				if e := vm.sessions.store.ClearAppraisals(); e != nil {
					v.problem = e.Error()
				} else {
					*v = appraisalView{}
				}
				vm.redraw()
			}), button("Cancel", func() { v.clear = false; vm.redraw() })))
		} else {
			left = append(left, buttons(button("Clear queue…", func() { v.clear = true; vm.redraw() })))
		}
	}
	right := []formRow{}
	if selected == nil && len(v.compare) == 0 {
		right = append(right, heading("Compare checked items"), hint("Choose a check, then Add to comparison. The first item is the reference for property changes."))
	}
	if selected != nil {
		a := *selected
		label := "Estimate"
		if a.Confidence != "" && a.Confidence != price.ConfidenceNone && !a.Price.IsZero() {
			label += " · " + string(a.Confidence)
		}
		right = append(right, heading(a.Item.DisplayName()), fact(label, appraisalPrice(a)))
		if !a.EstimatedAt.IsZero() {
			right = append(right, hint("Price as of "+a.EstimatedAt.Local().Format("2 Jan 15:04")))
		}
		var bs []formButton
		for _, t := range project.Tags {
			label := t
			if vm.desk.prefs.Queue {
				for i := 0; i < 4; i++ {
					if vm.desk.prefs.tag(i) == t {
						label = fmt.Sprintf("F%d %s", 7+i, t)
						break
					}
				}
			}
			bs = append(bs, formButton{label, func() {
				tag := t
				if tag == a.Tag {
					tag = ""
				}
				vm.assignTag(a.ID, tag)
			}, a.Tag == t})
		}
		right = append(right, buttons(bs[:2]...), buttons(bs[2:]...), hint("Tags are local notes. Discard never deletes a game item."))
		idx := slices.Index(v.compare, a.ID)
		if idx >= 0 {
			right = append(right, buttons(button("Remove from comparison", func() { v.compare = slices.Delete(v.compare, idx, idx+1); vm.redraw() })))
		} else if len(v.compare) < 4 {
			right = append(right, buttons(button("Add to comparison", func() { v.compare = append(v.compare, a.ID); vm.redraw() })))
		}
		if vm.desk.items.open != nil {
			right = append(right, buttons(vm.openItemButton(project.WorkItem{ID: a.ID, Item: a.Item, League: a.League, Page: "Items"})))
		}
	}
	if len(v.compare) > 0 {
		right = append(right, heading("Compare up to four items"), buttons(button("Reset comparison", func() { v.compare = nil; vm.redraw() })))
		var first *project.WorkItem
		for _, id := range v.compare {
			i := slices.IndexFunc(v.rows, func(q project.Appraisal) bool { return q.ID == id })
			if i < 0 {
				continue
			}
			q := v.rows[i]
			x := project.WorkItem{Item: q.Item, League: q.League, Checked: q.Checked}
			name := q.Item.DisplayName()
			if q.Tag != "" {
				name = q.Tag + " · " + name
			}
			right = append(right, fact(name, appraisalPrice(q)))
			right = append(right, itemDetails(x, first)[1:]...)
			if first == nil {
				first = &x
			}
		}
	} else if selected != nil {
		right = append(right, itemDetails(project.WorkItem{League: selected.League, Item: selected.Item}, nil)[1:]...)
	}
	return left, right
}
