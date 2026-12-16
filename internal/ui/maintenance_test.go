package ui

import (
	"errors"
	"fmt"
	"testing"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

// The trade site down for maintenance (it answers with an HTML page and 405
// or 503): the backend's error text or note says "down for maintenance".
func TestMaintenance(t *testing.T) {
	const title, do = "The trade site is down for maintenance.", "Try again in a few minutes."
	down := errors.New("trade search: HTTP 503: the trade site is down for maintenance")

	// The check failed on it.
	for _, err := range []error{
		down,
		fmt.Errorf("price check: %w", down),
		fmt.Errorf("search: %w", &trade.APIError{Endpoint: "search", Status: 405, Message: "Down For Maintenance"}),
	} {
		a := errorViewModel(err, "").answer()
		if a.Kind != answerMessage || a.Title != title || a.Sentence != do {
			t.Errorf("check failed on %v: %+v", err, a)
		}
	}

	// No price, the trade source failed on it (error text or note).
	noPrice := func(s price.SourceResult) *price.Result {
		return &price.Result{Basis: price.BasisNone, Confidence: price.ConfidenceLow,
			Sources: []price.SourceResult{s, {Source: price.SourceNinja, Note: "no price for this item"}}}
	}
	for name, s := range map[string]price.SourceResult{
		"error":         {Source: price.SourceTrade, Err: down},
		"note":          {Source: price.SourceTrade, Note: "Down for maintenance (503)"},
		"exchange note": {Source: price.SourceExchange, Note: "the trade site is down for maintenance"},
	} {
		vm := final(noPrice(s))
		a := vm.answer()
		if vm.state() != stateNoPrice || a.Title != title || a.Sentence != do {
			t.Errorf("no price, %s: state %v %+v", name, vm.state(), a)
		}
	}
	// Another trade error still reads as before.
	if a := final(noPrice(price.SourceResult{Source: price.SourceTrade, Err: errors.New("trade search: HTTP 502: bad gateway")})).answer(); a.Title != textNoPrice || a.Sentence != textNoAnswer {
		t.Errorf("other error: %+v", a)
	}

	// Another source priced it: the answer as usual, the Trade row says why.
	for name, s := range map[string]price.SourceResult{
		"error": {Source: price.SourceTrade, Err: down},
		"note":  {Source: price.SourceTrade, Note: "the trade site is Down for Maintenance (503)"},
	} {
		res := &price.Result{Headline: ex(42), Basis: price.BasisMarket, HeadlineSource: price.SourceNinja,
			Confidence: price.ConfidenceMedium, Sources: []price.SourceResult{{Source: price.SourceNinja, Estimate: ex(42)}, s}}
		vm := final(res)
		if a := vm.answer(); a.Kind != answerPrice || a.Numeral != "42" {
			t.Errorf("priced, %s: %+v", name, a)
		}
		if got := sectionLines(vm.details(), "Sources"); !contains(got, "Trade | down for maintenance") {
			t.Errorf("priced, %s: sources %q", name, got)
		}
	}
}
