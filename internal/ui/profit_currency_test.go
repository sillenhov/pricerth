package ui

import (
	"math"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"pricerth/internal/practice"
	"pricerth/internal/price"
	"pricerth/internal/profit"
)

func TestCostCurrencies(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	rates := price.Rates{ExaltedPerDivine: 200, ChaosPerDivine: 20}
	vm.res = &price.Result{League: "League", Rates: rates, EstimatedAt: time.Now()}
	for raw, expected := range map[string]float64{
		"1.2": 1.2, "0.5div": .5, " 1.5 DIVINES ": 1.5, "5 ex": .025, "10exalts": .05, "20 Exalted Orbs": .1, "10c": .5, "2 Chaos": .1, "2 chaos orbs": .1,
	} {
		got, err := vm.readCost(raw)
		if got != expected || err != nil {
			t.Errorf("%s = %v, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"", "NaN", "Inf ex", "-1 ex", "5 ex 2c", "2 orbs", "8dollars", "ex", "1e500"} {
		if _, err := vm.readCost(raw); err == nil {
			t.Error("accepted", raw)
		}
	}
	if _, err := vm.leagueCost("4 ex", "Another"); err == nil {
		t.Error("wrong league")
	}
	vm.desk.sim.budgetInput = "20 ex"
	vm.applyPracticeBudget()
	if vm.desk.sim.limit == nil || *vm.desk.sim.limit != .1 {
		t.Error("practice budget", vm.desk.problem)
	}
	key, err := vm.readTrials(&trialView{seed: "1", copies: 2, budget: "20 ex", base: "1 chaos", replacement: "0.1 div", recovery: "2ex"})
	if err != nil || key.costs.Initial != .05 || key.costs.Budget != .1 || key.costs.Replacement != .1 || key.costs.Salvage != .01 {
		t.Error(key, err)
	}
	vm.res.StaleRates = true
	if _, err := vm.readCost("1 chaos"); err == nil {
		t.Error("used stale rates")
	}
	vm.desk.finder.report = &profit.Report{League: "League", Rates: rates, At: time.Now()}
	if v, err := vm.readCost("1 chaos"); err != nil || v != .05 {
		t.Error(v, err)
	}
	vm.desk.finder.report.Expires = time.Now().Add(-time.Second)
	if _, err := vm.readCost("1 chaos"); err == nil {
		t.Error("used expired scan")
	}
	if v, err := vm.readCost("1 div"); err != nil || v != 1 {
		t.Error("divine needs no rate")
	}
}

func TestProfitBudgetControls(t *testing.T) {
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
	click := func(label string) {
		t.Helper()
		rows, _ := vm.profitRows()
		for _, row := range rows {
			for _, b := range row.buttons {
				if b.label == label {
					b.action()
					return
				}
			}
		}
		t.Fatal("missing", label)
	}
	click("Manual search")
	s.budget = "50"
	click("Exalted")
	if s.targetText() != "1 ex · 25%" {
		t.Fatal(s.targetText())
	}
	click("High return")
	if s.order != "ROI" || s.targetText() != "No flat minimum · 100%" {
		t.Fatal(s.order, s.targetText())
	}
	var link string
	vm.browse = func(v string) { link, _ = url.QueryUnescape(v) }
	vm.openProfitSearch()
	if !strings.Contains(link, `"option":"exalted"`) || !strings.Contains(link, `"max":50`) {
		t.Fatal(link)
	}
	s.craft, s.buy = "2 chaos", "30ex"
	s.loadIdea(profit.Ideas()[0])
	f, err := s.selectRules()
	if err != nil || f.Units.Default != price.UnitExalted || f.Units.MaxCraft != price.UnitChaos || f.Units.MaxBuy != price.UnitExalted || f.Budget != 50 || f.MinProfit != 0 || f.MinROI != 1 {
		t.Fatal(f, err)
	}
	vm.saveStrategy()
	other := load()
	saved := other.desk.prefs.Strategies
	if len(saved) != 1 {
		t.Fatal(vm.desk.problem, saved)
	}
	peer := &other.desk.finder
	peer.loadStrategy(saved[0], true)
	reopened, err := peer.resolve()
	if err != nil || !reflect.DeepEqual(f, reopened) || peer.craft != "2 chaos" || peer.buy != "30 ex" || peer.order != "ROI" {
		t.Fatal(err, reopened, peer.craft, peer.buy, peer.order)
	}
	s.budget = "100"
	vm.leaveStrategy()
	if s.budget != "50" || s.filters.Units.Default != price.UnitExalted || s.order != "ROI" {
		t.Fatal("lost original search", s.budget, s.order)
	}
	click("Standard")
	click("Chaos")
	s.minimum = "5 ex"
	if s.targetText() != "5 ex · 25%" || s.order != "Profit" {
		t.Fatal(s.targetText(), s.order)
	}
	for _, raw := range []string{"0", "-3c", "???", "0 ex", "1 dollar"} {
		s.budget = raw
		if _, e := s.resolve(); e == nil {
			t.Error("invalid purchase limit", raw)
		}
	}
}

func TestProfitCurrencyReport(t *testing.T) {
	vm := newViewModel(nil, "Test")
	vm.redraw = func() {}
	vm.initializeFinder()
	s := &vm.desk.finder
	s.filters.Units.Default = price.UnitExalted
	s.budget, s.craft, s.minimum = "30", "2 chaos", "1 ex"
	f, err := s.resolve()
	if err != nil {
		t.Fatal(err)
	}
	s.applied = f
	now := time.Now()
	rates := price.Rates{ExaltedPerDivine: 200, ChaosPerDivine: 20}
	it, err := practice.Tiara()
	if err != nil {
		t.Fatal(err)
	}
	s.input, s.ask = it.Raw, "0.5 chaos"
	vm.importOffer(false)
	if len(s.imports) != 1 || s.imports[0].Listing.Amount != .5 || s.imports[0].Listing.Currency != "chaos" {
		t.Fatal("bad imported currency", vm.desk.problem)
	}
	l := price.Listing{Item: price.CandidateSummary(it, price.Deps{}), Divine: .025}
	c := profit.Choice{Group: profit.Recommended, Offer: profit.Offer{Listing: l, Item: it}, Steps: []profit.Step{{Material: "Example", Count: 1, Cost: .02, Known: true}}, Quote: profit.Quote{Complete: true, Known: true, Cost: .02, MaxCost: .02, Low: .1, Coverage: 1, Conservative: .055, ROI: 11.0 / 9, MaxBuy: .03}}
	vm.showOffers(profit.Report{At: now, Rates: rates, League: "Test", Results: []profit.Choice{c}, Checked: 1})
	rows := vm.profitCards()
	if !rowHas(rows, "Net profit · return", "+11 ex · +122.2%") || !rowHas(rows, "Ask · buy at most", "5 ex · 6 ex") {
		t.Fatal("cards should use ex")
	}
	left, _ := vm.opportunityRows(c)
	if !rowHas(left, "Total materials", "4 ex") || !rowHas(left, "Maximum investment", "9 ex") {
		t.Fatal("inspection should use ex")
	}
	s.filters.Units.Default = price.UnitChaos
	if s.money().gain(.055) != "+11 ex" {
		t.Error("changing next search rewrote existing results")
	}
	preset := s.forEditing(profit.FromChoice(c, s.appliedLimits()))
	if preset.Filters.Budget != 30 || preset.Filters.Units.Default != price.UnitExalted || preset.Filters.MaxCraft != 2 || preset.Filters.Units.MaxCraft != price.UnitChaos {
		t.Error("lost original units", preset.Filters)
	}
	var preview Check
	vm.openOffer = func(v Check) { preview = v }
	vm.transferOffer(c, "Sandbox")
	if math.Abs(preview.Options.TargetBudget-.1) > 1e-8 {
		t.Fatal("incorrect simulator limit", preview.Options.TargetBudget)
	}
	for _, m := range []profitMoney{{price.UnitChaos, 18.35}, {price.UnitExalted, 264}} {
		for _, v := range []float64{.000134599, .01, .199999, .2, 1.03, 1.99999, 15, 104.9} {
			raw := strings.Split(m.ceiling(v), " ")[0]
			n, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", ""), 64)
			if err != nil || n/m.rate > v || n/m.rate < .999*v {
				t.Error(m, v, raw, err)
			}
		}
	}
}
