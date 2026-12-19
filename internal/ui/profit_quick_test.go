package ui

import (
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/profit"
)

func clickProfit(t *testing.T, vm *viewModel, label string) {
	t.Helper()
	left, right := vm.profitRows()
	for _, row := range append(left, right...) {
		for _, b := range row.buttons {
			if b.label == label {
				b.action()
				return
			}
		}
	}
	t.Fatalf("no %q button", label)
}

func TestQuickProfitBudget(t *testing.T) {
	dir := t.TempDir()
	load := func() *viewModel {
		v := newViewModel(nil, "League")
		v.redraw = func() {}
		v.sessions.store.Dir = dir
		v.setupWorkspace(Options{ProjectDir: dir})
		v.initializeFinder()
		return v
	}
	vm := load()
	s := &vm.desk.finder
	left, _ := vm.profitRows()
	var input formRow
	for _, row := range left {
		if row.edit != nil {
			if input.edit != nil {
				t.Fatal("more than one input")
			}
			input = row
		}
	}
	if input.value != "10" || input.submit == nil || s.quick.unit != price.UnitExalted {
		t.Fatal(input, s.quick)
	}
	for _, invalid := range []string{"", "0", "-1 ex", "NaN", "5 orbs"} {
		input.edit(invalid)
		vm.desk.problem = ""
		clickProfit(t, vm, "I want to make money")
		if vm.desk.problem == "" || vm.desk.job != "" || s.quick.scanned {
			t.Fatal("invalid budget started an unlimited scan", invalid)
		}
	}
	clickProfit(t, vm, "Manual search")
	s.target, s.minimum, s.buy, s.band = "unknown", "bad draft", "3 div", 2
	s.filters.Runes = false
	clickProfit(t, vm, "‹ Simple scan")
	input.edit("2")
	clickProfit(t, vm, "Chaos")
	f, err := s.quick.rules([]profit.Criteria{{Class: "Rings"}, {Class: "Bows"}})
	if err != nil || f.Budget != 2 || f.Units.Default != price.UnitChaos || f.Class != "Rings" || len(f.Others) != 1 || f.MinProfit != 0 || f.MinROI != 0 || f.MaxBuy != 0 || !f.Runes {
		t.Fatal(err, f)
	}
	input.edit("5 ex")
	budget, err := s.quick.amount()
	if err != nil || budget.Unit != price.UnitExalted || budget.Value != 5 || s.minimum != "bad draft" {
		t.Fatal(err, budget, s.minimum)
	}
	manual := profit.Default()
	manual.Budget, manual.Units.Budget = 9, price.UnitChaos
	vm.desk.prefs.ProfitRules = &manual
	vm.saveDisplay()
	if got, _ := load().desk.finder.quick.amount(); got.Value != 9 || got.Unit != price.UnitChaos {
		t.Fatal("lost existing limit", got)
	}
	vm.desk.prefs.ProfitBudget = budget
	vm.saveDisplay()
	if other := load(); other.desk.finder.quick.unit != price.UnitExalted || other.desk.finder.quick.budget != "5" || other.desk.finder.filters.Budget != 9 {
		t.Fatal("budgets were mixed")
	}
}

func TestQuickProfitRecommendation(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.initializeFinder()
	s := &vm.desk.finder
	rules, _ := s.quick.rules(nil)
	r := profit.Report{At: time.Now(), League: "League", Rates: price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}}
	for i, name := range []string{"First", "Second", "Third", "Fourth", "Fifth"} {
		r.Markets.Leads = append(r.Markets.Leads, profit.MarketLead{Buy: name, Sell: name, Cost: .05, Profit: .06 - float64(i)*.01, ROI: 1, Inputs: 5, Outputs: 5, PayExalted: 5, ReceiveChaos: 1})
	}
	draw := func() string {
		left, right := vm.profitRows()
		var all []string
		for _, row := range append(left, right...) {
			all = append(all, row.label, row.value)
			for _, b := range row.buttons {
				all = append(all, b.label)
			}
		}
		return strings.Join(all, " ")
	}
	s.preview, vm.desk.job = &r, "Scanning"
	if text := draw(); !strings.Contains(text, "Early estimate") || strings.Contains(text, "Compare 5") || strings.Contains(text, "Manual search") {
		t.Fatal(text)
	}
	vm.desk.job = ""
	vm.finishQuickScan(r, rules)
	if text := draw(); strings.Count(text, "+6 ex") != 2 || !strings.Contains(text, "First") || !strings.Contains(text, "Second") || !strings.Contains(text, "At most 5 ex total") {
		t.Fatal(text)
	}
	clickProfit(t, vm, "Next 2 ›")
	if text := draw(); !strings.Contains(text, "Fifth") || !strings.Contains(text, "Est. profit · #4 of 5") {
		t.Fatal(text)
	}
	clickProfit(t, vm, "‹ Previous")
	if s.quick.index != 0 || s.quick.other {
		t.Fatal(s.quick)
	}
	left, _ := vm.profitRows()
	redraws := 0
	vm.post = func(f func()) { redraws++; f() }
	for _, row := range left {
		if row.edit != nil {
			row.edit("8")
			row.edit("80")
			if text := draw(); !strings.Contains(text, "Budget or category changed") || !strings.Contains(text, "First") || redraws != 1 {
				t.Fatal(text, redraws)
			}
			row.edit("10 ex")
		}
	}
	s.report.Expires = time.Now().Add(-time.Second)
	if text := draw(); !strings.Contains(text, "Saved estimates") || !strings.Contains(text, "First") || redraws != 2 {
		t.Fatal(text, redraws)
	}
	r.Markets.Leads = nil
	vm.finishQuickScan(r, rules)
	if text := draw(); !strings.Contains(text, "No clear profit found") {
		t.Fatal(text)
	}
	r.Results = []profit.Choice{{Group: profit.Recommended, Offer: profit.Offer{Listing: price.Listing{
		Item: &price.ItemSummary{Class: "Stackable Currency", BaseType: "Lot"}, Stack: 4, Amount: 1, Currency: "chaos", Divine: .1,
	}}, Quote: profit.Quote{Known: true, Complete: true, Conservative: .02, Low: .12, Sellers: 4}}}
	vm.finishQuickScan(r, rules)
	if text := draw(); !strings.Contains(text, "Buy all 4 1 chaos · 10 ex") || !strings.Contains(text, "Best estimated profit · +2 ex") {
		t.Fatal(text)
	}
	clickProfit(t, vm, "Inspect")
	if s.selected != &s.report.Results[0] {
		t.Fatal("wrong listing")
	}
}

func TestProfitBuyActionFollowsSelection(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"XDG_CONFIG_HOME", "APPDATA"} {
		t.Setenv(key, dir)
	}
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.initializeFinder()
	s := &vm.desk.finder
	rules, _ := s.quick.rules(nil)
	r := profit.Report{League: "League", At: time.Now(), Rates: price.Rates{ExaltedPerDivine: 100}}
	r.Markets.Leads = []profit.MarketLead{{Buy: "Coin", Sell: "Coin", Profit: 1, Cost: .05}}
	for i, name := range []string{"Second", "First"} {
		l := price.Listing{Item: &price.ItemSummary{Class: "Helmets", Name: name, BaseType: "Tiara", Rarity: "Rare", ItemLevel: 80 + i}, Currency: "exalted", Amount: float64(2 + i), Divine: .02 + float64(i)/100, Seller: "private", ID: "item-" + name}
		r.Results = append(r.Results, profit.Choice{Offer: profit.Offer{Listing: l, Origin: "Trade", Seen: r.At}, Group: profit.Recommended, Quote: profit.Quote{Complete: true, Known: true, Conservative: .1 + float64(i)/100}})
	}
	vm.finishQuickScan(r, rules)
	left, _ := vm.profitRows()
	var tiles []benchTile
	for _, row := range left {
		tiles = append(tiles, row.tiles...)
	}
	if len(tiles) != 2 || !tiles[0].active || !strings.Contains(tiles[0].title, "First") || !strings.Contains(tiles[0].caption, "Buy 3 ex") || !strings.Contains(tiles[0].caption, "+11 ex") {
		t.Fatal(tiles)
	}
	var opened string
	vm.browse = func(u string) { opened = u }
	clickProfit(t, vm, "Open on trade · 3 ex ↗")
	if !strings.HasPrefix(opened, "https://www.pathofexile.com/trade2/search/poe2/League?q=") || strings.Contains(opened, "#") {
		t.Fatal(opened)
	}
	pressForm(t, vm.travelSettings(), "Prepare Chrome helper")
	tiles[1].press()
	opened = ""
	clickProfit(t, vm, "Travel to Hideout · 2 ex ↗")
	if !strings.Contains(opened, "#pricerth=") || strings.Contains(opened, "private") || strings.Contains(opened, "item-Second") {
		t.Fatal(opened)
	}
	now := time.Now()
	buy := vm.buyButton(s.report, r.Results[0].Offer.Listing, "")
	opened = ""
	s.quick.budget = "1"
	buy.action()
	s.quick.budget = "10"
	s.report.Expires = now.Add(-time.Second)
	buy.action()
	vm.finishQuickScan(r, rules)
	buy.action()
	if opened != "" {
		t.Fatal("expired, changed budget or old snapshot was actionable")
	}
	clickProfit(t, vm, "Other deals · 1")
	_, right := vm.profitRows()
	for _, row := range right {
		for _, b := range row.buttons {
			if strings.Contains(b.label, "Hideout") {
				t.Fatal("travel on an exchange estimate")
			}
		}
	}
	clickProfit(t, vm, "Items to buy · 2")
	clickProfit(t, vm, "Inspect")
	if s.selected != &s.report.Results[1] {
		t.Fatal("new scan did not select the best item")
	}
	pressForm(t, vm.travelSettings(), "Turn off one-click travel")
	if travelHelper().Ready() {
		t.Fatal("travel still enabled")
	}
}
