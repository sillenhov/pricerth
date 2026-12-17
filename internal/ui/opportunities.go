package ui

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"pricerth/internal/character"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

type summarizeItem func(*parser.Item) *price.ItemSummary
type marketPick struct {
	index  int
	bench  price.Benchmark
	margin float64
}
type opportunities struct {
	profitOrder        string
	road               roadView
	scenario           *candidate
	yieldOrder, robust bool
	absolute           bool
	pob                bool
	metric             string
	flips              *flipScan
	crafting           bool
	budget, minimum    string
	gear               bool
	gearOrder          int
	passingOnly        bool
	report             *scanReport
}
type scanReport struct {
	held                  map[string]bool
	budget, minimum       float64
	verified              map[int]character.Performance
	source                *price.Result
	entries               []candidate
	picks                 []marketPick
	upgrades              []character.Upgrade
	setups                []character.Upgrade // stable indices across sorting, verification and per-slot alternatives
	evaluated             int
	limited               bool
	bySlot                []int
	failed                map[int]string
	profile               character.Profile
	weak, excess, skipped int
}

func gearFor(c candidate, class string) character.Option {
	if c.offer == nil && c.item != nil {
		return character.Option{Gear: character.Equipped(c.item), Cost: c.cost, Slots: character.Slots(c.item.Class)}
	}
	if c.offer == nil || c.offer.Item == nil {
		return character.Option{}
	}
	gear := project.SummaryGear(c.offer.Item)
	gear.Name = c.name
	return character.Option{Gear: gear, Slots: character.Slots(class), Cost: c.cost}
}
func (s *scanReport) scan(ctx context.Context, summarize summarizeItem, budget, minimum float64) error {
	s.budget, s.minimum = budget, minimum
	var options []character.Option
	res := s.source
	if res == nil || res.Item == nil {
		return fmt.Errorf("No item for this search.")
	}
	for i, c := range s.entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if budget > 0 && c.cost > budget {
			s.excess++
			continue
		}
		option := gearFor(c, res.Item.Class)
		option.Key = i
		option.Slots = slices.DeleteFunc(option.Slots, func(slot string) bool { return s.held[slot] })
		if len(option.Slots) > 0 {
			options = append(options, option)
		}
		if c.crafted || c.cost == 0 {
			s.skipped++
			continue
		}
		var offer price.Listing
		if c.offer != nil {
			offer = *c.offer
		} else if c.item != nil && c.item.Class == res.Item.Class && summarize != nil {
			offer = price.Listing{Item: summarize(c.item), Divine: c.cost}
		} else {
			s.skipped++
			continue
		}
		bench, err := res.BenchmarkOffer(ctx, offer)
		if err != nil {
			return err
		}
		if !bench.Supported {
			s.weak++
			continue
		}
		if delta := bench.Low - c.cost; delta > 1e-8 && delta+1e-8 >= minimum {
			s.picks = append(s.picks, marketPick{i, bench, delta})
		}
	}
	slices.SortStableFunc(s.picks, func(a, b marketPick) int { return cmp.Compare(b.margin, a.margin) })
	plan, err := s.profile.PlanUpgrades(ctx, options, budget)
	if err != nil {
		return err
	}
	s.upgrades, s.setups, s.evaluated, s.limited = plan.Choices, plan.Choices, plan.Evaluated, plan.Limited
	for _, solo := range plan.BySlot {
		i := slices.IndexFunc(s.upgrades, func(u character.Upgrade) bool { return slices.Equal(solo.Swaps, u.Swaps) })
		if i < 0 {
			i = len(s.setups)
			s.setups = append(s.setups, solo)
		}
		s.bySlot = append(s.bySlot, i)
	}
	return nil
}
func (vm *viewModel) scanOffers() {
	d := &vm.desk.deals
	budget, err := readAmount(d.budget)
	minimum, other := readAmount(d.minimum)
	if err != nil || other != nil {
		vm.desk.problem = "Enter nonnegative costs in divine."
		vm.redraw()
		return
	}
	entries := vm.upgradeCandidates()
	if len(entries) == 0 && !d.gear {
		vm.desk.problem = "Add an item or run the search first."
		vm.redraw()
		return
	}
	d.pob = false
	h := vm.characterView()
	report := &scanReport{source: vm.candidateSource(), entries: entries, profile: h.profile.Clone(), held: maps.Clone(h.held)}
	summarize := vm.summarize
	vm.runJob("Checking prices and gear combinations…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		err := report.scan(ctx, summarize, budget, minimum)
		return func() { d.report = report; d.crafting = false; d.passingOnly = false }, err
	})
}
func (vm *viewModel) opportunityRows() ([]formRow, []formRow) {
	d := &vm.desk.deals
	if d.road.open {
		return vm.roadRows()
	}
	if d.budget == "" && d.minimum == "" {
		d.minimum = "0"
		d.budget = decimal(vm.desk.econ.Budget)
	}
	candidates := vm.candidates()
	left := []formRow{heading("Check offers on demand"), hint("Use the existing pool, run one search or add your own items. No background searches or buying."), fact("Available offers", count(len(candidates))), field("Total budget in divine", &d.budget, "0 means no limit"), field("Minimum gap or craft margin in divine", &d.minimum, "0 for any positive gap"), buttons(button("Analyze these offers", vm.scanOffers), button("Find profitable crafts", vm.scanFlips))}
	left = append(left, buttons(button("Upgrade roadmap", vm.openRoad), button("Compare in Build goals", func() { vm.goPanel("Build goals") })))
	if c := d.scenario; c != nil {
		left = append(left, heading("Hypothetical craft"), fact(c.name, vm.targetCost(c.cost)), hint("Gear and PoB2 only. The branch cost assumes this roll succeeds on the owned item."), buttons(button("Remove simulated craft", func() { vm.cancelJob(); d.scenario = nil; d.report = nil; vm.desk.hero.shopping = nil; vm.redraw() })))
	}
	left = append(left, vm.candidateRows()...)
	tab := func(gear, crafting, pob bool) func() {
		return func() {
			vm.cancelJob()
			vm.desk.problem = ""
			d.gear, d.crafting, d.pob = gear, crafting, pob
			vm.redraw()
		}
	}
	right := []formRow{buttons(formButton{"Price gaps", tab(false, false, false), !d.gear && !d.crafting && !d.pob}, formButton{"Gear upgrades", tab(true, false, false), d.gear && !d.crafting && !d.pob}, formButton{"Crafts", tab(false, true, false), d.crafting}, formButton{"PoB2", tab(false, false, true), d.pob})}
	if d.pob {
		return left, append(right, vm.shoppingRows()...)
	}
	if d.crafting {
		return left, append(right, vm.flipRows()...)
	}
	if d.gear {
		right = append(right, hint("Try up to four items together within one budget. Each gear goal is worth 100 points. Replacements must preserve goals already met."))
		h := vm.characterView()
		if len(h.profile.Items) > 0 {
			right = append(right, heading("Keep equipped"), hint("Select slots to exclude from gear upgrades, then analyze offers."))
			for group := range slices.Chunk(slices.Sorted(maps.Keys(h.profile.Items)), 3) {
				var opts []formButton
				for _, slot := range group {
					label := slot
					if h.held[slot] {
						label = "Keep " + slot
					}
					opts = append(opts, formButton{label, func() {
						vm.cancelJob()
						if h.held == nil {
							h.held = map[string]bool{}
						}
						h.held[slot] = !h.held[slot]
						d.report = nil
						vm.redraw()
					}, h.held[slot]})
				}
				right = append(right, buttons(opts...))
			}
		}
	} else {
		right = append(right, hint("Compare each offer with three or more other close sellers of the same base. A gap to asking prices does not establish a resale price."))
	}
	report := d.report
	if report == nil || report.source != vm.candidateSource() {
		return left, append(right, hint("Analyze offers to see comparisons."))
	}
	if budget, e := readAmount(d.budget); e != nil || budget != report.budget {
		return left, append(right, warning("Your budget changed. Analyze these offers again."))
	}
	if minimum, e := readAmount(d.minimum); !d.gear && (e != nil || minimum != report.minimum) {
		return left, append(right, warning("Your minimum gap changed. Analyze these offers again."))
	}
	right = append(right, heading("Last analysis · "+plural(len(report.entries), "offer", "offers")))
	if report.excess > 0 {
		right = append(right, fact("Over budget", count(report.excess)))
	}
	if d.gear {
		if len(report.profile.Goals) == 0 {
			return left, append(right, buttons(button("Set equipment targets", func() { vm.changePage("Character") })))
		}
		right = append(right, vm.compareGear(report)...)
		if len(report.upgrades) == 0 {
			return left, append(right, hint("Keep your gear. No improvement found in the combinations checked."))
		}
		before := report.profile.Totals()
		h := vm.characterView()
		canVerify := h.imported != "" && character.EngineAvailable()
		if canVerify {
			right = append(right, hint("PoB2 equips the selected items together on the imported build."))
			if len(report.verified) > 0 {
				var examples []shopResult
				for _, n := range slices.Sorted(maps.Keys(report.verified)) {
					examples = append(examples, shopResult{perf: report.verified[n]})
				}
				right = append(right, vm.limitRows(examples)...)
			}
			if len(h.limits.minimum) > 0 {
				right = append(right, hint("Build limits apply to the PoB2 check. The initial shortlist uses equipment targets."))
			}
		}
		right, indices := vm.rankUpgrades(right, report, canVerify)
		for position, n := range indices {
			right = append(right, vm.upgradeRows(report, n, position, report.setups[n], before, canVerify)...)
		}
		return left, right
	}
	right = append(right, fact("Insufficient independent evidence", count(report.weak)), fact("Owned or unsupported offers", count(report.skipped)))
	if len(report.picks) == 0 {
		return left, append(right, hint("No offers clear the requested gap with enough evidence."))
	}
	picks := slices.Clone(report.picks)
	stable := func(x marketPick) bool {
		return x.bench.WithoutAnchor > report.entries[x.index].cost+1e-8 && x.bench.WithoutAnchor-report.entries[x.index].cost+1e-8 >= report.minimum
	}
	right = append(right, buttons(formButton{"Largest gap", func() { d.yieldOrder = false; vm.redraw() }, !d.yieldOrder}, formButton{"Gap per divine", func() { d.yieldOrder = true; vm.redraw() }, d.yieldOrder}), buttons(formButton{"Require gap without main seller", func() { d.robust = !d.robust; vm.redraw() }, d.robust}))
	if d.robust {
		picks = slices.DeleteFunc(picks, func(x marketPick) bool { return !stable(x) })
	}
	if d.yieldOrder {
		slices.SortStableFunc(picks, func(a, b marketPick) int {
			return cmp.Compare(b.margin/report.entries[b.index].cost, a.margin/report.entries[a.index].cost)
		})
	}
	if len(picks) == 0 {
		return left, append(right, hint("No gap still clears your minimum with the main seller removed and three close sellers left."))
	}
	for _, x := range picks[:min(len(picks), 12)] {
		c := report.entries[x.index]
		b := x.bench
		right = append(right, heading(c.name), fact("Asked", vm.targetCost(c.cost)), fact("Comparable low – high", vm.targetCost(b.Low)+" – "+vm.targetCost(b.High)), fact("Gap below the low estimate", vm.targetCost(x.margin)), fact("Close sellers", count(b.Near)))
		right = append(right, fact("Gap per divine spent", fmt.Sprintf("%.2f div", x.margin/c.cost)))
		if stable(x) {
			right = append(right, fact("Gap without main seller", vm.targetCost(b.WithoutAnchor-c.cost)))
		} else {
			right = append(right, hint("Gap unconfirmed without the main seller."))
		}
		if c.offer != nil {
			if c.offer.Gap != "" {
				right = append(right, hint(c.offer.Gap))
			}
			if !c.offer.Indexed.IsZero() {
				right = append(right, hint("Listed "+c.offer.Indexed.Local().Format("2 Jan 15:04")))
			}
		}
		if c.item != nil && vm.plannerForItem() != nil && strings.EqualFold(c.item.Class, vm.item.Class) {
			right = append(right, buttons(button("Check as a crafting base", func() { vm.changePage("Recreate"); vm.recreateFrom(&c) })))
		}
	}
	return left, right
}
