package ui

import (
	"context"
	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"slices"
	"strconv"
	"strings"
)

type modEditor struct {
	side    string
	header  int
	options []craft.EditOption
	family  string
	index   int
	values  []string
}

func (vm *viewModel) openModEditor(side string, header int) {
	s := &vm.desk.sim
	s.selected = nil
	s.inspect = false
	s.clearSearch()
	e := &modEditor{side: side, header: header}
	s.edit = e
	f := s.frames[s.current]
	if side != "" {
		e.options = slices.DeleteFunc(f.planner.EditOptions(header, s.locks), func(v craft.EditOption) bool { return v.Side != side })
		if header != 0 {
			for _, m := range f.state.Affixes {
				if m.Header == header {
					for i, r := range e.options {
						if r.ID == m.Side+"|"+m.Text && r.Tier == m.Tier {
							e.choose(i)
							var vals []string
							for _, line := range f.state.Item.Mods {
								if line.Header == header {
									for _, v := range line.Values {
										vals = append(vals, strconv.FormatFloat(v, 'f', -1, 64))
									}
								}
							}
							if len(vals) == len(e.values) {
								e.values = vals
							}
							break
						}
					}
				}
			}
		}
	}
	vm.desk.problem = ""
	vm.redraw()
}
func (e *modEditor) choose(i int) {
	r := e.options[i]
	e.family = r.ID
	e.index = i
	e.values = nil
	for _, b := range r.Ranges {
		e.values = append(e.values, strconv.FormatFloat(max(b[0], b[1]), 'f', -1, 64))
	}
}
func (vm *viewModel) saveEdit(remove bool) {
	s := &vm.desk.sim
	e := s.edit
	parent := s.current
	f := s.frames[parent]
	var want *craft.EditOption
	var values []float64
	label := "Removed modifier"
	if !remove {
		want = &e.options[e.index]
		label = "Set " + want.Label + " · T" + count(want.Tier)
		for _, raw := range e.values {
			v, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
			if err != nil {
				vm.desk.problem = "Enter a number in every roll field."
				vm.redraw()
				return
			}
			values = append(values, v)
		}
	}
	header, locks := e.header, slices.Clone(s.locks)
	vm.runJob("Checking the new modifiers…", func(ctx context.Context) (func(), error) {
		p, err := f.planner.Edit(ctx, header, want, values, locks)
		if err != nil {
			return nil, err
		}
		return func() {
			s.add(simulationFrame{planner: p, state: p.State(), action: "Manual · " + label, note: "No currency spent", paid: f.paid, unknown: f.unknown, parent: parent, depth: f.depth + 1})
			vm.loadSimulationActions()
		}, nil
	})
}
func (vm *viewModel) editorRows() []formRow {
	s := &vm.desk.sim
	e := s.edit
	f := s.frames[s.current]
	done := func() { s.edit = nil; s.clearSearch(); vm.desk.problem = ""; vm.redraw() }
	rows := []formRow{buttons(button("Back to currency", done)), heading("Edit modifiers · free")}
	if e.side == "" {
		rows = append(rows, hint("Select a modifier to replace it, change its tier or remove it. Only this copy changes."))
		for _, side := range []string{"prefix", "suffix"} {
			label := "Prefixes"
			if side == "suffix" {
				label = "Suffixes"
			}
			rows = append(rows, heading(label))
			for _, m := range f.state.Affixes {
				if m.Side == side {
					name := strings.Join(m.Lines, " · ")
					if m.Fractured || slices.Contains(s.locks, side+"|"+m.Text) {
						rows = append(rows, hint(name+" · Locked"))
						continue
					}
					rows = append(rows, buttons(button(name, func() { vm.openModEditor(side, m.Header) })))
				}
			}
			if used, limit := f.slots(side); used < limit {
				rows = append(rows, buttons(button("Add "+side, func() { vm.openModEditor(side, 0) })))
			}
		}
		return rows
	}
	back := button("All modifiers", func() { vm.openModEditor("", 0) })
	if e.header != 0 {
		rows = append(rows, buttons(back, button("Remove", func() { vm.saveEdit(true) })))
	} else {
		rows = append(rows, buttons(back))
	}
	if e.family == "" {
		var opts []simulationOption
		seen := map[string]bool{}
		for i, r := range e.options {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			opts = append(opts, simulationOption{strings.ReplaceAll(r.Label, "\n", " · "), "Choose", func() { e.choose(i); vm.redraw() }})
		}
		if len(opts) == 0 {
			return append(rows, hint("No open slot or eligible modifiers. Replace an existing modifier first."))
		}
		return append(rows, vm.simulationOptions(opts, "Search "+e.side)...)
	}
	opt := e.options[e.index]
	rows = append(rows, callout(opt.Description), buttons(button("Choose another modifier", func() { e.family = ""; s.clearSearch(); vm.redraw() })))
	var tiers []formButton
	for i, r := range e.options {
		if r.ID == e.family {
			tiers = append(tiers, formButton{"T" + count(r.Tier), func() { e.choose(i); vm.redraw() }, e.index == i})
			if len(tiers) == 4 {
				rows = append(rows, buttons(tiers...))
				tiers = nil
			}
		}
	}
	if len(tiers) > 0 {
		rows = append(rows, buttons(tiers...))
	}
	for j, b := range opt.Ranges {
		lo, hi := min(b[0], b[1]), max(b[0], b[1])
		if lo == hi {
			continue
		}
		name := "Value " + count(j+1) + " · " + strconv.FormatFloat(lo, 'f', -1, 64) + " to " + strconv.FormatFloat(hi, 'f', -1, 64)
		rows = append(rows, field(name, &e.values[j], "Roll"))
	}
	if e.header == 0 && f.state.Item.Rarity != parser.RarityRare {
		if used, _ := f.slots(e.side); used > 0 {
			rows = append(rows, hint("Adding this "+e.side+" makes the copy rare."))
		} else if f.state.Item.Rarity == parser.RarityNormal {
			rows = append(rows, hint("Adding this "+e.side+" makes the copy magic."))
		}
	}
	return append(rows, primary("Apply edit · no currency", func() { vm.saveEdit(false) }))
}
