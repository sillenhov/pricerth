package ui

import (
	"pricerth/internal/parser"
	"testing"
)

func TestOpportunityNoAutomaticLookup(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Opportunities"
	wait := jobQueue(vm)
	p := vm.characterView()
	p.profile.Goals["Life"] = 80
	vm.desk.library.manual = []candidate{{name: "Ring", item: &parser.Item{Class: "Rings", Mods: []parser.Mod{{Text: "+80 to maximum Life"}}}, cost: 1}}
	l, _ := vm.deskRows()
	if vm.desk.deals.report != nil {
		t.Fatal("passive analysis")
	}
	pressForm(t, l, "Analyze these offers")
	wait(t)
	r := vm.desk.deals.report
	if len(r.upgrades) != 1 || len(r.picks) != 0 || r.upgrades[0].Cost != 1 {
		t.Fatal(r)
	}
	vm.invalidateCandidates()
	if vm.desk.deals.report != nil {
		t.Fatal("stale comparison")
	}
}
