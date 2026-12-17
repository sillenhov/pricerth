package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

type trendView struct {
	selected, tab, filter, query, problem string
	days, limit, retention                int
	loaded, off                           bool
	current                               *price.Result
	items                                 []project.WorkItem
	data                                  price.Trends
	sales                                 []price.TrendPoint
}

func (vm *viewModel) readTrends() {
	t := &vm.desk.trend
	if t.loaded {
		return
	}
	t.loaded, t.current, t.data, t.sales, t.items, t.problem = true, nil, price.Trends{}, nil, nil, ""
	if t.days == 0 {
		t.days = 7
	}
	if t.tab == "" {
		t.tab = "Estimate"
	}
	t.limit = 10
	cfg, err := config.Load()
	if err != nil {
		t.problem = err.Error()
		return
	}
	t.off = !config.Enabled(cfg.History)
	if t.off || vm.desk.noHistory {
		return
	}
	if t.items, err = vm.sessions.store.Items(); err != nil {
		t.problem = err.Error()
		return
	}
	if !vm.home && t.selected == "" {
		t.current = vm.res
	}
	for _, w := range t.items {
		if w.ID == t.selected || vm.home && t.selected == "" {
			t.current = &price.Result{Item: w.Item, League: w.League}
			t.selected = w.ID
			break
		}
	}
	r := t.current
	if r == nil || r.Item == nil {
		return
	}
	now := time.Now()
	t.retention = cfg.HistoryDays
	if t.retention == 0 {
		t.retention = price.DefaultHistoryDays
	}
	if t.tab != "My sales" {
		t.days = min(t.days, t.retention)
	}
	t.data, err = r.Trends(config.CacheDir(), now, min(t.days, t.retention))
	if err != nil {
		t.problem = err.Error()
		return
	}
	library, err := vm.sessions.store.LoadLibrary()
	if err != nil {
		t.problem = err.Error()
		return
	}
	since := now.Add(-time.Duration(t.days) * 24 * time.Hour)
	base, rarity, corrupted := r.Item.BaseType, string(r.Item.Rarity), r.Item.Corrupted
	if r.Mine != nil {
		base, rarity, corrupted = r.Mine.BaseType, r.Mine.Rarity, r.Mine.Corrupted
	}
	for _, sale := range library.Sales {
		if sale.At.Before(since) || sale.At.After(now) || sale.Received <= 0 || sale.League != r.League || sale.Class != r.Item.Class || base == "" || sale.Base != base || !strings.EqualFold(sale.Rarity, rarity) || sale.Corrupted != corrupted {
			continue
		}
		t.sales = append(t.sales, price.TrendPoint{At: sale.At.Local(), Divine: sale.Received})
	}
	slices.SortStableFunc(t.sales, func(a, b price.TrendPoint) int { return b.At.Compare(a.At) })
}

func (vm *viewModel) trendRows() ([]formRow, []formRow) {
	t := &vm.desk.trend
	vm.readTrends()
	refresh := func() { t.loaded = false; vm.redraw() }
	controls := func() { vm.desk.settings = settingsView{tab: "Data"}; vm.changePage("Display") }
	left := []formRow{heading("Price history"), buttons(button("Refresh", refresh), button("Data settings", controls))}
	if vm.desk.noHistory {
		return left, []formRow{hint("History is disabled for this check.")}
	}
	if t.off {
		return left, []formRow{heading("History is off"), hint("Enable recording in Settings → Data to see local trends.")}
	}
	if t.problem != "" {
		return left, []formRow{warning(t.problem)}
	}
	pick := func(id string) func() { return func() { t.selected = id; refresh() } }
	if !vm.home {
		left = append(left, buttons(formButton{"Current check", pick(""), t.selected == ""}))
	}
	left = append(left, heading("Saved items"), field("Item, base or league", &t.filter, "Search saved items"), buttons(button("Search", func() { t.query = strings.ToLower(strings.TrimSpace(t.filter)); vm.redraw() }), button("Show all", func() { t.query, t.filter = "", ""; vm.redraw() })))
	for _, w := range t.items {
		if !strings.Contains(strings.ToLower(w.Item.DisplayName()+" "+w.Item.BaseType+" "+w.League), t.query) {
			continue
		}
		name := w.Item.DisplayName() + " · " + w.League
		if w.Favorite {
			name = "★ " + name
		}
		left = append(left, buttons(formButton{name, pick(w.ID), t.selected == w.ID}))
	}
	if t.current == nil || t.current.Item == nil {
		return left, []formRow{heading("Choose an item"), hint("Open Trends during a price check. Use F2 to pin an item so you can find it here later.")}
	}
	right := []formRow{heading(t.current.Item.DisplayName()), hint(t.current.League + " · local observations in divine")}
	if t.data.Filtered {
		right = append(right, hint("Custom filters and weights · tracked separately from the standard search."))
	}
	var periods []formButton
	maxDays := t.retention
	if t.tab == "My sales" {
		maxDays = 365
	}
	for _, n := range []int{1, 7, 30, 90, 180, 365} {
		n = min(n, maxDays)
		label := fmt.Sprintf("%d days", n)
		if n == 1 {
			label = "24 hours"
		}
		periods = append(periods, formButton{label, func() { t.days = n; refresh() }, t.days == n})
		if n == maxDays {
			break
		}
	}
	if len(periods) > 4 {
		right = append(right, buttons(periods[:3]...))
		periods = periods[3:]
	}
	right = append(right, buttons(periods...))
	var modes []formButton
	for _, tab := range []string{"Estimate", "Search asks", "My sales"} {
		modes = append(modes, formButton{tab, func() { t.tab = tab; refresh() }, t.tab == tab})
	}
	right = append(right, buttons(modes...))
	points := t.data.Estimates
	switch t.tab {
	case "Search asks":
		points = t.data.Asks
		right = append(right, hint("Median asking price for the same trade query. One ask per seller, at least two sellers. Reusing the same cached response adds no point."))
	case "My sales":
		points = t.sales
		right = append(right, hint("Confirmed sales for this league, base, rarity and corruption state. The rolls can differ. These records are managed in Projects."))
	default:
		right = append(right, hint("Your estimate for this item and league, sampled at most once an hour. Bounds and uncertain checks with cautions are excluded."))
	}
	right = append(right, trendSummary(points)...)
	if len(points) > 0 {
		right = append(right, heading("Newest first · local time"))
		for _, p := range points[:min(t.limit, len(points))] {
			label := p.At.Format("2 Jan 2006 · 15:04")
			if p.Sellers > 0 {
				label += " · " + plural(p.Sellers, "seller", "sellers")
			}
			right = append(right, fact(label, sessionAmount(p.Divine)))
		}
		if len(points) > t.limit {
			right = append(right, buttons(button("Show more samples", func() { t.limit += 20; vm.redraw() })))
		}
	}
	return left, right
}

func trendSummary(points []price.TrendPoint) []formRow {
	if len(points) == 0 {
		return []formRow{heading("No samples in this period"), hint("Choose a longer period or check again later. Viewing this page never runs a trade search.")}
	}
	first, last := points[len(points)-1], points[0]
	if len(points) == 1 {
		return []formRow{fact("Only sample", sessionAmount(last.Divine)), hint("One sample cannot establish a trend.")}
	}
	prices := make([]float64, len(points))
	for i, p := range points {
		prices[i] = p.Divine
	}
	slices.Sort(prices)
	med := (prices[len(prices)/2] + prices[(len(prices)-1)/2]) / 2
	summary := "Unchanged"
	if last.Divine != first.Divine {
		dir := "Up"
		change := (last.Divine/first.Divine - 1) * 100
		if change < 0 {
			dir, change = "Down", -change
		}
		amount := decimal(math.Round(change*10) / 10)
		if change < 0.1 {
			amount = "<0.1"
		}
		summary = dir + " " + amount + "%"
	}
	return []formRow{
		callout(summary + " · " + sessionAmount(first.Divine) + " → " + sessionAmount(last.Divine)),
		fact("Observation span · "+plural(len(points), "sample", "samples"), ageShort(last.At.Sub(first.At))),
		fact("Median", sessionAmount(med)), fact("Lowest → highest", sessionAmount(prices[0])+" → "+sessionAmount(prices[len(prices)-1])),
	}
}
