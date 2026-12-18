package ui

import (
	"errors"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// actionKeys is the key-caps and labels of the actions row, "L Listings 12|I Details".
func actionKeys(acts []actionView) string {
	s := ""
	for i, a := range acts {
		if i > 0 {
			s += "|"
		}
		s += a.Key + " " + a.Label
		if a.Open {
			s += " (open)"
		}
		if a.Right {
			s += " >"
		}
	}
	return s
}

func TestActions(t *testing.T) {
	waiting := newViewModel(rareRing(), "")
	if got := actionKeys(waiting.actions()); got != "I Details >" {
		t.Errorf("waiting: %q", got)
	}

	vm := final(similarResult())
	if got := actionKeys(vm.actions()); got != "L Listings 12|O Trade site|I Details >" {
		t.Errorf("final: %q", got)
	}
	// The Crafts action appears only when crafts can be offered.
	vm.crafts = true
	if got := actionKeys(vm.actions()); got != "L Listings 12|S Crafts|O Trade site|I Details >" {
		t.Errorf("with crafts: %q", got)
	}
	vm.crafts = false

	// Bulk exchange offers.
	cur := newViewModel(&parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb"}, "")
	cur.applyFinal(&price.Result{Headline: ex(412), HeadlineSource: price.SourceExchange, Basis: price.BasisMarket, Rates: testRates,
		Sources: []price.SourceResult{{Source: price.SourceExchange, Estimate: ex(412),
			URL:     "https://www.pathofexile.com/trade2/exchange/poe2/X/abc",
			Entries: []price.Listing{{Amount: 410, Currency: "exalted", Stock: 20}, {Amount: 412, Currency: "exalted", Stock: 5}}}}})
	if got := actionKeys(cur.actions()); got != "L Offers 2|O Trade site|I Details >" {
		t.Errorf("bulk: %q", got)
	}

	// No price: Trade site and Details only.
	np := final(&price.Result{TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/abc",
		Sources: []price.SourceResult{{Source: price.SourceTrade, Entries: []price.Listing{cl(1, "")}}}})
	if got := actionKeys(np.actions()); got != "O Trade site|I Details >" {
		t.Errorf("no price: %q", got)
	}
	np = final(&price.Result{})
	if got := actionKeys(np.actions()); got != "I Details >" {
		t.Errorf("no price, no URL: %q", got)
	}
}

// The listing count is the listings in the panel that are not left out.
func TestListingsActionCount(t *testing.T) {
	res := similarResult()
	dup := cl(0.5, price.StandingWorse)
	dup.Status = price.ListingDuplicate
	res.Compared = append([]price.Listing{dup}, res.Compared...)
	if got := actionKeys(final(res).actions()); got != "L Listings 12|O Trade site|I Details >" {
		t.Errorf("%q", got)
	}
}

func TestTogglePanel(t *testing.T) {
	vm := final(similarResult())
	if !vm.togglePanel(panelListings) || vm.Panel != panelListings {
		t.Fatal("open listings")
	}
	if got := actionKeys(vm.actions()); got != "L Listings 12 (open)|O Trade site|I Details >" {
		t.Errorf("open: %q", got)
	}
	// One panel at a time: Details replaces Listings.
	if !vm.togglePanel(panelDetails) || vm.Panel != panelDetails {
		t.Fatal("switch to details")
	}
	if !vm.togglePanel(panelDetails) || vm.Panel != panelNone {
		t.Fatal("close details")
	}
	// Crafts cannot open while it is not offered.
	if vm.togglePanel(panelCrafts) || vm.Panel != panelNone {
		t.Error("crafts opened without a crafts callback")
	}
	// Listings cannot open without listings.
	waiting := newViewModel(rareRing(), "")
	if waiting.togglePanel(panelListings) {
		t.Error("listings without listings")
	}
	if !waiting.togglePanel(panelDetails) {
		t.Error("details are always available")
	}
	// No item copied: nothing opens.
	if errorViewModel(errors.New("could not read item data: empty clipboard"), "").togglePanel(panelDetails) {
		t.Error("details on the no-item overlay")
	}
	// A failed check: Details only (the cause is there).
	failed := errorViewModel(errors.New("boom"), "")
	if !failed.togglePanel(panelDetails) || failed.togglePanel(panelListings) {
		t.Error("a failed check opens Details and nothing else")
	}
}

// partialRing is the partial state: the trade search has a first price from
// listings in exalted (their divine values imply the rate), a link, and is
// still running.
func partialRing() *viewModel {
	vm := newViewModel(rareRing(), "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: ex(980),
		Listings: 3, Confidence: price.ConfidenceMedium, URL: "https://www.pathofexile.com/trade2/search/poe2/X/pending",
		Entries: []price.Listing{
			{Amount: 979, Currency: "exalted", Divine: 5, Status: price.ListingUsed, Indexed: testNow.Add(-time.Hour)},
			{Amount: 1175, Currency: "exalted", Divine: 6, Status: price.ListingUsed, Indexed: testNow.Add(-time.Hour)},
			{Amount: 154, Currency: "chaos", Divine: 5, Status: price.ListingUsed, Indexed: testNow.Add(-time.Hour)},
		}}})
	return vm
}

// Spec §8, partial: actions as available; E, C and D act at once and rows use
// the display unit.
func TestActionsPartial(t *testing.T) {
	vm := partialRing()
	if vm.state() != statePartial {
		t.Fatalf("state %v", vm.state())
	}
	if got := actionKeys(vm.actions()); got != "L Listings 3|O Trade site|I Details >" {
		t.Errorf("partial: %q", got)
	}
	if a := vm.answer(); a.Numeral != "980" || a.UnitWord != "exalted" {
		t.Errorf("partial headline %q %q", a.Numeral, a.UnitWord)
	}
	if !vm.chooseUnit(price.UnitDivine) {
		t.Fatal("D does nothing in the partial state")
	}
	if a := vm.answer(); a.Numeral != "5" || a.UnitWord != "divine" {
		t.Errorf("partial in divine %q %q", a.Numeral, a.UnitWord)
	}
	if got := linesText(vm.listingLines(testNow)); got[0] != "5 div |  |  | 1 h" {
		t.Errorf("rows follow the unit: %q", got)
	}
	if !vm.chooseUnit(price.UnitChaos) || vm.answer().Numeral != "150" { // 154 chaos, an estimate
		t.Errorf("partial in chaos %q", vm.answer().Numeral)
	}
	// Without any rate (no listings), the choice is kept for later.
	bare := newViewModel(rareRing(), "")
	bare.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(5), Listings: 10,
		Confidence: price.ConfidenceMedium}})
	if bare.chooseUnit(price.UnitExalted) || bare.answer().UnitWord != "divine" {
		t.Error("no rate: nothing can change yet")
	}
	if bare.canSwitchUnit() {
		t.Error("no rate: E, C, D cannot switch")
	}
}

// Spec §7: a panel whose action disappears closes.
func TestPanelClosesWithItsAction(t *testing.T) {
	vm := partialRing()
	if !vm.togglePanel(panelListings) {
		t.Fatal("open listings in the partial state")
	}
	vm.applyFinal(&price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade}}}) // no price, no listings
	if vm.Panel != panelNone {
		t.Errorf("listings still open: %v", vm.Panel)
	}
	// Details stays: its action is always there.
	vm = partialRing()
	vm.togglePanel(panelDetails)
	vm.applyFinal(&price.Result{})
	if vm.Panel != panelDetails {
		t.Errorf("details closed: %v", vm.Panel)
	}
}

// The panel state machine: one panel at a time; a key opens its panel,
// closes it when open, switches from another; an unavailable panel changes
// nothing.
func TestPanelStateMachine(t *testing.T) {
	vm := final(similarResult())
	vm.crafts = true
	steps := []struct {
		p    panelKind
		ok   bool
		open panelKind
	}{
		{panelListings, true, panelListings},
		{panelCrafts, true, panelCrafts},
		{panelDetails, true, panelDetails},
		{panelDetails, true, panelNone},
		{panelNone, false, panelNone},
		{panelCrafts, true, panelCrafts},
		{panelCrafts, true, panelNone},
	}
	for i, s := range steps {
		if ok := vm.togglePanel(s.p); ok != s.ok || vm.Panel != s.open {
			t.Fatalf("step %d: toggle(%v) = %v, open %v; want %v, %v", i, s.p, ok, vm.Panel, s.ok, s.open)
		}
	}
	vm.crafts = false
	vm.togglePanel(panelListings)
	if vm.togglePanel(panelCrafts) || vm.Panel != panelListings {
		t.Error("an unavailable panel must change nothing")
	}
}

func TestCraftAdviceBesidePrice(t *testing.T) {
	vm := final(similarResult())
	vm.crafts, vm.targets = true, true
	vm.redraw = func() {}
	if title, body := vm.priceAdvice(); !vm.priceCard() || title != "Check craft value" || body != "" {
		t.Fatal(title, body)
	}
	if got := actionKeys(vm.quickActions()); got != "L Listings 12|P Plan|I Details >" {
		t.Fatal(got)
	}
	vm.desk.open = true
	calls := 0
	vm.startAdvice = func() { calls++ }
	left, _ := vm.valuationRows()
	if calls != 0 {
		t.Fatal("automatic craft search")
	}
	pressForm(t, left, "Check craft value")
	if vm.desk.page != "Crafts" || calls != 1 {
		t.Fatal(vm.desk.page, calls)
	}
	run, _ := vm.craftStart()
	vm.craftDone(run, CraftAdvice{Lines: []CraftLine{{Kind: CraftVerdict, Text: "Try a Regal Orb."}, {Kind: CraftFact, Summary: true, Text: "Expected profit", Cost: "+2 ex"}}})
	if title, body := vm.priceAdvice(); title != "View craft advice" || body != "Try a Regal Orb.  Expected profit +2 ex" {
		t.Fatal(title, body)
	}
	vm.craft.advice.UpgradeOnly = true
	if _, body := vm.priceAdvice(); body != "Try a Regal Orb. · resale value unknown" {
		t.Fatal("implied resale gain", body)
	}
	vm.crafts = false
	if title, body := vm.priceAdvice(); title != "" || body != "" {
		t.Fatal(title, body)
	}
}
