package ui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/craft"
	"pricerth/internal/gamedata"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

type benchTile struct {
	slot                              int
	icon, title, caption, tip, rarity string
	press                             func()
	drop                              func()
	active, gear, small               bool
}

func (t benchTile) size() int {
	if t.gear {
		if t.small {
			return 58
		}
		return 90
	}
	return 52
}

// Reserve the image slot while a thumbnail loads so a pending download
// cannot move a control out from under the pointer.
func (t benchTile) initials() string {
	var letters []rune
	title := t.title
	if strings.HasPrefix(title, "#") {
		_, title, _ = strings.Cut(title, " ")
		title, _, _ = strings.Cut(title, " · ")
	}
	for _, word := range strings.Fields(title) {
		if word == "of" || word == "the" || word == "·" {
			continue
		}
		letters = append(letters, []rune(word)[0])
		if len(letters) == 3 {
			break
		}
	}
	return strings.ToUpper(string(letters))
}

type benchImage struct {
	pixels  []byte
	ready   map[string]func([]byte)
	loading bool
}
type benchArt struct {
	icons, cached *gamedata.Icons
	offline       bool
	images        map[string]*benchImage
}

// Only the UI thread touches the cache or the latest visible widget.
func (vm *viewModel) icon(t benchTile, ready func([]byte)) {
	a := &vm.art
	if a.icons == nil || t.icon == "" || vm.post == nil {
		return
	}
	if a.offline != vm.desk.prefs.CachedArt {
		a.offline = vm.desk.prefs.CachedArt
		a.images = nil
	}
	n := t.size()
	key := fmt.Sprint(n, "/", t.icon)
	// Multiple offers may have identical titles and captions.
	listener := fmt.Sprint(t.slot, "/", t.title, t.caption)
	if entry := a.images[key]; entry != nil {
		if entry.loading {
			entry.ready[listener] = ready
		} else if entry.pixels != nil {
			ready(entry.pixels)
		}
		return
	}
	if a.images == nil {
		a.images = map[string]*benchImage{}
	}
	im := &benchImage{loading: true, ready: map[string]func([]byte){listener: ready}}
	a.images[key] = im
	ctx, post, icons := vm.workCtx, vm.post, a.icons
	if a.offline {
		if a.cached == nil {
			a.cached = gamedata.CachedIcons(icons.Dir)
		}
		icons = a.cached
	}
	go func() {
		b := icons.Icon(ctx, t.icon, n)
		if ctx.Err() != nil {
			return
		}
		post(func() {
			im.pixels, im.loading = b, false
			if len(b) > 0 {
				for _, notify := range im.ready {
					notify(b)
				}
			}
			im.ready = nil
		})
	}()
}

func itemTile(it *parser.Item, detail string, press func()) formRow {
	name := htc.BaseName(it)
	title := name
	if it.Name != "" {
		title = it.Name + " · " + name
	}
	caption := fmt.Sprintf("%s · Item level %d", it.Rarity, it.ItemLevel)
	if it.Quality > 0 {
		caption += fmt.Sprintf(" · +%d%% quality", it.Quality)
	}
	if it.RuneSockets > 0 {
		caption += " · " + plural(it.RuneSockets, "socket", "sockets")
	}
	if detail != "" {
		caption += "\n" + detail
	}
	return formRow{tiles: []benchTile{{gear: true, icon: name, title: title, caption: caption, rarity: strings.ToLower(string(it.Rarity)), press: press, tip: it.DisplayName()}}}
}

func (vm *viewModel) enterBench() {
	if vm.desk.page != "Sandbox" || vm.desk.tree.route != nil || vm.desk.job != "" {
		return
	}
	s := &vm.desk.sim
	if len(s.frames) == 0 && !s.picker {
		if vm.plannerForItem() != nil {
			vm.startSimulation()
		} else if !vm.targets || vm.target.problem != "" {
			vm.pickBase()
		}
	} else if len(s.frames) > 0 && s.actions == nil && !s.picker {
		vm.loadSimulationActions()
	}
}

func (vm *viewModel) pickBase() {
	s := &vm.desk.sim
	vm.cancelJob()
	s.itemOnly = false
	s.picker = true
	if s.level == "" {
		s.level = "82"
		if vm.item != nil && vm.item.ItemLevel > 0 {
			s.level = count(vm.item.ItemLevel)
		}
	}
	s.query, s.search, s.offset = "", "", 0
	vm.redraw()
}
func (vm *viewModel) baseRows() []formRow {
	s := &vm.desk.sim
	var opts []simulationOption
	for _, b := range htc.Bases() {
		opts = append(opts, simulationOption{b.Name + " · " + b.Class, "Start", func() {
			level, err := strconv.Atoi(strings.TrimSpace(s.level))
			if err != nil || level < 1 || level > 100 {
				vm.desk.problem = "Choose an item level from 1 to 100."
				vm.redraw()
				return
			}
			it := &parser.Item{BaseType: b.Name, ItemLevel: level, Class: b.Class, Rarity: parser.RarityNormal, Advanced: true}
			origin := vm.plannerForItem()
			vm.runJob("Preparing "+b.Name+"…", func(ctx context.Context) (func(), error) {
				var p *craft.TargetPlanner
				var e error
				if origin != nil {
					p, e = origin.ForItem(ctx, it)
				} else {
					eng, err := htc.New()
					if err != nil {
						return nil, err
					}
					p, e = craft.NewTargetPlanner(ctx, craft.Inputs{Engine: eng, Item: it})
				}
				if e != nil {
					return nil, e
				}
				return func() { vm.beginBench(p, true) }, nil
			})
		}})
	}
	rows := []formRow{heading("Choose a base"), field("Item level", &s.level, "1–100")}
	var controls []formButton
	if len(s.frames) > 0 {
		controls = append(controls, button("Cancel", func() { s.picker = false; s.clearSearch(); vm.desk.problem = ""; vm.enterBench(); vm.redraw() }))
	}
	if vm.plannerForItem() != nil {
		controls = append(controls, button("Use checked item", vm.startSimulation))
	}
	if len(controls) > 0 {
		rows = append(rows, buttons(controls...))
	}
	if len(s.frames) > 1 {
		rows = append(rows, warning("Starting over clears this simulation and its branches."))
	}
	return append(rows, vm.simulationOptions(opts, "Search by base or class")...)
}
func (vm *viewModel) submitBenchSearch() {
	s := &vm.desk.sim
	s.search = strings.TrimSpace(s.query)
	s.offset = 0
	vm.redraw()
}
func (vm *viewModel) benchSearch(title string) []formRow {
	s := &vm.desk.sim
	input := field(title, &s.query, "Type a name and press Enter")
	input.submit = vm.submitBenchSearch
	bar := []formButton{button("Find", vm.submitBenchSearch)}
	if s.search != "" {
		bar = append(bar, button("Clear", func() { s.clearSearch(); vm.redraw() }))
	}
	return []formRow{input, buttons(bar...)}
}
func (s *sandboxView) clearSearch() { s.query = ""; s.search = ""; s.offset = 0 }

func benchGroup(a craft.CraftAction) string {
	switch a.Step.Currency {
	case "essence", "perfect-essence":
		return "Essences"
	case "prepare", "desecrate", "forgemark", "reforge":
		return "Bench"
	}
	return "Orbs"
}
func (vm *viewModel) stash() []formRow {
	s := &vm.desk.sim
	var groups, omens []string
	for _, a := range s.actions {
		if a.Step.Omen != "" && !slices.Contains(omens, a.Step.OmenName) {
			omens = append(omens, a.Step.OmenName)
		}
		if a.Step.OmenName != s.omen {
			continue
		}
		group := benchGroup(a)
		if !slices.Contains(groups, group) {
			groups = append(groups, group)
		}
	}
	if len(omens) > 0 {
		groups = append(groups, "Omens")
	}
	if len(groups) == 0 {
		return []formRow{hint("No legal currency for this rarity, open slots and Keep locks. Undo or change your goals to try a different path.")}
	}
	if !slices.Contains(groups, s.group) {
		s.group = groups[0]
	}
	var tabs []formButton
	for _, g := range groups {
		tabs = append(tabs, formButton{g, func() { s.group = g; s.selected = nil; s.clearSearch(); vm.redraw() }, s.group == g})
	}
	rows := []formRow{buttons(tabs...)}
	if s.omen != "" {
		rows = append(rows, buttons(button("Disarm · "+s.omen+" · "+vm.omenTile(s.omen).caption, func() { s.omen = ""; s.group = "Orbs"; s.selected = nil; s.clearSearch(); vm.redraw() })))
	}
	var tiles []benchTile
	if s.group == "Omens" {
		rows = append(rows, hint("Arm one omen, then choose a compatible currency."))
		for _, o := range omens {
			tiles = append(tiles, vm.omenTile(o))
		}
	} else {
		seen := map[string]bool{}
		for i := range s.actions {
			a := &s.actions[i]
			if benchGroup(*a) != s.group || a.Step.OmenName != s.omen || seen[a.Step.Name] {
				continue
			}
			seen[a.Step.Name] = true
			cost := vm.unitCaption(*a, a.Step.Name)
			if a.Step.Currency == "reforge" {
				cost = "Marks paid"
			}
			title := strings.Replace(a.Step.Name, "Essence of ", "", 1)
			active := s.selected != nil && s.selected.Step.Name == a.Step.Name
			selectTile := func() { s.clearSearch(); s.selected = a; vm.redraw() }
			tiles = append(tiles, benchTile{icon: a.Step.Name, title: title, caption: cost, tip: vm.currencyTip(*a, cost), active: active, press: selectTile, drop: func() {
				if vm.canDrop(a) {
					s.selected = a
					vm.useCurrency()
				}
			}})
		}
	}
	if len(tiles) > 9 {
		rows = append(rows, vm.benchSearch("Filter currency")...)
		if s.search != "" {
			terms := targetTerms(s.search)
			tiles = slices.DeleteFunc(tiles, func(t benchTile) bool { return targetScore(craft.TargetMod{Text: t.icon + " " + t.title}, terms) == 0 })
			if len(tiles) == 0 {
				return append(rows, hint("No matching currency. Clear the search to see this group."))
			}
		}
	}
	for len(tiles) > 0 {
		n := min(len(tiles), 3)
		rows = append(rows, formRow{tiles: tiles[:n]})
		tiles = tiles[n:]
	}
	return rows
}
func (vm *viewModel) useCurrency() {
	s := &vm.desk.sim
	a := s.selected
	if vm.desk.job != "" || a == nil {
		return
	}
	if a.Step.Currency == "forgemark" || a.Step.Currency == "reforge" || a.Step.Currency == "desecrate" || a.Offers > 1 {
		s.inspect = true
		s.clearSearch()
		vm.redraw()
		return
	}
	vm.simulate(*a, -1)
}

func (vm *viewModel) canDrop(a *craft.CraftAction) bool {
	s := &vm.desk.sim
	if !vm.desk.open || vm.renderPage() != "Sandbox" || vm.desk.tree.route != nil || vm.desk.job != "" || s.finish != "" || s.edit != nil || s.picker || s.itemOnly || s.inspect || a.Step.OmenName != s.omen || s.group != benchGroup(*a) {
		return false
	}
	for i := range s.actions {
		if &s.actions[i] == a {
			return true
		}
	}
	return false
}

func (vm *viewModel) benchKey(key int) bool {
	if !vm.desk.open || vm.renderPage() != "Sandbox" || vm.desk.tree.route != nil || vm.desk.job != "" {
		return false
	}
	s := &vm.desk.sim
	if s.itemOnly {
		if key == 27 {
			s.itemOnly = false
			vm.redraw()
			return true
		}
		return false
	}
	if key == 27 {
		switch {
		case s.finish != "":
			s.finish = ""
		case s.edit != nil:
			s.edit = nil
		case s.picker && len(s.frames) > 0:
			s.picker = false
		case s.selected != nil:
			s.selected = nil
			s.inspect = false
		case s.omen != "":
			s.omen = ""
		default:
			return false
		}
		s.clearSearch()
		vm.desk.problem = ""
		vm.redraw()
		return true
	}
	if s.finish != "" || s.edit != nil || s.picker || s.inspect || len(s.actions) == 0 {
		return false
	}
	if key == 13 && s.selected != nil {
		vm.useCurrency()
		return true
	}
	if key >= '1' && key <= '9' {
		n := key - '1'
		for _, row := range vm.stash() {
			for _, tile := range row.tiles {
				if n == 0 {
					tile.press()
					return true
				}
				n--
			}
		}
	}
	return false
}

func benchStats(it *parser.Item) string {
	var parts []string
	for _, k := range []string{"Armour", "Evasion Rating", "Energy Shield", "Total DPS"} {
		if n := it.Properties[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %.0f", k, n))
		}
	}
	return strings.Join(parts, "   ·   ")
}

// Narrow workspaces share a single scroll area under the item. On wider
// screens only the item card stays fixed above the cost and modifier list.
type benchLayout struct {
	header []formRow
	side   int
}

func (vm *viewModel) narrowCraft(width int) bool {
	return width < 800 || vm.desk.prefs.Large && width < 900
}

func (vm *viewModel) benchLayout(width int, right []formRow) benchLayout {
	layout := benchLayout{side: -1}
	if vm.renderPage() != "Sandbox" || vm.desk.tree.route != nil {
		return layout
	}
	s := &vm.desk.sim
	narrow := vm.narrowCraft(width)
	if !narrow || s.picker || vm.desk.problem != "" || vm.desk.job != "" {
		s.itemOnly = false
	}
	if narrow {
		layout.side = 0
	}
	if len(right) == 0 || len(right[0].tiles) != 1 || !right[0].tiles[0].gear {
		return layout
	}
	tile := right[0].tiles[0]
	tile.small = narrow
	if narrow {
		tile.caption = strings.ReplaceAll(tile.caption, "\n", " · ")
	}
	layout.header = []formRow{{tiles: []benchTile{tile}}}
	if !narrow || len(right) < 2 || s.picker {
		return layout
	}
	if s.itemOnly {
		layout.side = 1
	}
	pick := func(item bool) func() { return func() { s.itemOnly = item; vm.redraw() } }
	title := "Currency & tools"
	if s.edit != nil {
		title = "Edit mods"
	} else if s.inspect {
		title = "Pick result"
	}
	copyLabel := "Item & costs"
	if right[1].value != "" {
		copyLabel += " · " + right[1].value
	}
	tabs := []formButton{{title, pick(false), !s.itemOnly}, {copyLabel, pick(true), s.itemOnly}}
	if !s.itemOnly && len(s.frames) > 0 && s.frames[s.current].parent >= 0 {
		tabs = append(tabs, button("Undo", vm.jumpFrame(s.frames[s.current].parent)))
	}
	layout.header = append(layout.header, buttons(tabs...))
	return layout
}

func (vm *viewModel) headerTile() benchTile {
	if vm.item == nil || vm.home || vm.res == nil || vm.art.icons == nil {
		return benchTile{}
	}
	name := strings.TrimPrefix(htc.BaseName(vm.item), "Superior ")
	return benchTile{icon: name, title: name, caption: "Checked item"}
}
