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
)

type dataTools struct {
	tab, path, checkedPath, notice, from, to string
	preview                                  *project.Transfer
	rules                                    project.AlertHours
	cache                                    *price.CacheReport
}

func (vm *viewModel) openTransfer() {
	vm.desk.settings = settingsView{tab: "Data", tools: dataTools{tab: "Backup"}}
	vm.changePage("Display")
}

func (vm *viewModel) openNotificationRules() {
	list, e := vm.sessions.store.Watches()
	if e != nil {
		vm.desk.problem = e.Error()
		vm.redraw()
		return
	}
	a := list.Hours
	if a.Start == a.End {
		a.Start = 22
		a.End = 7
	}
	vm.desk.settings.tools = dataTools{tab: "Notifications", rules: a, from: count(a.Start), to: count(a.End)}
	vm.redraw()
}
func (vm *viewModel) toolRows(head []formRow) ([]formRow, []formRow) {
	v := &vm.desk.settings.tools
	head = append(head, buttons(button("Back to data", func() { vm.cancelJob(); vm.desk.settings = settingsView{tab: "Data"}; vm.redraw() })))
	if v.notice != "" {
		head = append(head, callout(v.notice))
	}
	switch v.tab {
	case "Queue":
		return append(head, vm.queueSettings()...), []formRow{heading("Review items quickly"), hint("Use F3 → Queue to compare items. Assign Queue to F4, F5 or F6 in Display. Tag keys work in the popup and Queue while Pricerth has focus."), hint("Tags and comparisons never perform game actions. Clear the queue separately from price history.")}
	case "Notifications":
		a := &v.rules
		left := append(head, heading("Quiet hours"), vm.settingToggle("Silence notifications", &a.Enabled), field("From hour · local time", &v.from, "22"), field("Until hour · local time", &v.to, "7"), hint("Hours run from 0 to 23. An interval from 22 to 7 ends the next morning. Muted alerts remain unread in Watch."))
		right := []formRow{heading("Silence by category"), vm.settingToggle("Gear", &a.MuteGear), vm.settingToggle("Search prices", &a.MuteSearch), vm.settingToggle("Materials and currencies", &a.MuteExchange), vm.settingToggle("Crafting supplies", &a.MuteSupplies), hint("The master mute in Watch overrides these choices."), primary("Save notification rules", func() {
			start, e := strconv.Atoi(strings.TrimSpace(v.from))
			end, e2 := strconv.Atoi(strings.TrimSpace(v.to))
			if e != nil || e2 != nil {
				vm.desk.problem = "Enter whole hours from 0 to 23."
				vm.redraw()
				return
			}
			a.Start, a.End = start, end
			list, e := vm.sessions.store.SetAlertHours(*a)
			if e == nil {
				v.notice = "Notification rules saved."
			}
			vm.afterWatch(list, e)
		})}
		return left, right
	case "Health":
		return vm.healthRows(head)
	}
	return vm.transferRows(head)
}

func (vm *viewModel) transferRows(head []formRow) ([]formRow, []formRow) {
	v := &vm.desk.settings.tools
	store, dir := vm.sessions.store, config.CacheDir()
	left := append(head, heading("Local backup"), hint("Includes all leagues, projects, presets, appraisals, saved items, inventory, roadmaps, sales, profiles, watches and price history. Excludes credentials, raw trade results, PoB2 exports, display and application settings."), hint("Keep the file private. It contains equipment, strategy labels and trading history."), primary("Create backup", func() {
		v.preview = nil
		vm.runJob("Saving local data…", func(ctx context.Context) (func(), error) {
			path, e := store.Backup(dir)
			return func() { v.notice = "Backup saved in " + path; v.path = path }, e
		})
	}))
	left = append(left, vm.backupChoices()...)
	right := []formRow{heading("Import project or restore backup"), field("Local JSON file", &v.path, "Full path"), buttons(button("Preview file", func() {
		v.preview = nil
		v.notice = ""
		path := strings.TrimSpace(v.path)
		vm.runJob("Checking file and current data…", func(ctx context.Context) (func(), error) {
			preview, e := store.PreviewTransfer(path, dir)
			return func() {
				if path == strings.TrimSpace(v.path) {
					v.preview = &preview
					v.checkedPath = path
				}
			}, e
		})
	}))}
	if v.preview == nil {
		return left, append(right, hint("Export individual projects from Projects → Sessions. Imported projects get a new ID and start paused."))
	}
	preview := *v.preview
	for _, label := range preview.Summary() {
		right = append(right, hint(label))
	}
	action := "Import paused copy"
	if !preview.Single() {
		action = "Confirm restore"
		right = append(right, warning("Replaces all local project data and price history across leagues. A recovery copy is saved first. Finish edits in other windows and reopen them after restoring."))
	}
	right = append(right, buttons(button(action, func() {
		if strings.TrimSpace(v.path) != v.checkedPath {
			v.preview = nil
			v.notice = "File changed. Preview the new file before continuing."
			vm.redraw()
			return
		}
		path, e := store.Restore(preview, dir)
		if e != nil {
			vm.desk.problem = e.Error()
			v.preview = nil
			vm.redraw()
			return
		}
		vm.desk.problem = ""
		v.preview = nil
		v.notice = "Imported a paused copy in Projects."
		if !preview.Single() {
			v.notice = "Restored. Recovery copy saved in " + path
			reset := func(w *viewModel) {
				w.cancelJob()
				w.desk.projects = projectsView{}
				w.desk.inventory = inventoryView{}
				w.desk.queue = appraisalView{}
				w.desk.trend.loaded = false
				w.desk.deals.road = roadView{}
				w.desk.watches = watchView{}
				w.desk.items.blocked = true
				w.desk.items.problem = "Restored local data. Reopen this item before saving drafts."
				if w.home {
					w.desk.items.problem = ""
				}
				if w.sessions.current != nil {
					w.sessions.stale = true
				}
			}
			for w := range vm.links {
				if w != vm {
					reset(w)
				}
			}
			reset(vm)
		}
		vm.readSessions()
		vm.redraw()
	}), button("Cancel", func() { v.preview = nil; vm.redraw() })))
	return left, right
}

func (vm *viewModel) healthRows(head []formRow) ([]formRow, []formRow) {
	s := &vm.desk.settings
	t := &s.tools
	left := append(head, heading("Price database and trade cache"), fact("Saved estimates", count(s.usage.Estimates)), fact("Search observations", count(s.usage.Searches)), fact("Trade result files", count(s.cacheCount)), buttons(button("Inspect cache", func() {
		s.refresh()
		dir := config.CacheDir()
		vm.runJob("Checking result timestamps…", func(ctx context.Context) (func(), error) {
			c, e := price.InspectCache(dir, time.Now())
			return func() { t.cache = &c }, e
		})
	})))
	if s.dataError != "" {
		left = append(left, warning(s.dataError))
	}
	if c := t.cache; c != nil {
		left = append(left, fact("Under five minutes old", count(c.Fresh)), fact("Expired", count(c.Expired)), fact("Incomplete fetches", count(c.Incomplete)), fact("Unreadable or unusable", count(c.Invalid)), fact("Skipped · 32 MiB scan limit", count(c.Skipped)))
		if !c.Newest.IsZero() {
			left = append(left, hint("Latest query · "+c.Newest.Local().Format("2 Jan 2006 15:04")))
		}
	}
	right := []formRow{heading("Current check")}
	if r := vm.res; r != nil {
		if !r.EstimatedAt.IsZero() {
			right = append(right, fact("Price calculated", r.EstimatedAt.Local().Format("2 Jan 15:04:05")))
		}
		for _, src := range r.Sources {
			label := src.Estimate.String()
			if src.Estimate.IsZero() {
				label = "No price"
			}
			if src.Err != nil {
				label = sourceProblem(src.Err, src.Source)
			}
			right = append(right, fact(src.Source, label), hint(fmt.Sprintf("%d listings · %d ms", src.Listings, src.Elapsed.Milliseconds())))
		}
		for _, reason := range r.Cautions {
			right = append(right, warning(reason))
		}
		for _, info := range r.Diagnostics {
			right = append(right, hint(info))
		}
		missing := map[string]bool{}
		for _, route := range vm.target.result.Routes {
			if route.Known {
				continue
			}
			for _, u := range route.Supplies {
				for _, k := range []string{u.Omen, u.Currency} {
					if k != "" {
						missing[k] = true
					}
				}
			}
		}
		if len(missing) > 0 {
			var materials []string
			for k := range missing {
				materials = append(materials, k)
			}
			slices.Sort(materials)
			right = append(right, heading("Routes missing a price"), hint("Check quotes for these inputs. Some may already have prices."), hint(strings.Join(materials, " · ")))
		}
	} else {
		right = append(right, hint("Open Diagnostics from an item check for source delays, missing prices and warnings."))
	}
	if l, e := vm.sessions.store.Watches(); e == nil {
		left = append(left, heading("Watch freshness"))
		for _, w := range l.Rules {
			if w.Paused {
				continue
			}
			label := "Waiting for first quote"
			if len(w.Recent) > 0 {
				label = w.Recent[0].At.Local().Format("2 Jan 15:04")
			}
			if w.Problem != "" {
				label = w.Problem
			}
			left = append(left, fact(w.Name, label))
		}
	}
	return left, right
}
