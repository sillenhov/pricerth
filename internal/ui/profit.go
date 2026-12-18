package ui

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/gamedata"
	"pricerth/internal/htc"
	"pricerth/internal/price"
	"pricerth/internal/profit"
	"pricerth/internal/trade"
)

const profitPage = "Profit Maker"

type finderDraft struct {
	target, league, minimum, roi, budget, buy, craft, chance, level, prefix, suffix, tier, mod, totals string
	filters                                                                                            profit.Filters
}
type finderView struct {
	finderDraft
	input, ask, seller         string
	imports                    profit.Snapshot
	advanced, adding, choosing bool
	report                     *profit.Report
	applied                    profit.Filters
	group, order               string
	offset                     int
}

func (vm *viewModel) initializeFinder() {
	s := &vm.desk.finder
	if s.filters.Preset != "" {
		return
	}
	s.filters = profit.Default()
	s.minimum, s.roi = vm.desk.prefs.ProfitMin, vm.desk.prefs.ProfitROI
	if s.minimum == "" {
		s.minimum = "1"
	}
	if s.roi == "" {
		s.roi = "25"
	}
	s.league = vm.leagueName()
	s.group, s.order = profit.Recommended, "Profit"
	if vm.item != nil && !vm.home {
		s.target = htc.BaseName(vm.item)
		if s.target == "" {
			s.target = vm.item.Class
		}
	}
}
func (s *finderView) preset(name string) {
	s.filters.Preset = name
	s.filters.Quality, s.filters.Sockets, s.filters.Runes = name == profit.Easy || name == profit.Upside, name == profit.Easy || name == profit.Upside, name == profit.Easy || name == profit.Upside
	s.filters.Slams = name == profit.Slam || name == profit.Upside
	if name == profit.Slam {
		s.filters.Rarity = "Rare"
	}
}

func equipment(input string) (string, string) {
	input = strings.TrimSpace(input)
	for _, b := range htc.Bases() {
		if gamedata.ClassCategory(b.Class) == "" {
			continue
		}
		if strings.EqualFold(input, b.Class) {
			return b.Class, ""
		}
		if strings.EqualFold(input, b.Name) {
			return b.Class, b.Name
		}
	}
	return "", ""
}
func number(text string) (float64, error) {
	if strings.TrimSpace(text) == "" {
		return 0, nil
	}
	return readAmount(text)
}
func (s finderDraft) resolve() (profit.Filters, error) {
	f := s.filters
	f.Class, f.Base = equipment(s.target)
	if f.Class == "" {
		return f, fmt.Errorf("Choose an equipment class or base from Matches.")
	}
	for _, p := range []struct {
		text string
		v    *float64
	}{{s.minimum, &f.MinProfit}, {s.roi, &f.MinROI}, {s.budget, &f.Budget}, {s.buy, &f.MaxBuy}, {s.craft, &f.MaxCraft}, {s.chance, &f.MinChance}} {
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
	}{{s.prefix, &f.Prefixes, 3}, {s.suffix, &f.Suffixes, 4}, {s.level, &f.Level, 100}, {s.tier, &f.Tier, 30}} {
		n, e := number(p.text)
		if e != nil || n > float64(p.limit) || n != math.Trunc(n) {
			return f, fmt.Errorf("Use a whole number from 0 to %d for the level, tier or slot count.", p.limit)
		}
		*p.v = int(n)
	}
	f.Mod = strings.TrimSpace(s.mod)
	f.Totals = price.ItemTotals{}
	if strings.TrimSpace(s.totals) != "" {
		for _, part := range strings.Split(s.totals, ",") {
			key, value, ok := strings.Cut(part, "=")
			v, e := number(strings.TrimSuffix(strings.TrimSpace(value), "%"))
			found := false
			for _, k := range price.TotalStats {
				if ok && e == nil && v > 0 && (strings.EqualFold(k.Label, strings.TrimSpace(key)) || strings.EqualFold(k.ID, strings.TrimSpace(key))) {
					f.Totals[k.ID] = v
					found = true
					break
				}
			}
			if !found {
				return f, fmt.Errorf("Enter totals such as Maximum life=80, Elemental resistance=60.")
			}
		}
	}
	return f, nil
}

func (vm *viewModel) importOffer(peer bool) {
	s := &vm.desk.finder
	it, _, e := candidateCopy(s.input)
	v, err := readAmount(s.ask)
	seller := trade.SellerKey(strings.TrimSpace(s.seller))
	switch {
	case e != nil:
		vm.desk.problem = e.Error()
	case err != nil || v <= 0:
		vm.desk.problem = "Enter an asking price greater than zero."
	case peer && seller == "":
		vm.desk.problem = "Enter a seller for an independent comparison."
	case s.league == "":
		vm.desk.problem = "Enter the league for imported offers."
	default:
		now := time.Now()
		s.imports = append(s.imports, profit.Offer{Item: it, Seen: now, EvidenceOnly: peer, Listing: price.Listing{Seller: seller, Divine: v, Amount: v, Currency: "divine", Indexed: now}})
		if s.target == "" {
			s.target = htc.BaseName(it)
		}
		s.input, s.ask, s.seller = "", "", ""
		vm.desk.problem = ""
		s.report = nil
	}
	vm.redraw()
}
func (vm *viewModel) scanProfit(refresh bool) {
	s := &vm.desk.finder
	f, err := s.resolve()
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	vm.desk.prefs.ProfitMin, vm.desk.prefs.ProfitROI = decimal(f.MinProfit), decimal(f.MinROI*100)
	vm.saveDisplay()
	source := profit.Local{League: strings.TrimSpace(s.league), Check: vm.res, Imports: slices.Clone(s.imports), Dir: config.CacheDir()}
	lookup, choices := vm.lookup, slices.Clone(vm.filters.applied)
	vm.runJob("Comparing independent asks and material costs…", func(ctx context.Context) (func(), error) {
		if refresh && lookup != nil && source.Check != nil && source.Check.League == source.League && source.Check.Item != nil && source.Check.Item.Class == f.Class {
			r := lookup(ctx, choices)
			if r == nil || r.FilterError != "" || r.League != source.League || len(r.MarketListings()) == 0 {
				return nil, fmt.Errorf("The current search could not be refreshed. Check the listing on the trade site.")
			}
			source.Check = r
		}
		finder, e := profit.Load(ctx, source, f)
		if e != nil {
			return nil, e
		}
		report, e := finder.Scan(ctx, f)
		if e != nil {
			return nil, e
		}
		return func() {
			s.report = &report
			s.applied = f
			s.league = report.League
			s.offset = 0
			s.group = profit.Recommended
			if !slices.ContainsFunc(report.Results, func(c profit.Choice) bool { return c.Group == s.group }) && len(report.Results) > 0 {
				s.group = report.Results[0].Group
			}
		}, nil
	})
}

func (vm *viewModel) profitRows() ([]formRow, []formRow) {
	vm.initializeFinder()
	s := &vm.desk.finder
	redraw := vm.redraw
	if vm.desk.job != "" {
		return []formRow{hint("The price check stays open. Cancel to change filters.")}, []formRow{heading("Profit Maker"), hint("Checking only current results, fresh cached searches and your imports.")}
	}
	target := field("Equipment class or base", &s.target, "Body Armours or Assassin Garb")
	target.submit = func() { s.choosing = true; redraw() }
	left := []formRow{heading("Find items to improve"), target, buttons(button("Matches", target.submit), button("Any base in class", func() {
		if class, _ := equipment(s.target); class != "" {
			s.target = class
		}
		redraw()
	}))}
	if s.choosing {
		var matches []formRow
		seen := map[string]bool{}
		for _, b := range htc.Bases() {
			if gamedata.ClassCategory(b.Class) == "" {
				continue
			}
			for _, name := range []string{b.Class, b.Name} {
				if !seen[name] && strings.Contains(strings.ToLower(name), strings.ToLower(strings.TrimSpace(s.target))) && len(matches) < 8 {
					seen[name] = true
					matches = append(matches, buttons(button(name, func() { s.target = name; s.choosing = false; redraw() })))
				}
			}
		}
		if len(matches) == 0 {
			matches = append(matches, hint("No matching base. Try a shorter name."))
		}
		left = append(left, matches...)
	}
	for _, pair := range [][2]string{{profit.Easy, profit.Slam}, {profit.Base, profit.Upside}} {
		var bs []formButton
		for _, name := range pair {
			bs = append(bs, formButton{name, func() { s.preset(name); redraw() }, s.filters.Preset == name})
		}
		left = append(left, buttons(bs...))
	}
	desc := map[string]string{profit.Easy: "Quality, sockets and compatible Iron Runes", profit.Slam: "One Exalted Orb, with or without a directional omen", profit.Base: "T1 or fractured modifiers with open slots", profit.Upside: "Preparation followed by one slam. Includes risky routes."}
	left = append(left, hint(desc[s.filters.Preset]), field("Total budget · divine", &s.budget, "No limit"), field("Minimum net profit · divine", &s.minimum, "1"), field("Minimum return · %", &s.roi, "25"), primary("Find opportunities", func() { vm.scanProfit(false) }))
	toggle := func(label string, v *bool) formButton { return formButton{label, func() { *v = !*v; redraw() }, *v} }
	left = append(left, buttons(toggle("Advanced filters", &s.advanced), toggle("Import offers", &s.adding)))
	if s.advanced {
		var rb []formButton
		for _, name := range []string{"Rare", "Magic", "Any"} {
			r := name
			if r == "Any" {
				r = ""
			}
			rb = append(rb, formButton{name, func() { s.filters.Rarity = r; redraw() }, s.filters.Rarity == r})
		}
		left = append(left, heading("Eligible improvements"), buttons(toggle("Quality", &s.filters.Quality), toggle("Sockets", &s.filters.Sockets), toggle("Runes", &s.filters.Runes), toggle("Slams", &s.filters.Slams)), buttons(rb...), field("Minimum open prefixes", &s.prefix, "0"), field("Minimum open suffixes", &s.suffix, "0"), field("Minimum item level", &s.level, "Any"), field("Modifier contains", &s.mod, "maximum Life"), field("Modifier tier or better", &s.tier, "1 is best"), field("Required totals", &s.totals, "Maximum life=80, Energy Shield=300"), field("Maximum buy · divine", &s.buy, "No limit"), field("Maximum materials · divine", &s.craft, "No limit"), field("Minimum break-even chance · %", &s.chance, "0"), buttons(toggle("Require high confidence", &s.filters.HighOnly)), primary("Apply and search", func() { vm.scanProfit(false) }))
	}
	league := field("League", &s.league, "Auto-detect on search")
	league.edit = func(v string) {
		if s.league != v {
			s.imports = nil
			s.report = nil
		}
		s.league = v
	}
	left = append(left, league)
	if s.adding {
		left = append(left, hint("Paste advanced item text or a local file. Use the same seller name for that seller's offers. Imports stay in memory for this league."), field("Item copy or file", &s.input, "Ctrl+Alt+C text or file path"), field("Ask · divine", &s.ask, "5"), field("Seller", &s.seller, "Required for comparable offers"), buttons(button("Add candidate", func() { vm.importOffer(false) }), button("Add comparable", func() { vm.importOffer(true) })))
		for i, o := range s.imports {
			label := "Candidate"
			if o.EvidenceOnly {
				label = "Comparable"
			}
			left = append(left, fact(label+" · "+o.Item.DisplayName(), decimal(o.Listing.Divine)+" div"), buttons(button("Remove offer "+count(i+1), func() { s.imports = slices.Delete(s.imports, i, i+1); s.report = nil; redraw() })))
		}
	}
	return left, vm.profitResults()
}

func (vm *viewModel) profitResults() []formRow {
	s := &vm.desk.finder
	if s.report == nil {
		return []formRow{heading("Profit Maker"), hint("Start with a price check or import an asking price. Add independent comparable items before and after the craft."), hint("Searches use the current check and local offers cached in the last five minutes. All values are asking prices. Nothing is purchased."), buttons(button("Find candidates on trade site", vm.openProfitSearch))}
	}
	r := s.report
	out := []formRow{heading(fmt.Sprintf("%d checked · %d market offers", r.Checked, r.Offered)), hint(r.League + " · " + r.At.Local().Format("15:04:05") + " · asking prices in divine"), buttons(button("Trade site", vm.openProfitSearch), button("Refresh", func() { vm.scanProfit(true) }))}
	if r.Skipped > 0 || r.Stale > 0 {
		out = append(out, hint(fmt.Sprintf("%d stale offers excluded · %d beyond the cheapest 32. Narrow your filters.", r.Stale, r.Skipped)))
	}
	for _, c := range r.Results {
		if c.Group != s.group {
			continue
		}
		out = append(out, heading(c.Group), summaryTile(c.Offer.Listing.Item, c.Action()), hint(c.Reason))
		if c.Quote.Complete {
			out = append(out, fact("Buy · materials", fmt.Sprintf("%.2f · %.2f", c.Offer.Listing.Divine, c.Quote.Cost)), fact("Conservative profit", fmt.Sprintf("%.2f div", c.Quote.Conservative)))
		}
	}
	if len(r.Results) == 0 {
		out = append(out, hint("No matches. Check another item, broaden filters or import a candidate."))
	}
	return out
}
func (vm *viewModel) openProfitSearch() {
	s := &vm.desk.finder
	f, err := s.resolve()
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	vm.browseProfit(profit.TradeURL(s.league, f, nil))
}
func (vm *viewModel) browseProfit(url string) {
	if url == "" || !safeURL(url) || vm.browse == nil {
		vm.desk.problem = "Choose a league and an equipment class first."
		vm.redraw()
		return
	}
	vm.browse(url)
}
