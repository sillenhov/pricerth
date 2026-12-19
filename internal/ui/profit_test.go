package ui

import (
	"os"
	"path/filepath"
	"pricerth/config"
	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/practice"
	"pricerth/internal/price"
	"pricerth/internal/profit"
	"pricerth/internal/trade"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProfitNavigation(t *testing.T) {
	for _, home := range []bool{false, true} {
		vm := newViewModel(nil, "League")
		vm.home = home
		vm.redraw = func() {}
		if !slices.Contains(vm.deskPages(), profitPage) {
			t.Fatal("missing Profit Maker")
		}
		vm.changePage(profitPage)
		left, right := vm.deskRows()
		var actions []string
		for _, row := range left {
			for _, b := range row.buttons {
				if b.action != nil {
					actions = append(actions, b.label)
				}
			}
		}
		if len(right) == 0 || !slices.ContainsFunc(left, func(row formRow) bool { return row.edit != nil && row.submit != nil }) {
			t.Fatal("missing budget or results")
		}
		for _, label := range []string{"All categories ▾", "I want to make money", "Manual search"} {
			if !slices.Contains(actions, label) {
				t.Fatal("missing", label)
			}
		}
		s := &vm.desk.finder
		s.target = "Assassin Garb"
		s.totals = "Elemental resistance=60, Energy shield=300"
		f, e := s.resolve()
		if e != nil || f.MinProfit != 1 || f.MinROI != .25 || f.Class != "Body Armours" || f.Base != s.target || f.Totals[trade.PseudoEleRes] != 60 || f.Totals["Energy Shield"] != 300 {
			t.Fatal(f, e)
		}
		s.filters.Runes = false
		s.target = "Helmets"
		s.roi = "50"
		s.minimum = ".1"
		s.prefix = "2"
		f, e = s.resolve()
		if e != nil || !f.Slams || f.Runes || f.Prefixes != 2 || f.MinProfit != .1 || f.MinROI != .5 || f.Base != "" {
			t.Fatal(f, e)
		}
		s.minimum = "NaN"
		if _, e = s.resolve(); e == nil {
			t.Fatal("bad threshold")
		}
	}
}

func TestProfitTransfer(t *testing.T) {
	original := &parser.Item{Name: "Original"}
	vm := newViewModel(original, "Test")
	vm.desk.prefs = deskPrefs{Width: 940, Height: 640, Large: true}
	vm.desk.finder.applied.Budget = 4.5
	vm.desk.finder.report = &profit.Report{League: "Test"}
	it := &parser.Item{Class: "Helmets", Name: "Listed", Raw: "Private", Properties: map[string]float64{"Energy Shield": 214}, Mods: []parser.Mod{{Text: "Example", Values: []float64{10}}}}
	choice := profit.Choice{Offer: profit.Offer{Item: it, Listing: price.Listing{Divine: 4, Item: price.CandidateSummary(it, price.Deps{})}}}
	for _, page := range []string{"Sandbox", "Plan"} {
		var c Check
		vm.openOffer = func(v Check) { c = v }
		vm.transferOffer(choice, page)
		o := c.Options
		if c.Item == nil || c.Item == it || c.Item.Raw != "" || c.Item.Name != "Listed" || o.Workspace != page || !o.NoHistory || !o.Opportunity || !o.Stored || o.ProjectDir != "" || o.Targets == nil || o.RefreshOffers != nil {
			t.Fatal("listing preview should be isolated", page)
		}
		child := c.model()
		child.applyFinal(<-c.Final)
		if child.desk.prefs.Width != 940 || !child.desk.prefs.Large || child.desk.econ.Budget != .5 {
			t.Fatal("lost display or remaining budget")
		}
		if !child.pinned || !slices.Equal(child.deskPages(), []string{"Valuation", "Plan", "Sandbox"}) {
			t.Fatal("unexpected preview navigation", child.deskPages())
		}
		c.Item.Mods[0].Text = "New modifier"
		c.Item.Mods[0].Values[0] = 20
		c.Item.Properties["Energy Shield"] = 18
		if it.Mods[0].Values[0] != 10 || it.Mods[0].Text != "Example" || it.Properties["Energy Shield"] != 214 || it.Raw != "Private" || original.Name != "Original" {
			t.Fatal("modified original")
		}
	}
}

func TestProfitNarrowResults(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.initializeFinder()
	vm.desk.prefs.Large = true
	s := &vm.desk.finder
	s.report = &profit.Report{At: time.Now(), League: "League", Offered: 4, Checked: 1, Below: 1}
	rows := vm.profitCards()
	var checked bool
	for _, row := range rows {
		if len(row.buttons) != 3 || !strings.HasPrefix(row.buttons[0].label, "Top picks") {
			continue
		}
		checked = true
		for i, b := range row.buttons {
			if len(b.label) > 12 {
				t.Error(b.label)
			}
			b.action()
			if s.group != []string{profit.Recommended, profit.Risk, profit.Missing}[i] {
				t.Error(s.group)
			}
		}
	}
	if !checked || !strings.Contains(rows[len(rows)-1].label, "both targets") {
		t.Fatal("missing controls or search feedback")
	}
}

func TestProfitShortlist(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.sessions.store.Dir = t.TempDir()
	vm.setupWorkspace(Options{ProjectDir: vm.sessions.store.Dir})
	vm.initializeFinder()
	s := &vm.desk.finder
	s.target, s.tier, s.mod, s.budget = "Helmets", "2", "Life", "12"
	add := func() {
		t.Helper()
		f, e := s.selectRules()
		if e != nil {
			t.Fatal(e)
		}
		vm.rememberSearch(f)
	}
	add()
	s.edit(-1)
	s.target = "Assassin Garb"
	s.totals = "Energy shield=310"
	add()
	s.edit(1)
	add()
	vm2 := newViewModel(nil, "League")
	vm2.setupWorkspace(Options{ProjectDir: vm.sessions.store.Dir})
	vm2.initializeFinder()
	v, e := vm2.desk.finder.selectRules()
	if e != nil || len(v.Others) != 1 || v.Class != "Helmets" || v.Tier != 2 || v.Mod != "Life" || v.Others[0].Totals["Energy Shield"] != 310 || v.Budget != 12 {
		t.Fatal(v, e)
	}
	s.edit(0)
	s.mod = "Mana"
	add()
	if s.shortlist[0].Mod != "Mana" || len(s.shortlist) != 2 {
		t.Fatal(s.shortlist)
	}
}

func TestProfitShortlistAlert(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.sessions.store.Dir = t.TempDir()
	vm.setupWorkspace(Options{ProjectDir: vm.sessions.store.Dir})
	vm.initializeFinder()
	s := &vm.desk.finder
	s.target = "Helmets"
	s.buy, s.craft, s.chance = "8", ".4", "65"
	s.filters.Slams = false
	vm.profitWatchRows()[0].buttons[0].action()
	if vm.desk.problem != "" {
		t.Fatal(vm.desk.problem)
	}
	peer := newViewModel(nil, "League")
	peer.setupWorkspace(Options{ProjectDir: vm.sessions.store.Dir})
	peer.initializeFinder()
	rules, err := peer.desk.finder.selectRules()
	if err != nil || rules.Slams || rules.MaxBuy != 8 || rules.MaxCraft != .4 || rules.MinChance != .65 {
		t.Fatal("lost watch criteria", rules, err)
	}
	now := time.Now()
	c := profit.Choice{Group: profit.Recommended, Offer: profit.Offer{Listing: price.Listing{ID: "private-offer", Seller: "private-person", Divine: 4, Item: &price.ItemSummary{Class: "Helmets", BaseType: "Ancestral Tiara"}}}, Quote: profit.Quote{Conservative: 3, Known: true, Complete: true}}
	r := profit.Report{League: "League", At: now, Expires: now.Add(price.ResultTTL), Results: []profit.Choice{c, c}}
	r.Partial = true
	vm.publishMatches(r)
	r.Partial = false
	vm.desk.noHistory = true
	vm.publishMatches(r)
	l, e := vm.sessions.store.Watches()
	if e != nil || len(l.Rules) != 1 || l.Rules[0].Unread {
		t.Fatal("published partial or preview", l, e)
	}
	vm.desk.noHistory = false
	vm.publishMatches(r)
	l, e = vm.sessions.store.Watches()
	if e != nil || !l.Rules[0].Visible(now) || len(l.Rules[0].Recent) != 1 {
		t.Fatal(l, e)
	}
	buf, e := os.ReadFile(filepath.Join(vm.sessions.store.Dir, "price-alerts.json"))
	if e != nil || strings.Contains(string(buf), "private-") {
		t.Fatal("exposed listing or seller")
	}
}

func TestProfitIdleExpiry(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.workCtx = t.Context()
	vm.redraw = func() {}
	vm.desk.open = true
	queue := make(chan func(), 4)
	vm.post = func(f func()) { queue <- f }
	past := time.Now().Add(-time.Second)
	vm.offerGuide = &offerGuide{expires: past}
	a := &craft.CraftAction{}
	vm.desk.sim.selected, vm.desk.sim.recommended = a, a
	vm.expireAt(past)
	select {
	case apply := <-queue:
		apply()
	case <-time.After(2 * time.Second):
		t.Fatal("no expiry notification")
	}
	if vm.desk.sim.selected != nil || vm.desk.sim.recommended != nil || !strings.Contains(vm.desk.sim.caution, "expired") {
		t.Fatal("old guidance remained armed")
	}
	vm.desk.finder.report = &profit.Report{At: past, Expires: past, Results: []profit.Choice{{Group: profit.Recommended}}}
	c := profit.Choice{Group: profit.Recommended, Offer: profit.Offer{Listing: price.Listing{Item: &price.ItemSummary{Class: "Helmets", BaseType: "Ancestral Tiara"}}}, Steps: []profit.Step{{Name: "Old craft"}}}
	left, _ := vm.opportunityRows(c)
	for _, row := range left {
		if strings.Contains(row.label, "Old craft") {
			t.Fatal("expired action is still visible")
		}
	}
	for _, r := range vm.profitCards() {
		for _, b := range r.buttons {
			if b.label == "Simulate" || strings.Contains(b.label, profit.Recommended) {
				t.Fatal("expired top pick")
			}
		}
	}
}

func TestProfitBranches(t *testing.T) {
	c := profit.Choice{Outcomes: []profit.Outcome{{Probability: 1, Next: &profit.Route{Outcomes: []profit.Outcome{{Probability: .6, Market: price.Benchmark{Supported: true}}, {Probability: .3, Next: &profit.Route{}}, {Probability: .1}}}}}}
	rows := branchRows(c)
	for _, x := range []struct{ label, value string }{{"Sell at this point", "60.0%"}, {"Continue crafting", "30.0%"}, {"Stop for missing prices", "10.0%"}} {
		if !rowHas(rows, x.label, x.value) {
			t.Fatal(x, rows)
		}
	}
}

// Exercise the complete event path with no network, UI timer or project
// mutations. A cheap import can use several independent, dearer copies.
func TestProfitWatchImport(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(key, dir)
	}
	data := filepath.Join(config.CacheDir(), "data")
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	b, e := os.ReadFile("../gamedata/testdata/stats.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(data, "stats.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.workCtx = t.Context()
	vm.sessions.store.Dir = t.TempDir()
	vm.setupWorkspace(Options{ProjectDir: vm.sessions.store.Dir})
	vm.initializeFinder()
	s := &vm.desk.finder
	s.target = "Helmets"
	s.filters.Slams = false
	vm.profitWatchRows()[0].buttons[0].action()
	if vm.desk.problem != "" {
		t.Fatal(vm.desk.problem)
	}
	wait := jobQueue(vm)
	item, e := practice.Tiara()
	if e != nil {
		t.Fatal(e)
	}
	for i := range 6 {
		s.imports = append(s.imports, profit.Offer{Seen: time.Now(), EvidenceOnly: true, Item: item, Listing: price.Listing{Seller: "example" + count(i), Divine: 8}})
	}
	s.input, s.ask, s.seller = item.Raw, "4", "example owner"
	vm.importOffer(false)
	if vm.desk.problem != "" {
		t.Fatal(vm.desk.problem)
	}
	wait(t)
	l, e := vm.sessions.store.Watches()
	if e != nil || len(l.Rules) != 1 || !l.Rules[0].Visible(time.Now()) || l.Rules[0].Alert.Price != 4 {
		t.Fatal(l, e)
	}
	if s.report != nil || vm.desk.job != "" {
		t.Fatal("background watch took over foreground")
	}
}

func TestProfitPresetEditor(t *testing.T) {
	dir := t.TempDir()
	load := func() *viewModel {
		vm := newViewModel(nil, "League")
		vm.redraw = func() {}
		vm.sessions.store.Dir = dir
		vm.setupWorkspace(Options{ProjectDir: dir})
		vm.initializeFinder()
		return vm
	}
	vm := load()
	s := &vm.desk.finder
	s.budget = "12"
	s.loadIdea(profit.Ideas()[0])
	s.finish = "Energy Shield=500, Quality=20"
	s.sequence = "Quality, Socket, Greater Iron Rune"
	vm.saveStrategy()
	if vm.desk.problem != "" {
		t.Fatal(vm.desk.problem)
	}
	peer := load()
	prefs := &peer.desk.prefs
	if len(prefs.Strategies) != 1 || len(prefs.Shortlist) != 0 {
		t.Fatal("lost preset or modified shortlist")
	}
	saved := prefs.Strategies[0]
	if saved.Filters.Budget != 12 || !saved.Filters.Unaugmented || !saved.Filters.NoQuality || saved.Filters.Finish["Energy Shield"] != 500 || len(saved.Filters.Sequence) != 3 {
		t.Fatal(saved)
	}
	s = &peer.desk.finder
	s.loadStrategy(saved, true)
	s.name = "ES copy"
	s.finish = "Energy Shield=520"
	peer.saveStrategy()
	if len(prefs.Strategies) != 1 || prefs.Strategies[0].Name != "ES copy" || prefs.Strategies[0].Filters.Finish["Energy Shield"] != 520 {
		t.Fatal(prefs.Strategies)
	}
	peer.leaveStrategy()
	if s.custom || s.finish != "" || s.sequence != "" || len(s.filters.Sequence) != 0 {
		t.Fatal("leaked preset")
	}
	s.browsing = true
	left, right := peer.profitRows()
	if len(left) < 4 || len(right) < 5 {
		t.Fatal("missing preset rows")
	}
}

func TestProfitProbeSelectedSearch(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.sessions.store.Dir = t.TempDir()
	vm.setupWorkspace(Options{ProjectDir: vm.sessions.store.Dir})
	vm.initializeFinder()
	s := &vm.desk.finder
	s.budget = "12"
	add := func(target string) {
		s.edit(-1)
		s.target = target
		f, e := s.selectRules()
		if e != nil {
			t.Fatal(e)
		}
		vm.rememberSearch(f)
	}
	add("")
	add("Vile Robe")
	add("Andvarius")
	add("Vile Robe")
	if len(s.shortlist) != 2 || s.shortlist[1].Name != "Andvarius" || s.probeIndex != 0 || s.shortlist[0].Class != "Body Armours" {
		t.Fatal(s.shortlist, s.probeIndex)
	}
	left, _ := vm.profitRows()
	for _, row := range left {
		if len(row.buttons) == 3 && strings.HasPrefix(row.buttons[0].label, "Andvarius") {
			row.buttons[0].action()
		}
	}
	if s.probeIndex != 1 || s.editing {
		t.Fatal("missing probe selection")
	}
	s.edit(1)
	f, e := s.resolve()
	if e != nil || f.Name != "Andvarius" || f.Base != "Gold Ring" || f.Rarity != "Unique" {
		t.Fatal(f, e)
	}
	s.edit(-1)
	s.band = 2
	s.budget = ""
	vm.scanProfit(false)
	if !strings.Contains(vm.desk.problem, "budget") {
		t.Fatal("unbounded price band", vm.desk.problem)
	}
}

func TestProfitPresetIdeasReopen(t *testing.T) {
	for _, st := range profit.Ideas() {
		s := finderView{}
		s.loadStrategy(st, false)
		f, e := s.selectRules()
		if e != nil || f.Class != st.Filters.Class || f.Rarity != st.Filters.Rarity || f.Base != st.Filters.Base || len(f.Totals) != len(st.Filters.Totals) || len(f.Finish) != len(st.Filters.Finish) {
			t.Fatal(st.Name, f, e)
		}
		for id, v := range st.Filters.Finish {
			if f.Finish[id] != v {
				t.Fatal(st.Name, f.Finish)
			}
		}
	}
}

func TestProfitRepeatedRunePreview(t *testing.T) {
	mod := price.ItemMod{Domain: "rune", Text: "18% increased Armour, Evasion and Energy Shield"}
	before := &price.ItemSummary{}
	after := &price.ItemSummary{Mods: []price.ItemMod{mod, mod}}
	if !slices.Equal(addedLines(before, after), []string{"2 × " + mod.Text}) {
		t.Fatal("did not group identical runes")
	}
	before.Mods = []price.ItemMod{mod}
	if !slices.Equal(addedLines(before, after), []string{mod.Text}) {
		t.Fatal("adding the same rune again hid the improvement")
	}
}

func TestProfitPresetResultsAndLeads(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.initializeFinder()
	s := &vm.desk.finder
	s.applied = profit.Default()
	f := profit.Default()
	f.MaxCraft = .45
	f.Class = "Body Armours"
	it := &parser.Item{Class: f.Class, Rarity: parser.RarityRare, BaseType: "Vile Robe", Name: "Sample", Advanced: true, Properties: map[string]float64{"Energy Shield": 633}}
	end := *it
	end.Properties = map[string]float64{"Energy Shield": 878}
	l := price.Listing{Item: price.CandidateSummary(it, price.Deps{}), Divine: 1}
	c := profit.Choice{Offer: profit.Offer{Item: it, Listing: l, Preset: 1, PreparationOnly: true}, Group: profit.Lead, Steps: []profit.Step{{Name: "Quality", Count: 20, Material: "Armourer's Scrap"}}, Projected: &end, Quote: profit.Quote{Known: true, Cost: .24, Low: 3, Conservative: 1.76, Investment: 1.24, ROI: 1.42}}
	r := profit.Report{At: time.Now(), League: "League", Offered: 12, Checked: 1, Presets: []profit.PresetResult{{Strategy: profit.Strategy{Name: "Other"}}, {Strategy: profit.Strategy{Name: "My robe", Filters: f}, Checked: 1, Leads: 1}}, Results: []profit.Choice{c}}
	vm.showOffers(r)
	if s.group != profit.Lead {
		t.Fatal(s.group)
	}
	rows := vm.profitCards()
	var preset, lead, details bool
	for _, row := range rows {
		preset = preset || row.label == "My robe"
		lead = lead || strings.Contains(row.label, "Potential gap")
		for _, b := range row.buttons {
			if b.label == "Scan details" {
				details = true
				b.action()
			}
			if b.label == "Simulate" {
				t.Fatal("merged affixes cannot enter simulator")
			}
		}
	}
	if !preset || !lead || !details || !s.diagnostics {
		t.Fatal(preset, lead, details, s.diagnostics)
	}
	if !slices.ContainsFunc(vm.profitCards(), func(row formRow) bool { return row.label == "Results by preset" }) {
		t.Fatal("missing breakdown")
	}
	left, _ := vm.opportunityRows(c)
	for _, row := range left {
		for _, b := range row.buttons {
			if b.label == "Simulate" || b.label == "Plan" {
				t.Fatal("incomplete preview")
			}
		}
	}
	var preview Check
	vm.openOffer = func(v Check) { preview = v }
	c.Offer.PreparationOnly = false
	vm.transferOffer(c, "Sandbox")
	if preview.Options.TargetBudget != .45 {
		t.Fatal("wrong preset budget", preview.Options.TargetBudget)
	}
}
