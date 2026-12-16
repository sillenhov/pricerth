package ui

import (
	"errors"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// A2: an unidentified item without a price says why; the title stays.
func TestUnidentifiedNoPrice(t *testing.T) {
	unid := func() *parser.Item {
		it := rareRing()
		it.Unidentified = true
		return it
	}
	vm := newViewModel(unid(), "")
	vm.applyFinal(&price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade}}, Rates: testRates})
	a := vm.answer()
	if a.Kind != answerMessage || a.Title != "No price found" || a.Sentence != "This item is unidentified. Identify it and check again." {
		t.Errorf("no price: %+v", a)
	}
	// A failure says what failed: identifying would not help now.
	vm = newViewModel(unid(), "")
	vm.applyFinal(&price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade, Err: errors.New("trade search: HTTP 502")}}, Rates: testRates})
	if a := vm.answer(); a.Sentence != textNoAnswer {
		t.Errorf("trade failed: %q", a.Sentence)
	}
	// Priced, it is shown as any other.
	vm = newViewModel(unid(), "")
	res := similarResult()
	res.Rates = testRates
	vm.applyFinal(res)
	if a := vm.answer(); a.Kind != answerPrice || a.Numeral != "7" || a.Trust.Reason != "12 close matches" {
		t.Errorf("priced: %+v", a)
	}
}

func questItem() *parser.Item {
	return &parser.Item{Class: "Quest Items", Rarity: parser.Rarity("Quest"), BaseType: "Kabala Clan Relic"}
}

// A3: a quest item cannot be traded, whatever the price check says; no
// Trade site (the O key does nothing), Details stays.
func TestQuestItem(t *testing.T) {
	priced := similarResult()
	priced.Rates = testRates
	tests := []struct {
		name  string
		apply func(vm *viewModel)
	}{
		{"waiting", func(vm *viewModel) {}},
		{"no price", func(vm *viewModel) {
			vm.applyFinal(&price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade}}, Rates: testRates,
				TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/abc"})
		}},
		{"a price after all", func(vm *viewModel) { vm.applyFinal(priced) }},
	}
	for _, tt := range tests {
		vm := newViewModel(questItem(), "")
		tt.apply(vm)
		a := vm.answer()
		if a.Kind != answerMessage || a.Title != "Cannot be traded" || a.Sentence != "Quest items cannot be traded." ||
			a.Hint != "" || a.Cautions != nil {
			t.Errorf("%s: %+v", tt.name, a)
		}
		acts := vm.actions()
		if len(acts) != 1 || acts[0].Label != "Details" || acts[0].Key != "I" {
			t.Errorf("%s: actions %+v", tt.name, acts)
		}
		if u := vm.tradeURL(); u != "" {
			t.Errorf("%s: trade URL %q", tt.name, u)
		}
		if !vm.togglePanel(panelDetails) || vm.togglePanel(panelListings) {
			t.Errorf("%s: Details must open, Listings not", tt.name)
		}
	}
}
