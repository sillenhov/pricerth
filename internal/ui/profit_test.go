package ui

import (
	"os"
	"path/filepath"
	"pricerth/internal/parser"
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
		if len(left) < 6 || len(right) == 0 {
			t.Fatal("missing search")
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
