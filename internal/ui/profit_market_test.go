package ui

import (
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/profit"
)

func TestProfitMarketViews(t *testing.T) {
	vm := newViewModel(nil, "League")
	vm.redraw = func() {}
	vm.initializeFinder()
	s := &vm.desk.finder
	s.quick.manual = true
	s.applied = profit.Default()
	s.applied.Units.Default = price.UnitExalted
	s.filters = s.applied
	report := profit.Report{
		At: time.Now(), League: "League", Rates: price.Rates{ExaltedPerDivine: 200, ChaosPerDivine: 20},
		Presets: []profit.PresetResult{{Strategy: profit.Strategy{Name: "Gear"}}},
		Markets: profit.MarketReview{End: time.Now().Truncate(time.Hour), Checked: 11, Leads: []profit.MarketLead{
			{Buy: "Rune", Sell: "Rune", Inputs: 1, Outputs: 1, PayExalted: 3, ReceiveChaos: 1, Profit: .03, ROI: 2, InputVolume: 123, OutputVolume: 34},
			{Buy: "Lesser", Sell: "Regular", Inputs: 9, Outputs: 3, PayExalted: 15, ReceiveChaos: 4, Profit: .105, ROI: 1.4},
		}},
	}
	vm.showOffers(report)
	render := func(rows []formRow) string {
		var all []string
		for _, r := range rows {
			all = append(all, r.label, r.value)
			for _, b := range r.buttons {
				all = append(all, b.label)
			}
		}
		return strings.Join(all, " ")
	}
	click := func(label string) {
		t.Helper()
		for _, r := range vm.profitCards() {
			for _, b := range r.buttons {
				if b.label == label {
					b.action()
					return
				}
			}
		}
		t.Fatalf("no %q button", label)
	}
	text := render(vm.profitCards())
	for _, want := range []string{"Market leads · 2", "Whole-lot", "Buy 9", "At most 15 ex", "Reforging Bench", "Sell 3 × Regular", "At least 4 chaos", "+21 ex", "123 for exalts", "may never fill"} {
		if !strings.Contains(text, want) {
			t.Fatal(want, text)
		}
	}
	if strings.Index(text, "Lesser") > strings.Index(text, "Rune") {
		t.Fatal(text)
	}
	click("ROI")
	text = render(vm.profitCards())
	if strings.Index(text, "Rune") > strings.Index(text, "Lesser") || report.Markets.Leads[0].Buy != "Rune" {
		t.Fatal(text)
	}
	click("‹ Listings · 0")
	click("Market leads · 2")
	if !s.showMarket {
		t.Fatal("could not reopen market leads")
	}
	s.report.At = time.Now().Add(-price.ResultTTL)
	if text := render(vm.profitCards()); strings.Contains(text, "Buy 9") || !strings.Contains(text, "expired") {
		t.Fatal(text)
	}
	s.preview = &report
	vm.desk.job = "Scanning"
	_, rows := vm.profitRows()
	if text := render(rows); !strings.Contains(text, "+21 ex") {
		t.Fatal(text)
	}
	for _, row := range rows {
		if len(row.buttons) != 0 {
			t.Fatal("preview exposed an action")
		}
	}
	vm.desk.job = ""
	report.Results = []profit.Choice{{Group: profit.Recommended}}
	vm.showOffers(report)
	if s.showMarket || s.preview != nil {
		t.Fatal("must prioritize real recommendations")
	}
	report.Results = nil
	report.Markets.Leads = []profit.MarketLead{{Sell: "The Taming", Rings: &profit.RingPrices{Source: "poe.ninja index", Prices: [4]float64{.6, .1, .1, 2}}, Profit: 1, ROI: 1.25}}
	vm.showOffers(report)
	text = render(vm.profitCards())
	for _, want := range []string{"Azmerian Ranges", "poe.ninja index", "Berek's Grip", "Taming ↗", "Total to buy", "+200 ex"} {
		if !strings.Contains(text, want) {
			t.Fatal(want, text)
		}
	}
	report.Markets.Leads = []profit.MarketLead{
		{Forge: &profit.ForgePrices{ForgeRecipe: profit.ForgeRecipe{Name: "Splinterheart", Class: "Bows", Base: "Recurve Bow", Upgrade: "Runeforged Recurve Bow", Verisium: 205}, Start: .01, Ore: .035, Crest: .005}, Cost: .05, Profit: .075, Proceeds: .125, ROI: 1.5},
		{Buy: "Greater Jeweller's Orb", Sell: "Regal Orb", Inputs: 3, Outputs: 50, PayExalted: 13, ReceiveExalted: 46, MiddleVolume: 276, Profit: .142, ROI: 2.184},
	}
	vm.showOffers(report)
	text = render(vm.profitCards())
	for _, want := range []string{"50% for Runeforging", "Buy Recurve Bow 2 ex", "205 Verisium 7 ex", "Medved's Crest of the Circle 1 ex", "Total cost 10 ex", "Runeforged Recurve Bow 25 ex", "Check base ↗", "Check upgrade ↗", "At most 13 ex", "Trade all 3 for 50 × Regal Orb", "Sell all 50 At least 46 ex", "276 Greater Jeweller's Orbs", "three gold fees"} {
		if !strings.Contains(text, want) {
			t.Fatal(want, text)
		}
	}
	if strings.Contains(text, "Reforging Bench") || strings.Contains(text, "0 chaos") || strings.Index(text, "Potential gain") > strings.Index(text, "At most 13 ex") {
		t.Fatal(text)
	}
	s.applied.Units.Default = price.UnitChaos
	text = render(vm.profitCards())
	if !strings.Contains(text, "Verisium 7 ex") || !strings.Contains(text, "Total cost 10 ex · 1 chaos") || !strings.Contains(text, "25 ex · 2.5 chaos") {
		t.Fatal(text)
	}
}
