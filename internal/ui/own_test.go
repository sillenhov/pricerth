package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
)

func TestOwnAskShownSeparately(t *testing.T) {
	res := similarResult()
	control := final(res).answer()
	res.EstimatedAt = testNow
	res.OwnListing = &price.Listing{Amount: 3, Currency: "divine", Divine: 3, Status: price.ListingOwn, Indexed: testNow.Add(-48 * time.Hour), Stuck: true}
	vm := final(res)
	a := vm.answer()
	if a.OwnListing != "Listed 2 days ago at 3 divine. Excluded from estimate." || len(a.Cautions) != 0 || !slices.Equal(a.Evidence, control.Evidence) || vm.listingCount() != len(res.Compared) {
		t.Fatalf("answer=%+v", a)
	}
	if !slices.Equal(a.Asks.Rows, control.Asks.Rows) {
		t.Fatalf("included own ask: %+v", a.Asks)
	}
	lines := vm.listingLines(testNow)
	last := lines[len(lines)-1].Row
	if lines[len(lines)-2].Heading != groupLeftOut || last.Gap != "this item" || !last.LeftOut || last.Match != "" || !last.Stuck {
		t.Errorf("last row %+v", last)
	}
	vm.setUnit(price.UnitChaos)
	b := vm.answer()
	if b.OwnListing != a.OwnListing || b.Asks.Rows[0].Prices == a.Asks.Rows[0].Prices || vm.listingLines(testNow)[len(lines)-1].Row.Unit != "chaos" {
		t.Error("original ask should stay fixed while market prices and rows convert")
	}
}

func TestOwnAskOnly(t *testing.T) {
	res := &price.Result{OwnListing: &price.Listing{Amount: 3, Currency: "divine", Status: price.ListingOwn}}
	vm := final(res)
	a := vm.answer()
	if a.Kind != answerMessage || !strings.Contains(a.Sentence, "No other") || a.OwnListing != "Listed at 3 divine. Excluded from estimate." || !vm.togglePanel(panelListings) {
		t.Fatalf("answer %+v", a)
	}
	lines := vm.listingLines(testNow)
	if len(lines) != 2 || lines[0].Heading != groupLeftOut || lines[1].Row.Gap != "this item" {
		t.Fatalf("%v", linesText(lines))
	}
}
