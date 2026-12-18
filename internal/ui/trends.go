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
	"pricerth/internal/watch"
)

type trendView struct {
	selected, tab, filter, query, problem string
	chart                                 chartView
	days, retention                       int
	searchEnabled                         bool
	loaded, off                           bool
	current                               *price.Result
	items                                 []project.WorkItem
	data                                  price.Trends
}

func (vm *viewModel) readTrends() {
	t := &vm.desk.trend
	if t.loaded {
		return
	}
	t.loaded, t.current, t.data, t.items, t.problem = true, nil, price.Trends{}, nil, ""
	if t.days == 0 {
		t.days = 7
	}
	if t.tab == "" {
		t.tab = "Estimate"
	}
	t.chart.page, t.chart.pick = 0, 0
	cfg, err := config.Load()
	if err != nil {
		t.problem = err.Error()
		return
	}
	t.off = !config.Enabled(cfg.History)
	t.searchEnabled = config.Enabled(cfg.SearchHistory)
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
	t.days = min(t.days, t.retention)
	t.data, err = r.Trends(config.CacheDir(), now, min(t.days, t.retention))
	if err != nil {
		t.problem = err.Error()
		return
	}

}

// Keep the price overview local and scoped to the current item. Reading
// history is deferred until the full workspace is opened.
func (vm *viewModel) recentPrices() []formRow {
	t := &vm.desk.trend
	if !vm.desk.open || vm.desk.page != "Valuation" || vm.res == nil || vm.practice || vm.home || vm.desk.noHistory || vm.sessions.store.Dir == "" {
		return nil
	}
	if t.selected != "" || t.current != nil && t.current != vm.res {
		t.selected = ""
		t.loaded = false
	}
	vm.readTrends()
	points := t.data.Estimates
	if t.current != vm.res || t.off || t.problem != "" || len(points) < 2 {
		return nil
	}
	points = points[:min(len(points), 4)]
	var peak float64
	for _, p := range points {
		peak = max(peak, p.Divine)
	}
	if peak <= 0 {
		return nil
	}
	rows := []formRow{heading("Recent estimates"), hint("This item · newest first · select a row for history")}
	for _, p := range points {
		stamp := p.At.Local().Format("2 Jan 15:04")
		amount := vm.estimateText(p.Divine)
		open := func() { t.tab = "Estimate"; t.chart = chartView{}; vm.changePage("Trends") }
		rows = append(rows, formRow{kind: "chart", label: stamp, value: amount, fraction: p.Divine / peak, buttons: []formButton{button(stamp+" · "+amount, open)}})
	}
	return rows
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
	for _, tab := range []string{"Estimate", "Search asks", "Same base"} {
		modes = append(modes, formButton{tab, func() { t.tab = tab; refresh() }, t.tab == tab})
	}
	right = append(right, buttons(modes...))
	points := t.data.Estimates
	switch t.tab {
	case "Search asks":
		points = t.data.Asks
		right = append(right, hint("Median asking price for the same trade query. One ask per seller, at least two sellers. Reusing the same cached response adds no point."))
	case "Same base":
		return left, append(right, peerRows(t.data)...)
	default:
		right = append(right, hint("Your estimate for this item and league, sampled at most once an hour. Bounds and uncertain checks with cautions are excluded."))
	}
	summary := trendSummary(points)
	right = append(right, summary[0])
	if len(points) > 1 {
		samples := make([]chartPoint, 0, len(points))
		for _, p := range points {
			var notes []string
			if p.Confidence != "" {
				notes = append(notes, string(p.Confidence)+" confidence")
			}
			if p.Support > 0 {
				notes = append(notes, plural(p.Support, "close seller", "close sellers"))
			}
			if p.Sellers > 0 {
				notes = append(notes, plural(p.Sellers, "seller", "sellers"))
			}
			samples = append(samples, chartPoint{p.At, p.Divine, strings.Join(notes, " · ")})
		}
		bars, detail := vm.chartPanel(&t.chart, samples)
		right = append(right, bars...)
		left = slices.Insert(left, 2, append([]formRow{heading("Selected sample")}, detail...)...)
		right = append(right, heading("Period summary"))
	}
	right = append(right, summary[1:]...)
	if t.tab == "Estimate" {
		right = append(right, movementRows(t.data)...)
	}
	if t.tab == "Search asks" && t.searchEnabled && t.data.Query != "" {
		base := t.data.SearchReference()
		if base.Count >= 3 {
			right = append(right, heading("Watch this search"), fact("Median · "+plural(base.Count, "hourly sample", "hourly samples"), sessionAmount(base.Median)), hint("Add an alert when the median falls below the selected price. Refreshes on matching checks only."))
			var drop []formButton
			for _, pct := range []int{10, 20, 30} {
				target := base.Median * float64(100-pct) / 100
				drop = append(drop, button(count(pct)+"% · "+sessionAmount(target), func() {
					vm.addWatch(project.WatchRule{League: t.current.League, Quantity: 1, Name: "Median · " + t.current.Item.DisplayName(), SearchKey: t.data.Query, DropFrom: base.Median, Target: target}, watch.Quote{})
				}))
			}
			right = append(right, buttons(drop...))
		} else {
			right = append(right, hint("A drop alert needs three quotes at least an hour apart."))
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
	d := price.Describe(points)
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
	rows := []formRow{
		callout(summary + " · " + sessionAmount(first.Divine) + " → " + sessionAmount(last.Divine)),
		fact("Observation span · "+plural(len(points), "sample", "samples"), ageShort(last.At.Sub(first.At))),
		fact("Median", sessionAmount(d.Median)), fact("Middle 50%", sessionAmount(d.Low)+" – "+sessionAmount(d.High)),
	}
	if len(points) >= 3 {
		rows = append(rows, fact("Typical move per check", fmt.Sprintf("%.1f%%", d.TypicalMove)))
	}
	return rows
}

func peerRows(t price.Trends) []formRow {
	if t.Filtered {
		return []formRow{hint("Reset filters to compare standard estimates on this base.")}
	}
	d := price.Describe(t.Peers)
	rows := []formRow{heading("Other items you checked"), hint("Same league, base, rarity, sockets, level band and crafting state. Each other item contributes one medium or high confidence estimate. Rolls can differ.")}
	if d.Count < 3 {
		return append(rows, hint("Need three other items for a comparison. Found "+count(d.Count)+"."))
	}
	rows = append(rows, fact("Other items", count(d.Count)), fact("Median", sessionAmount(d.Median)), fact("Middle 50%", sessionAmount(d.Low)+" – "+sessionAmount(d.High)))
	if len(t.Estimates) > 0 {
		v := t.Estimates[0].Divine
		rows = append(rows, fact("This item", sessionAmount(v)), fact("Difference from median", fmt.Sprintf("%+.1f%%", 100*(v/d.Median-1))), hint("This is a comparison of your checks. It does not change the estimate."))
	}
	return rows
}

func movementRows(t price.Trends) []formRow {
	if len(t.Estimates) < 2 {
		return nil
	}
	before, now := t.Estimates[len(t.Estimates)-1], t.Estimates[0]
	rows := []formRow{heading("What changed?")}
	if before.Confidence != "" && now.Confidence != "" {
		rows = append(rows, fact("Confidence", string(before.Confidence)+" → "+string(now.Confidence)))
		if before.Support > 0 || now.Support > 0 {
			rows = append(rows, fact("Close sellers", count(before.Support)+" → "+count(now.Support)))
		}
		if now.Confidence == price.ConfidenceLow {
			rows = append(rows, warning("Few similar offers. One seller can move this price."))
		}
	}
	if a, b, ok := t.PairedAsks(); ok {
		rows = append(rows, fact("Matching asks", sessionAmount(a.Divine)+" → "+sessionAmount(b.Divine)), fact("Independent sellers", count(a.Sellers)+" → "+count(b.Sellers)))
		item, market := now.Divine/before.Divine-1, b.Divine/a.Divine-1
		switch {
		case math.Abs(item-market) < .05:
			rows = append(rows, hint("The estimate moved within five percentage points of the same search’s median."))
		case item*market < 0:
			rows = append(rows, hint("The estimate and asking prices moved in opposite directions. Check the mix of comparable rolls in Evidence."))
		default:
			rows = append(rows, hint("The estimate moved differently from the matching asks. Changes in rolls, weights or seller mix may affect the comparison."))
		}
	} else {
		rows = append(rows, hint("No matching search at both endpoints. The reason for this change is uncertain."))
	}
	return rows
}
