package ui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// linesText renders listing lines compactly: "# heading (n)" or
// "price unit | gap | match | age[ unsold][ *sets][ ~left]".
func linesText(lines []listingLine) []string {
	var out []string
	for _, l := range lines {
		if l.Heading != "" {
			out = append(out, fmt.Sprintf("# %s (%d)", l.Heading, l.Count))
			continue
		}
		r := l.Row
		pu := r.Price
		if r.Unit != "" {
			pu += " " + r.Unit
		}
		s := fmt.Sprintf("%s | %s | %s | %s", pu, r.Gap, r.Match, r.Age)
		if r.Stuck {
			s += " unsold"
		}
		if r.Sets {
			s += " *sets"
		}
		if r.LeftOut {
			s += " ~left"
		}
		out = append(out, s)
	}
	return out
}

func withCmp(l price.Listing, match float64, gap string) price.Listing {
	l.Cmp = &price.Comparison{Match: match}
	l.Gap = gap
	l.Item = &price.ItemSummary{Name: "Bramble Quill", BaseType: "Topaz Ring", Rarity: "Rare"}
	return l
}

func TestListingGroups(t *testing.T) {
	sets := withCmp(cl(7, price.StandingBetter), 0.61, "+23 life")
	sets.Sets, sets.Indexed = true, testNow.Add(-14*time.Hour)
	same := withCmp(cl(8, price.StandingSame), 0.72, "same stats")
	same.Indexed = testNow.Add(-8 * time.Hour)
	better := withCmp(cl(10, price.StandingBetter), 0.58, "+15% rarity")
	better.Indexed = testNow.Add(-2 * time.Hour)
	closeL := withCmp(cl(5, price.StandingClose), 0.8, "−4 life")
	stuck := withCmp(cl(0.65, price.StandingWorse), 0.43, "no resistances")
	stuck.Stuck, stuck.Indexed = true, testNow.Add(-26*time.Hour)
	worse := withCmp(cl(4, price.StandingWorse), 0.47, "no resistances")
	worse.Indexed = testNow.Add(-3 * time.Hour)
	dup := cl(0.5, price.StandingWorse)
	dup.Status = price.ListingDuplicate
	unpriced := price.Listing{Amount: 2, Currency: "mirror", Status: price.ListingUnpriced, Standing: price.StandingWorse, Indexed: testNow.Add(-time.Hour)}
	inc := withCmp(cl(3, price.StandingWorse), 0.3, "")
	inc.Cmp.Incomparable = true
	notCompared := cl(6, "")

	res := similarResult()
	// Deliberately out of price order: the groups sort themselves.
	res.Compared = []price.Listing{better, sets, same, worse, stuck, closeL, dup, unpriced, inc, notCompared}
	got := linesText(final(res).listingLines(testNow))
	want := []string{
		"# Similar strength (1)",
		"8 div | same stats | 72% | 8 h",
		"# Stronger (2)",
		"7 div | +23 life | 61% | 14 h *sets",
		"10 div | +15% rarity | 58% | 2 h",
		"# Slightly weaker (1)",
		"5 div | −4 life | 80% | 1 h",
		"# Weaker (2)",
		"0.65 div | no resistances | 43% | 26 h unsold",
		"4 div | no resistances | 47% | 3 h",
		"# Left out (4)",
		"0.5 div | same seller |  | 1 h ~left",
		"3 div | no key mod |  | 1 h ~left",
		"6 div | not compared |  | 1 h ~left",
		"– | unknown currency |  | 1 h ~left",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("groups:\n got %s\nwant %s", strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

func TestListingGroupsSkipEmpty(t *testing.T) {
	res := similarResult()
	got := linesText(final(res).listingLines(testNow))
	if len(got) != 15 || got[0] != "# Similar strength (1)" || got[2] != "# Stronger (2)" || got[5] != "# Weaker (9)" {
		t.Errorf("%q", got)
	}
	for _, l := range got {
		if strings.HasPrefix(l, "# Slightly weaker") || strings.HasPrefix(l, "# Left out") {
			t.Errorf("empty group shown: %q", l)
		}
	}
}

// Results without Compared (uniques, currency, today's results): the headline
// source's entries as plain rows, left-out ones last.
func TestListingPlainRows(t *testing.T) {
	dup := cl(1.5, "")
	dup.Status = price.ListingDuplicate
	bait := cl(0.2, "")
	bait.Status = price.ListingBait
	entries := []price.Listing{bait, cl(1.2, ""), dup, cl(2.4, ""), {Amount: 1, Currency: "alch", Status: price.ListingUnpriced}}
	vm := final(&price.Result{Headline: div(1.5), HeadlineSource: price.SourceTrade,
		Sources: []price.SourceResult{{Source: price.SourceTrade, Estimate: div(1.5), Entries: entries}}})
	got := linesText(vm.listingLines(testNow))
	want := []string{
		"1.2 div |  |  | 1 h",
		"2.4 div |  |  | 1 h",
		"# Left out (3)",
		"0.2 div | too cheap |  | 1 h ~left",
		"1.5 div | same seller |  | 1 h ~left",
		"– | unknown currency |  |  ~left",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("plain:\n got %q\nwant %q", got, want)
	}
}

// Today's results: a listing with an item but no Cmp is compared with the
// user's item for its match (price.Compare or the demo's stand-in).
func TestListingMatchFallback(t *testing.T) {
	e := cl(1.2, "")
	e.Item = &price.ItemSummary{BaseType: "Topaz Ring"}
	vm := final(&price.Result{Headline: div(1.5), HeadlineSource: price.SourceTrade, Mine: &price.ItemSummary{BaseType: "Topaz Ring"},
		Sources: []price.SourceResult{{Source: price.SourceTrade, Estimate: div(1.5), Entries: []price.Listing{e}}}})
	vm.cmp = func(mine, theirs *price.ItemSummary) price.Comparison { return price.Comparison{Match: 0.92} }
	if got := linesText(vm.listingLines(testNow)); !reflect.DeepEqual(got, []string{"1.2 div |  | 92% | 1 h"}) {
		t.Errorf("%q", got)
	}
	vm.cmp = func(mine, theirs *price.ItemSummary) price.Comparison {
		return price.Comparison{Match: 0.3, Incomparable: true}
	}
	if got := linesText(vm.listingLines(testNow)); !reflect.DeepEqual(got, []string{"# Left out (1)", "1.2 div | no key mod |  | 1 h ~left"}) {
		t.Errorf("incomparable: %q", got)
	}
}

func TestListingUnitSwitch(t *testing.T) {
	vm := final(similarResult())
	vm.setUnit(price.UnitChaos)
	got := linesText(vm.listingLines(testNow))
	if got[1] != "246 chaos |  |  | 1 h" || got[3] != "216 chaos |  |  | 1 h" {
		t.Errorf("similar and stronger chaos rows %q, %q", got[1], got[3])
	}
}

// Bulk exchange offers: price per unit, "stock {n}" in the gap column, no
// match, no age.
func TestListingOffers(t *testing.T) {
	cur := newViewModel(&parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb"}, "")
	cur.applyFinal(&price.Result{Headline: ex(412), HeadlineSource: price.SourceExchange, Basis: price.BasisMarket, Rates: testRates,
		Sources: []price.SourceResult{{Source: price.SourceExchange, Estimate: ex(412), Entries: []price.Listing{
			{Amount: 412, Currency: "exalted", Divine: 412 / 195.8, Stock: 20, Status: price.ListingUsed, Indexed: testNow.Add(-time.Hour)},
			{Amount: 410, Currency: "exalted", Divine: 410 / 195.8, Stock: 1200, Status: price.ListingUsed},
		}}}})
	got := linesText(cur.listingLines(testNow))
	want := []string{"410 ex | stock 1,200 |  | ", "412 ex | stock 20 |  | "}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("offers %q", got)
	}
}

// At most 12 lines are visible, the fold line among them: while rows are
// hidden below, the 12th line is "{n} more below", counting the listing rows
// from the 12th line on (headings are not listings); at the end it is gone.
func TestMoreBelow(t *testing.T) {
	var lines []listingLine
	lines = append(lines, listingLine{Heading: "Similar strength", Count: 3})
	for i := 0; i < 3; i++ {
		lines = append(lines, listingLine{Row: listingRowView{Price: "1"}})
	}
	lines = append(lines, listingLine{Heading: "Weaker", Count: 14})
	for i := 0; i < 14; i++ {
		lines = append(lines, listingLine{Row: listingRowView{Price: "1"}})
	}
	// The hint has its own row, leaving eleven visible on a tall display.
	for _, tt := range []struct{ first, visible, want int }{
		{0, 11, 8}, {5, 11, 3}, {6, 11, 2}, {7, 11, 1}, {8, 11, 0},
		{0, 4, 14}, {1, 4, 14}, {2, 4, 13}, {15, 4, 0}, {0, 19, 0},
	} {
		if got := moreBelow(lines, tt.first, tt.visible); got != tt.want {
			t.Errorf("at %d with %d visible: got %d, want %d", tt.first, tt.visible, got, tt.want)
		}
	}
	// The scroll position in lines: 52 px is two lines down.
	for px, want := range map[float64]int{0: 0, 12: 0, 13: 1, 26: 1, 38: 1, 52: 2, 286: 11} {
		if got := topLine(px); got != want {
			t.Errorf("topLine(%v) = %d, want %d", px, got, want)
		}
	}
}

// The demo tooltip index counts listing rows in panel order (headings skipped).
func TestListingRowByNumber(t *testing.T) {
	lines := final(similarResult()).listingLines(testNow)
	r, ok := rowByNumber(lines, 4)
	if !ok || r.Price != "0.65" {
		t.Errorf("4th row %+v %v", r, ok)
	}
	if _, ok := rowByNumber(lines, 99); ok {
		t.Error("out of range")
	}
}

// Spec §7.1: a left-out bulk offer shows its reason, not its stock.
func TestListingOffersLeftOut(t *testing.T) {
	cur := newViewModel(&parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb"}, "")
	dup := price.Listing{Amount: 415, Currency: "exalted", Divine: 415 / 195.8, Stock: 30, Status: price.ListingDuplicate}
	cur.applyFinal(&price.Result{Headline: ex(412), HeadlineSource: price.SourceExchange, Basis: price.BasisMarket, Rates: testRates,
		Sources: []price.SourceResult{{Source: price.SourceExchange, Estimate: ex(412), Entries: []price.Listing{
			{Amount: 412, Currency: "exalted", Divine: 412 / 195.8, Stock: 20, Status: price.ListingUsed},
			dup,
			{Amount: 3, Currency: "mirror", Stock: 2, Status: price.ListingUnpriced},
		}}}})
	got := linesText(cur.listingLines(testNow))
	want := []string{"412 ex | stock 20 |  | ", "# Left out (2)", "415 ex | same seller |  |  ~left", "– | unknown currency |  |  ~left"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("offers:\n got %q\nwant %q", got, want)
	}
}

// Spec §7.1: a listing in a grouped result that turns out not to be
// comparable (no Cmp from the estimator, price.Compare says so) is left out.
func TestListingGroupedIncomparable(t *testing.T) {
	res := similarResult()
	odd := cl(3, price.StandingWorse)
	odd.Item = &price.ItemSummary{BaseType: "Topaz Ring"}
	res.Compared = sortByDivine(append(res.Compared, odd))
	res.Mine = &price.ItemSummary{BaseType: "Topaz Ring"}
	vm := final(res)
	vm.cmp = func(mine, theirs *price.ItemSummary) price.Comparison {
		return price.Comparison{Match: 0.4, Incomparable: true}
	}
	got := linesText(vm.listingLines(testNow))
	if got[len(got)-2] != "# Left out (1)" || got[len(got)-1] != "3 div | no key mod |  | 1 h ~left" {
		t.Errorf("grouped incomparable:\n%s", strings.Join(got, "\n"))
	}
	if got := actionKeys(vm.actions()); got != "L Listings 12|O Trade site|I Details >" {
		t.Errorf("count without the left-out one: %q", got)
	}
}

// A match below 100 % never reads "100%", one above 0 never "0%", in the row and in the
// tooltip's header.
func TestMatchNeverRoundsToTheEnds(t *testing.T) {
	e := cl(1.2, "")
	e.Item = &price.ItemSummary{BaseType: "Topaz Ring"}
	vm := final(&price.Result{Headline: div(1.5), HeadlineSource: price.SourceTrade, Mine: &price.ItemSummary{BaseType: "Topaz Ring"},
		Sources: []price.SourceResult{{Source: price.SourceTrade, Estimate: div(1.5), Entries: []price.Listing{e}}}})
	for match, want := range map[float64]string{0.996: "99%", 0.003: "1%", 1: "100%", 0: "0%", 0.61: "61%"} {
		vm.cmp = func(mine, theirs *price.ItemSummary) price.Comparison { return price.Comparison{Match: match} }
		if got := vm.listingLines(testNow)[0].Row.Match; got != want {
			t.Errorf("row, match %v: %q, want %q", match, got, want)
		}
		if v := tooltipFor(vm.cmp, e, tipMine, price.UnitExalted, testRates, testNow); v.Match != want+" match" {
			t.Errorf("tooltip, match %v: %q, want %q", match, v.Match, want+" match")
		}
	}
}
