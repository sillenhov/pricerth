package ui

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/htc"
	"pricerth/internal/price"
	"pricerth/internal/profit"
	"pricerth/internal/trade"
)

const profitPage = "Profit Maker"

type finderDraft struct {
	finish, sequence                                                                                   string
	target, league, minimum, roi, budget, buy, craft, chance, level, prefix, suffix, tier, mod, totals string
	mods, exclude                                                                                      string
	filters                                                                                            profit.Filters
}
type finderView struct {
	presetView
	quick                   quickProfit
	initialized, editing    bool
	index                   int
	shortlist               []profit.Criteria
	search                  profit.Search
	selected                *profit.Choice
	normalized              bool
	research, compareRoutes bool
	sort, diagnostics       bool
	provider                profit.Finder
	finderDraft
	input, ask, seller         string
	imports                    profit.Snapshot
	market                     profit.Snapshot
	marketLeague               string
	band                       int
	probeIndex, finishOffset   int
	advanced, adding, choosing bool
	stopReading                context.CancelFunc
	read                       int
	report                     *profit.Report
	preview                    *profit.Report
	showMarket                 bool
	applied                    profit.Filters
	group, order               string
	offset                     int
}

func (s *finderView) detachQuickScan() {
	if s.quick.scanned && s.quick.last != nil {
		for i := range s.quick.last.Deals {
			s.quick.last.Deals[i].live = nil
		}
	}
	s.quick.scanned = false
}

func (s *finderView) clearResults() {
	s.detachQuickScan()
	s.selected, s.report, s.preview = nil, nil, nil
	s.showMarket = false
	s.provider, s.search = profit.Finder{}, profit.Search{}
}

func (vm *viewModel) initializeFinder() {
	s := &vm.desk.finder
	if s.initialized {
		return
	}
	s.initialized = true
	s.shortlist = slices.Clone(vm.desk.prefs.Shortlist)
	s.editing = len(s.shortlist) == 0
	s.index = -1
	s.filters = profit.Default()
	if p := vm.desk.prefs.ProfitRules; p != nil {
		s.filters = *p
	}
	s.quick.init(vm.desk.prefs)
	s.setLimits()
	s.league = vm.leagueName()
	s.quick.last = vm.loadProfitScan()
	s.group = profit.Recommended
	if vm.item != nil && !vm.home {
		s.editing = true
		s.target = htc.BaseName(vm.item)
		if vm.item.Rarity == "Unique" {
			if v, ok := profit.ResolveItem(vm.item.Name + " " + vm.item.BaseType); ok {
				s.target = v.Label()
			}
		}
		if s.target == "" {
			s.target = vm.item.Class
		}
	}
}
func (s *finderView) setLimits() {
	f := s.filters
	s.minimum, s.roi = amountText(f.MinProfit, f.Units.MinProfit), decimal(f.MinROI*100)
	s.order = "Profit"
	if f.MinProfit == 0 && f.MinROI == 1 {
		s.order = "ROI"
	}
	optional := func(v float64, u price.Unit) string {
		if v == 0 {
			return ""
		}
		return amountText(v, u)
	}
	s.budget, s.buy, s.craft = optional(f.Budget, f.Units.Budget), optional(f.MaxBuy, f.Units.MaxBuy), optional(f.MaxCraft, f.Units.MaxCraft)
	s.chance = optional(f.MinChance*100, "")
}
func (s *finderView) edit(i int) {
	c := profit.Criteria{}
	if i >= 0 {
		c = s.shortlist[i]
	}
	s.editing, s.index, s.choosing = true, i, false
	s.setCriteria(c)
	s.advanced = i >= 0
}
func (s *finderView) setCriteria(c profit.Criteria) {
	s.target, s.mod = c.Label(), c.Mod
	s.filters.Criteria = c
	num := func(n int) string {
		if n == 0 {
			return ""
		}
		return count(n)
	}
	s.mods, s.exclude = num(c.ModCount), c.ExcludeMod
	s.prefix, s.suffix, s.tier, s.level = num(c.Prefixes), num(c.Suffixes), num(c.Tier), num(c.Level)
	s.totals = totalsText(c.Totals)
}
func (s *finderView) selectRules() (profit.Filters, error) {
	if s.custom {
		return s.resolve()
	}
	d := s.finderDraft
	if !s.editing && len(s.shortlist) > 0 {
		d.target = s.shortlist[0].Label()
	}
	f, err := d.resolve()
	if err != nil {
		return f, err
	}
	list := slices.Clone(s.shortlist)
	if s.editing {
		if s.index >= 0 {
			list = slices.Delete(list, s.index, s.index+1)
		}
		if !slices.ContainsFunc(list, func(v profit.Criteria) bool { return reflect.DeepEqual(v, f.Criteria) }) {
			if s.index < 0 {
				// A budget-only scan is a starting point. The first
				// specific filter should actually narrow the results.
				if len(list) == 1 && broadSearch(list[0]) && !broadSearch(f.Criteria) {
					list = nil
				}
				list = append(list, f.Criteria)
			} else {
				list = slices.Insert(list, s.index, f.Criteria)
			}
		}
	}
	if len(list) == 0 {
		return f, fmt.Errorf("Add a base or class to the shortlist.")
	}
	f.Criteria, f.Others = list[0], list[1:]
	return f, nil
}

func broadSearch(c profit.Criteria) bool {
	if len(c.Totals) == 0 {
		c.Totals = nil
	}
	return reflect.DeepEqual(c, profit.Criteria{Class: profit.AllTypes})
}
func (vm *viewModel) rememberSearch(f profit.Filters) {
	s := &vm.desk.finder
	s.quick.manual = true
	if s.editing {
		draft, _ := s.resolve()
		s.probeIndex = max(0, slices.IndexFunc(f.Searches(), func(c profit.Criteria) bool { return reflect.DeepEqual(c, draft.Criteria) }))
	}
	s.shortlist = f.Searches()
	s.probeIndex = min(s.probeIndex, len(s.shortlist)-1)
	s.edit(-1)
	s.editing = false
	s.clearResults()
	vm.desk.problem = ""
	prefs := &vm.desk.prefs
	prefs.Shortlist = slices.Clone(s.shortlist)
	f.Criteria, f.Others = profit.Criteria{}, nil
	prefs.ProfitRules = &f
	vm.stopLocalScan()
	vm.saveDisplay()
}

func number(text string) (float64, error) {
	if strings.TrimSpace(text) == "" {
		return 0, nil
	}
	return readAmount(text)
}
func (s finderDraft) resolve() (profit.Filters, error) {
	f := s.filters
	selected, _ := profit.ResolveItem(s.target)
	f.Class, f.Base, f.Name = selected.Class, selected.Base, selected.Name
	if f.Name != "" {
		f.Rarity = "Unique"
	}
	if f.Class == "" {
		return f, fmt.Errorf("Choose an item type, base or unique from Matches.")
	}
	if err := s.readLimits(&f); err != nil {
		return f, err
	}
	for _, p := range []struct {
		text string
		v    *float64
	}{{s.roi, &f.MinROI}, {s.chance, &f.MinChance}} {
		n, e := number(p.text)
		if e != nil {
			return f, fmt.Errorf("Use nonnegative amounts and percentages.")
		}
		*p.v = n
	}
	if f.MinChance > 100 {
		return f, fmt.Errorf("Success chance must be between 0 and 100.")
	}
	f.MinChance /= 100
	f.MinROI /= 100
	for _, p := range []struct {
		text  string
		v     *int
		limit int
	}{{s.prefix, &f.Prefixes, 3}, {s.suffix, &f.Suffixes, 4}, {s.level, &f.Level, 100}, {s.tier, &f.Tier, 30}, {s.mods, &f.ModCount, 7}} {
		n, e := number(p.text)
		if e != nil || n > float64(p.limit) || n != math.Trunc(n) {
			return f, fmt.Errorf("Use a whole number from 0 to %d for the level, tier or slot count.", p.limit)
		}
		*p.v = int(n)
	}
	f.Mod = strings.TrimSpace(s.mod)
	f.ExcludeMod = strings.TrimSpace(s.exclude)
	var err error
	if f.Totals, err = parseTotals(s.totals); err != nil {
		return f, err
	}
	if f.Finish, err = parseTotals(s.finish); err != nil {
		return f, err
	}
	f.Sequence = nil
	if strings.TrimSpace(s.sequence) != "" {
		for _, raw := range strings.Split(strings.ReplaceAll(s.sequence, "→", ","), ",") {
			name := strings.TrimSpace(raw)
			if name == "" || len(name) > 100 || len(f.Sequence) >= 20 {
				return f, fmt.Errorf("Use up to 20 steps separated by commas.")
			}
			f.Sequence = append(f.Sequence, name)
		}
	}
	return f, nil
}

func parseTotals(input string) (price.ItemTotals, error) {
	out := price.ItemTotals{}
	if strings.TrimSpace(input) != "" {
		for _, part := range strings.Split(input, ",") {
			key, value, ok := strings.Cut(part, "=")
			v, e := number(strings.TrimSuffix(strings.TrimSpace(value), "%"))
			found := false
			for _, k := range price.TotalStats {
				if ok && e == nil && v > 0 && (strings.EqualFold(k.Label, strings.TrimSpace(key)) || strings.EqualFold(k.ID, strings.TrimSpace(key))) {
					out[k.ID] = v
					found = true
					break
				}
			}
			if !found {
				return nil, fmt.Errorf("Enter totals such as Maximum life=80, Elemental resistance=60.")
			}
		}
	}
	return out, nil
}
func (vm *viewModel) importOffer(peer bool) {
	s := &vm.desk.finder
	it, _, e := candidateCopy(s.input)
	v, currency, err := readCurrency(s.ask)
	seller := trade.SellerKey(strings.TrimSpace(s.seller))
	switch {
	case e != nil:
		vm.desk.problem = e.Error()
	case err != nil:
		vm.desk.problem = err.Error()
	case v <= 0:
		vm.desk.problem = "Enter an asking price greater than zero."
	case peer && seller == "":
		vm.desk.problem = "Enter a seller for an independent comparison."
	case s.league == "":
		vm.desk.problem = "Enter the league for imported offers."
	default:
		now := time.Now()
		unit := s.filters.Units.Unit(currency)
		amount := v / float64(max(1, it.StackSize))
		s.imports = append(s.imports, profit.Offer{Item: it, Seen: now, EvidenceOnly: peer, Listing: price.Listing{Seller: seller, Stack: it.StackSize, Amount: amount, Currency: string(unit)}})
		if s.target == "" && len(s.shortlist) == 0 {
			if v, ok := profit.ResolveItem(htc.BaseName(it)); ok {
				s.target = v.Label()
			}
		}
		s.input, s.ask, s.seller = "", "", ""
		vm.checkImportedOffer(it.Class)
		vm.desk.problem = ""
		s.clearResults()
	}
	vm.redraw()
}
func (vm *viewModel) freshSearch(f profit.Filters) bool {
	r := vm.res
	return vm.refreshOffers != nil && r != nil && r.League == strings.TrimSpace(vm.desk.finder.league) && r.Item != nil && slices.ContainsFunc(f.Searches(), func(c profit.Criteria) bool {
		return (c.Class == profit.AllTypes || r.Item.Class == c.Class) && (c.Base == "" || strings.EqualFold(htc.BaseName(r.Item), c.Base))
	})
}
func (vm *viewModel) refreshLabel() string {
	if r := vm.desk.finder.report; r != nil && len(r.Presets) > 0 {
		return "Scan again"
	}
	if vm.freshSearch(vm.desk.finder.applied) {
		return "Refresh asks"
	}
	return "Recheck cache"
}
func (vm *viewModel) scanProfit(refresh bool) {
	s := &vm.desk.finder
	all := !s.custom && (!refresh || s.report != nil && len(s.report.Presets) > 0)
	vm.runProfitScan(refresh && !all, nil, all)
}

func (vm *viewModel) scanWith(refresh bool, probe *profit.Probe) {
	vm.runProfitScan(refresh, probe, false)
}

func (vm *viewModel) runProfitScan(refresh bool, probe *profit.Probe, all bool) {
	s := &vm.desk.finder
	auto := all && s.simpleProfit()
	var f profit.Filters
	var err error
	if refresh {
		f = s.applied
	} else if auto {
		f, err = s.quick.rules(s.shortlist)
	} else {
		f, err = s.selectRules()
	}
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	if !auto && !refresh && s.band != 0 && f.Budget == 0 && f.MaxBuy == 0 {
		vm.desk.problem = "Set a budget or maximum buy price to search one price band."
		vm.redraw()
		return
	}
	previous := s.report
	s.preview = nil
	s.stopReading, s.read = nil, 0
	if !refresh {
		s.diagnostics = false
		if !s.custom && !all {
			vm.rememberSearch(f)
			f.Criteria = f.Searches()[min(s.probeIndex, len(f.Others))]
			f.Others = nil
		} else if !auto {
			s.clearResults()
		}
	}
	source := profit.Local{League: strings.TrimSpace(s.league), Check: vm.res, Imports: slices.Clone(s.imports), Dir: config.CacheDir()}
	if s.marketLeague == source.League && source.League != "" {
		source.Market = slices.Clone(s.market)
	}
	if all {
		source.Batch = &profit.PresetBatch{Saved: slices.Clone(vm.desk.prefs.Strategies)}
		if previous != nil && previous.League == source.League {
			source.Batch.Previous = slices.Clone(previous.Presets)
		}
		if auto {
			amount := price.Amount{Value: f.Budget, Unit: f.Units.Default}
			s.quick.budget, s.quick.unit = decimal(amount.Value), amount.Unit
			s.quick.menu = ""
			if vm.desk.prefs.ProfitBudget != amount || vm.desk.prefs.ProfitCategory != f.Category {
				vm.desk.prefs.ProfitCategory = f.Category
				vm.desk.prefs.ProfitBudget = amount
				vm.saveDisplay()
			}
			source.Automatic = true
		} else {
			source.Band = s.band
		}
	} else if probe != nil {
		f = s.applied
		source.Request = probe
		if s.report != nil {
			for _, st := range s.report.Presets {
				source.Presets = append(source.Presets, st.Strategy)
				source.Reads = append(source.Reads, st.Coverage)
			}
		}
	} else if !refresh {
		source.Request = &profit.Probe{Criteria: f.Searches()[min(s.probeIndex, len(f.Others))], Band: s.band, Compare: true}
	}
	preview := auto && s.quick.last == nil
	lookup, choices := vm.refreshOffers, slices.Clone(vm.filters.applied)
	fresh := refresh && probe == nil && vm.freshSearch(f)
	if refresh && probe == nil && s.report != nil {
		s.report.Expires = time.Now()
	}
	job := "Comparing independent asks and material costs…"
	if auto {
		job = "Comparing deals within your budget…"
	} else if all {
		job = "Checking all presets within your budget…"
	} else if source.Request != nil {
		job = "Checking current listings and comparable prices…"
	}
	if fresh {
		job = "Refreshing your price search and checking material costs…"
	}
	vm.runJob(job, func(ctx context.Context) (func(), error) {
		if fresh {
			r := lookup(ctx, choices)
			if r == nil || r.FilterError != "" || r.League != source.League || len(r.MarketListings()) == 0 {
				return nil, fmt.Errorf("The current search could not be refreshed. Check the listing on the trade site.")
			}
			source.Check = r
			if len(f.Others) == 0 {
				source.Dir = ""
			}
		}
		if all && (!auto || preview) {
			source.Preview = func(review profit.MarketReview, rates price.Rates, league string) {
				vm.post(func() {
					if ctx.Err() != nil {
						return
					}
					s.preview = &profit.Report{Markets: review, Rates: rates, League: league, At: time.Now()}
					vm.redraw()
				})
			}
		}
		source.Reading = func(n int, stop context.CancelFunc) {
			vm.post(func() {
				if ctx.Err() != nil {
					return
				}
				s.read, s.stopReading = n, stop
				vm.redraw()
			})
		}
		source.Progress = func(c profit.Coverage) {
			vm.post(func() {
				if ctx.Err() != nil {
					return
				}
				vm.desk.job = c.Scope + " · checking trade…"
				if c.Returned > 0 {
					vm.desk.job = fmt.Sprintf("%s · %d of %d read", c.Scope, c.Fetched, c.Returned)
				}
				vm.redraw()
			})
		}
		finder, e := profit.Load(ctx, source, f)
		if e != nil {
			return nil, e
		}
		search, e := finder.Begin(ctx, f)
		if e != nil {
			return nil, e
		}
		local, _ := finder.Source.(profit.Local)
		finder.Source = nil
		queueSize := search.Report.Skipped
		vm.post(func() {
			if ctx.Err() == nil {
				s.market, s.marketLeague = local.Market, local.League
				vm.desk.job = fmt.Sprintf("Evaluating %d matching offers…", queueSize)
				vm.redraw()
			}
		})
		progress := vm.scanProgress(ctx, finder, f)
		if auto {
			// A checkpoint is provisional. Publish the entire ranked list
			// only after the worker finishes and the job is still current.
			progress = nil
			if preview {
				progress = func(cp profit.Search) {
					vm.post(func() {
						if ctx.Err() == nil {
							s.preview = &cp.Report
							vm.redraw()
						}
					})
				}
			}
		}
		report, e := search.Advance(ctx, progress)
		if e != nil {
			return nil, e
		}
		return func() {
			s.market, s.marketLeague = local.Market, report.League
			if auto {
				if vm.finishQuickScan(report, f) {
					s.provider, s.search = finder, search
				}
				return
			}
			s.selected = nil
			s.provider = finder
			s.search = search
			s.applied = f
			s.league = report.League
			vm.showOffers(report)
			if s.custom {
				vm.recordStrategy(report)
			} else if len(report.Presets) == 0 {
				vm.publishMatches(report)
			}
		}, nil
	})
}

// Publish a copy of each completed prefix on the UI thread. Cancel
// discards queued updates without invalidating the last checkpoint.
func (vm *viewModel) scanProgress(ctx context.Context, finder profit.Finder, filters profit.Filters) func(profit.Search) {
	var last time.Time
	post := vm.post
	return func(checkpoint profit.Search) {
		post(func() {
			if ctx.Err() != nil {
				return
			}
			s := &vm.desk.finder
			s.provider, s.search, s.applied = finder, checkpoint, filters
			s.selected = nil
			s.league = checkpoint.Report.League
			vm.showOffers(checkpoint.Report)
			if time.Since(last) > 125*time.Millisecond {
				last = time.Now()
				vm.redraw()
			}
		})
	}
}

func (vm *viewModel) showOffers(report profit.Report) {
	s := &vm.desk.finder
	vm.expireAt(report.Expires)
	s.detachQuickScan()
	s.report = &report
	s.preview = nil
	s.showMarket = len(report.Markets.Leads) > 0 && !slices.ContainsFunc(report.Results, func(c profit.Choice) bool { return c.Group == profit.Recommended || c.Group == profit.Lead })
	s.offset = 0
	s.group = profit.Recommended
	if len(report.Results) > 0 && !slices.ContainsFunc(report.Results, func(c profit.Choice) bool { return c.Group == s.group }) {
		s.group = report.Results[0].Group
		if slices.ContainsFunc(report.Results, func(c profit.Choice) bool { return c.Group == profit.Lead }) {
			s.group = profit.Lead
		}
	}
}

func (vm *viewModel) moreOffers() {
	s := &vm.desk.finder
	if expired(s.report) {
		vm.desk.problem = "Refresh expired offers first."
		vm.redraw()
		return
	}
	search, finder, filters := s.search, s.provider, s.applied
	vm.runJob("Checking more offers…", func(ctx context.Context) (func(), error) {
		report, err := search.Advance(ctx, vm.scanProgress(ctx, finder, filters))
		return func() {
			s.search = search
			vm.showOffers(report)
			if s.custom {
				vm.recordStrategy(report)
			} else if len(report.Presets) == 0 {
				vm.publishMatches(report)
			}
		}, err
	})
}

func (vm *viewModel) profitRows() ([]formRow, []formRow) {
	vm.initializeFinder()
	s := &vm.desk.finder
	if s.selected != nil && s.report != nil && vm.desk.job == "" {
		if !s.simpleProfit() || !s.quick.scanned || !expired(s.report) {
			return vm.opportunityRows(*s.selected)
		}
		// When a live inspection expires, return to its saved deal.
		s.selected = nil
	}
	if s.simpleProfit() {
		return vm.quickProfitRows()
	}
	redraw := vm.redraw
	if vm.desk.job != "" {
		left := []formRow{hint("Cancel keeps completed evaluations. A trade request in progress can be stopped at any time.")}
		if stop := s.stopReading; stop != nil {
			left = []formRow{primary(fmt.Sprintf("Evaluate %d offers now", s.read), func() { s.stopReading = nil; stop(); vm.redraw() }), hint("End live searches early and check everything read so far against all presets.")}
		}
		if !expired(s.preview) {
			return left, vm.marketRows(s.preview, false)
		}
		if s.report != nil && !expired(s.report) {
			rows := vm.profitCards()
			rows = slices.DeleteFunc(rows, func(row formRow) bool { return len(row.buttons) > 0 })
			for _, r := range rows {
				for i := range r.tiles {
					r.tiles[i].press = nil
				}
			}
			return left, rows
		}
		return left, []formRow{heading("Profit Maker"), hint("Checking recent offers and current material prices…")}
	}
	if s.browsing {
		return vm.strategyRows()
	}
	target := field("Item type, base or unique", &s.target, profit.AllTypes)
	target.submit = func() { s.choosing = true; redraw() }
	label := "Strategies"
	if s.report != nil && !expired(s.report) && len(s.report.Suggestions) > 0 {
		label += " · " + count(len(s.report.Suggestions)) + " suggested"
	}
	var left []formRow
	scan := "Scan all presets"
	if s.custom {
		scan = "Test against market"
		save := "Save preset"
		if s.editingName != "" {
			save = "Update preset"
			if f, e := s.resolve(); e == nil && s.matchesPreset(vm.desk.prefs.Strategies, f) && vm.desk.problem == "" {
				save = "Saved"
			}
		}
		left = append(left, buttons(button("‹ Back", vm.leaveStrategy), button(save, vm.saveStrategy)), field("Preset name", &s.name, "My craft"))
	} else {
		left = append(left, buttons(button("‹ Simple scan", func() { s.quick.manual = false; vm.desk.problem = ""; redraw() }), button(label, func() { s.browsing = true; redraw() }), button("+ Create preset", func() { s.loadIdea(profit.Strategy{Filters: profit.Default()}); redraw() })))
	}
	left = append(left, s.budgetRows(redraw)...)
	left = append(left, primary(scan, func() { vm.scanProfit(false) }))
	unit := shortUnit(s.filters.Units.Unit(""))
	if !s.custom {
		left = append(left, hint(fmt.Sprintf("%d built-in presets · %d saved · market leads", len(profit.Ideas()), len(vm.desk.prefs.Strategies))))
		if len(s.shortlist) > 0 {
			left = append(left, heading("Your shortlist"))
			if len(s.shortlist) > 1 && !s.editing {
				left = append(left, hint("Select a row to search only that market in depth."))
			}
		}
		for i, c := range s.shortlist {
			label := c.Label()
			if c.Mod != "" {
				label += " · " + c.Mod
			}
			if c.Tier > 0 {
				label += " · T" + count(c.Tier) + "+"
			}
			selectRow := formButton{label, func() { s.probeIndex = i; s.choosing = false; redraw() }, !s.editing && i == s.probeIndex}
			left = append(left, buttons(selectRow, button("Edit", func() { s.edit(i); redraw() }), button("Remove", func() {
				if i < s.probeIndex {
					s.probeIndex--
				}
				s.shortlist = slices.Delete(s.shortlist, i, i+1)
				s.probeIndex = max(0, min(s.probeIndex, len(s.shortlist)-1))
				s.edit(-1)
				s.editing = len(s.shortlist) == 0
				s.clearResults()
				vm.stopLocalScan()
				vm.desk.prefs.Shortlist = slices.Clone(s.shortlist)
				vm.saveDisplay()
			})))
		}
	}
	if !s.editing {
		left = append(left, buttons(button("+ Add search", func() { s.edit(-1); redraw() })))
	} else {
		left = append(left, target, buttons(button("Matches", target.submit), button("All types", func() { s.target = ""; s.choosing = false; redraw() }), button("Any base in class", func() {
			if choice, ok := profit.ResolveItem(s.target); ok {
				s.target = choice.Class
			}
			redraw()
		})))
		if s.choosing {
			var matches []formRow
			for _, name := range profit.Matches(s.target) {
				matches = append(matches, buttons(button(name, func() { s.target = name; s.choosing = false; redraw() })))
			}
			if len(matches) == 0 {
				matches = append(matches, hint("No matching base. Try a shorter name."))
			}
			left = append(left, matches...)
		}
		if !s.custom {
			saveLabel := "Add to shortlist"
			if s.index >= 0 {
				saveLabel = "Update search"
			}
			bs := []formButton{button(saveLabel, func() {
				f, err := s.selectRules()
				if err != nil {
					vm.desk.problem = err.Error()
					redraw()
					return
				}
				vm.rememberSearch(f)
			})}
			if len(s.shortlist) > 0 {
				bs = append(bs, button("Cancel edit", func() { s.edit(-1); s.editing = false; redraw() }))
			}
			left = append(left, buttons(bs...))
		}
	}
	if !s.custom {
		left = append(left, buttons(button("Scan selected search only", func() { vm.scanWith(false, nil) })))
	}
	if s.custom {
		left = append(left, field("Finished totals", &s.finish, "Energy Shield=500, Quality=20"), field("Exact steps · optional", &s.sequence, "Quality, Socket, Greater Iron Rune"))
		appendStep := func(step string) formButton {
			return button("+ "+step, func() {
				if strings.TrimSpace(s.sequence) != "" {
					s.sequence += ", "
				}
				s.sequence += step
				redraw()
			})
		}
		left = append(left, buttons(appendStep("Quality"), appendStep("Socket"), appendStep("Greater Iron Rune")))
		left = append(left, buttons(button("Clear steps and optimize", func() { s.sequence = ""; redraw() })))
	}
	toggle := func(label string, v *bool) formButton { return formButton{label, func() { *v = !*v; redraw() }, *v} }
	left = append(left, buttons(toggle("Advanced filters", &s.advanced), toggle("Import offers", &s.adding)))
	if s.advanced {
		left = append(left, heading("Profit targets"), field("Minimum net profit · "+unit, &s.minimum, "0"), field("Minimum return · %", &s.roi, "0"))
		var bands []formButton
		for i, name := range []string{"All prices", "Low", "Mid", "High"} {
			bands = append(bands, formButton{name, func() { s.band = i; redraw() }, s.band == i})
		}
		left = append(left, heading("Live search · price range"), buttons(bands...), hint("Each band covers one third of the lower of your budget and buy limit."))
		if s.editing {
			left = append(left, heading("Starting item"), buttons(toggle("0% quality", &s.filters.NoQuality), toggle("No augments", &s.filters.Unaugmented), toggle("No sockets", &s.filters.Unsocketed)), field("Exact modifier count", &s.mods, "Any"), field("Exclude modifier", &s.exclude, "Optional"))
			var rb []formButton
			for _, name := range []string{"Rare", "Magic", "Normal", "Unique", "Any"} {
				r := name
				if r == "Any" {
					r = ""
				}
				rb = append(rb, formButton{name, func() { s.filters.Rarity = r; redraw() }, s.filters.Rarity == r})
			}
			left = append(left, buttons(rb[:2]...), buttons(rb[2:]...), field("Minimum open prefixes", &s.prefix, "0"), field("Minimum open suffixes", &s.suffix, "0"), field("Minimum item level", &s.level, "Any"), field("Modifier contains", &s.mod, "maximum Life"), field("Modifier tier or better", &s.tier, "1 is best"), field("Required totals", &s.totals, "Energy Shield=300, Maximum life=80"))
		} else {
			left = append(left, hint("Select a search above to edit its modifier requirements."))
		}
		scope := "All searches"
		if s.custom {
			scope = "Crafts and spending limits"
		}
		left = append(left, heading(scope), buttons(toggle("Quality", &s.filters.Quality), toggle("Sockets", &s.filters.Sockets), toggle("Runes", &s.filters.Runes), toggle("Rolls", &s.filters.Slams)), field("Maximum buy · "+unit, &s.buy, "No limit"), field("Maximum materials · "+unit, &s.craft, "No limit"), field("Minimum break-even chance · %", &s.chance, "0"), buttons(toggle("Require high confidence", &s.filters.HighOnly)), primary("Apply and search", func() { vm.scanProfit(false) }))
	}
	if s.advanced || s.adding {
		league := field("League", &s.league, "Auto-detect on search")
		league.edit = func(v string) {
			if s.league != v {
				s.imports = nil
				s.market, s.marketLeague = nil, ""
				s.clearResults()
			}
			s.league = v
		}
		left = append(left, league)
		if !s.custom && s.advanced && vm.sessions.store.Dir != "" && !vm.desk.noHistory {
			left = append(left, vm.profitWatchRows()...)
		}
	}
	if s.adding {
		left = append(left, hint("Paste advanced item text or a local file. Use the same seller name for that seller's offers. Imports stay in memory for this league."), field("Item copy or file", &s.input, "Ctrl+Alt+C text or file path"), field("Total ask · "+unit, &s.ask, "5"), field("Seller", &s.seller, "Required for comparable offers"), buttons(button("Add candidate", func() { vm.importOffer(false) }), button("Add comparable", func() { vm.importOffer(true) })))
		for i, o := range s.imports {
			label := "Candidate"
			if o.EvidenceOnly {
				label = "Comparable"
			}
			left = append(left, fact(label+" · "+o.Item.DisplayName(), fmtNum(o.Listing.Amount*float64(max(1, o.Listing.Stack)), 4)+" "+shortUnit(price.Unit(o.Listing.Currency))), buttons(button("Remove offer "+count(i+1), func() { s.imports = slices.Delete(s.imports, i, i+1); s.clearResults(); redraw() })))
		}
	}
	right := vm.profitResults()
	if !s.editing && s.choosing {
		choices := []formRow{heading("Open a trade search")}
		for _, c := range s.shortlist {
			choices = append(choices, buttons(button(c.Label(), func() {
				f, e := s.selectRules()
				if e != nil {
					vm.desk.problem = e.Error()
					redraw()
					return
				}
				f.Criteria = c
				s.choosing = false
				vm.openBudgetSearch(f)
				redraw()
			})))
		}
		right = append(choices, right...)
	}
	return left, right
}

func (vm *viewModel) profitResults() []formRow {
	s := &vm.desk.finder
	if s.report == nil {
		rows := []formRow{heading("Find a profitable deal"), hint("Set a budget and scan all presets. Each listing appears once, with its best route first. Market leads show exchange orders and recipes to check by hand.")}
		if s.custom {
			rows = []formRow{heading("What to buy")}
			if s.target != "" {
				rows = append(rows, hint(strings.TrimSpace(s.filters.Rarity+" "+s.target)))
			}
			if s.totals != "" {
				rows = append(rows, hint(strings.ReplaceAll(s.totals, "=", " ≥ ")))
			}
			if s.filters.NoQuality {
				rows = append(rows, hint("0% quality"))
			}
			if s.filters.Unsocketed {
				rows = append(rows, hint("No sockets"))
			} else if s.filters.Unaugmented {
				rows = append(rows, hint("No augments · empty sockets allowed"))
			}
			if s.mod != "" {
				rows = append(rows, hint("Requires "+s.mod))
			}
			method := "Compare selling unchanged with the best craft after material costs."
			if !s.filters.Quality && !s.filters.Sockets && !s.filters.Runes && !s.filters.Slams {
				method = "Compare unchanged items of the same variant and stack size."
			}
			if s.sequence != "" {
				method = s.sequence
			}
			rows = append(rows, heading("How to finish"), hint(method))
			if s.finish != "" {
				rows = append(rows, hint("Target · "+strings.ReplaceAll(s.finish, "=", " ≥ ")))
			}
		}
		rows = append(rows, heading("Small budget"), hint("High return looks for deals that could double your total spend. It ranks the largest percentage gains first."), hint("Choose a currency for numbers and results. You can mix units by typing 30 ex, 2 chaos or 0.5 div in any price field."), hint("Trade limits can restrict the sample. Prices are asks and no purchases are made."), buttons(button("Open filtered trade search", vm.openProfitSearch)))
		return rows
	}
	cards := vm.profitCards()
	current, e := s.selectRules()
	if !s.custom && !s.editing && len(s.report.Presets) == 0 && len(current.Others) > 0 {
		current.Criteria = current.Searches()[min(s.probeIndex, len(current.Others))]
		current.Others = nil
	}
	if e != nil || !reflect.DeepEqual(current, s.applied) {
		cards = append([]formRow{hint("Showing the previous scan. Scan again to apply your changes.")}, cards...)
	}
	return cards
}
func (vm *viewModel) openProfitSearch() {
	s := &vm.desk.finder
	f, err := s.selectRules()
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	if s.editing {
		f, _ = s.resolve()
	} else if len(f.Others) > 0 {
		s.choosing = !s.choosing
		vm.redraw()
		return
	}
	vm.openBudgetSearch(f)
}
func (vm *viewModel) browseProfit(url string) {
	if url == "" || !safeURL(url) || vm.browse == nil {
		vm.desk.problem = "Choose a league and an item type first."
		vm.redraw()
		return
	}
	vm.browse(url)
}
