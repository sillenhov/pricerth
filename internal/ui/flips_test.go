package ui

import (
	"context"
	"fmt"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func TestFlipCoverageAndRisk(t *testing.T) {
	f := flip{item: candidate{cost: 2}, cost: 1, value: 8, unchanged: 5, chance: .8, coverage: .8}
	if !f.viable() || f.margin != 5 {
		t.Fatal(f)
	}
	f.unchanged = 7
	if f.viable() {
		t.Fatal("better to sell unchanged")
	}
	f.unchanged = 0
	f.coverage = .799
	if f.viable() {
		t.Fatal("unknown outcomes")
	}
	f.coverage = 1
	f.chance = .49
	if f.viable() {
		t.Fatal("too speculative")
	}
	a := craft.CraftAction{Cost: 1, Known: true, Offers: 1, Evidence: "Verified", Outcomes: []htc.Outcome{{P: 1, Added: &htc.Roll{}, Removed: -1}}}
	if !addition(a) {
		t.Fatal(a)
	}
	a.Evidence = "Estimated"
	if addition(a) {
		t.Fatal("estimated odds")
	}
	a.Evidence = "Verified"
	a.Outcomes[0].Removed = 0
	if addition(a) {
		t.Fatal("can destroy an affix")
	}
}

func TestFlipOnDemandWithRealTiaraActions(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.page = "Opportunities"
	wait := jobQueue(vm)
	ctx := context.Background()
	planner := vm.plannerForItem()
	vm.summarize = func(it *parser.Item) *price.ItemSummary {
		s := price.CandidateSummary(it, price.Deps{})
		for i := range s.Mods {
			s.Mods[i].StatID = "explicit." + s.Mods[i].Text
		}
		return s
	}
	original := vm.summarize(vm.item)
	actions, err := planner.Actions(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var finished *price.ItemSummary
	for _, a := range actions {
		if !addition(a) || len(a.Outcomes) != 1 {
			continue
		}
		it, err := planner.Preview(a, 0)
		if err != nil {
			continue
		}
		finished = price.ProjectAddition(vm.item, it, original, vm.summarize)
		if finished != nil {
			break
		}
	}
	if finished == nil {
		t.Fatalf("no deterministic addition on %d actions", len(actions))
	}
	for i := range 5 {
		item := *finished
		item.Props = []price.ItemProp{{Name: "Energy Shield", Value: 257}}
		vm.res.Compared = append(vm.res.Compared, price.Listing{Seller: fmt.Sprint(i), Item: &item, Divine: 8})
	}
	vm.item.Properties = map[string]float64{"Energy Shield": 214}
	vm.desk.library.manual = []candidate{{name: "Tiara", item: vm.item, cost: 2}}
	l, _ := vm.deskRows()
	if vm.desk.deals.flips != nil {
		t.Fatal("automatic scan")
	}
	vm.desk.deals.budget = "3"
	pressForm(t, l, "Find profitable crafts")
	wait(t)
	scan := vm.desk.deals.flips
	if len(scan.picks) != 1 || scan.picks[0].margin < 4.9 || scan.picks[0].cost != 1 || scan.picks[0].near != 5 {
		t.Fatalf("%+v finished=%+v", scan, finished)
	}
	vm.desk.deals.budget = "2.99"
	vm.scanFlips()
	wait(t)
	if len(vm.desk.deals.flips.picks) != 0 {
		t.Fatal("purchase and cost exceed budget")
	}
	vm.invalidateCandidates()
	if vm.desk.deals.flips != nil {
		t.Fatal("kept stale offers")
	}
}

func TestDeterministicSetupAndAffordableSecondStep(t *testing.T) {
	vm := simulationFixture(t)
	ctx := context.Background()
	summarize := func(it *parser.Item) *price.ItemSummary { return price.CandidateSummary(it, price.Deps{}) }
	p := vm.plannerForItem()
	original := price.Listing{Item: summarize(vm.item)}
	c := candidate{item: vm.item, cost: 2}
	keep := []string{"prefix|#% increased Energy Shield"}
	for _, budget := range []float64{3.99, 4} {
		s := flipScan{source: vm.res, budget: budget}
		routes, err := s.evaluate(ctx, p, c, original, summarize, keep, 0)
		if err != nil {
			t.Fatal(err)
		}
		if (budget == 4) != (s.chains > 0) {
			t.Fatalf("budget %g, checked %d, chains %d", budget, s.actions, s.chains)
		}
		for _, f := range routes {
			if f.first != "" && (f.cost != 2 || f.setupCost != 1 || f.coverage != 0 || f.viable()) {
				t.Fatal(f)
			}
		}
	}
}
