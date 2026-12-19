package ui

import (
	"fmt"
	"os"
	"time"

	"pricerth/config"
	"pricerth/internal/price"
)

type settingsView struct {
	query, testResult                                       string
	testUntil                                               time.Time
	focusSearch                                             bool
	tools                                                   dataTools
	tab, confirm, notice, problem                           string
	loaded, history, searches, drafts, market, ninja, scout bool
	days, pruneDays                                         int
	unit, budget                                            string
	usage                                                   price.HistoryStats
	cacheCount                                              int
	cacheBytes                                              int64
	dataError                                               string
}

func (s *settingsView) read() {
	if s.loaded {
		return
	}
	s.loaded = true
	cfg, err := config.Load()
	if err != nil {
		s.problem = "Check config.json before saving settings."
		return
	}
	s.history = config.Enabled(cfg.History)
	s.searches = config.Enabled(cfg.SearchHistory)
	s.drafts = config.Enabled(cfg.RememberItems)
	s.days = cfg.HistoryDays
	if s.days == 0 {
		s.days = price.DefaultHistoryDays
	}
	s.pruneDays = s.days
	s.unit, s.budget = cfg.Unit, decimal(cfg.Crafts.BudgetDivine)
	s.market = config.Enabled(cfg.Crafts.CheckMarket)
	s.ninja, s.scout = config.Enabled(cfg.Sources.PoeNinja), config.Enabled(cfg.Sources.Poe2Scout)
	if s.tab == "Data" {
		s.refresh()
	}
}
func (s *settingsView) refresh() {
	var err error
	s.dataError = ""
	s.usage, err = price.HistoryUsage(config.CacheDir())
	if err != nil {
		s.dataError = "History unavailable. " + err.Error()
	}
	s.cacheCount, s.cacheBytes, err = price.SearchCache(config.CacheDir(), false)
	if err != nil {
		s.dataError = "Search cache unavailable. " + err.Error()
	}
}

func (vm *viewModel) settingToggle(name string, on *bool) formRow {
	state := "Off"
	if *on {
		state = "On"
	}
	return buttons(formButton{name + " · " + state, func() { *on = !*on; vm.desk.settings.notice = ""; vm.redraw() }, *on})
}
func (vm *viewModel) settingDays(value *int) []formRow {
	var rows []formRow
	for _, options := range [][]int{{1, 7, 30}, {90, 180, 365}} {
		var choices []formButton
		for _, n := range options {
			choices = append(choices, formButton{plural(n, "day", "days"), func() { *value = n; vm.desk.settings.confirm = ""; vm.desk.settings.notice = ""; vm.redraw() }, *value == n})
		}
		rows = append(rows, buttons(choices...))
	}
	return rows
}

func (vm *viewModel) settingsRows(left, right []formRow) ([]formRow, []formRow) {
	s := &vm.desk.settings
	if s.tab == "" {
		s.tab = "Display"
	}
	var tabs []formButton
	for _, name := range []string{"Setup", "Display", "Pricing & crafts", "Data"} {
		label := name
		if name == "Setup" {
			label = "Setup & search"
		}
		tabs = append(tabs, formButton{label, func() {
			if s.tab != name || s.tools.tab != "" || s.query != "" {
				vm.cancelJob()
				*s = settingsView{tab: name, focusSearch: name == "Setup"}
			}
			vm.redraw()
		}, s.tab == name})
	}
	head := []formRow{buttons(tabs[:3]...), buttons(tabs[3:]...)}
	if s.tab == "Setup" {
		return vm.setupRows(head)
	}
	if s.tab == "Display" {
		p := &vm.desk.prefs
		right = append(right, heading("Craft images"), buttons(
			formButton{"Load on demand", func() { p.CachedArt = false; vm.saveDisplay() }, !p.CachedArt},
			formButton{"Cached only", func() { p.CachedArt = true; vm.saveDisplay() }, p.CachedArt}),
			hint("Uses public item and currency images. Practice always works offline."))
		return append(head, left...), right
	}
	if s.tab == "Data" && s.tools.tab != "" && !vm.desk.noHistory {
		return vm.toolRows(head)
	}
	if s.tab == "Data" && vm.desk.noHistory {
		return append(head, hint("History disabled for this check.")), []formRow{hint("Use the resident Home window to manage local data.")}
	}
	s.read()
	if s.problem != "" {
		return append(head, warning(s.problem)), []formRow{buttons(button("Reload", func() { *s = settingsView{tab: s.tab}; vm.redraw() }))}
	}
	if s.notice != "" {
		head = append(head, callout(s.notice))
	}
	if s.tab == "Pricing & crafts" {
		left = append(head, heading("Default price unit"))
		var units []formButton
		for _, u := range []string{"", "divine", "exalted", "chaos"} {
			label := map[string]string{"": "Auto", "divine": "Divine", "exalted": "Exalted", "chaos": "Chaos"}[u]
			units = append(units, formButton{label, func() { s.unit = u; s.notice = ""; vm.redraw() }, s.unit == u})
		}
		left = append(left, buttons(units[:2]...), buttons(units[2:]...), heading("Additional price sources"), vm.settingToggle("poe.ninja", &s.ninja), vm.settingToggle("PoE2 Scout", &s.scout))
		right = []formRow{heading("New craft plans"), field("Budget · div, ex or chaos", &s.budget, "0 means no limit"), vm.settingToggle("Check craft prices", &s.market), hint("New budgets are saved in divine at the current rate. Existing projects keep their budgets."), primary("Save pricing settings", func() {
			n, err := vm.readCost(s.budget)
			if err != nil {
				vm.desk.problem = err.Error()
			} else if err = config.SavePricingPreferences(s.unit, n, s.market, s.ninja, s.scout); err != nil {
				vm.desk.problem = err.Error()
			} else {
				s.notice = "Saved for the next price check."
				vm.desk.problem = ""
			}
			vm.redraw()
		})}
		return left, append(right, vm.travelSettings()...)
	}
	left = append(head, buttons(button("Backup and restore", vm.openTransfer), button("Diagnostics", func() { s.tools.tab = "Health"; s.refresh(); vm.redraw() })), buttons(button("Notifications", vm.openNotificationRules)))
	left = append(left, heading("Local history"), vm.settingToggle("Record price history", &s.history), vm.settingToggle("Include trade searches", &s.searches), vm.settingToggle("Save pinned items and drafts", &s.drafts), hint("Turning off price history also stops automatic draft saves. Existing projects and saved items stay available."))
	left = append(left, heading("Keep history for "+plural(s.days, "day", "days")))
	left = append(left, vm.settingDays(&s.days)...)
	left = append(left, hint("Older prices expire on the next recorded check. Prune now to apply a cutoff immediately."), primary("Save data settings", func() {
		if err := config.SaveDataPreferences(s.history, s.searches, s.drafts, s.days); err != nil {
			vm.desk.problem = err.Error()
		} else {
			vm.desk.problem = ""
			s.notice = "Data preferences saved."
			vm.syncHistory(!s.history, !s.history || !s.drafts)
		}
		vm.redraw()
	}))
	right = []formRow{heading("Local storage"), fact("Item estimates", count(s.usage.Estimates)), fact("Search snapshots", count(s.usage.Searches)), fact("Price database", fmt.Sprintf("%.1f KiB", float64(s.usage.Bytes)/1024))}
	if !s.usage.Oldest.IsZero() {
		right = append(right, fact("Oldest sample", s.usage.Oldest.Format("2 Jan 2006 15:04")))
	}
	if s.dataError != "" {
		right = append(right, warning(s.dataError))
	}
	right = append(right, buttons(button("Refresh usage", func() { s.refresh(); s.confirm = ""; vm.redraw() }), button("View trends", func() { vm.changePage("Trends") })))
	if s.confirm != "" {
		action := s.confirm
		msg := "Remove all local price observations, including imported estimates?"
		if action == "Prune" {
			msg = "Remove price samples older than " + plural(s.pruneDays, "day", "days") + "?"
		}
		if action == "Clear cache" {
			msg = "Remove cached trade responses and the last Profit Maker scan? Future checks may need a new search."
		}
		return left, append(right, warning(msg), hint("Keeps saved items, projects, watches, backups, settings and rate limits."), buttons(button("Cancel", func() { s.confirm = ""; vm.redraw() }), button("Confirm "+action, func() { vm.cleanData(action) })))
	}
	choose := func(action string) formButton {
		return button(action+"…", func() { s.notice = ""; s.confirm = action; vm.redraw() })
	}
	right = append(right, heading("Prune older than "+plural(s.pruneDays, "day", "days")))
	right = append(right, vm.settingDays(&s.pruneDays)...)
	right = append(right, buttons(choose("Prune"), choose("Clear history")), hint("Pruning frees space for reuse inside the database. Clearing history removes the price database. Your items, projects, watches, backups and settings stay saved."),
		heading("Trade result cache"), fact(plural(s.cacheCount, "response", "responses"), fmt.Sprintf("%.1f KiB", float64(s.cacheBytes)/1024)))
	if vm.cacheProfit() {
		if fi, err := os.Stat(vm.sessions.store.ProfitScanPath()); err == nil {
			right = append(right, fact("Last Profit Maker scan", fmt.Sprintf("%.1f KiB", float64(fi.Size())/1024)))
		}
	}
	right = append(right, buttons(choose("Clear cache")))
	return left, right
}

func (vm *viewModel) syncHistory(clear, stop bool) {
	update := func(w *viewModel) {
		if clear && w.res != nil {
			w.desk.hideHistory = true
		}
		if stop {
			w.desk.items.enabled = false
		}
		w.desk.trend.loaded = false
		if w != vm {
			w.desk.settings.loaded = false
		}
	}
	update(vm)
	for other := range vm.links {
		if other != vm {
			update(other)
		}
	}
}
func (vm *viewModel) cleanData(action string) {
	s := &vm.desk.settings
	var err error
	var n int
	dir := config.CacheDir()
	switch action {
	case "Prune":
		n, err = price.PruneHistory(dir, time.Now().Add(-time.Duration(s.pruneDays)*24*time.Hour))
		s.notice = "Removed " + plural(n, "sample", "samples") + "."
	case "Clear history":
		err = price.ClearHistory(dir)
		s.notice = "Local price history cleared."
	case "Clear cache":
		n, _, err = price.SearchCache(dir, true)
		if err == nil {
			err = vm.clearProfitScan()
		}
		s.notice = "Cleared the last Profit Maker scan and " + plural(n, "cached response", "cached responses") + "."
	default:
		return
	}
	s.confirm = ""
	vm.desk.problem = ""
	if err != nil {
		s.notice = ""
		vm.desk.problem = err.Error()
	} else if action != "Clear cache" {
		vm.syncHistory(true, false)
	}
	s.refresh()
	vm.redraw()
}
