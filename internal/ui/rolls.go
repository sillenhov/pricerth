package ui

import (
	"fmt"
	"pricerth/internal/craft"
	"pricerth/internal/project"
	"slices"
	"strings"
	"time"
)

type rollView struct {
	method, goal, expected, notice, patch string
	from                                  project.Roll
	deleting                              time.Time
	verify                                bool
}

func (vm *viewModel) openRollLog(step *project.Entry) {
	v := &vm.desk.roll
	*v = rollView{patch: craft.RulesPatch}
	if s := vm.sessions.current; step != nil && s != nil {
		v.method, _, _ = strings.Cut(step.Action, "\n")
		v.from.Session, v.from.ConfirmedAt = s.ID, step.At
		if step.Patch != "" {
			v.patch = step.Patch
		}
		if step.Finish != nil {
			v.goal = "All project goals on this action"
			v.expected = decimal(100 * *step.Finish)
		}
	}
	vm.changePage("Roll log")
}
func (vm *viewModel) rollRows() ([]formRow, []formRow) {
	v := &vm.desk.roll
	league := vm.leagueName()
	if vm.item == nil || league == "" || vm.desk.noHistory || vm.sessions.store.Dir == "" {
		return []formRow{hint("Check an item with local history enabled to log rolls.")}, nil
	}
	if v.patch == "" {
		v.patch = craft.RulesPatch
	}
	store := vm.sessions.store
	lib, e := store.LoadLibrary()
	if e != nil {
		return []formRow{warning(e.Error())}, nil
	}
	left := []formRow{heading("Record one outcome"), hint(league + " · " + vm.item.BaseType + " · rules " + v.patch)}
	if v.notice != "" {
		left = append(left, callout(v.notice))
	}
	if v.from.Session != "" {
		left = append(left, hint("Confirmed action · "+v.from.ConfirmedAt.Local().Format("2 Jan 15:04:05")), buttons(button("Use a separate roll", func() { vm.openRollLog(nil) })))
	} else {
		for _, names := range [][]string{{"Forgemark", "Fracture", "Essence", "Abyss"}, {"Corrupt", "Double corrupt", "Sanctify"}} {
			var bs []formButton
			for _, name := range names {
				bs = append(bs, button(name, func() { v.method = name; v.expected = ""; vm.redraw() }))
			}
			left = append(left, buttons(bs...))
		}
	}
	left = append(left, field("Action and grade", &v.method, "e.g. Greater Forgemark"), field("What counts as a hit?", &v.goal, "e.g. T2+ fire resistance"), field("Predicted chance for this event (%)", &v.expected, "Optional · 0 to 100"), hint("Use the chance for this action only. Blocked means the interaction was unavailable."))
	save := func(result string) func() {
		return func() {
			r := v.from
			r.At = time.Now().UTC()
			r.Method = strings.TrimSpace(v.method)
			r.Goal = strings.TrimSpace(v.goal)
			r.League, r.Patch, r.Base, r.Result = league, v.patch, vm.item.BaseType, result
			if v.expected != "" && result != "Blocked" {
				p, err := readAmount(v.expected)
				if err != nil || p > 100 {
					vm.desk.problem = "Use a percentage from 0 to 100."
					vm.redraw()
					return
				}
				p /= 100
				r.Expected = &p
			}
			updated := lib
			updated.Rolls = append(slices.Clone(lib.Rolls), r)
			if err := store.SaveLibrary(&updated); err != nil {
				vm.desk.problem = err.Error()
			} else {
				vm.desk.projects.loaded = false
				vm.desk.problem = ""
				v.notice = "Recorded · " + result
				v.deleting = time.Time{}
				if r.Session != "" {
					v.from = project.Roll{}
					v.method = ""
					v.goal = ""
					v.expected = ""
					v.patch = craft.RulesPatch
				}
			}
			vm.redraw()
		}
	}
	left = append(left, buttons(button("Hit", save("Hit")), button("Miss", save("Miss")), button("Blocked", save("Blocked"))), hint("Personal evidence only. These observations never change protected routes."))
	right := []formRow{heading("Observed results · " + league + " · " + v.patch), buttons(formButton{"Needs review", func() { v.verify = !v.verify; vm.redraw() }, v.verify}, button("Refresh", vm.redraw))}
	stats := lib.RollStats(league, v.patch)
	if len(stats) == 0 {
		right = append(right, hint("No observations yet. Log every attempt, including misses."))
	}
	for _, x := range stats {
		if v.verify && !x.Check() {
			continue
		}
		right = append(right, heading(x.Method+" · "+x.Base), hint(x.Goal), fact("Hits / misses / blocked", fmt.Sprintf("%d / %d / %d", x.Hits, x.Misses, x.Blocked)))
		if n := x.Hits + x.Misses; n > 0 {
			right = append(right, fact("Observed hit rate", targetOdds(float64(x.Hits)/float64(n))))
		}
		if x.Predicted > 0 {
			right = append(right, fact(fmt.Sprintf("%d with predictions · hits vs expected", x.Predicted), fmt.Sprintf("%d vs %.2f", x.Matched, x.Expected)))
		}
		if x.Check() {
			right = append(right, warning("Verify the interaction, conditions and odds before relying on them."))
		}
	}
	left = append(left, heading("Recent rolls"))
	for i := len(lib.Rolls) - 1; i >= 0; i-- {
		r := lib.Rolls[i]
		if r.League != league {
			continue
		}
		label := "Delete"
		if v.deleting.Equal(r.At) {
			label = "Confirm deletion"
		}
		left = append(left, hint(r.At.Local().Format("2 Jan 15:04")+" · "+r.Patch+" · "+r.Method+" · "+r.Result+" · "+r.Goal), buttons(button(label, func() {
			if !v.deleting.Equal(r.At) {
				v.deleting = r.At
				vm.redraw()
				return
			}
			updated := lib
			updated.Rolls = slices.Delete(slices.Clone(lib.Rolls), i, i+1)
			if e := store.SaveLibrary(&updated); e != nil {
				vm.desk.problem = e.Error()
			} else {
				vm.desk.projects.loaded = false
				v.notice = "Roll removed"
				vm.desk.problem = ""
			}
			v.deleting = time.Time{}
			vm.redraw()
		})))
		if len(left) > 55 {
			break
		}
	}
	return left, right
}
