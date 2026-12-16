package ui

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func sourceNames(srcs []price.SourceResult) []string {
	var s []string
	for _, r := range srcs {
		s = append(s, r.Source)
	}
	return s
}

func TestUpsertSourceKeepsCanonicalOrder(t *testing.T) {
	var srcs []price.SourceResult
	for _, src := range []string{price.SourceScout, "mystery", price.SourceTrade, price.SourceNinja, "other", price.SourceExchange} {
		srcs = upsertSource(srcs, price.SourceResult{Source: src})
	}
	want := []string{price.SourceTrade, price.SourceExchange, price.SourceNinja, price.SourceScout, "mystery", "other"}
	if got := sourceNames(srcs); !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %q, want %q", got, want)
	}
	srcs = upsertSource(srcs, price.SourceResult{Source: price.SourceNinja, Note: "new"})
	if len(srcs) != 6 || srcs[2].Note != "new" {
		t.Fatalf("replace failed: %+v", srcs)
	}
}

func TestViewModelFlow(t *testing.T) {
	vm := newViewModel(rareRing(), "Conquerors of Wraeclast")
	if vm.Done || vm.state() != stateWaiting {
		t.Fatalf("initial state %v", vm.state())
	}
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceScout, Err: errors.New("down")}})
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Estimate: div(1.5), Listings: 14,
		Confidence: price.ConfidenceMedium}})
	if got := sourceNames(vm.sources); !reflect.DeepEqual(got, []string{price.SourceTrade, price.SourceScout}) {
		t.Fatalf("sources = %q", got)
	}
	if vm.state() != statePartial {
		t.Fatalf("state %v, want partial", vm.state())
	}
	// The final result is authoritative and may carry sources whose update was missed.
	vm.applyFinal(&price.Result{Headline: div(1.5), Confidence: price.ConfidenceHigh, HeadlineSource: price.SourceTrade,
		TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/abc", Rates: testRates,
		Sources: []price.SourceResult{
			{Source: price.SourceTrade, Estimate: div(1.5), Listings: 14, Confidence: price.ConfidenceHigh},
			{Source: price.SourceNinja, Estimate: div(1.7)},
			{Source: price.SourceScout, Err: errors.New("down")},
		}})
	if !vm.Done || vm.state() != stateFinal {
		t.Fatalf("final state %v", vm.state())
	}
	if got := sourceNames(vm.sources); !reflect.DeepEqual(got, []string{price.SourceTrade, price.SourceNinja, price.SourceScout}) {
		t.Fatalf("sources after final = %q", got)
	}
	if vm.sources[0].Confidence != price.ConfidenceHigh {
		t.Errorf("trade not replaced by final: %+v", vm.sources[0])
	}
}

func TestTradeURLFallback(t *testing.T) {
	vm := newViewModel(&parser.Item{BaseType: "Divine Orb"}, "")
	vm.applyFinal(&price.Result{Sources: []price.SourceResult{
		{Source: price.SourceNinja, URL: "https://poe.ninja/poe2/economy/x/currency"},
		{Source: price.SourceExchange, URL: "https://www.pathofexile.com/trade2/exchange/poe2/X/abc"},
	}})
	if vm.tradeURL() != "https://www.pathofexile.com/trade2/exchange/poe2/X/abc" {
		t.Errorf("fallback TradeURL = %q", vm.tradeURL())
	}
	vm = newViewModel(&parser.Item{BaseType: "Divine Orb"}, "")
	vm.applyFinal(&price.Result{TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/main",
		Sources: []price.SourceResult{{Source: price.SourceTrade, URL: "https://www.pathofexile.com/trade2/search/poe2/X/other"}}})
	if vm.tradeURL() != "https://www.pathofexile.com/trade2/search/poe2/X/main" {
		t.Errorf("Result.TradeURL must win: %q", vm.tradeURL())
	}
	// While waiting, a trade source's own search page is already usable.
	vm = newViewModel(rareRing(), "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true,
		URL: "https://www.pathofexile.com/trade2/search/poe2/X/pending"}})
	if vm.tradeURL() != "https://www.pathofexile.com/trade2/search/poe2/X/pending" {
		t.Errorf("pending URL = %q", vm.tradeURL())
	}
}

func TestSetUnit(t *testing.T) {
	vm := final(similarResult())
	if !vm.setUnit(price.UnitChaos) {
		t.Fatal("setUnit returned false")
	}
	a := vm.answer()
	if a.Numeral != "220" || a.UnitWord != "chaos" {
		t.Errorf("chaos headline %q %q", a.Numeral, a.UnitWord)
	}
	if len(a.Others) != 2 || a.Others[0].Text != "7 div" || a.Others[1].Text != "1,400 ex" {
		t.Errorf("others %+v", a.Others)
	}
	if vm.setUnit(price.UnitChaos) {
		t.Error("unchanged unit must return false")
	}
	if !vm.setUnit(price.UnitDivine) || vm.answer().Numeral != "7" {
		t.Errorf("back to divine: %q", vm.answer().Numeral)
	}
}

func TestSetUnitNotAvailable(t *testing.T) {
	vm := newViewModel(rareRing(), "")
	if vm.setUnit(price.UnitChaos) {
		t.Error("before final")
	}
	res := similarResult()
	vm = newViewModel(rareRing(), "")
	vm.applyFinal(res) // no rates
	if vm.setUnit(price.UnitChaos) || vm.answer().Numeral != "7" {
		t.Error("without rates nothing may change")
	}
}

// The player's choice holds for the life of the overlay: a unit picked
// before the final result is applied when it arrives.
func TestUnitChoiceHolds(t *testing.T) {
	vm := newViewModel(rareRing(), "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(5), Listings: 10}})
	vm.chooseUnit(price.UnitExalted)
	res := similarResult()
	res.Rates = testRates
	vm.applyFinal(res)
	if a := vm.answer(); a.UnitWord != "exalted" || a.Numeral != "1,400" {
		t.Errorf("choice not applied: %q %q", a.Numeral, a.UnitWord)
	}
}

func TestBand(t *testing.T) {
	tests := []struct {
		name string
		item *parser.Item
		want bandView
		text string
	}{
		{"rare ring", rareRing(),
			bandView{Title: "Skull Whorl", Rarity: "rare", Base: "Topaz Ring", Facts: []string{"level 75"}},
			"Topaz Ring, level 75"},
		{"quality and corrupted", &parser.Item{Rarity: parser.RarityRare, Name: "Doom Visor", BaseType: "Archon Crown", ItemLevel: 82, Quality: 20, Corrupted: true},
			bandView{Title: "Doom Visor", Rarity: "rare", Base: "Archon Crown", Facts: []string{"level 82", "20% quality"}, Corrupted: "corrupted"},
			"Archon Crown, level 82, 20% quality, corrupted"},
		{"twice corrupted unique", &parser.Item{Rarity: parser.RarityUnique, Name: "Kingsguard", BaseType: "Conqueror Plate", ItemLevel: 79, Corrupted: true, TwiceCorrupted: true},
			bandView{Title: "Kingsguard", Rarity: "unique", Base: "Conqueror Plate", Facts: []string{"level 79"}, Corrupted: "twice corrupted"},
			"Conqueror Plate, level 79, twice corrupted"},
		{"magic item: its title, no base", &parser.Item{Rarity: parser.RarityMagic, BaseType: "Sapphire Ring of the Penguin", ItemLevel: 12},
			bandView{Title: "Sapphire Ring of the Penguin", Rarity: "magic", Facts: []string{"level 12"}},
			"level 12"},
		{"currency stack", &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Scroll of Wisdom", StackSize: 8},
			bandView{Title: "Scroll of Wisdom", Rarity: "currency", Facts: []string{"stack of 8"}},
			"stack of 8"},
		{"single currency", &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb", StackSize: 1},
			bandView{Title: "Divine Orb", Rarity: "currency"}, ""},
		{"gem", &parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Fireball", GemLevel: 20, Quality: 10},
			bandView{Title: "Fireball", Rarity: "gem", Facts: []string{"level 20", "10% quality"}},
			"level 20, 10% quality"},
		{"waystone with the tier in its name", &parser.Item{Class: "Waystones", Rarity: parser.RarityNormal, BaseType: "Waystone (Tier 15)", WaystoneTier: 15, ItemLevel: 79},
			bandView{Title: "Waystone (Tier 15)", Rarity: "normal", Facts: []string{"level 79"}},
			"level 79"},
		{"waystone without", &parser.Item{Class: "Waystones", Rarity: parser.RarityNormal, BaseType: "Waystone", WaystoneTier: 15},
			bandView{Title: "Waystone", Rarity: "normal", Facts: []string{"tier 15"}},
			"tier 15"},
		{"flags", &parser.Item{Rarity: parser.RarityRare, Name: "X", BaseType: "Y", Unidentified: true, Mirrored: true},
			bandView{Title: "X", Rarity: "rare", Base: "Y", Facts: []string{"unidentified", "mirrored"}},
			"Y, unidentified, mirrored"},
	}
	for _, tt := range tests {
		got := newViewModel(tt.item, "").band()
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tt.name, got, tt.want)
		}
		if got.text() != tt.text {
			t.Errorf("%s: text %q, want %q", tt.name, got.text(), tt.text)
		}
	}
	if b := newViewModel(nil, "").band(); b.Title != "pricerth" || !b.Plain {
		t.Errorf("nil item band %+v", b)
	}
}

// Rarity tint: Slate mixed with 22 % of the rarity colour (spec §6.1).
func TestMixHex(t *testing.T) {
	if got := mixHex(colSlate, "#FFFF77", bandTint); got != "#353931" {
		t.Errorf("rare tint = %s", got)
	}
	if got := mixHex(colSlate, colSlate, bandTint); got != "#1E2329" {
		t.Errorf("slate = %s", got)
	}
}

func TestTextContrast(t *testing.T) {
	linear := func(c float64) float64 {
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	luminance := func(hex string) float64 {
		r, g, b := rgb01(hex)
		return .2126*linear(r) + .7152*linear(g) + .0722*linear(b)
	}
	check := func(bg string, colors ...string) {
		for _, fg := range colors {
			if ratio := (luminance(fg) + .05) / (luminance(bg) + .05); ratio < 4.5 {
				t.Errorf("contrast of %s on %s is %.2f", fg, bg, ratio)
			}
		}
	}
	for _, c := range rarityColours {
		check(mixHex(colSlate, c.hex, bandTint), c.hex, colAsh, colRust)
	}
	for _, bg := range []string{colSlate, colSoot} {
		check(bg, colBone, colBrass, colAsh, colRust, colVerdigris)
	}
}
