package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

func sectionsText(secs []detailSection) []string {
	var out []string
	for _, s := range secs {
		out = append(out, "# "+s.Heading)
		for _, l := range s.Lines {
			out = append(out, strings.Join(l.Cells, " | "))
		}
	}
	return out
}

// sectionLines are the lines of the section with the given heading.
func sectionLines(secs []detailSection, heading string) []string {
	var out []string
	for _, s := range secs {
		if s.Heading == heading {
			for _, l := range s.Lines {
				out = append(out, strings.Join(l.Cells, " | "))
			}
		}
	}
	return out
}

// Spec §7.4.
func TestDetails(t *testing.T) {
	res := similarResult()
	res.League = "Conquerors of Wraeclast"
	res.Diagnostics = []string{"only 2 listings resemble your item (5 found)"}
	res.Sources = []price.SourceResult{
		{Source: price.SourceTrade, Estimate: div(7), Listings: 12, Total: 12, Tried: []string{
			"exact: 0 listings",
			"totals: 0 listings",
			"without +158 total maximum Mana, +83% total Elemental Resistance: 256 listings, ~161 exalted",
			"without +83% total Elemental Resistance: 11 listings, ~10.0 divine (used)",
		}},
		{Source: price.SourceNinja},
		{Source: price.SourceScout, Err: errors.New("poe2scout: 503 Service Unavailable")},
	}
	got := sectionsText(final(res).details())
	want := []string{
		"# Sources",
		"Trade | 7 div | 12 listings",
		"poe.ninja | no price for this item",
		"poe2scout | not reachable (503)",
		"# Searches",
		"Exact stats: 0 found.",
		"Totals: 0 found.",
		"Without +158 total maximum Mana, +83% total Elemental Resistance: 256 found, about 160 ex.",
		"Without +83% total Elemental Resistance: 11 found, about 10 div, used for the price.",
		"# Rates",
		"1 divine = 196 exalted = 30.8 chaos (poe.ninja)",
		"# League",
		"Conquerors of Wraeclast",
		"# Notes",
		"Only 2 listings resemble your item (5 found).",
		"# Keys",
		"L listings · O trade site · I details",
		"E, C, D switch unit · Esc, Q or right click close",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("details:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

// When the main view had to cut the cautions short, Details lists them all;
// the notes are the diagnostics (spec §9: a result with a Basis shows no
// Warnings); a result without a Basis has the sources' notes instead.
func TestDetailsCautionsAndNotes(t *testing.T) {
	res := similarResult()
	res.Cautions = []string{"One.", "Two.", "Three."}
	res.Diagnostics = []string{"League auto-detected."}
	res.Warnings = []string{"stat data unavailable: mods were not matched (offline)", "One."}
	got := sectionsText(final(res).details())
	if len(got) == 0 || got[0] != "# Cautions" {
		t.Fatalf("folded cautions should open Details: %v", got)
	}
	assertContains(t, got, []string{"# Cautions", "One.", "Two.", "Three.", "# Notes", "League auto-detected."})
	n := 0
	for _, l := range got {
		if l == "One." {
			n++
		}
	}
	if n != 1 {
		t.Errorf("a warning that is also a caution is shown %d times: %q", n, got)
	}

	legacy := &price.Result{Headline: div(1.5), HeadlineSource: price.SourceTrade, Warnings: []string{"2 mods could not be matched"},
		Sources: []price.SourceResult{{Source: price.SourceTrade, Estimate: div(1.5), Listings: 14, Total: 63,
			Note: "closest listings lack 20% increased Critical Hit Chance; exact match: 1 at ~2.40 divine; 3 bait listings ignored"}}}
	got = sectionsText(final(legacy).details())
	assertContains(t, got, []string{"Trade | 1.5 div | 14 of 63 listings", "# Notes",
		"Trade: closest listings lack 20% increased Critical Hit Chance.",
		"Trade: exact match: 1 at ~2.40 divine.",
		"Trade: 3 bait listings ignored."})
}

func assertContains(t *testing.T, got, want []string) {
	t.Helper()
	i := 0
	for _, g := range got {
		if i < len(want) && g == want[i] {
			i++
		}
	}
	if i != len(want) {
		t.Errorf("missing %q (in order) in\n%s", want[i:], strings.Join(got, "\n"))
	}
}

func TestDetailsWhileWaiting(t *testing.T) {
	vm := newViewModel(rareRing(), "Standard")
	vm.crafts = true
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true,
		Tried: []string{"exact: 0 listings"}}})
	got := sectionsText(vm.details())
	want := []string{
		"# Sources", "Trade | searching…",
		"# Searches", "Exact stats: 0 found.",
		"# League", "Standard",
		"# Keys", "I details", "Esc, Q or right click close",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("waiting:\n got %q\nwant %q", got, want)
	}
}

func TestSearchLine(t *testing.T) {
	tests := map[string]string{
		"exact: 0 listings":                                              "Exact stats: 0 found.",
		"exact: 1 listing, ~2.40 divine":                                 "Exact stats: 1 found, about 2.4 div.",
		"totals: 0 listings":                                             "Totals: 0 found.",
		"near: 0 listings":                                               "All stats at 80 % or better: 0 found.",
		"near: 12 listings, ~3.10 divine (used)":                         "All stats at 80 % or better: 12 found, about 3.1 div, used for the price.",
		"near: failed: timed out":                                        "All stats at 80 % or better: failed (timed out).",
		"any base: 4 listings (1 excluded)":                              "Any base: 4 found, 1 left out.",
		"weaker rolls: 9 listings, ~161 exalted":                         "Weaker rolls: 9 found, about 160 ex.",
		"weaker rolls: 1379 listings (1200 excluded), ~0.004 divine":     "Weaker rolls: 1,379 found, 1,200 left out, about 0.12 chaos.",
		"only +83% to Fire: 3 listings (2 excluded), ~4.00 chaos (used)": "Only +83% to Fire: 3 found, 2 left out, about 4 chaos, used for the price.",
		"any base: failed: timed out":                                    "Any base: failed (timed out).",
		"something new":                                                  "Something new.",
	}
	for in, want := range tests {
		if got := searchLine(in, testRates); got != want {
			t.Errorf("searchLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSourceProblem(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{errors.New("poe2scout: 503 Service Unavailable"), "not reachable (503)"},
		{&sources.HTTPError{URL: "https://poe.ninja/x", Status: 502}, "not reachable (502)"},
		{fmt.Errorf("search: %w", &trade.APIError{Endpoint: "search", Status: 400, Message: "Invalid query"}), "refused the search (400)"},
		{fmt.Errorf("x: %w", &trade.RateLimitError{Wait: 40 * time.Second}), "rate limited (40 s)"},
		{errors.New("rate limited, retry in 40s"), "rate limited (40 s)"},
		{fmt.Errorf("x: %w", context.DeadlineExceeded), "timed out"},
		{&url.Error{Op: "Get", URL: "https://poe.ninja/x", Err: errors.New("dial tcp: lookup poe.ninja: no such host")}, "not reachable"},
		{errors.New("something odd happened"), "something odd happened"},
	}
	for _, tt := range tests {
		if got := sourceProblem(tt.err, price.SourceScout); got != tt.want {
			t.Errorf("sourceProblem(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

func TestRatesLine(t *testing.T) {
	// Rates are quoted: up to three significant digits.
	if got := ratesLine(testRates); got != "1 divine = 196 exalted = 30.8 chaos (poe.ninja)" {
		t.Errorf("%q", got)
	}
	if got := ratesLine(price.Rates{ExaltedPerDivine: 1234.56}); got != "1 divine = 1,230 exalted" {
		t.Errorf("%q", got)
	}
	if got := ratesLine(price.Rates{}); got != "" {
		t.Errorf("%q", got)
	}
}

// Spec §7.4, What buyers pay for: first, in the result's order; bars of
// Units × 40 px cut at 80; 0 units "ignored"; Role key marked.
func TestDetailsDrivers(t *testing.T) {
	res := similarResult()
	res.Drivers = []price.Driver{
		{Label: "Rarity of Items found", Amount: "27%", Units: 2.6, Role: "key"},
		{Label: "Lightning damage to Attacks", Amount: "3–66", Units: 1.75, Role: "valuable"},
		{Label: "Light Radius", Amount: "15%", Units: 0, Role: "minor"},
		{Label: "Open slots", Amount: "1 prefix, 0 suffixes", Units: 0.5},
	}
	secs := final(res).details()
	if secs[0].Heading != "What buyers pay for" || len(secs[0].Lines) != 0 {
		t.Fatalf("first section %+v", secs[0])
	}
	want := []driverLine{
		{Label: "Rarity of Items found", Amount: "27%", BarPx: 80, Key: true},
		{Label: "Lightning damage to Attacks", Amount: "3–66", BarPx: 70},
		{Label: "Light Radius", Amount: "15%", Ignored: true},
		{Label: "Open slots", Amount: "1 prefix, 0 suffixes", BarPx: 20},
	}
	if !reflect.DeepEqual(secs[0].Drivers, want) {
		t.Errorf("drivers:\n got %+v\nwant %+v", secs[0].Drivers, want)
	}
	if secs[1].Heading != "Rates" {
		t.Errorf("then the rest: %q", secs[1].Heading)
	}
	// None: no section.
	if got := final(similarResult()).details()[0].Heading; got != "Rates" {
		t.Errorf("without drivers: %q", got)
	}
}

// Spec §7.4: the bulk exchange counts offers.
func TestDetailsOffers(t *testing.T) {
	cur := newViewModel(&parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb"}, "")
	cur.applyFinal(&price.Result{Headline: ex(412), HeadlineSource: price.SourceExchange, Basis: price.BasisMarket, Rates: testRates,
		Sources: []price.SourceResult{{Source: price.SourceExchange, Estimate: ex(412), Listings: 12, Total: 1379}}})
	assertContains(t, sectionsText(cur.details()), []string{"# Sources", "Exchange | 412 ex | 12 of 1,379 offers"})
}

// Spec §7.4: the Keys legend lists a key only when its action exists now.
func TestKeysLegendByState(t *testing.T) {
	keys := func(vm *viewModel) []string {
		var out []string
		for _, l := range vm.keyLines() {
			out = append(out, l.Cells[0])
		}
		return out
	}
	waiting := newViewModel(rareRing(), "")
	if got := keys(waiting); !reflect.DeepEqual(got, []string{"I details", "Esc, Q or right click close"}) {
		t.Errorf("waiting %q", got)
	}
	if got := keys(final(similarResult())); !reflect.DeepEqual(got, []string{"L listings · O trade site · I details",
		"E, C, D switch unit · Esc, Q or right click close"}) {
		t.Errorf("final %q", got)
	}
	noRates := newViewModel(rareRing(), "")
	noRates.applyFinal(&price.Result{Headline: div(3), Basis: price.BasisAsks, Listings: 4, HeadlineSource: price.SourceTrade})
	if got := keys(noRates); !reflect.DeepEqual(got, []string{"I details", "Esc, Q or right click close"}) {
		t.Errorf("no rates %q", got)
	}
	np := final(&price.Result{TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/abc"})
	if got := keys(np); !reflect.DeepEqual(got, []string{"O trade site · I details", "Esc, Q or right click close"}) {
		t.Errorf("no price %q", got)
	}
}

// E, C and D are offered only when the headline as printed would change; rows follow the
// headline's printed unit, never a third one.
func TestUnitSwitchOnlyWhenPrintedChanges(t *testing.T) {
	cheap := func() *viewModel {
		vm := newViewModel(&parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Scroll of Wisdom"}, "")
		vm.applyFinal(&price.Result{Headline: ex(0.00438), Basis: price.BasisMarket, HeadlineSource: price.SourceNinja, Rates: testRates,
			Sources: []price.SourceResult{{Source: price.SourceExchange, Estimate: ex(1),
				Entries: []price.Listing{{Amount: 1, Currency: "exalted", Divine: 1 / 195.8, Stock: 5, Status: price.ListingUsed}}}}})
		return vm
	}
	vm := cheap()
	if vm.canSwitchUnit() {
		t.Error("a cheap item offers E, C, D")
	}
	for _, l := range vm.keyLines() {
		if strings.Contains(l.Cells[0], "switch unit") {
			t.Errorf("Keys legend offers a switch: %q", l.Cells[0])
		}
	}
	rows := linesText(vm.listingLines(testNow))
	for _, u := range []price.Unit{price.UnitDivine, price.UnitChaos} {
		vm := cheap()
		if vm.chooseUnit(u) {
			t.Errorf("%s changed the display", u)
		}
		if a := vm.answer(); a.Numeral != "228" || a.UnitWord != "per exalted" {
			t.Errorf("%s: headline %q %q", u, a.Numeral, a.UnitWord)
		}
		if got := linesText(vm.listingLines(testNow)); !reflect.DeepEqual(got, rows) {
			t.Errorf("%s: rows %q, want %q", u, got, rows)
		}
	}

	// A headline under 0.01 divine picked in divine prints in chaos; its rows
	// follow chaos.
	small := final(&price.Result{Headline: div(0.005), Basis: price.BasisAsks, Listings: 2, HeadlineSource: price.SourceTrade, Rates: testRates,
		Sources: []price.SourceResult{{Source: price.SourceTrade, Estimate: div(0.005), Entries: []price.Listing{
			{Amount: 1, Currency: "exalted", Divine: 1 / 195.8, Status: price.ListingUsed, Indexed: testNow.Add(-time.Hour)}}}}})
	if small.Unit != price.UnitChaos {
		t.Errorf("display unit %q, want chaos", small.Unit)
	}
	if got := linesText(small.listingLines(testNow)); len(got) != 1 || !strings.HasPrefix(got[0], "0.157 chaos |") {
		t.Errorf("rows %q", got)
	}
	if !small.canSwitchUnit() {
		t.Error("exalted would print differently: E must be offered")
	}
	if !small.chooseUnit(price.UnitExalted) || small.answer().UnitWord != "exalted" {
		t.Errorf("E: %+v", small.answer())
	}

	// An ordinary price offers the switch.
	if !final(similarResult()).canSwitchUnit() {
		t.Error("an ordinary price does not offer E, C, D")
	}
}

func TestPriceGuideAndHistoryUnits(t *testing.T) {
	res := similarResult()
	res.Rates = price.Rates{ExaltedPerDivine: 100}
	res.Suggestions = &price.ListingPrices{Quick: 7, Fair: 7, Patient: 8, Sellers: 5}
	res.History = &price.PriceHistory{Previous: 6, At: time.Unix(1800000000, 0), Count: 2, Min: 6, Max: 9}
	vm := final(res)
	guide := sectionLines(vm.details(), headingGuide)
	if len(guide) != 2 || !strings.Contains(guide[0], "7 div") {
		t.Fatalf("guide %v", guide)
	}
	vm.chooseUnit(price.UnitExalted)
	hist := sectionLines(vm.details(), headingHistory)
	guide = sectionLines(vm.details(), headingGuide)
	if len(hist) != 2 || !strings.Contains(hist[0], "600 ex") || !strings.Contains(guide[1], "800 ex") {
		t.Fatalf("switched %v %v", guide, hist)
	}
	res.Rates = price.Rates{ExaltedPerDivine: 195.7}
	res.Headline = div(.35)
	res.Suggestions = &price.ListingPrices{Quick: .3, Fair: .35, Patient: .45, Sellers: 4}
	vm = final(res)
	vm.chooseUnit(price.UnitExalted)
	head, ok := vm.printedIn(vm.Unit)
	if !ok || vm.estimateText(.35) != head.String() {
		t.Errorf("fair market %s differs from headline %s", vm.estimateText(.35), head.String())
	}
}
