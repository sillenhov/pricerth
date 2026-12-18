package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
)

type flexibleState struct {
	outcome       outcomeView
	query, search string
	floors        map[string]*string
	page          int
	savings       []craft.Saving
	checked       bool
	generation    int
}

func flexTier(n int) string {
	if n == 0 {
		return "Any tier"
	}
	return tierButtonName(n)
}
func cloneRules(r craft.Constraints) craft.Constraints {
	r.Minimum = maps.Clone(r.Minimum)
	r.Any = slices.Clone(r.Any)
	r.Avoid = slices.Clone(r.Avoid)
	r.Prefer = slices.Clone(r.Prefer)
	return r
}
func ruleCount(r craft.Constraints) int {
	return len(r.Minimum) + len(r.Any) + len(r.Avoid) + len(r.Prefer) + r.FreePrefixes + r.FreeSuffixes
}

type rulesBackend struct {
	*craft.TargetPlanner
	goals craft.GoalSet
}

func (b rulesBackend) SolveWith(ctx context.Context, _ []craft.Goal, _, _ []string) (craft.TargetResult, error) {
	return b.SolveGoals(ctx, b.goals)
}
func (vm *viewModel) plannerForItem() *craft.TargetPlanner {
	p, _ := vm.target.backend.(*craft.TargetPlanner)
	if s := vm.sessions.current; s != nil && p != nil {
		paid, _ := s.Spent()
		return p.WithBudget(max(0, s.Budget-paid))
	}
	if p != nil && vm.target.outcomeBudget > 0 {
		return p.WithBudget(vm.target.outcomeBudget)
	}
	return p
}
func (vm *viewModel) ruleRows() []formRow {
	t := &vm.target
	if ruleCount(t.rules) == 0 && t.outcomeBudget == 0 {
		return nil
	}
	title := "Flexible goals · More → Goals"
	if vm.desk.open {
		title = "Flexible goals · edit in Goals"
	}
	lines := []formRow{heading(title)}
	if t.outcomeBudget > 0 {
		lines = append(lines, fact("Crafting limit", vm.targetCost(t.outcomeBudget)))
	}
	if len(t.rules.Any) > 0 {
		var options []string
		for _, g := range t.rules.Any {
			options = append(options, t.mod(g.ID).Label())
		}
		lines = append(lines, hint("One of "+strings.Join(options, " or ")))
	}
	if n := len(t.rules.Minimum); n > 0 {
		lines = append(lines, hint(plural(n, "roll minimum", "roll minimums")+" · only tiers that guarantee it"))
	}
	if n := t.rules.FreePrefixes + t.rules.FreeSuffixes; n > 0 {
		lines = append(lines, hint(fmt.Sprintf("Leave open · %d prefixes, %d suffixes", t.rules.FreePrefixes, t.rules.FreeSuffixes)))
	}
	if len(t.rules.Avoid)+len(t.rules.Prefer) > 0 {
		lines = append(lines, hint(fmt.Sprintf("Avoid %d · Prefer %d", len(t.rules.Avoid), len(t.rules.Prefer))))
	}
	return lines
}
func (vm *viewModel) reviewSavings() {
	s, d := &vm.target, &vm.desk.flex
	p := vm.plannerForItem()
	if p == nil || !vm.canSpend() || s.solving {
		return
	}
	d.outcome.open = false
	d.checked = false
	vm.changePage("Goals")
	g, id := s.goalsCopy(), s.generation
	e, err := vm.limitTrialBudget(vm.desk.econ)
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	vm.startJob("Checking lower tiers…", true, func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		choices, err := p.Compromises(ctx, g, e)
		return func() {
			if id == s.generation {
				d.savings, d.checked, d.generation = choices, true, id
			}
		}, err
	})
}

func (vm *viewModel) goalsRows() ([]formRow, []formRow) {
	s, d := &vm.target, &vm.desk.flex
	r := &s.rules
	if s.backend == nil {
		return []formRow{heading("Loading available modifiers…"), warning(s.problem)}, nil
	}
	apply := func() {
		vm.cancelJob()
		d.checked = false
		vm.desk.problem = ""
		vm.solve()
	}
	if d.outcome.open {
		return vm.outcomeRows()
	}
	left := []formRow{buttons(button("Plan from final stats", func() { d.outcome.open = true; vm.redraw() })), heading("Required rolls")}
	if len(s.goals) == 0 {
		left = append(left, hint("Choose Add in Plan first."))
	} else {
		left = append(left, hint("Only tiers whose lowest roll meets your minimum count."))
	}
	if d.floors == nil {
		d.floors = map[string]*string{}
	}
	for id := range d.floors {
		if _, ok := s.chosen(id); !ok {
			delete(d.floors, id)
		}
	}
	for _, g := range s.goals {
		value := d.floors[g.ID]
		if value == nil {
			value = new(string)
			if n, ok := r.Minimum[g.ID]; ok {
				*value = decimal(n)
			}
			d.floors[g.ID] = value
		}
		m := s.mod(g.ID)
		name, _, hybrid := strings.Cut(m.Label(), " · ")
		if g.Tier > 0 {
			left = append(left, hint(tierName(g.Tier)+" · "+tierRange(m, g.Tier)))
		}
		if hybrid {
			name += " only"
		}
		left = append(left, field("Minimum "+name, value, "No minimum"))
		if p := vm.plannerForItem(); p != nil && g.Tier > 0 && r.Minimum[g.ID] > 0 {
			if x, ok := p.RollFraction(g.ID, g.Tier, r.Minimum[g.ID]); ok && x > 0 && x < 1 {
				left = append(left, hint(fmt.Sprintf("Estimated %.1f%% within T%d, assuming uniform integer rolls. Excluded from the safe route.", 100*x, g.Tier)))
			}
		}
	}
	if len(s.goals) > 0 {
		left = append(left, buttons(button("Apply minimums", func() {
			floors := map[string]float64{}
			for _, g := range s.goals {
				v := strings.TrimSpace(*d.floors[g.ID])
				if v == "" {
					continue
				}
				n, err := readAmount(v)
				if err != nil || n == 0 {
					vm.desk.problem = "Use a positive roll or leave it blank."
					vm.redraw()
					return
				}
				floors[g.ID] = n
			}
			r.Minimum = floors
			apply()
		})))
	}
	left = append(left, heading("Leave slots open"))
	pref, suff := s.backend.Limits()
	for i, lim := range []int{pref, suff} {
		name, val := "Prefixes", &r.FreePrefixes
		if i == 1 {
			name, val = "Suffixes", &r.FreeSuffixes
		}
		var opts []formButton
		for n := 0; n <= lim; n++ {
			opts = append(opts, formButton{count(n), func() { *val = n; apply() }, *val == n})
		}
		left = append(left, hint(name), buttons(opts...))
	}
	left = append(left, heading("Other conditions"), hint("One of requires at least one choice. Prefer is optional. Avoid excludes that modifier at the finish."))
	for i, list := range [][]craft.Goal{r.Any, r.Prefer} {
		for _, g := range list {
			name := []string{"One of", "Prefer"}[i]
			if g.Tier > 0 {
				name += " · " + tierButtonName(g.Tier)
			}
			items := &r.Any
			if i == 1 {
				items = &r.Prefer
			}
			m := s.mod(g.ID)
			left = append(left, fact(m.Label(), name))
			if g.Tier > 0 {
				left = append(left, hint(tierRange(m, g.Tier)))
			}
			opts := []formButton{button("Clear condition", func() {
				*items = slices.DeleteFunc(*items, func(other craft.Goal) bool { return g.ID == other.ID })
				apply()
			})}
			if len(m.Tiers) > 0 {
				tiers := tierOptions(m)
				pos := slices.Index(tiers, g.Tier)
				set := func(n int) func() {
					return func() {
						for j, other := range *items {
							if other.ID == g.ID {
								(*items)[j].Tier = tiers[n]
								break
							}
						}
						apply()
					}
				}
				if pos > 0 {
					opts = append(opts, button(flexTier(tiers[pos-1]), set(pos-1)))
				}
				if pos+1 < len(tiers) {
					opts = append(opts, button(flexTier(tiers[pos+1]), set(pos+1)))
				}
			}
			left = append(left, buttons(opts...))
		}
	}
	for _, id := range r.Avoid {
		left = append(left, fact(s.mod(id).Label(), "Avoid"), buttons(button("Clear condition", func() { r.Avoid = slices.DeleteFunc(r.Avoid, func(key string) bool { return key == id }); apply() })))
	}
	left = append(left, buttons(button("View plan", func() { vm.changePage("Plan") }), button("Clear flexible goals", func() { s.rules = craft.Constraints{}; d.floors = nil; apply() })))
	var right []formRow
	if s.solving {
		right = append(right, hint("Calculating…"))
	} else if s.problem != "" {
		right = append(right, warning(s.problem))
	} else if s.result.Message != "" {
		right = append(right, hint(s.result.Message))
	} else if len(s.routes()) > 0 || s.result.Complete {
		right = append(right, heading(vm.planSummary()))
	}
	right = append(right, heading("Find another modifier"), field("Search by name or abbreviation", &d.query, "fire res, es, dex"), buttons(button("Search", func() { d.search = d.query; d.page = 0; vm.redraw() })))
	if d.search != "" {
		right = append(right, hint("Choose at least one of the alternatives, prefer a bonus or exclude a modifier."))
		copy := *s
		copy.query = d.search
		matches := append(copy.matches("prefix"), copy.matches("suffix")...)
		matches = slices.DeleteFunc(matches, func(m craft.TargetMod) bool {
			has := func(g craft.Goal) bool { return g.ID == m.ID }
			return m.Fractured || slices.ContainsFunc(r.Any, has) || slices.ContainsFunc(r.Prefer, has) || slices.Contains(r.Avoid, m.ID)
		})
		const per = 5
		d.page = min(d.page, max(0, (len(matches)-1)/per))
		if len(matches) == 0 {
			right = append(right, hint("No unassigned modifiers matched."))
		}
		for _, m := range matches[d.page*per : min(len(matches), (d.page+1)*per)] {
			add := func(kind string) func() {
				return func() {
					goal := craft.Goal{ID: m.ID}
					switch kind {
					case "One of":
						r.Any = append(r.Any, goal)
					case "Prefer":
						r.Prefer = append(r.Prefer, goal)
					case "Avoid":
						r.Avoid = append(r.Avoid, m.ID)
					}
					apply()
				}
			}
			right = append(right, fact(m.Label(), m.Side), buttons(button("One of", add("One of")), button("Prefer", add("Prefer")), button("Avoid", add("Avoid"))))
		}
		if len(matches) > per {
			right = append(right, buttons(button("Previous", func() { d.page = max(0, d.page-1); vm.redraw() }), button("Next", func() { d.page++; vm.redraw() })))
		}
	}
	right = append(right, heading("Find savings"), hint("Check one tier first, then up to two tier changes if needed to cut average cost by 25% or unlock a route. Locks and numeric minimums stay in place. Uses the costs applied in Compare."))
	if vm.plannerForItem() != nil && vm.canSpend() && !s.solving && len(s.goals) > 0 {
		right = append(right, buttons(button("Compare lower tiers", vm.reviewSavings)))
		if d.checked && d.generation == s.generation {
			if len(d.savings) == 0 {
				right = append(right, hint("No cheaper one-tier change or major two-tier saving found."))
			}
			for i, c := range d.savings {
				label := "Alternative requirements"
				if i == 0 {
					label = "Lowest average among tested changes"
				}
				right = append(right, heading(label))
				for _, x := range c.Changes {
					right = append(right, fact(s.mod(x.ID).Label(), tierName(x.Tier)))
				}
				right = append(right, fact("Average cost", vm.targetCost(c.Average)), fact("Chance on this item", targetOdds(c.Route.Chance)))
				if c.Route.Chance > 0 && c.Route.Chance < 1 {
					right = append(right, hint(fmt.Sprintf("About %.1f attempts per success on identical starting items. This copy can still miss.", 1/c.Route.Chance)))
				}
				if c.BaselineKnown {
					right = append(right, fact("Average saved", vm.targetCost(c.Reduction)))
				}
				if !vm.desk.econ.ReplacementKnown {
					right = append(right, hint("Excludes replacement costs."))
				}
				right = append(right, buttons(button("Use this tier", func() { vm.loadGoals(c.Goals); vm.changePage("Plan"); vm.solve() })))
			}
		}
	}
	if !vm.practice && len(s.goals) > 0 {
		right = append(right, buttons(button("Compare starting items", func() { vm.desk.reverse = reverseView{usePlan: true}; vm.changePage("Recreate") })))
	}
	return left, right
}
