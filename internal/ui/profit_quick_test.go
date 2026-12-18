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
	s.quick.scanned = true
	s.applied, _ = s.quick.rules(nil)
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
	vm.showOffers(r)
	if text := draw(); strings.Count(text, "+6 ex") != 1 || !strings.Contains(text, "First") || strings.Contains(text, "Second") || !strings.Contains(text, "At most 5 ex total") {
		t.Fatal(text)
	}
	clickProfit(t, vm, "Compare 5 deals")
	clickProfit(t, vm, "More deals ›")
	if text := draw(); !strings.Contains(text, "Fifth") || !strings.Contains(text, "Deal 5 of 5") {
		t.Fatal(text)
	}
	clickProfit(t, vm, "‹ Previous")
	clickProfit(t, vm, "Back to best deal")
	if s.quick.index != 0 || s.quick.compare {
		t.Fatal(s.quick)
	}
	left, _ := vm.profitRows()
	redraws := 0
	vm.post = func(f func()) { redraws++; f() }
	for _, row := range left {
		if row.edit != nil {
			row.edit("8")
			row.edit("80")
			if text := draw(); !strings.Contains(text, "Budget changed") || strings.Contains(text, "First") || redraws != 1 {
				t.Fatal(text, redraws)
			}
			row.edit("10 ex")
		}
	}
	s.report.Expires = time.Now().Add(-time.Second)
	if text := draw(); !strings.Contains(text, "Prices expired") || strings.Contains(text, "First") || redraws != 2 {
		t.Fatal(text, redraws)
	}
	r.Markets.Leads = nil
	vm.showOffers(r)
	if text := draw(); !strings.Contains(text, "No clear profit found") {
		t.Fatal(text)
	}
	r.Results = []profit.Choice{{Group: profit.Recommended, Offer: profit.Offer{Listing: price.Listing{
		Item: &price.ItemSummary{Class: "Stackable Currency", BaseType: "Lot"}, Stack: 4, Amount: 1, Currency: "chaos", Divine: .1,
	}}, Quote: profit.Quote{Known: true, Complete: true, Conservative: .02, Low: .12, Sellers: 4}}}
	vm.showOffers(r)
	if text := draw(); !strings.Contains(text, "Buy all 4 1 chaos · 10 ex") || !strings.Contains(text, "Best estimated profit · +2 ex") {
		t.Fatal(text)
	}
	clickProfit(t, vm, "Inspect")
	if s.selected != &s.report.Results[0] {
		t.Fatal("wrong listing")
	}
}
