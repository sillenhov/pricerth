package ui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"pricerth/internal/sources"
	"pricerth/internal/watch"
)

type watchView struct {
	draft                                          *price.OfferRule
	chart                                          chartView
	belowOthers                                    int
	ready, gear, above, upgrade                    bool
	league, kind, query, quantity, target, ceiling string
	selected, removing                             uint64
	choices                                        []watch.Quote
	picked                                         watch.Quote
	foundLeague, foundKind                         string
}

func (vm *viewModel) recordOffers(r *price.Result, class string, m *price.ItemSummary, ask float64) {
	s := vm.sessions.store
	if s.Dir == "" || vm.leagueName() == "" || (m == nil && (r == nil || len(r.MarketListings()) == 0)) {
		return
	}
	l, err := s.WatchOffers(vm.leagueName(), r, class, m, ask)
	if err == nil && slices.ContainsFunc(l.Rules, func(w project.Watch) bool { return w.Pending }) {
		watch.Changed()
	}
}

func (vm *viewModel) afterWatch(l project.Watchlist, err error) {
	d := &vm.desk
	if err != nil {
		d.problem = err.Error()
		vm.redraw()
		return
	}
	d.problem = ""
	v := &d.watches
	v.removing = 0
	if len(l.Rules) == 0 {
		v.selected = 0
	}
	watch.Changed()
	for other := range vm.links {
		if other != vm && (other.desk.page == "Watch" || other.home || other.desk.find.active) && other.sessions.store.Dir == vm.sessions.store.Dir {
			other.redraw()
		}
	}
	vm.redraw()
}
func (vm *viewModel) addWatch(r project.WatchRule, quote watch.Quote) {
	s := vm.sessions.store
	var origin *project.WatchOrigin
	if r.Offer != nil && vm.desk.watches.draft == nil && vm.desk.items.enabled && vm.item != nil && !vm.desk.noHistory {
		origin = &project.WatchOrigin{WorkID: project.WorkKey(vm.leagueName(), vm.item)}
		for _, f := range vm.filters.applied {
			if customized(f) {
				origin.Filters = append(origin.Filters, f)
			}
		}
	}
	l, err := s.AddWatchFor(r, origin)
	if err == nil {
		v := &vm.desk.watches
		v.selected = l.Sequence
		now := time.Now().UTC()
		if !r.UsesExchange() {
			vm.desk.page = "Watch"
			l, err = s.WatchOffers(r.League, vm.candidateSource(), "", nil, 0)
			v.ceiling = ""
			v.draft = nil
		} else if len(r.Basket) > 0 {
			vm.desk.page = "Watch"
		} else if quote.ID == r.ExchangeID && time.Since(quote.At) <= watch.Interval {
			l, err = s.UpdateWatches([]project.WatchUpdate{{ID: v.selected, At: now, Point: project.WatchPoint{Source: "poe.ninja", At: quote.At, Price: quote.Unit * float64(r.Quantity)}}})
			v.target = ""
		}
	}
	vm.afterWatch(l, err)
}
func (vm *viewModel) watchRows() ([]formRow, []formRow) {
	v, s := &vm.desk.watches, vm.sessions.store
	gear := vm.res.OfferRule()
	if v.draft != nil {
		gear = v.draft
	}
	list, err := s.Watches()
	if err != nil {
		return []formRow{warning(err.Error())}, []formRow{hint("Check the watchlist file in your projects folder.")}
	}
	if !v.ready {
		v.ready, v.gear, v.league, v.kind, v.quantity = true, gear != nil, vm.leagueName(), "Currency", "1"
		if v.league == "" {
			if cfg, e := config.Load(); e == nil {
				v.league = cfg.League
			}
		}
		if v.league == "" && len(list.Rules) > 0 {
			v.league = list.Rules[len(list.Rules)-1].League
		}
	}
	left := []formRow{heading("Create a price alert")}
	if v.draft != nil {
		left = append(left, hint("Draft from Build goals. Check the minimums and price before saving."), buttons(button("Discard watch draft", func() { v.draft = nil; v.ceiling = ""; vm.redraw() })))
	}
	if gear != nil {
		left = append(left, buttons(formButton{"Gear", func() { vm.cancelJob(); v.gear = true; vm.desk.problem = ""; vm.redraw() }, v.gear}, formButton{"Materials", func() { v.gear = false; vm.desk.problem = ""; vm.redraw() }, !v.gear}))
	}
	if gear != nil && v.gear {
		left = append(left, heading(gear.Base), hint(gearDescription(*gear)+" · "+vm.leagueName()))
		for _, min := range gear.Required {
			left = append(left, hint("Required · "+min.Label))
		}
		if len(gear.Required) == 0 {
			left = append(left, warning("Any rolls can match. To require specific stats, open Price → Filters and apply your requirements."))
		}
		if amount := gear.Lowest(vm.candidateSource()); amount > 0 {
			left = append(left, fact("Lowest matching ask", sessionAmount(amount)))
		}
		if profile, err := s.LoadProfile(vm.leagueName()); err == nil && len(profile.Goals) > 0 && len(profile.Items) > 0 {
			left = append(left, buttons(formButton{"All matches", func() { v.upgrade = false; vm.redraw() }, !v.upgrade}, formButton{"Upgrades only", func() { v.upgrade = true; vm.redraw() }, v.upgrade}))
			if v.upgrade {
				left = append(left, hint("Requires an equipped slot and progress toward your saved equipment goals. Already met goals must hold."))
			}
		} else {
			v.upgrade = false
		}
		var discounts []formButton
		for _, n := range []int{0, 10, 20, 30} {
			label := count(n) + "%"
			if n == 0 {
				label = "Off"
			}
			discounts = append(discounts, formButton{label, func() { v.belowOthers = n; vm.redraw() }, v.belowOthers == n})
		}
		left = append(left, heading("Also require a discount"), buttons(discounts...))
		if v.belowOthers > 0 {
			left = append(left, hint("Compare with the median of at least three other matching sellers. Only a clear low offer within your budget can trigger this. Imports alone cannot qualify."))
			if !v.upgrade {
				if low, reference := gear.Deal(vm.candidateSource(), nil); reference > 0 {
					left = append(left, fact("Other sellers’ median", sessionAmount(reference)), fact("Lowest ask vs median", fmt.Sprintf("%.1f%% below", 100*(1-low/reference))))
				} else {
					left = append(left, hint("Waiting for enough independent offers with a consistent price range."))
				}
			}
		}
		if vm.lookup != nil {
			left = append(left, buttons(button("Check current search", vm.findCandidates)))
		}
		left = append(left, field("Alert at or below (divine)", &v.ceiling, "Maximum asking price"),
			primary("Watch matching gear", func() {
				amount, e := readAmount(v.ceiling)
				if e != nil || amount <= 0 {
					vm.desk.problem = "Enter a positive price in divine."
					vm.redraw()
					return
				}
				vm.addWatch(project.WatchRule{Name: gear.Base, Offer: gear, BelowOthers: v.belowOthers, Upgrade: v.upgrade, League: vm.leagueName(), Quantity: 1, Target: amount}, watch.Quote{})
			}), hint("Gear is checked on demand. Applied minimums determine eligibility. Weights only affect ranking."))
	} else {
		left = append(left, vm.materialRows()...)
	}
	return left, vm.savedWatches(list)
}

func gearDescription(m price.OfferRule) string {
	state := "Uncorrupted"
	if m.Corrupted {
		state = "Corrupted"
	}
	return m.Rarity + " · " + state
}

func (vm *viewModel) materialRows() []formRow {
	v := &vm.desk.watches
	rows := []formRow{hint("The applet checks saved materials about once an hour via poe.ninja. A watch tracks the total price for your quantity."),
		field("Exchange league", &v.league, "League name, e.g. Standard"), heading("Category")}
	for group := range slices.Chunk(sources.NinjaExchangeTypes, 3) {
		var bs []formButton
		for _, k := range group {
			label := map[string]string{"LineageSupportGems": "Lineage gems", "SoulCores": "Soul cores", "UncutGems": "Uncut gems"}[k]
			if label == "" {
				label = k
			}
			bs = append(bs, formButton{label, func() {
				vm.cancelJob()
				v.kind = k
				v.choices = nil
				v.picked = watch.Quote{}
				vm.desk.problem = ""
				vm.redraw()
			}, v.kind == k})
		}
		rows = append(rows, buttons(bs...))
	}
	rows = append(rows, field("Material name", &v.query, "e.g. exalted, essence of mind"), buttons(button("Find prices", vm.findMaterials)))
	if v.picked.ID == "" {
		for _, q := range v.choices[:min(len(v.choices), 10)] {
			rows = append(rows, buttons(button(q.Name+" · "+sessionAmount(q.Unit), func() { v.picked = q; vm.redraw() })))
		}
		if len(v.choices) > 10 {
			rows = append(rows, hint("Showing 10 of "+count(len(v.choices))+". Type a longer name to narrow the results."))
		}
		return rows
	}
	q := v.picked
	return append(rows, heading(q.Name+" · "+v.foundLeague), fact("Per item", sessionAmount(q.Unit)),
		field("Quantity", &v.quantity, "1"), buttons(formButton{"At or below", func() { v.above = false; vm.redraw() }, !v.above}, formButton{"At or above", func() { v.above = true; vm.redraw() }, v.above}),
		field("Total price in divine", &v.target, "Target for the whole quantity"),
		primary("Watch this material", func() {
			qty, e := strconv.Atoi(strings.TrimSpace(v.quantity))
			amount, err := readAmount(v.target)
			if v.foundLeague != strings.TrimSpace(v.league) || v.foundKind != v.kind {
				vm.desk.problem = "Find prices again for your new league or category."
				vm.redraw()
				return
			}
			if e != nil || qty < 1 || qty > 1000000 || err != nil || amount <= 0 {
				vm.desk.problem = "Enter a whole quantity from 1 to 1,000,000 and a positive target."
				vm.redraw()
				return
			}
			vm.addWatch(project.WatchRule{League: v.foundLeague, Category: v.kind, ExchangeID: q.ID, Name: q.Name, Quantity: qty, Target: amount, Above: v.above}, q)
		}))
}

func (vm *viewModel) findMaterials() {
	v := &vm.desk.watches
	league, category, name := strings.TrimSpace(v.league), v.kind, v.query
	if league == "" {
		vm.desk.problem = "Enter the exchange league."
		vm.redraw()
		return
	}
	v.picked, v.choices = watch.Quote{}, nil
	vm.runJob("Looking up "+category+"…", func(ctx context.Context) (func(), error) {
		found, err := watch.Find(ctx, league, category, name)
		return func() { v.choices, v.foundLeague, v.foundKind = found, league, category }, err
	})
}

func (vm *viewModel) savedWatches(list project.Watchlist) []formRow {
	v, s := &vm.desk.watches, vm.sessions.store
	change := func(w project.Watch, a project.WatchAction) formButton {
		return button(string(a), func() { vm.afterWatch(s.ChangeWatch(w, a)) })
	}
	unread := 0
	exchange := false
	for _, w := range list.Rules {
		if w.Visible(time.Now()) {
			unread++
		}
		exchange = exchange || !w.Paused && w.UsesExchange()
	}
	title := "My watches"
	if unread > 0 {
		title += fmt.Sprintf(" · %d unread", unread)
	}
	rows := []formRow{heading(title)}
	if len(list.Rules) == 0 {
		return append(rows, hint("No watches yet. Add one on the left. Alerts stay here until you mark them read."), hint("To watch gear, check it first, apply the stats you require and choose F3 → Watch."))
	}
	quiet := project.QuietWatches
	if list.Quiet {
		quiet = project.LoudWatches
	}
	rows = append(rows, buttons(button("Reload", vm.redraw), change(project.Watch{}, quiet)))
	if exchange {
		rows = append(rows, buttons(button("Refresh materials", func() {
			vm.runJob("Checking exchange prices…", func(ctx context.Context) (func(), error) {
				err := watch.Refresh(ctx, s, true)
				watch.Changed()
				return nil, err
			})
		})))
	}
	slices.Reverse(list.Rules)
	now := time.Now()
	slices.SortStableFunc(list.Rules, func(a, b project.Watch) int {
		if a.Visible(now) == b.Visible(now) {
			return 0
		}
		if a.Visible(now) {
			return -1
		}
		return 1
	})
	if !slices.ContainsFunc(list.Rules, func(w project.Watch) bool { return v.selected == w.ID }) {
		v.selected = list.Rules[0].ID
	}
	for _, w := range list.Rules {
		label := w.Name
		if w.Quantity > 1 {
			label = fmt.Sprintf("%d × %s", w.Quantity, w.Name)
		}
		if w.BelowOthers > 0 {
			label += " · " + count(w.BelowOthers) + "% off"
		}
		if w.DropFrom > 0 {
			label += " · ↓ " + sessionAmount(w.Target)
		}
		if w.Paused {
			label = "Paused · " + label
		}
		if w.Visible(time.Now()) {
			label = "New · " + label
		}
		if len(w.Recent) > 0 {
			label += " · " + sessionAmount(w.Recent[0].Price)
		}
		rows = append(rows, buttons(formButton{label, func() { v.selected = w.ID; v.removing = 0; v.chart = chartView{}; vm.redraw() }, v.selected == w.ID}))
		if v.selected != w.ID {
			continue
		}
		when := "At or below"
		if w.Above {
			when = "At or above"
		}
		rows = append(rows, fact(when, sessionAmount(w.Target)))
		if w.DropFrom > 0 {
			rows = append(rows, fact("Saved reference", sessionAmount(w.DropFrom)))
		}
		if w.BelowOthers > 0 {
			rows = append(rows, fact("Below other sellers", count(w.BelowOthers)+"% or more"))
			if w.Alert.Reference > 0 && w.Unread {
				rows = append(rows, fact("Other sellers at alert", sessionAmount(w.Alert.Reference)))
			}
		}
		if w.ProjectID != "" {
			rows = append(rows, buttons(button("Open linked project", func() { vm.openWatchProject(w) })))
		}
		if w.Upgrade {
			rows = append(rows, callout("Upgrades only · saved equipment goals"))
		}
		if w.SearchKey != "" {
			rows = append(rows, hint(w.League+" · Median of the same search. Run the same check and filters to refresh it. Requires search history."))
		} else if w.Offer != nil {
			scope := " · On check or import"
			if w.BelowOthers > 0 {
				scope = " · On check only"
			}
			rows = append(rows, hint(w.League+" · "+gearDescription(*w.Offer)+scope))
			for _, m := range w.Offer.Required {
				rows = append(rows, hint("Required · "+m.Label))
			}
		} else if len(w.Basket) > 0 {
			rows = append(rows, hint(w.League+" · Hourly material prices"))
			if c := w.Compare; c != nil {
				rows = append(rows, fact("Success per try", targetOdds(c.Chance)), fact("First base", sessionAmount(c.Initial)), fact("Replacement", sessionAmount(c.Replacement)), hint("Alert compares mean spend per success with your fixed buy price."))
			}
			for _, m := range w.Basket {
				rows = append(rows, fact(m.Name, "× "+count(m.Quantity)))
			}
		} else {
			rows = append(rows, hint(w.League+" · "+w.Category+" · Hourly in the applet"))
		}
		if w.Unread {
			if w.Visible(time.Now()) {
				rows = append(rows, callout("Target reached · "+sessionAmount(w.Alert.Price)+" · "+watchTime(w.Alert)), buttons(change(w, project.ReadWatch), vm.snoozeButton([]project.Watch{w})))
			} else {
				rows = append(rows, hint("Snoozed until "+w.SnoozedUntil.Local().Format("2 Jan 15:04")), buttons(button("Resume alerts", func() { vm.reviewAlerts([]project.Watch{w}, time.Now().UTC()) }), change(w, project.ReadWatch)))
			}
		}
		if b, ok := vm.watchItemButton(w); ok {
			rows = append(rows, buttons(b))
		}
		if w.Problem != "" {
			rows = append(rows, warning(w.Problem+". Earlier prices shown below."))
		}
		action := project.PauseWatch
		if w.Paused {
			action = project.ResumeWatch
		}
		if v.removing == w.ID {
			rows = append(rows, warning("Remove this watch and its price history?"), buttons(change(w, project.DeleteWatch), button("Cancel", func() { v.removing = 0; vm.redraw() })))
		} else {
			rows = append(rows, buttons(change(w, action), button("Remove…", func() { v.removing = w.ID; vm.redraw() })))
		}
		if len(w.Recent) == 0 {
			rows = append(rows, hint("Waiting for a matching price."))
			continue
		}
		if !w.Paused && w.Problem == "" {
			var drops []formButton
			for _, pct := range []int{10, 20, 30} {
				if rule, err := w.WithDrop(pct); err == nil {
					drops = append(drops, button(count(pct)+"% · "+sessionAmount(rule.Target), func() { vm.addWatch(rule, watch.Quote{}) }))
				}
			}
			if len(drops) > 0 {
				rows = append(rows, heading("New drop alert from "+sessionAmount(w.Recent[0].Price)), buttons(drops...))
			}
		}
		rows = append(rows, vm.priceChart(w.Recent)...)
	}
	return rows
}
func watchTime(p project.WatchPoint) string {
	return p.At.Local().Format("2 Jan 15:04") + " · " + p.Source
}

func (vm *viewModel) priceChart(points []project.WatchPoint) []formRow {
	if len(points) == 0 {
		return nil
	}
	rows := []formRow{heading("Recent prices")}
	if last := points[len(points)-1]; len(points) > 1 && last.Price > 0 {
		rows = append(rows, fact("Change since oldest sample", fmt.Sprintf("%+.2f%%", 100*(points[0].Price/last.Price-1))))
	}
	samples := make([]chartPoint, 0, len(points))
	for _, p := range points {
		samples = append(samples, chartPoint{p.At, p.Price, p.Source})
	}
	return append(rows, vm.chartRows(&vm.desk.watches.chart, samples)...)
}

func (vm *viewModel) openWatchProject(w project.Watch) {
	vm.readSessions()
	if slices.ContainsFunc(vm.sessions.list, func(s project.CraftSession) bool {
		return s.ID == w.ProjectID && (vm.home || vm.leagueName() == s.League)
	}) {
		vm.desk.projects.selected = w.ProjectID
		vm.desk.projects.page = "Sessions"
		vm.changePage("Projects")
		return
	}
	vm.desk.problem = "Project unavailable in this league. Check Projects from Home."
	vm.redraw()
}

func (vm *viewModel) focusAlert(id uint64) {
	if id == 0 {
		return
	}
	before := vm.currentPanel()
	vm.desk.find = commandSearch{}
	vm.desk.watches.selected = id
	defer func() { vm.remember(before, vm.currentPanel()) }()
	vm.cancelJob()
	vm.desk.page = "Watch"
	if l, e := vm.sessions.store.Watches(); e == nil {
		for _, w := range l.Rules {
			if w.ID == id && w.ProjectID != "" && slices.ContainsFunc(vm.sessions.list, func(s project.CraftSession) bool { return s.ID == w.ProjectID }) {
				vm.desk.projects.selected = w.ProjectID
				vm.desk.projects.page = "Sessions"
				vm.desk.page = "Projects"
				break
			}
		}
	}
}
