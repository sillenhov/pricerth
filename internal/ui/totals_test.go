package ui

import (
	"pricerth/internal/price"
	"testing"
)

func TestSummaryChanges(t *testing.T) {
	a := &price.ItemSummary{Class: "Body Armours", Sockets: 2, Props: []price.ItemProp{{Name: "Energy Shield", Value: 451}}, SlotsKnown: true}
	b := &price.ItemSummary{Class: a.Class, Sockets: 1, Props: []price.ItemProp{{Name: "Energy Shield", Value: 447}}, Mods: []price.ItemMod{{Text: "+85 to maximum Life"}}}
	got := map[string][4]string{}
	for _, r := range totalLines(a, b, false, "Yours", "Theirs") {
		got[r.id] = r.cells
	}
	if got["Energy Shield"][3] != "-4" || got["Life"][3] != "+85" || got["Sockets"][2] != "1/2" || got["Open prefixes"][3] != "?" {
		t.Fatalf("%v", got)
	}
}
