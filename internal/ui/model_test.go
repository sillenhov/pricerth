package ui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func div(v float64) price.Amount { return price.Amount{Value: v, Unit: price.UnitDivine} }
func ex(v float64) price.Amount  { return price.Amount{Value: v, Unit: price.UnitExalted} }

func sources(rows []sourceRow) []string {
	var s []string
	for _, r := range rows {
		s = append(s, r.Source)
	}
	return s
}

func TestUpsertRowKeepsCanonicalOrder(t *testing.T) {
	var rows []sourceRow
	for _, src := range []string{price.SourceScout, "mystery", price.SourceTrade, price.SourceNinja, "other", price.SourceExchange} {
		rows = upsertRow(rows, sourceRow{Source: src})
	}
	want := []string{price.SourceTrade, price.SourceExchange, price.SourceNinja, price.SourceScout, "mystery", "other"}
	if got := sources(rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %q, want %q", got, want)
	}
	// Replacing keeps position and length.
	rows = upsertRow(rows, sourceRow{Source: price.SourceNinja, Price: "new"})
	if len(rows) != 6 || rows[2].Price != "new" {
		t.Fatalf("replace failed: %+v", rows)
	}
}

func TestRowFor(t *testing.T) {
	tests := []struct {
		name string
		in   price.SourceResult
		want sourceRow
	}{
		{
			name: "estimate with listings, total and note",
			in: price.SourceResult{Source: price.SourceTrade, Estimate: div(1.5), Low: div(0.8), High: div(2.1),
				Listings: 14, Total: 63, Confidence: price.ConfidenceHigh, Note: "3 bait listings ignored"},
			want: sourceRow{Source: price.SourceTrade, Label: "Trade", Status: rowOK, Price: "1.50 divine",
				Detail: "14/63 listings", Note: "3 bait listings ignored", Confidence: price.ConfidenceHigh,
				Tooltip: "range 0.80–2.10 divine"},
		},
		{
			name: "estimate without listings",
			in:   price.SourceResult{Source: price.SourceNinja, Estimate: ex(42), Confidence: price.ConfidenceMedium},
			want: sourceRow{Source: price.SourceNinja, Label: "poe.ninja", Status: rowOK, Price: "42.0 exalted",
				Confidence: price.ConfidenceMedium},
		},
		{
			name: "error strips the source prefix",
			in:   price.SourceResult{Source: price.SourceScout, Err: errors.New("poe2scout: 503 Service Unavailable"), Note: "try later"},
			want: sourceRow{Source: price.SourceScout, Label: "poe2scout", Status: rowFailed, Price: "—",
				Detail: "503 Service Unavailable", Note: "try later", Tooltip: "poe2scout: 503 Service Unavailable"},
		},
		{
			name: "long multi-line error is cut",
			in:   price.SourceResult{Source: price.SourceExchange, Err: errors.New("the exchange answered with something very long indeed\nmore")},
			want: sourceRow{Source: price.SourceExchange, Label: "Exchange", Status: rowFailed, Price: "—",
				Detail:  "the exchange answered with something very…",
				Tooltip: "the exchange answered with something very long indeed\nmore"},
		},
		{
			name: "url error drops the URL; timeouts read as timed out",
			in: price.SourceResult{Source: price.SourceExchange, Err: fmt.Errorf("exchange: %w",
				&url.Error{Op: "Post", URL: "https://www.pathofexile.com/api/trade2/exchange/poe2/x", Err: context.DeadlineExceeded})},
			want: sourceRow{Source: price.SourceExchange, Label: "Exchange", Status: rowFailed, Price: "—",
				Detail:  "timed out",
				Tooltip: "exchange: Post \"https://www.pathofexile.com/api/trade2/exchange/poe2/x\": context deadline exceeded"},
		},
		{
			name: "url error with another cause",
			in: price.SourceResult{Source: price.SourceNinja, Err: &url.Error{Op: "Get", URL: "https://poe.ninja/x",
				Err: errors.New("dial tcp: lookup poe.ninja: no such host")}},
			want: sourceRow{Source: price.SourceNinja, Label: "poe.ninja", Status: rowFailed, Price: "—",
				Detail:  "dial tcp: lookup poe.ninja: no such host",
				Tooltip: "Get \"https://poe.ninja/x\": dial tcp: lookup poe.ninja: no such host"},
		},
		{
			name: "no price, no listings",
			in:   price.SourceResult{Source: price.SourceTrade},
			want: sourceRow{Source: price.SourceTrade, Label: "Trade", Status: rowEmpty, Price: "—", Detail: "no price"},
		},
		{
			name: "no price but a note",
			in:   price.SourceResult{Source: price.SourceTrade, Total: 2, Note: "only 2 listings, all bait"},
			want: sourceRow{Source: price.SourceTrade, Label: "Trade", Status: rowEmpty, Price: "—",
				Detail: "2 listings", Note: "only 2 listings, all bait"},
		},
		{
			name: "long note is kept whole (shown on its own wrapped line)",
			in: price.SourceResult{Source: price.SourceTrade, Estimate: ex(4.24), Listings: 10, Total: 866,
				Confidence: price.ConfidenceHigh, Note: "mostly listed at 1 Chaos Orb; similar items (relaxed search)"},
			want: sourceRow{Source: price.SourceTrade, Label: "Trade", Status: rowOK, Price: "4.24 exalted",
				Detail: "10/866 listings", Note: "mostly listed at 1 Chaos Orb; similar items (relaxed search)",
				Confidence: price.ConfidenceHigh},
		},
		{
			name: "no price with a total",
			in:   price.SourceResult{Source: price.SourceTrade, Total: 1},
			want: sourceRow{Source: price.SourceTrade, Label: "Trade", Status: rowEmpty, Price: "—", Detail: "1 listing"},
		},
	}
	for _, tt := range tests {
		if got := rowFor(tt.in); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.name, got, tt.want)
		}
	}
}

func TestListingsText(t *testing.T) {
	tests := []struct {
		n, total int
		want     string
	}{
		{0, 0, "0 listings"},
		{1, 0, "1 listing"},
		{14, 0, "14 listings"},
		{14, 63, "14 of 63 listings"},
		{14, 14, "14 listings"},
		{0, 5, "5 listings"},
		{0, 1, "1 listing"},
	}
	for _, tt := range tests {
		if got := listingsText(tt.n, tt.total); got != tt.want {
			t.Errorf("listingsText(%d,%d) = %q, want %q", tt.n, tt.total, got, tt.want)
		}
	}
}

func TestRangeText(t *testing.T) {
	tests := []struct {
		low, high price.Amount
		want      string
	}{
		{div(0.8), div(2.1), "0.80–2.10 divine"},
		{ex(30), ex(55), "30.0–55.0 exalted"},
		{ex(50), div(1.2), "50.0 exalted – 1.20 divine"},
		{div(1.5), div(1.5), ""},
		{price.Amount{}, price.Amount{}, ""},
		{price.Amount{}, div(2), "up to 2.00 divine"},
		{div(2), price.Amount{}, "from 2.00 divine"},
	}
	for _, tt := range tests {
		if got := rangeText(tt.low, tt.high); got != tt.want {
			t.Errorf("rangeText(%v,%v) = %q, want %q", tt.low, tt.high, got, tt.want)
		}
	}
}

func TestHeadlineParts(t *testing.T) {
	tests := []struct {
		in          price.Amount
		value, unit string
	}{
		{div(1.5), "1.50", "divine"},
		{ex(412), "412", "exalted"},
		{price.Amount{}, "—", ""},
	}
	for _, tt := range tests {
		v, u := headlineParts(tt.in)
		if v != tt.value || u != tt.unit {
			t.Errorf("headlineParts(%v) = %q,%q want %q,%q", tt.in, v, u, tt.value, tt.unit)
		}
	}
}

func TestSummaryLine(t *testing.T) {
	ninjaCurrency := []price.SourceResult{
		{Source: price.SourceExchange, Estimate: ex(1), Listings: 10, Total: 25},
		{Source: price.SourceNinja, Estimate: ex(0.00438)},
	}
	tests := []struct {
		name string
		res  *price.Result
		want string
	}{
		{"range and Result.Listings", &price.Result{Headline: div(1.5), Low: div(0.8), High: div(2.1), Listings: 14,
			HeadlineSource: price.SourceTrade}, "0.80–2.10 divine · 14 listings"},
		{"one listing", &price.Result{Headline: div(4), Listings: 1, HeadlineSource: price.SourceTrade}, "1 listing"},
		{"poe.ninja headline: name the source, never borrow the exchange's 10 listings",
			&price.Result{Headline: ex(0.00438), HeadlineSource: price.SourceNinja, Sources: ninjaCurrency}, "via poe.ninja"},
		{"poe2scout headline", &price.Result{Headline: ex(405), HeadlineSource: price.SourceScout}, "via poe2scout"},
		{"range plus via", &price.Result{Headline: ex(412), Low: ex(398), High: ex(425), HeadlineSource: price.SourceNinja},
			"398–425 exalted · via poe.ninja"},
		{"no listings, no source: nothing (the overlay shows only the confidence)",
			&price.Result{Headline: ex(0.00438), Sources: ninjaCurrency}, ""},
		{"no headline: no via", &price.Result{HeadlineSource: price.SourceNinja}, ""},
		{"empty", &price.Result{}, ""},
		{"nil", nil, ""},
	}
	for _, tt := range tests {
		if got := summaryLine(tt.res); got != tt.want {
			t.Errorf("%s: summary = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestPerUnitText(t *testing.T) {
	tests := []struct {
		in   price.Amount
		want string
	}{
		{ex(0.00438), "≈ 228 per exalted"},
		{ex(0.0004), "≈ 2,500 per exalted"},
		{ex(0.0000008), "≈ 1,250,000 per exalted"},
		{ex(0.099), "≈ 10 per exalted"},
		{ex(0.1), ""},
		{ex(4.24), ""},
		{div(0.05), ""}, // only for exalted
		{price.Amount{Value: 0.01, Unit: price.UnitChaos}, ""},
		{price.Amount{}, ""},
		{ex(-0.01), ""},
		{ex(math.NaN()), ""},
		{ex(math.Inf(1)), ""},
		{ex(math.Inf(-1)), ""},
		{ex(1e-20), ""}, // 1/v beyond int64 range
		{ex(1e-13), ""}, // 1e13 per exalted: above the 1e12 cap
		{ex(1e-12), "≈ 1,000,000,000,000 per exalted"},
	}
	for _, tt := range tests {
		if got := perUnitText(tt.in); got != tt.want {
			t.Errorf("perUnitText(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestThousands(t *testing.T) {
	tests := map[int64]string{0: "0", 7: "7", 228: "228", 1000: "1,000", 12345: "12,345", 1234567: "1,234,567", -4500: "-4,500",
		-1: "-1", math.MaxInt64: "9,223,372,036,854,775,807", math.MinInt64: "-9,223,372,036,854,775,808"}
	for in, want := range tests {
		if got := thousands(in); got != want {
			t.Errorf("thousands(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestStackTotal(t *testing.T) {
	scroll := &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Scroll of Wisdom", StackSize: 8}
	want := "stack of 8 · ≈ " + price.Amount{Value: 8 * 0.00438, Unit: price.UnitExalted}.String() + " total"
	if got := itemSubtitle(scroll, ex(0.00438)); got != want {
		t.Errorf("subtitle = %q, want %q", got, want)
	}
	if got := itemSubtitle(scroll, price.Amount{}); got != "stack of 8" {
		t.Errorf("subtitle before the headline = %q", got)
	}
	divine := &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb", StackSize: 3}
	if got, want := itemSubtitle(divine, ex(412)), "stack of 3 · ≈ 1236 exalted total"; got != want {
		t.Errorf("subtitle = %q, want %q", got, want)
	}
	single := &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb", StackSize: 1}
	if got := itemSubtitle(single, ex(412)); got != "" {
		t.Errorf("single item subtitle = %q", got)
	}

	// The view model fills the total in when the final result arrives.
	vm := newViewModel(scroll, "")
	if vm.Subtitle != "stack of 8" || vm.PerUnit != "" {
		t.Fatalf("initial subtitle %q per-unit %q", vm.Subtitle, vm.PerUnit)
	}
	vm.applyFinal(&price.Result{Headline: ex(0.00438), Confidence: price.ConfidenceMedium, HeadlineSource: price.SourceNinja})
	if vm.Subtitle != want || vm.PerUnit != "≈ 228 per exalted" || vm.Summary != "via poe.ninja" {
		t.Errorf("final: subtitle %q per-unit %q summary %q", vm.Subtitle, vm.PerUnit, vm.Summary)
	}
}

func TestViewModelFlow(t *testing.T) {
	item := &parser.Item{Rarity: parser.RarityRare, Name: "Doom Visor", BaseType: "Archon Crown", ItemLevel: 82, Corrupted: true}
	vm := newViewModel(item, "Conquerors of Wraeclast")
	if vm.Title != "Doom Visor" || vm.Subtitle != "Archon Crown · ilvl 82" || vm.Done || vm.hasPrice() {
		t.Fatalf("initial vm = %+v", vm)
	}
	if !reflect.DeepEqual(vm.Flags, []string{"Corrupted"}) {
		t.Errorf("flags = %q", vm.Flags)
	}

	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceScout, Err: errors.New("down")}})
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Estimate: div(1.5), Listings: 14}})
	if got := sources(vm.Rows); !reflect.DeepEqual(got, []string{price.SourceTrade, price.SourceScout}) {
		t.Fatalf("rows = %q", got)
	}

	// The final result is authoritative and may carry sources whose update was missed.
	vm.applyFinal(&price.Result{
		Headline: div(1.5), Low: div(0.8), High: div(2.1), Confidence: price.ConfidenceHigh,
		Listings: 14, HeadlineSource: price.SourceTrade,
		TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/abc",
		Warnings: []string{"2 mods could not be matched"},
		Sources: []price.SourceResult{
			{Source: price.SourceTrade, Estimate: div(1.5), Listings: 14, Confidence: price.ConfidenceHigh},
			{Source: price.SourceNinja, Estimate: div(1.7), Listings: 80},
			{Source: price.SourceScout, Err: errors.New("down")},
		},
	})
	if !vm.Done || !vm.hasPrice() || vm.Error != "" {
		t.Fatalf("final vm = %+v", vm)
	}
	if got := sources(vm.Rows); !reflect.DeepEqual(got, []string{price.SourceTrade, price.SourceNinja, price.SourceScout}) {
		t.Fatalf("rows after final = %q", got)
	}
	if vm.Rows[0].Confidence != price.ConfidenceHigh {
		t.Errorf("trade row not replaced by final: %+v", vm.Rows[0])
	}
	if vm.Summary != "0.80–2.10 divine · 14 listings" || vm.TradeURL == "" || len(vm.Warnings) != 1 {
		t.Errorf("final fields: %+v", vm)
	}
}

func TestTradeURLFallback(t *testing.T) {
	vm := newViewModel(&parser.Item{BaseType: "Divine Orb"}, "")
	vm.applyFinal(&price.Result{Sources: []price.SourceResult{
		{Source: price.SourceNinja, URL: "https://poe.ninja/poe2/economy/x/currency"},
		{Source: price.SourceExchange, URL: "https://www.pathofexile.com/trade2/exchange/poe2/X/abc"},
	}})
	if vm.TradeURL != "https://www.pathofexile.com/trade2/exchange/poe2/X/abc" {
		t.Errorf("fallback TradeURL = %q", vm.TradeURL)
	}
	vm = newViewModel(&parser.Item{BaseType: "Divine Orb"}, "")
	vm.applyFinal(&price.Result{TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/main",
		Sources: []price.SourceResult{{Source: price.SourceTrade, URL: "https://www.pathofexile.com/trade2/search/poe2/X/other"}}})
	if vm.TradeURL != "https://www.pathofexile.com/trade2/search/poe2/X/main" {
		t.Errorf("Result.TradeURL must win: %q", vm.TradeURL)
	}
}

func TestViewModelNoResult(t *testing.T) {
	vm := newViewModel(&parser.Item{BaseType: "Waystone (Tier 15)"}, "")
	vm.applyFinal(nil)
	if !vm.Done || vm.Error == "" || vm.hasPrice() {
		t.Errorf("nil final: %+v", vm)
	}

	vm = newViewModel(&parser.Item{BaseType: "Sapphire Ring"}, "")
	vm.applyFinal(&price.Result{Warnings: []string{"no listings"}})
	if !vm.Done || vm.Error != "" || vm.hasPrice() {
		t.Errorf("empty final: %+v", vm)
	}
}

func TestNewViewModelNilItemAndError(t *testing.T) {
	if vm := newViewModel(nil, "L"); vm.Title != "pricerth" || vm.League != "L" {
		t.Errorf("nil item vm = %+v", vm)
	}
	vm := errorViewModel(errors.New("could not parse item data"), "L")
	if !vm.Done || vm.Error != "could not parse item data" || vm.Title != "pricerth" {
		t.Errorf("error vm = %+v", vm)
	}
	if vm := errorViewModel(nil, ""); vm.Error == "" {
		t.Error("nil error must still show a message")
	}
}

func TestItemSubtitle(t *testing.T) {
	tests := []struct {
		item parser.Item
		want string
	}{
		{parser.Item{Name: "Doom Visor", BaseType: "Archon Crown", ItemLevel: 82, Quality: 20}, "Archon Crown · ilvl 82 · 20% quality"},
		{parser.Item{Rarity: parser.RarityMagic, BaseType: "Sapphire Ring of the Penguin", ItemLevel: 12}, "ilvl 12"},
		{parser.Item{Class: "Waystones", BaseType: "Waystone (Tier 15)", WaystoneTier: 15, ItemLevel: 79}, "ilvl 79"},
		{parser.Item{Class: "Waystones", Rarity: parser.RarityRare, Name: "Twisted Path", BaseType: "Waystone (Tier 15)", WaystoneTier: 15}, "Waystone (Tier 15)"},
		{parser.Item{Class: "Waystones", BaseType: "Waystone", WaystoneTier: 15}, "tier 15"},
		{parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Fireball", GemLevel: 20, Quality: 10}, "level 20 · 10% quality"},
		{parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb", StackSize: 3}, "stack of 3"},
		{parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb", StackSize: 1}, ""},
	}
	for _, tt := range tests {
		if got := itemSubtitle(&tt.item, price.Amount{}); got != tt.want {
			t.Errorf("itemSubtitle(%s) = %q, want %q", tt.item.BaseType, got, tt.want)
		}
	}
}

func TestItemFlags(t *testing.T) {
	item := &parser.Item{Corrupted: true, TwiceCorrupted: true, Mirrored: true, Unidentified: true}
	if got, want := itemFlags(item), []string{"Twice Corrupted", "Mirrored", "Unidentified"}; !reflect.DeepEqual(got, want) {
		t.Errorf("flags = %q, want %q", got, want)
	}
	if got := itemFlags(&parser.Item{}); got != nil {
		t.Errorf("no flags = %q", got)
	}
}

func TestShortErrorAndTruncate(t *testing.T) {
	if got := shortError(errors.New("trade: rate limited, retry in 40s"), price.SourceTrade); got != "rate limited, retry in 40s" {
		t.Errorf("label prefix not stripped: %q", got)
	}
	if got := shortError(errors.New("poe.ninja: 404"), price.SourceNinja); got != "404" {
		t.Errorf("source prefix not stripped: %q", got)
	}
	if got := shortError(errors.New("context deadline exceeded (Client.Timeout exceeded while awaiting headers)"), ""); got != "timed out" {
		t.Errorf("plain timeout text = %q", got)
	}
	if got := shortError(errors.New("\n"), ""); got != "failed" {
		t.Errorf("blank error = %q", got)
	}
	if got := shortError(nil, ""); got != "" {
		t.Errorf("nil error = %q", got)
	}
	if got := truncate("äöü", 3); got != "äöü" {
		t.Errorf("truncate kept = %q", got)
	}
	if got := truncate("abcdef", 4); got != "abc…" {
		t.Errorf("truncate cut = %q", got)
	}
}

func TestFooterHint(t *testing.T) {
	tests := []struct {
		opts   Options
		hasURL bool
		want   string
	}{
		{Options{CloseOnMouseMove: true}, false, "e/c/d units · L listings · Esc / right-click to close"},
		{Options{CloseOnMouseMove: true}, true, "e/c/d units · L listings · O trade site · Esc / right-click to close"},
		{Options{}, false, "e/c/d units · L listings · Esc / right-click to close"},
		{Options{}, true, "e/c/d units · L listings · O trade site · Esc / right-click to close"},
	}
	for _, tt := range tests {
		if got := footerHint(tt.opts, tt.hasURL); got != tt.want {
			t.Errorf("footerHint(%+v,%v) = %q, want %q", tt.opts, tt.hasURL, got, tt.want)
		}
	}
}

func TestClasses(t *testing.T) {
	if rarityClass(parser.RarityUnique) != "unique" || rarityClass("weird") != "plain" {
		t.Error("rarityClass")
	}
	if confidenceClass(price.ConfidenceLow) != "conf-low" || confidenceClass(price.ConfidenceNone) != "conf-none" {
		t.Error("confidenceClass")
	}
	if confidenceText(price.ConfidenceMedium) != "medium confidence" || confidenceText("") != "" {
		t.Error("confidenceText")
	}
}
