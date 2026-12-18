package ui

import (
	"fmt"
	"pricerth/internal/price"
	"pricerth/internal/profit"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"
)

type presetView struct {
	previous                      *finderDraft
	previousOrder                 string
	browsing, custom              bool
	name, editingName, removeName string
}
type presetSummary struct {
	Name, League     string
	At               time.Time
	Checked, Matches int
	Best             float64
}

func totalsText(t price.ItemTotals) string {
	var rows []string
	for _, k := range price.TotalStats {
		if v := t[k.ID]; v > 0 {
			rows = append(rows, k.Label+"="+decimal(v))
		}
	}
	return strings.Join(rows, ", ")
}

// A new idea inherits the current budget and targets. Opening a saved
// strategy uses its own limits, even if it is in a different currency.
func (s *finderView) loadIdea(st profit.Strategy) {
	draft := s.finderDraft
	s.loadStrategy(st, false)
	s.filters.Units = draft.filters.Units
	s.budget, s.buy, s.craft = draft.budget, draft.buy, draft.craft
	s.minimum, s.roi, s.chance = draft.minimum, draft.roi, draft.chance
	s.order = s.previousOrder
}

func (s *finderView) loadStrategy(st profit.Strategy, editing bool) {
	previous, order := s.previous, s.previousOrder
	if previous == nil {
		draft := s.finderDraft
		previous, order = &draft, s.order
	}
	s.presetView = presetView{custom: true, name: st.Name, previous: previous, previousOrder: order}
	if editing {
		s.editingName = st.Name
	}
	s.filters = st.Filters
	s.setLimits()
	s.setCriteria(st.Filters.Criteria)
	s.finish = totalsText(st.Filters.Finish)
	s.sequence = strings.Join(st.Filters.Sequence, ", ")
	s.index = -1
	s.band = 0
	s.advanced = true
	s.editing = true
	s.choosing = false
	s.clearResults()
}

func (vm *viewModel) leaveStrategy() {
	s := &vm.desk.finder
	s.edit(-1)
	if s.previous != nil {
		league := s.league
		s.finderDraft, s.order = *s.previous, s.previousOrder
		s.league = league
	}
	s.presetView = presetView{}
	s.editing = len(s.shortlist) == 0 || s.target != ""
	s.clearResults()
	vm.desk.problem = ""
	vm.redraw()
}

func (s *finderView) matchesPreset(list []profit.Strategy, f profit.Filters) bool {
	return s.editingName != "" && s.editingName == s.name && slices.ContainsFunc(list, func(st profit.Strategy) bool { return st.Name == s.editingName && reflect.DeepEqual(st.Filters, f) })
}

func (vm *viewModel) saveStrategy() {
	s, d := &vm.desk.finder, &vm.desk
	name := strings.TrimSpace(s.name)
	if name == "" || len([]rune(name)) > 72 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		d.problem = "Give your preset a name of 1–72 characters."
		vm.redraw()
		return
	}
	f, e := s.resolve()
	if e != nil {
		d.problem = e.Error()
		vm.redraw()
		return
	}
	list := slices.Clone(d.prefs.Strategies)
	i := -1
	for n, st := range list {
		if st.Name == s.editingName {
			i = n
		} else if strings.EqualFold(st.Name, name) {
			d.problem = "This name is taken. Rename your preset or edit the existing one."
			vm.redraw()
			return
		}
	}
	st := profit.Strategy{Name: name, Filters: f}
	if i >= 0 {
		list[i] = st
	} else {
		list = append(list, st)
	}
	if !s.matchesPreset(d.prefs.Strategies, f) {
		d.prefs.Probes = slices.DeleteFunc(slices.Clone(d.prefs.Probes), func(p presetSummary) bool { return p.Name == s.editingName })
	}
	d.prefs.Strategies = list
	s.name, s.editingName = name, name
	d.problem = ""
	if s.report != nil {
		vm.recordStrategy(*s.report)
	}
	vm.saveDisplay()
}

func (vm *viewModel) recordStrategy(r profit.Report) {
	s, d := &vm.desk.finder, &vm.desk
	if !s.custom || s.editingName == "" || r.Partial || r.Skipped > 0 || r.Coverage.Problem != "" || expired(&r) || d.noHistory {
		return
	}
	if !s.matchesPreset(d.prefs.Strategies, s.applied) {
		return
	}
	h := presetSummary{Name: s.editingName, League: r.League, At: r.At, Checked: r.Checked}
	for _, c := range r.Results {
		if c.Group == profit.Recommended {
			h.Matches++
			h.Best = max(h.Best, c.Quote.Conservative)
		}
	}
	prev := slices.DeleteFunc(slices.Clone(d.prefs.Probes), func(v presetSummary) bool { return v.Name == h.Name })
	d.prefs.Probes = append(prev, h)
	vm.saveDisplay()
}

func (vm *viewModel) strategyRows() ([]formRow, []formRow) {
	s, d := &vm.desk.finder, &vm.desk
	open := func(st profit.Strategy, edit bool) { s.loadStrategy(st, edit); d.problem = ""; vm.redraw() }
	idea := func(st profit.Strategy) { s.loadIdea(st); d.problem = ""; vm.redraw() }
	left := []formRow{buttons(button("‹ Back", func() { s.browsing = false; vm.redraw() })), heading("My presets"), primary("+ Create preset", func() { idea(profit.Strategy{Filters: profit.Default()}) })}
	if len(d.prefs.Strategies) == 0 {
		left = append(left, hint("Save your own rules or copy a strategy to try it with your budget."))
	}
	for _, st := range d.prefs.Strategies {
		left = append(left, heading(st.Name))
		if !d.noHistory {
			for _, h := range d.prefs.Probes {
				if h.Name == st.Name && h.League == s.league {
					left = append(left, hint(fmt.Sprintf("Last test · %s · %d of %d matched · best %s", h.At.Local().Format("2 Jan 15:04"), h.Matches, h.Checked, profitGain(h.Best))))
				}
			}
		}
		left = append(left, buttons(button("Open", func() { open(st, true) }), button("Duplicate", func() { st.Name += " copy"; open(st, false) }), button("Delete", func() { s.removeName = st.Name; vm.redraw() })))
		if s.removeName == st.Name {
			left = append(left, buttons(button("Confirm delete", func() {
				d.prefs.Strategies = slices.DeleteFunc(slices.Clone(d.prefs.Strategies), func(v profit.Strategy) bool { return v.Name == st.Name })
				d.prefs.Probes = slices.DeleteFunc(slices.Clone(d.prefs.Probes), func(v presetSummary) bool { return v.Name == st.Name })
				s.removeName = ""
				if s.editingName == st.Name {
					s.editingName = ""
				}
				vm.saveDisplay()
			}), button("Cancel", func() { s.removeName = ""; vm.redraw() })))
		}
	}
	right := []formRow{heading("Suggested this scan")}
	if s.report == nil || expired(s.report) || len(s.report.Suggestions) == 0 {
		right = append(right, hint("A strategy needs profitable examples from two sellers with independent prices for both stages."))
	} else {
		for _, v := range s.report.Suggestions {
			tag := "Preparation"
			if v.Random {
				tag = "Random craft"
			}
			right = append(right, buttons(button(v.Name, func() { open(s.forEditing(v.Strategy), false) })), hint(fmt.Sprintf("%s · %d sellers · up to %s", tag, v.Sellers, s.money().gain(v.Best))))
		}
	}
	right = append(right, heading("Ideas to test"), hint("Choose an idea to edit its filters. A fresh scan checks whether it pays."))
	for _, st := range profit.Ideas() {
		right = append(right, buttons(button(st.Name, func() { idea(st) })))
	}
	return left, right
}
