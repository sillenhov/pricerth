package ui

import (
	"context"
	"slices"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/price"
	"pricerth/internal/profit"
	"pricerth/internal/project"
	"pricerth/internal/watch"
)

func shortlistWatch(l project.Watchlist, league string) (project.Watch, bool) {
	for _, w := range l.Rules {
		if w.Profit && w.League == league {
			return w, true
		}
	}
	return project.Watch{}, false
}

func (vm *viewModel) profitWatchRows() []formRow {
	s := &vm.desk.finder
	league := strings.TrimSpace(s.league)
	if league == "" {
		return nil
	}
	store := vm.sessions.store
	l, err := store.Watches()
	if err != nil {
		return []formRow{warning(err.Error())}
	}
	if w, ok := shortlistWatch(l, league); ok {
		label := "Manage shortlist alerts"
		if w.Paused {
			label = "Shortlist alerts paused · Manage"
		}
		return []formRow{buttons(button(label, func() { vm.focusAlert(w.ID); vm.redraw() }))}
	}
	return []formRow{buttons(button("Watch shortlist", func() {
		f, e := s.selectRules()
		if e != nil {
			vm.desk.problem = e.Error()
			vm.redraw()
			return
		}
		vm.rememberSearch(f)
		if vm.desk.problem != "" {
			return
		}
		vm.afterWatch(store.AddWatch(project.WatchRule{Profit: true, League: league, Name: profitPage, Above: true, Quantity: 1}))
	})), hint("Get alerts on new checks, imports and scans. Uses fresh local prices only.")}
}

func (vm *viewModel) stopLocalScan() {
	if vm.desk.stopWatchScan != nil {
		vm.desk.stopWatchScan()
		vm.desk.stopWatchScan = nil
	}
}

func (vm *viewModel) checkImportedOffer(class string) {
	if vm.desk.noHistory || vm.sessions.store.Dir == "" {
		return
	}
	if l, e := vm.sessions.store.Watches(); e == nil {
		vm.checkProfitWatch(l, vm.res, vm.desk.finder.league, class, nil, 0)
	}
}

// The latest check or import supersedes an unfinished local pass. This
// worker cannot issue HTTP requests or move the foreground search cursor.
func (vm *viewModel) checkProfitWatch(l project.Watchlist, r *price.Result, league, class string, m *price.ItemSummary, ask float64) {
	w, ok := shortlistWatch(l, league)
	prefs := vm.desk.prefs
	if !ok || w.Paused || vm.desk.noHistory || vm.workCtx == nil || vm.post == nil || len(prefs.Shortlist) == 0 || prefs.ProfitRules == nil {
		return
	}
	if class == "" && r != nil && r.Item != nil {
		class = r.Item.Class
	}
	if !slices.ContainsFunc(prefs.Shortlist, func(c profit.Criteria) bool { return c.IncludesClass(class) }) {
		return
	}
	f := *prefs.ProfitRules
	f.Criteria, f.Others = prefs.Shortlist[0], prefs.Shortlist[1:]
	local := profit.Local{League: league, Check: r, Dir: config.CacheDir(), CacheOnly: true}
	if s := &vm.desk.finder; s.league == league {
		local.Imports = slices.Clone(s.imports)
	}
	if m != nil && ask > 0 {
		local.Imports = append(local.Imports, profit.Offer{Listing: price.Listing{Item: m, Divine: ask}, Seen: time.Now()})
	}
	vm.stopLocalScan()
	ctx, cancel := context.WithTimeout(vm.workCtx, 20*time.Second)
	vm.desk.stopWatchScan = cancel
	post := vm.post
	go func() {
		finder, err := profit.Load(ctx, local, f)
		if err != nil {
			cancel()
			return
		}
		search, err := finder.Begin(ctx, f)
		if err != nil {
			cancel()
			return
		}
		report, err := search.Next(ctx)
		if err != nil || ctx.Err() != nil {
			cancel()
			return
		}
		post(func() {
			defer cancel()
			if ctx.Err() == nil && vm.desk.prefs.ProfitRules == prefs.ProfitRules {
				vm.publishMatches(report)
			}
		})
	}()
}

func (vm *viewModel) publishMatches(r profit.Report) {
	store := vm.sessions.store
	if vm.desk.noHistory || store.Dir == "" || r.Partial || r.Coverage.Problem != "" || expired(&r) {
		return
	}
	l, e := store.Watches()
	w, ok := shortlistWatch(l, r.League)
	if e != nil || !ok || w.Paused {
		return
	}
	var hits []project.WatchPoint
	for _, c := range r.Results {
		if c.Group != profit.Recommended || !c.Quote.Complete || !c.Quote.Known || c.Offer.Listing.Item == nil {
			continue
		}
		hits = append(hits, project.WatchPoint{Key: c.Offer.WatchKey(), Price: c.Quote.Conservative, Source: c.Offer.Listing.Item.BaseType + " · " + profitDiv(c.Offer.Listing.Divine) + " ask", At: r.At.UTC(), Expires: r.Expires.UTC()})
	}
	if len(hits) > 128 {
		hits = hits[:128]
	}
	if len(hits) > 0 {
		if l, err := store.WatchProfits(r.League, hits); err == nil {
			if latest, _ := shortlistWatch(l, r.League); latest.Pending {
				watch.Changed()
			}
		}
	}
}
