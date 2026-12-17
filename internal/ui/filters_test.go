package ui

import (
	"errors"
	"strings"
	"testing"

	"pricerth/internal/price"
)

func filterFixture() *viewModel {
	res := similarResult()
	res.Filters = []price.FilterRow{{ID: "res", Label: "+37% to Lightning Resistance"}, {ID: "local", Label: "96% increased Energy Shield", LockOnly: true}}
	vm := newViewModel(rareRing(), "League")
	vm.reprice = true
	vm.applyFinal(res)
	return vm
}

func TestFiltersDraftApplyReset(t *testing.T) {
	vm := filterFixture()
	vm.pinned = true
	vm.target.query = "energy"
	vm.target.path = []int{2}
	before := vm.res
	if !vm.togglePanel(panelFor(keyFilters)) || vm.Panel != panelFilters || !vm.holdTimer() {
		t.Fatal("filters unavailable")
	}
	s := &vm.filters
	s.adjust(0, 20)
	s.adjust(1, 1)
	s.toggle(1)
	if s.weight(0) != "3×" || s.weight(1) != "1×" || !s.required(1) || s.active() || !s.dirty() || !s.canApply() {
		t.Fatalf("draft %+v", s)
	}
	s.adjust(0, -20)
	if s.weight(0) != "0.5×" {
		t.Fatal("minimum weight")
	}
	vm.togglePanel(panelFilters)
	vm.togglePanel(panelFilters)
	if !s.dirty() || !s.changed(0) || !s.changed(1) {
		t.Fatal("draft lost")
	}
	id, picks, ok := vm.beginFilters()
	if !ok || !s.pending || s.canApply() || len(picks) != 2 || !picks[1].Required {
		t.Fatal("bad apply")
	}
	s.adjust(0, 1)
	s.toggle(1)
	if !s.required(1) || s.weight(0) != "0.5×" {
		t.Fatal("pending search was edited")
	}
	res := similarResult()
	res.Headline = div(20)
	if vm.finishFilters(id+1, res) || !vm.finishFilters(id, res) || vm.res != res || !s.active() || s.dirty() || !strings.Contains(s.summary(), "1 required") {
		t.Fatal("wrong search applied")
	}
	s.reset()
	if _, _, ok := vm.beginFilters(); ok || vm.res != before || s.active() || s.dirty() || vm.Panel != panelFilters {
		t.Fatal("reset failed to restore original price")
	}
	if !vm.pinned || vm.target.query != "energy" || len(vm.target.path) != 1 {
		t.Fatal("price reset lost planner or pin")
	}
	if !vm.togglePanel(panelFilters) || !vm.holdTimer() {
		t.Fatal("lost pin after panel switch")
	}
	vm.pinned = false
	if vm.holdTimer() {
		t.Fatal("timer stayed paused after unpin")
	}
}

func TestFiltersFailuresAndCancellation(t *testing.T) {
	vm := filterFixture()
	vm.togglePanel(panelFilters)
	s := &vm.filters
	original := vm.res
	s.toggle(0)
	for _, result := range []*price.Result{nil, {FilterError: "No such stat"}, {Sources: []price.SourceResult{{Source: price.SourceTrade, Err: errors.New("offline")}}}} {
		id, _, ok := vm.beginFilters()
		if !ok || !vm.finishFilters(id, result) || vm.res != original || s.problem == "" || !s.canApply() {
			t.Fatal("failed search must leave the price and support retry")
		}
	}
	if strings.Contains(s.problem, "offline") || !strings.Contains(s.problem, "try again") {
		t.Fatalf("unhelpful error: %s", s.problem)
	}
	id, _, _ := vm.beginFilters()
	limited := &price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade, Err: errors.New("rate limit")}}}
	if !vm.finishFilters(id, limited) || !strings.Contains(s.problem, "rate limit") || vm.res != original {
		t.Fatal("rate limit advice lost")
	}
	id, _, _ = vm.beginFilters()
	s.reset()
	vm.beginFilters()
	if vm.finishFilters(id, similarResult()) || s.pending || s.problem != "" || vm.res != original {
		t.Fatal("late result after reset")
	}
	s.toggle(1)
	id, _, _ = vm.beginFilters()
	none := &price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade}}}
	vm.finishFilters(id, none)
	if vm.res != none || vm.state() != stateNoPrice || !s.active() || vm.Panel != panelFilters || !strings.Contains(vm.answer().Title, "filters") || vm.hasListings() {
		t.Fatal("no matches retained the old price or listings")
	}
}

func TestFiltersWithoutReprice(t *testing.T) {
	if vm := final(filterFixture().res); vm.panelAvailable(panelFilters) {
		t.Fatal("filters shown without a repricing callback")
	}
	if vm := filterFixture(); vm.holdTimer() {
		t.Fatal("default price popup should still dismiss")
	}
}
