package ui

import (
	"pricerth/internal/price"
	"testing"
)

func TestSearchBramblePreviewRetainsEvidence(t *testing.T) {
	vm := filterFixture()
	vm.redraw = func() {}
	vm.toggleWorkspace()
	vm.goPanel("Filters")
	s := &vm.filters
	original := vm.res
	original.Headline = div(10)
	original.Confidence = price.ConfidenceLow
	a, b := cl(8, price.StandingSame), cl(22, price.StandingSame)
	a.Seller, b.Seller = "one", "two"
	a.Cmp, b.Cmp = &price.Comparison{}, &price.Comparison{}
	original.Compared = []price.Listing{a, b}
	custom := *original
	custom.Headline = div(11)
	custom.Compared = []price.Listing{b}
	searches := 0
	vm.requestFilters = func(reset bool) {
		if reset {
			s.reset()
		}
		id, _, need := vm.beginFilters()
		if need {
			searches++
			vm.finishFilters(id, &custom)
		}
	}
	s.toggle(0)
	press := func(label string) { t.Helper(); _, rows := vm.deskRows(); pressForm(t, rows, label) }
	press("Preview search")
	left, rows := vm.filterRows()
	rows = append(rows, left...)
	if vm.res != original || s.active() || s.preview != &custom || !rowHas(rows, "Change from original", "+10.0%") || !rowHas(rows, "Close matches", "1") || !rowHas(rows, "Close matches", "2") {
		t.Fatal("preview was lost or applied prematurely", rows)
	}
	if !rowHas(rows, "Similar strength", "8 div") || !rowHas(rows, "Similar strength", "22 div") {
		t.Fatal("individual asking prices missing", rows)
	}
	press("Use this result")
	if vm.res != &custom || !s.active() || vm.res.Confidence != price.ConfidenceLow {
		t.Fatal("wrong result")
	}
	press("Restore original · offline")
	if vm.res != original || searches != 1 || s.active() {
		t.Fatal("restore repeated a search")
	}
}
func TestSearchPreviewFailureLeavesActiveQuote(t *testing.T) {
	vm := filterFixture()
	s := &vm.filters
	s.toggle(0)
	s.trial = true
	id, _, _ := vm.beginFilters()
	vm.finishFilters(id, nil)
	if s.problem == "" || s.preview != nil || vm.res != s.original || s.trial {
		t.Fatal("lost original")
	}
	s.trial = true
	id, _, _ = vm.beginFilters()
	vm.finishFilters(id, similarResult())
	s.adjust(0, 1)
	if s.preview != nil {
		t.Fatal("stale draft")
	}
}
