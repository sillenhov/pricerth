package ui

import (
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/profit"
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

func TestProfitSocketComparison(t *testing.T) {
	base := &price.ItemSummary{Class: "Body Armours", Rarity: "Rare", SlotsKnown: true, OpenSuffixes: 1, Sockets: 2, SocketContentsKnown: true, OccupiedSockets: 1}
	c := profit.Choice{
		Offer:     profit.Offer{Listing: price.Listing{Item: base}, PreparationOnly: true},
		Steps:     []profit.Step{{Material: "Greater Iron Rune", Count: 1}},
		Projected: &parser.Item{Class: base.Class, Rarity: parser.RarityRare, RuneSockets: 2},
	}
	rows := map[string]totalLine{}
	for _, row := range totalLines(base, c.ProjectedSummary(), false, "Before", "After") {
		rows[row.id] = row
	}
	if r := rows["Empty sockets"]; r.cells != [4]string{"Empty sockets", "1", "0", "-1"} || r.tint != "" {
		t.Fatal(r)
	}
	if rows["Open prefixes"].cells[2] != "0" || rows["Open suffixes"].cells[2] != "1" || base.OccupiedSockets != 1 {
		t.Fatal(rows)
	}
	base.SocketContentsKnown = false
	if c.ProjectedSummary().SocketContentsKnown {
		t.Fatal("inferred unknown contents")
	}
	c.Offer.PreparationOnly = false
	c.Steps = append(c.Steps, profit.Step{Material: "Exalted Orb"})
	if c.ProjectedSummary().SlotsKnown {
		t.Fatal("retained starting slots across an affix change")
	}
}
