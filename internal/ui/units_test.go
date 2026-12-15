package ui

import (
	"math"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

var testRates = price.Rates{ExaltedPerDivine: 68.14, ChaosPerDivine: 16.55, Source: "poe.ninja"}

func chaos(v float64) price.Amount { return price.Amount{Value: v, Unit: price.UnitChaos} }

func TestEquivalents(t *testing.T) {
	got := equivalents(div(3), testRates)
	if len(got) != 2 || got[0].Unit != price.UnitExalted || !near(got[0].Value, 204.42) ||
		got[1].Unit != price.UnitChaos || !near(got[1].Value, 49.65) {
		t.Errorf("divine: %+v", got)
	}
	got = equivalents(ex(204.42), testRates)
	if len(got) != 2 || got[0].Unit != price.UnitChaos || !near(got[0].Value, 49.65) ||
		got[1].Unit != price.UnitDivine || !near(got[1].Value, 3) {
		t.Errorf("exalted: %+v", got)
	}
	if got := equivalents(div(3), price.Rates{}); got != nil {
		t.Errorf("zero rates: %+v", got)
	}
	if got := equivalents(price.Amount{}, testRates); got != nil {
		t.Errorf("zero amount: %+v", got)
	}
}

func finalVM(rates price.Rates) *viewModel {
	vm := newViewModel(&parser.Item{Rarity: parser.RarityRare, Name: "Doom Visor", BaseType: "Archon Crown"}, "")
	vm.applyFinal(&price.Result{
		Headline: div(3), Low: div(2), High: div(4), Listings: 5, HeadlineSource: price.SourceTrade,
		Rates: rates,
		Sources: []price.SourceResult{
			{Source: price.SourceTrade, Estimate: div(3), Low: div(2), High: div(4), Listings: 5},
			{Source: price.SourceNinja, Estimate: ex(200)},
			{Source: price.SourceScout, Estimate: price.Amount{Value: 5, Unit: "mirror"}},
		},
	})
	return vm
}

func TestSetUnit(t *testing.T) {
	vm := finalVM(testRates)
	if !vm.setUnit(price.UnitChaos) {
		t.Fatal("setUnit returned false")
	}
	if vm.Unit != price.UnitChaos || vm.Headline.Unit != price.UnitChaos || !near(vm.Headline.Value, 49.65) {
		t.Errorf("headline %+v unit %q", vm.Headline, vm.Unit)
	}
	if vm.Summary != "33.1–66.2 chaos · 5 listings" {
		t.Errorf("summary %q", vm.Summary)
	}
	if vm.Rows[0].Price != "49.7 chaos" || vm.Rows[1].Price != "48.6 chaos" {
		t.Errorf("rows %q / %q", vm.Rows[0].Price, vm.Rows[1].Price)
	}
	if vm.setUnit(price.UnitChaos) {
		t.Error("unchanged unit must return false")
	}
	// Back to divine restores the original numbers.
	if !vm.setUnit(price.UnitDivine) || vm.Headline != div(3) || vm.Rows[0].Price != "3.00 divine" {
		t.Errorf("back to divine: %+v %q", vm.Headline, vm.Rows[0].Price)
	}
}

func TestSetUnitNotAvailable(t *testing.T) {
	vm := newViewModel(&parser.Item{BaseType: "X"}, "")
	if vm.setUnit(price.UnitChaos) {
		t.Error("before final")
	}
	vm = finalVM(price.Rates{})
	before := *vm
	if vm.setUnit(price.UnitChaos) || vm.Headline != before.Headline || vm.Summary != before.Summary {
		t.Error("without rates nothing may change")
	}
	if got := equivalents(vm.Headline, vm.Rates); got != nil {
		t.Error("equivalents without rates")
	}
}

func TestSetUnitKeepsUnconvertible(t *testing.T) {
	vm := finalVM(testRates)
	vm.setUnit(price.UnitChaos)
	if vm.Rows[2].Price != "5.00 mirror" {
		t.Errorf("unknown unit row = %q", vm.Rows[2].Price)
	}
}

func TestAgeText(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "now"}, {-time.Minute, "now"}, {12 * time.Minute, "12m"},
		{3 * time.Hour, "3h"}, {50 * time.Hour, "2d"},
	}
	for _, tt := range tests {
		if got := ageText(tt.d); got != tt.want {
			t.Errorf("ageText(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestListingRows(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	entries := []price.Listing{
		{Amount: 2, Currency: "divine", CurrencyName: "Divine Orb", Divine: 2, Seller: "alice", Indexed: now.Add(-12 * time.Minute), Status: price.ListingUsed},
		{Amount: 5, Currency: "divine", Divine: 5, Seller: "bob", Status: price.ListingAbove},
		{Amount: 0.1, Currency: "divine", Divine: 0.1, Seller: "cheat", Status: price.ListingBait},
		{Amount: 2.5, Currency: "divine", Divine: 2.5, Seller: "alice", Status: price.ListingDuplicate},
		{Amount: 3, Currency: "mirror", Seller: "zed", Status: price.ListingUnpriced},
		{Amount: 1, Currency: "alch", CurrencyName: "Orb of Alchemy", Divine: 0.0016, Seller: "carol", Status: price.ListingUsed},
		{Amount: 1, Currency: "divine", Divine: 1, Seller: "averyveryverylongsellername", Status: price.ListingUsed},
		{Amount: 1, Currency: "exalted", Divine: 1.0 / 68.14, Seller: "dave", Stock: 200, Status: price.ListingUsed},
	}
	rows := listingRows(entries, nil, nil, price.UnitDivine, testRates, now)
	if len(rows) != len(entries) {
		t.Fatalf("len = %d", len(rows))
	}
	r := rows[0]
	if r.Value != "2.00 divine" || r.Age != "12m" || r.Dim || r.Strike || r.Tag != "" || r.Match != "" || r.Arrow != "" {
		t.Errorf("used: %+v", r)
	}
	if !rows[1].Dim || rows[1].Strike || rows[1].Tag != "" {
		t.Errorf("above: %+v", rows[1])
	}
	if !rows[2].Dim || !rows[2].Strike || rows[2].Tag != "bait" {
		t.Errorf("bait: %+v", rows[2])
	}
	if !rows[3].Dim || rows[3].Tag != "dup" {
		t.Errorf("dup: %+v", rows[3])
	}
	if rows[4].Tag != "?" || rows[4].Value != "—" || !rows[4].Dim {
		t.Errorf("unpriced: %+v", rows[4])
	}
	if rows[7].Stock != "200 in stock" {
		t.Errorf("exchange: %+v", rows[7])
	}
	// In chaos: values convert, listed-in-chaos has no Listed.
	crows := listingRows([]price.Listing{{Amount: 7, Currency: "chaos", Divine: 7 / 16.55, Status: price.ListingUsed}}, nil, nil, price.UnitChaos, testRates, now)
	if crows[0].Value != "7.00 chaos" || crows[0].Age != "" {
		t.Errorf("chaos: %+v", crows[0])
	}
	// Without rates a listing in another unit shows as listed.
	nr := listingRows([]price.Listing{{Amount: 7, Currency: "chaos", Divine: 0.4, Status: price.ListingUsed}}, nil, nil, price.UnitDivine, price.Rates{}, now)
	if nr[0].Value == "" {
		t.Errorf("no rates: %+v", nr[0])
	}
	many := make([]price.Listing, 30)
	if got := listingRows(many, nil, nil, price.UnitDivine, testRates, now); len(got) != maxListingRows {
		t.Errorf("max rows: %d", len(got))
	}
}

func TestPrimaryEntries(t *testing.T) {
	a := []price.Listing{{Amount: 1}}
	b := []price.Listing{{Amount: 2}, {Amount: 3}}
	got := primaryEntries([]price.SourceResult{{Source: price.SourceExchange, Entries: b}, {Source: price.SourceTrade, Entries: a}})
	if len(got) != 1 {
		t.Errorf("trade must win: %+v", got)
	}
	got = primaryEntries([]price.SourceResult{{Source: price.SourceTrade}, {Source: price.SourceExchange, Entries: b}})
	if len(got) != 2 {
		t.Errorf("exchange fallback: %+v", got)
	}
	if got := primaryEntries([]price.SourceResult{{Source: price.SourceNinja}}); got != nil {
		t.Errorf("none: %+v", got)
	}
}

func TestToggleLabelAndListingsOpen(t *testing.T) {
	if listingsToggleText(12, false) != "Listings (12) ▸" || listingsToggleText(12, true) != "Listings (12) ▾" {
		t.Error("toggle text")
	}
	vm := finalVM(testRates)
	if vm.hasListings() {
		t.Error("no entries yet")
	}
	vm.entries = []price.Listing{{Amount: 1}}
	if !vm.hasListings() || !vm.toggleListings() || !vm.ListingsOpen {
		t.Error("toggle open")
	}
	if !vm.toggleListings() || vm.ListingsOpen {
		t.Error("toggle close")
	}
	vm.entries = nil
	if vm.toggleListings() {
		t.Error("toggle without entries")
	}
}
