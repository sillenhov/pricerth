package ui

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"pricerth/internal/clipboard"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

// Spec §6.4: the meaning line and the qualifier, by basis.
func TestMeaningByBasis(t *testing.T) {
	tests := []struct {
		name      string
		res       *price.Result
		qualifier string
		meaning   string
	}{
		{"similar", &price.Result{Headline: div(7), Basis: price.BasisSimilar, Like: 12, Listings: 10, HeadlineSource: price.SourceTrade},
			"about", "12 close matches"},
		{"similar, one listing", &price.Result{Headline: div(7), Basis: price.BasisSimilar, Like: 1, Listings: 3, HeadlineSource: price.SourceTrade},
			"about", "1 close match"},
		{"similar, none close", &price.Result{Headline: div(7), Basis: price.BasisSimilar, Like: 0, Listings: 5, HeadlineSource: price.SourceTrade},
			"about", "No close matches. Using the nearest 5 listings."},
		{"below", &price.Result{Headline: div(2), Basis: price.BasisBelow, Listings: 5, HeadlineSource: price.SourceTrade},
			"under", "The closest items are stronger than yours."},
		{"above", &price.Result{Headline: div(9), Basis: price.BasisAbove, Listings: 5, HeadlineSource: price.SourceTrade},
			"over", "The closest items are weaker than yours."},
		{"asks", &price.Result{Headline: div(3), Basis: price.BasisAsks, Listings: 14, HeadlineSource: price.SourceTrade},
			"about", "Cheapest asking prices of 14 listings."},
		{"asks, one listing", &price.Result{Headline: div(3), Basis: price.BasisAsks, Listings: 1, HeadlineSource: price.SourceTrade},
			"about", "Cheapest asking price of 1 listing."},
		{"market, poe.ninja", &price.Result{Headline: ex(42), Basis: price.BasisMarket, HeadlineSource: price.SourceNinja},
			"", "poe.ninja price."},
		{"market, poe2scout", &price.Result{Headline: ex(42), Basis: price.BasisMarket, HeadlineSource: price.SourceScout},
			"", "poe2scout price."},
		{"market, bulk exchange", &price.Result{Headline: ex(42), Basis: price.BasisMarket, HeadlineSource: price.SourceExchange},
			"", "Bulk exchange rate."},
		// Spec §9: an empty basis with a headline is asks (market when the
		// headline source is not the trade search).
		{"empty basis, trade", &price.Result{Headline: div(1.5), Listings: 14, HeadlineSource: price.SourceTrade},
			"about", "Cheapest asking prices of 14 listings."},
		{"empty basis, poe.ninja", &price.Result{Headline: ex(42), HeadlineSource: price.SourceNinja},
			"", "poe.ninja price."},
		{"empty basis, exchange", &price.Result{Headline: ex(1), HeadlineSource: price.SourceExchange},
			"", "Bulk exchange rate."},
	}
	for _, tt := range tests {
		a := final(tt.res).answer()
		if a.Kind != answerPrice || a.Qualifier != tt.qualifier || a.Meaning != tt.meaning {
			t.Errorf("%s: kind %v qualifier %q meaning %q, want %q %q", tt.name, a.Kind, a.Qualifier, a.Meaning, tt.qualifier, tt.meaning)
		}
	}
}

func TestHeadlineAndOtherUnits(t *testing.T) {
	a := final(similarResult()).answer()
	if a.Numeral != "7" || a.UnitWord != "divine" {
		t.Errorf("headline %q %q", a.Numeral, a.UnitWord)
	}
	if len(a.Others) != 2 || a.Others[0].Text != "1,400 ex" || a.Others[1].Text != "220 chaos" {
		t.Errorf("others %+v", a.Others)
	}
}

// Stacks: the headline is the price of one; the meaning line starts with the
// stack. Cheap stackables read "228 per exalted".
func TestStackAndCheapHeadline(t *testing.T) {
	scroll := &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Scroll of Wisdom", StackSize: 8}
	vm := newViewModel(scroll, "")
	vm.applyFinal(&price.Result{Headline: ex(0.00438), HeadlineSource: price.SourceNinja, Basis: price.BasisMarket,
		Confidence: price.ConfidenceMedium, Rates: testRates})
	a := vm.answer()
	if a.Numeral != "228" || a.UnitWord != "per exalted" || a.Qualifier != "" {
		t.Errorf("cheap headline %q %q %q", a.Qualifier, a.Numeral, a.UnitWord)
	}
	if a.Meaning != "Stack of 8: 0.035 ex. poe.ninja price." {
		t.Errorf("meaning %q", a.Meaning)
	}
	if a.Others != nil {
		t.Errorf("other units under 0.01 must be left out: %+v", a.Others)
	}
}

func TestMarketEvidence(t *testing.T) {
	unique := &price.Result{Headline: ex(42), Basis: price.BasisMarket, HeadlineSource: price.SourceNinja,
		Sources: []price.SourceResult{
			{Source: price.SourceNinja, Estimate: ex(42)},
			{Source: price.SourceTrade, Estimate: ex(38), Low: ex(30), High: ex(55), Listings: 6},
		}}
	if got := final(unique).answer().Evidence; !reflect.DeepEqual(got, []string{"Trade listings start at 30 ex."}) {
		t.Errorf("unique: %q", got)
	}
	bulk := &price.Result{Headline: ex(412), Basis: price.BasisMarket, HeadlineSource: price.SourceExchange,
		Sources: []price.SourceResult{
			{Source: price.SourceExchange, Estimate: ex(412)},
			{Source: price.SourceNinja, Estimate: ex(405)},
		}}
	if got := final(bulk).answer().Evidence; !reflect.DeepEqual(got, []string{"poe.ninja says 405 ex."}) {
		t.Errorf("bulk: %q", got)
	}
	cheap := &price.Result{Headline: ex(0.00438), Basis: price.BasisMarket, HeadlineSource: price.SourceNinja,
		Sources: []price.SourceResult{
			{Source: price.SourceNinja, Estimate: ex(0.00438)},
			{Source: price.SourceExchange, Estimate: ex(1), Listings: 10},
		}}
	if got := final(cheap).answer().Evidence; !reflect.DeepEqual(got, []string{"Bulk sellers ask about 230× more."}) {
		t.Errorf("cheap: %q", got)
	}
	// A bulk rate close to the market price says nothing.
	close := &price.Result{Headline: ex(1), Basis: price.BasisMarket, HeadlineSource: price.SourceNinja,
		Sources: []price.SourceResult{{Source: price.SourceExchange, Estimate: ex(1.2)}}}
	if got := final(close).answer().Evidence; got != nil {
		t.Errorf("close bulk rate: %q", got)
	}
}

func TestTrust(t *testing.T) {
	for _, tt := range []struct {
		conf   price.Confidence
		reason string
		want   trustView
	}{
		{price.ConfidenceHigh, "", trustView{true, "High confidence", "12 close matches"}},
		{price.ConfidenceMedium, "few listings as good as yours", trustView{true, "Medium confidence", "12 close matches"}},
		{price.ConfidenceLow, "prices vary widely", trustView{true, "Low confidence", "Prices vary widely"}},
		{price.ConfidenceNone, "", trustView{}},
	} {
		res := similarResult()
		res.Confidence, res.ConfidenceReason = tt.conf, tt.reason
		if got := final(res).answer().Trust; got != tt.want {
			t.Errorf("%q: got %+v want %+v", tt.conf, got, tt.want)
		}
	}
}

func TestCautions(t *testing.T) {
	tests := []struct {
		name string
		res  *price.Result
		want []string
	}{
		{"in order", &price.Result{Cautions: []string{"A similar ring has sat unsold for 26 h at 0.65 div.", "Second."}},
			[]string{"A similar ring has sat unsold for 26 h at 0.65 div.", "Second."}},
		{"more than two", &price.Result{Cautions: []string{"One.", "Two.", "Three."}},
			[]string{"One.", "2 more in Details."}},
		{"a result with a Basis shows no warnings (spec §9)", &price.Result{Warnings: []string{"2 mods could not be matched"}},
			nil},
		{"warnings stay in Details when diagnostics exist", &price.Result{Diagnostics: []string{"League auto-detected."},
			Warnings: []string{"league auto-detected: X"}}, nil},
		{"none", &price.Result{}, nil},
	}
	for _, tt := range tests {
		tt.res.Headline, tt.res.HeadlineSource, tt.res.Basis = div(7), price.SourceTrade, price.BasisSimilar
		if got := final(tt.res).answer().Cautions; !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

// Spec §8: the states.
func TestWaitingState(t *testing.T) {
	vm := newViewModel(rareRing(), "")
	a := vm.answer()
	if a.Kind != answerChecking || a.Sentence != "Checking prices…" {
		t.Errorf("waiting: %+v", a)
	}
	// A pending trade update without an estimate is still waiting.
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Note: "exact: 0 listings"}})
	if a := vm.answer(); a.Kind != answerChecking {
		t.Errorf("pending without estimate: %+v", a)
	}
	// Before the first search the trade source may wait for the rate limit:
	// its note replaces "Checking prices…".
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true,
		Note: "waiting 12s for the trade rate limit…"}})
	if a := vm.answer(); a.Kind != answerChecking || a.Sentence != "Waiting 12 s for the trade rate limit…" {
		t.Errorf("rate limit wait: %+v", a)
	}
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Note: "exact: 0 listings"}})
	if a := vm.answer(); a.Sentence != "Checking prices…" {
		t.Errorf("after the wait: %+v", a)
	}
	// A failed source alone does not end the wait.
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceScout, Err: errors.New("down")}})
	if a := vm.answer(); a.Kind != answerChecking {
		t.Errorf("failed source: %+v", a)
	}
}

func TestPartialState(t *testing.T) {
	vm := newViewModel(rareRing(), "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(5),
		Listings: 10, Confidence: price.ConfidenceMedium, Note: "refining…"}})
	a := vm.answer()
	want := answerView{Kind: answerPrice, Qualifier: "about", Numeral: "5", UnitWord: "divine",
		Meaning: "Cheapest asking prices of 10 listings.", Hint: "Provisional price · Looking for closer matches…"}
	if !reflect.DeepEqual(a, want) {
		t.Errorf("partial:\n got %+v\nwant %+v", a, want)
	}
	// An aggregator answering first: its price, the trade search still running.
	vm = newViewModel(&parser.Item{Rarity: parser.RarityUnique, Name: "Kingsguard", BaseType: "Conqueror Plate"}, "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceNinja, Estimate: ex(42)}})
	if a := vm.answer(); a.Meaning != "poe.ninja price." || a.Qualifier != "" || a.Numeral != "42" {
		t.Errorf("aggregator first: %+v", a)
	}
	// The trade source wins once it has an estimate.
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Estimate: ex(38), Listings: 6, Confidence: price.ConfidenceMedium}})
	if a := vm.answer(); a.Numeral != "38" {
		t.Errorf("trade wins: %+v", a)
	}
}

func TestNoPriceStates(t *testing.T) {
	tests := []struct {
		name     string
		res      *price.Result
		sentence string
	}{
		{"nothing matches", &price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade}}},
			"No instant-buyout listing matches this item, even with fewer stats."},
		{"trade failed", &price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade, Err: errors.New("trade search: HTTP 502")}}},
			"The trade site did not answer. Try again in a moment."},
		{"only an aggregator failed", &price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade},
			{Source: price.SourceScout, Err: errors.New("503")}}},
			"No instant-buyout listing matches this item, even with fewer stats."},
		{"rate limited", &price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade,
			Err: fmt.Errorf("search: %w", &trade.RateLimitError{Wait: 40 * time.Second})}}},
			"Trade rate limit reached. Try again in 40 s."},
		{"rate limited, from the note", &price.Result{Sources: []price.SourceResult{{Source: price.SourceTrade,
			Err: errors.New("limited"), Note: "rate limited, retry in 1m20s"}}},
			"Trade rate limit reached. Try again in 80 s."},
	}
	for _, tt := range tests {
		tt.res.Rates = testRates
		a := final(tt.res).answer()
		if a.Kind != answerMessage || a.Title != "No price found" || a.Sentence != tt.sentence {
			t.Errorf("%s: %+v", tt.name, a)
		}
	}
	vm := newViewModel(rareRing(), "")
	vm.applyFinal(nil)
	if a := vm.answer(); a.Title != "No price found" || a.Sentence != "The price check ended without an answer. Try again in a moment." {
		t.Errorf("nil final: %+v", a)
	}
}

func TestErrorStates(t *testing.T) {
	for _, msg := range []string{
		"could not read item data: hover an item in game, then press the hotkey",
		"failed to read the item from the clipboard: " + clipboard.ErrNoText.Error(),
	} {
		var err error = errors.New(msg)
		if strings.Contains(msg, "clipboard") { // typed, as main.go wraps it
			err = fmt.Errorf("failed to read the item from the clipboard: %w", clipboard.ErrNoText)
		}
		vm := errorViewModel(err, "")
		a := vm.answer()
		want := answerView{Kind: answerMessage, Title: "No item copied",
			Sentence: "Hover an item in the game and press the hotkey again.",
			Hint:     textNoItemHint}
		if !reflect.DeepEqual(a, want) {
			t.Errorf("%q:\n got %+v\nwant %+v", msg, a, want)
		}
		if b := vm.band(); b.Title != "pricerth" || !b.Plain {
			t.Errorf("no item band: %+v", b)
		}
		if acts := vm.actions(); len(acts) != 0 {
			t.Errorf("no item actions: %+v", acts)
		}
	}
	vm := errorViewModel(errors.New("could not detect the current league (set \"league\" in config.json): offline"), "")
	a := vm.answer()
	if a.Title != "The price check failed" || a.Sentence != "Try again. The cause is in Details." {
		t.Errorf("other error: %+v", a)
	}
	if a := errorViewModel(nil, "").answer(); a.Title != "The price check failed" || a.Sentence == "" {
		t.Errorf("nil error: %+v", a)
	}
}

// Spec §8, Check failed: one sentence by cause; the cause in Details.
func TestCheckFailed(t *testing.T) {
	dns := &url.Error{Op: "Get", URL: "https://www.pathofexile.com/api/leagues", Err: &net.OpError{Op: "dial", Net: "tcp",
		Err: &net.DNSError{Err: "no such host", Name: "www.pathofexile.com", IsNotFound: true}}}
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"dns", fmt.Errorf("could not detect the current league (set \"league\" in config.json): %w", dns), textNoConnection},
		{"timeout", fmt.Errorf("search: %w", context.DeadlineExceeded), textNoConnection},
		{"trade http", fmt.Errorf("search: %w", &trade.APIError{Endpoint: "search", Status: 503, Message: "Service Unavailable"}),
			"The trade site answered with an error (503). Try again in a minute."},
		{"source http", &sources.HTTPError{URL: "https://poe.ninja/poe2/api/economy/x", Status: 502},
			"A price source answered with an error. Try again in a minute."},
		{"certificate", &url.Error{Op: "Get", URL: "https://www.pathofexile.com/api/leagues",
			Err: &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}}, "Try again. The cause is in Details."},
		{"hostname", &url.Error{Op: "Get", URL: "https://www.pathofexile.com/api/leagues",
			Err: x509.HostnameError{Host: "www.pathofexile.com", Certificate: &x509.Certificate{}}}, "Try again. The cause is in Details."},
		{"tls record", &url.Error{Op: "Get", URL: "https://www.pathofexile.com/api/leagues", Err: tls.RecordHeaderError{Msg: "first record does not look like a TLS handshake"}},
			"Try again. The cause is in Details."},
		{"scheme", &url.Error{Op: "Get", URL: "ftp://www.pathofexile.com", Err: errors.New(`unsupported protocol scheme "ftp"`)},
			"Try again. The cause is in Details."},
		{"other", errors.New("stat data: unexpected end of JSON input"), "Try again. The cause is in Details."},
		{"nil", nil, "Try again. The cause is in Details."},
	}
	for _, tt := range tests {
		vm := errorViewModel(tt.err, "")
		a := vm.answer()
		if a.Kind != answerMessage || a.Title != "The price check failed" || a.Sentence != tt.want {
			t.Errorf("%s: %+v", tt.name, a)
		}
		if b := vm.band(); b.Title != "pricerth" || !b.Plain {
			t.Errorf("%s: band %+v", tt.name, b)
		}
	}
	if textNoConnection != "No connection to the trade site. Check the network and press the hotkey again." {
		t.Error("spec text")
	}
	// The band shows the item when one was read.
	vm := errorViewModel(errors.New("boom"), "")
	vm.item = rareRing()
	if b := vm.band(); b.Title != "Skull Whorl" {
		t.Errorf("band with item %+v", b)
	}
	// The raw error goes to Details under "Cause"; Details is the only action.
	vm = errorViewModel(fmt.Errorf("could not detect the current league: %w", dns), "")
	got := sectionsText(vm.details())
	want := []string{"# Cause",
		`Could not detect the current league: Get "https://www.pathofexile.com/api/leagues": dial tcp: lookup www.pathofexile.com: no such host.`,
		"# Keys", "I details", "Esc, Q or right click close"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("details:\n got %q\nwant %q", got, want)
	}
	if got := actionKeys(vm.actions()); got != "I Details >" {
		t.Errorf("actions %q", got)
	}
}

// Spec §6.4: the evidence counts the listings it can price, so the number
// and the prices that follow agree.
func TestEvidenceCountsPricedListings(t *testing.T) {
	unpriced := cl(9, price.StandingBetter) // compared, but its price is missing
	unpriced.Amount, unpriced.Divine = 0, 0
	res := &price.Result{Headline: div(7), Basis: price.BasisSimilar, Listings: 3, HeadlineSource: price.SourceTrade,
		Compared: sortByDivine([]price.Listing{cl(7, price.StandingBetter), cl(8, price.StandingSame), unpriced})}
	if got := final(res).answer().Asks.Rows; !reflect.DeepEqual(got, []askRow{{"Similar strength", 1, "8 div"}, {"Stronger", 1, "7 div"}}) {
		t.Errorf("%v", got)
	}
}

// Spec §9: a result with a Basis shows only its Cautions as cautions and only
// its Diagnostics in Details, even when both are empty; one without a Basis
// (an older build) shows its Warnings as cautions.
func TestBasisDecidesCautions(t *testing.T) {
	res := similarResult()
	res.Warnings = []string{"stat data unavailable: mods were not matched (offline)"}
	vm := final(res)
	if c := vm.answer().Cautions; len(c) != 0 {
		t.Errorf("warnings shown as cautions: %q", c)
	}
	for _, l := range sectionsText(vm.details()) {
		if strings.Contains(l, "tat data unavailable") {
			t.Errorf("warning in Details: %q", l)
		}
	}
	legacy := &price.Result{Headline: div(1.5), Listings: 14, HeadlineSource: price.SourceTrade,
		Warnings: []string{"stat data unavailable: mods were not matched (offline)"}}
	if c := final(legacy).answer().Cautions; !reflect.DeepEqual(c, []string{"Stat data unavailable: mods were not matched (offline)."}) {
		t.Errorf("legacy cautions %q", c)
	}
	// A result without a price has no Basis either (price.BasisNone is "no price, or a result
	// that predates the field"): its Cautions show and its Diagnostics are listed under Notes.
	noPrice := &price.Result{Rates: testRates,
		Cautions:    []string{"League auto-detected: Rise of the Abyssal."},
		Diagnostics: []string{"stat data unavailable: mods were not matched (offline)"}}
	noPrice.Warnings = append(append([]string{}, noPrice.Cautions...), noPrice.Diagnostics...)
	vm = final(noPrice)
	if vm.state() != stateNoPrice {
		t.Fatalf("no-price state %v", vm.state())
	}
	if c := vm.answer().Cautions; !reflect.DeepEqual(c, []string{"League auto-detected: Rise of the Abyssal."}) {
		t.Errorf("no-price cautions %q", c)
	}
	notes := sectionLines(vm.details(), "Notes")
	if !reflect.DeepEqual(notes, []string{"Stat data unavailable: mods were not matched (offline)."}) {
		t.Errorf("no-price Notes %q", notes)
	}
}

// Spec §8, Partial: a price so far is shown only with medium or high
// confidence, or from a market source; a low one (or none) keeps the waiting
// state with "Looking for closer matches…" and the trade search's progress.
func TestPartialHoldsLowConfidence(t *testing.T) {
	tests := []struct {
		name     string
		conf     price.Confidence
		note     string
		kind     answerKind
		numeral  string
		sentence string
		hint     string
	}{
		{"medium: shown", price.ConfidenceMedium, "refining…", answerPrice, "5", "", "Provisional price · Looking for closer matches…"},
		{"high: shown", price.ConfidenceHigh, "refining…", answerPrice, "5", "", "Provisional price · Looking for closer matches…"},
		{"low: held back", price.ConfidenceLow, "refining…", answerChecking, "", "Looking for closer matches…", ""},
		{"none counts as low", price.ConfidenceNone, "", answerChecking, "", "Looking for closer matches…", ""},
		{"low, with progress", price.ConfidenceLow, "exact: 0 listings — waiting 5s for the trade rate limit…", answerChecking, "",
			"Looking for closer matches…", "Waiting 5 s for the trade rate limit…"},
	}
	for _, tt := range tests {
		vm := newViewModel(rareRing(), "")
		vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(5),
			Listings: 2, Confidence: tt.conf, Note: tt.note}})
		a := vm.answer()
		if a.Kind != tt.kind || a.Numeral != tt.numeral || a.Sentence != tt.sentence || a.Hint != tt.hint {
			t.Errorf("%s: %+v", tt.name, a)
		}
	}
	// A market source's price is shown whatever the trade search has so far.
	vm := newViewModel(&parser.Item{Rarity: parser.RarityUnique, Name: "Kingsguard", BaseType: "Conqueror Plate"}, "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: ex(9), Confidence: price.ConfidenceLow}})
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceNinja, Estimate: ex(42)}})
	if a := vm.answer(); a.Kind != answerPrice || a.Numeral != "42" || a.Meaning != "poe.ninja price." {
		t.Errorf("market source: %+v", a)
	}
	// The final result is shown whatever its confidence.
	vm = newViewModel(rareRing(), "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(5), Confidence: price.ConfidenceLow}})
	vm.applyFinal(&price.Result{Headline: div(5), Basis: price.BasisAsks, Listings: 2, Confidence: price.ConfidenceLow,
		HeadlineSource: price.SourceTrade, Rates: testRates})
	if a := vm.answer(); a.Kind != answerPrice || a.Numeral != "5" {
		t.Errorf("final low: %+v", a)
	}
}

// The progress text is what the trade note says it is doing now, sentence-cased, with "5s"
// written "5 s"; "refining…" and "searching…" give no line.
func TestTradeProgress(t *testing.T) {
	tests := []struct{ note, want string }{
		{"waiting 5s for the trade rate limit…", "Waiting 5 s for the trade rate limit…"},
		{"waiting 5 s for the trade rate limit…", "Waiting 5 s for the trade rate limit…"},
		{"exact: 0 listings; totals: 3 listings — waiting 12s for the trade rate limit…", "Waiting 12 s for the trade rate limit…"},
		{"exact: 0 listings — searching…", ""},
		{"searching…", ""},
		{"refining…", ""},
		{"exact: 0 listings — relaxing the search…", "Relaxing the search…"},
		{"", ""},
	}
	for _, tt := range tests {
		vm := newViewModel(rareRing(), "")
		vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Note: tt.note}})
		if got := vm.tradeProgress(); got != tt.want {
			t.Errorf("%q: got %q, want %q", tt.note, got, tt.want)
		}
	}
	// The wait before the first search, in either form, is the waiting
	// sentence.
	for _, note := range []string{"waiting 12s for the trade rate limit…", "waiting 12 s for the trade rate limit…", "exact: 0 listings — waiting 12 s for the trade rate limit…"} {
		vm := newViewModel(rareRing(), "")
		vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Note: note}})
		if a := vm.answer(); a.Sentence != "Waiting 12 s for the trade rate limit…" {
			t.Errorf("%q: waiting sentence %q", note, a.Sentence)
		}
	}
	// Show one progress line, including the wait when known.
	vm := partialRing()
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: ex(980),
		Listings: 3, Confidence: price.ConfidenceMedium, Note: "waiting 5 s for the trade rate limit…"}})
	if a := vm.answer(); a.Kind != answerPrice || len(a.Evidence) > 0 || a.Trust.Show ||
		a.Hint != "Provisional price · Waiting 5 s for the trade rate limit…" {
		t.Errorf("partial with a wait: %+v", a)
	}
}

// Once a price so far has been shown, it stays with its meaning line until the final result; a
// later low-confidence update only brings its progress: no return to waiting, and an open panel
// stays open.
func TestPartialPriceStays(t *testing.T) {
	for _, later := range []price.SourceResult{
		{Source: price.SourceTrade, Pending: true, Estimate: ex(300), Listings: 2, Confidence: price.ConfidenceLow,
			Note: "waiting 5 s for the trade rate limit…"},
		{Source: price.SourceTrade, Pending: true, Note: "exact: 3 listings — waiting 5 s for the trade rate limit…"},
	} {
		vm := partialRing()
		vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: ex(980),
			Listings: 3, Confidence: price.ConfidenceMedium, Entries: vm.sources[0].Entries}, Basis: price.BasisSimilar, Like: 3})
		if !vm.togglePanel(panelListings) {
			t.Fatal("open Listings")
		}
		before := vm.answer()
		vm.applyUpdate(price.Update{Source: later})
		a := vm.answer()
		if vm.state() != statePartial || vm.Panel != panelListings {
			t.Errorf("%q: state %v, panel %v", later.Note, vm.state(), vm.Panel)
		}
		if a.Numeral != before.Numeral || a.Qualifier != before.Qualifier || a.Meaning != before.Meaning {
			t.Errorf("%q: the shown price changed: %q %q %q → %q %q %q", later.Note,
				before.Qualifier, before.Numeral, before.Meaning, a.Qualifier, a.Numeral, a.Meaning)
		}
		if a.Hint != "Provisional price · Waiting 5 s for the trade rate limit…" {
			t.Errorf("%q: progress %q", later.Note, a.Hint)
		}
	}
	// A later confident price replaces it.
	vm := partialRing()
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: ex(700),
		Listings: 5, Confidence: price.ConfidenceHigh}})
	if a := vm.answer(); a.Numeral != "700" {
		t.Errorf("a newer confident price: %q", a.Numeral)
	}
}

func TestPartialTradeBounds(t *testing.T) {
	vm := newViewModel(rareRing(), "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Total: 124}})
	if a := vm.answer(); a.Kind != answerChecking || a.Sentence != "124 listings found · Checking prices…" {
		t.Fatalf("no progress while fetching prices: %+v", a)
	}
	u := price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true,
		Estimate: ex(32), Listings: 2, Confidence: price.ConfidenceLow}, Basis: price.BasisBelow}
	vm.applyUpdate(u)
	a := vm.answer()
	if a.Kind != answerPrice || a.Qualifier != "under" || a.Numeral != "32" ||
		!strings.Contains(a.Hint, "Provisional · 2 listings") || !strings.Contains(a.Meaning, "stronger") || vm.provisional() {
		t.Fatalf("missing provisional ceiling: %+v", a)
	}
	u.Source.Estimate, u.Source.Listings = ex(80), 1
	vm.applyUpdate(u)
	if vm.answer().Numeral != "32" {
		t.Fatal("one listing displaced the provisional ceiling")
	}
	vm = newViewModel(rareRing(), "")
	vm.applyUpdate(u)
	if vm.state() != stateWaiting || !vm.provisional() {
		t.Fatal("showed a one-listing estimate")
	}
	u.Source.Listings, u.Basis, u.Like = 2, price.BasisSimilar, 2
	vm.applyUpdate(u)
	if vm.state() != statePartial || !strings.Contains(vm.answer().Meaning, "2 close matches") {
		t.Fatalf("did not show the two close matches: %+v", vm.answer())
	}
	u.Source.Estimate, u.Source.Confidence = ex(40), price.ConfidenceMedium
	vm.applyUpdate(u)
	u.Source.Estimate, u.Source.Confidence = ex(55), price.ConfidenceLow
	vm.applyUpdate(u)
	if vm.answer().Numeral != "40" {
		t.Fatal("weaker estimate replaced a better supported price")
	}
}

// A partial price reads like a final one: its update's Basis and Like give the same qualifier
// and meaning line; without a Basis, the asks.
func TestPartialReadsLikeFinal(t *testing.T) {
	tests := []struct {
		basis     price.Basis
		like      int
		qualifier string
		meaning   string
	}{
		{price.BasisSimilar, 4, "about", "4 close matches"},
		{price.BasisSimilar, 0, "about", "No close matches. Using the nearest 8 listings."},
		{price.BasisBelow, 0, "under", "The closest items are stronger than yours."},
		{price.BasisAbove, 0, "over", "The closest items are weaker than yours."},
		{price.BasisAsks, 0, "about", "Cheapest asking prices of 8 listings."},
		{price.BasisNone, 0, "about", "Cheapest asking prices of 8 listings."},
	}
	for _, tt := range tests {
		vm := newViewModel(rareRing(), "")
		vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(7.7),
			Listings: 8, Confidence: price.ConfidenceMedium}, Basis: tt.basis, Like: tt.like, ConfidenceReason: "few listings as good as yours"})
		a := vm.answer()
		if a.Qualifier != tt.qualifier || a.Meaning != tt.meaning {
			t.Errorf("%q like %d: %q / %q", tt.basis, tt.like, a.Qualifier, a.Meaning)
		}
		// The same numbers as a final result read the same.
		f := final(&price.Result{Headline: div(7.7), Basis: tt.basis, Like: tt.like, Listings: 8, HeadlineSource: price.SourceTrade,
			Confidence: price.ConfidenceMedium, Rates: testRates})
		if fa := f.answer(); fa.Qualifier != a.Qualifier || fa.Meaning != a.Meaning {
			t.Errorf("%q: partial %q / %q, final %q / %q", tt.basis, a.Qualifier, a.Meaning, fa.Qualifier, fa.Meaning)
		}
	}
}

func TestNoDuplicateConfidenceExplanation(t *testing.T) {
	res := similarResult()
	res.Like = 0
	res.Listings = 12
	for _, s := range []string{"12 similar listings", "no listing close to yours"} {
		res.ConfidenceReason = s
		if got := final(res).trustReason(price.BasisSimilar); got != "" {
			t.Errorf("repeated: %q", got)
		}
	}
	res.ConfidenceReason = "a similar item is not selling"
	if got := final(res).trustReason(price.BasisSimilar); got != res.ConfidenceReason {
		t.Errorf("lost reason: %q", got)
	}
}

func TestWideEquipmentRangeAndLocalCraftHint(t *testing.T) {
	r := similarResult()
	r.Mine = &price.ItemSummary{Class: "Body Armours", Rarity: "Rare", ItemLevel: 78}
	r.Low, r.High = div(4.16), div(9.17)
	vm := final(r)
	vm.crafts, vm.targets = true, true
	vm.item = &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, ItemLevel: 78, Properties: map[string]float64{"Energy Shield": 521}}
	if got := vm.answer().Trust.Reason; got != "Wide estimate · 4.2–9.2 div" {
		t.Fatal(got)
	}
	vm.Unit = price.UnitExalted
	if got := vm.answer().Trust.Reason; !strings.Contains(got, "ex") || strings.Contains(got, "div") {
		t.Fatal(got)
	}
	if title, hint := vm.priceAdvice(); title != "Check craft value" || !strings.Contains(hint, "Greater Iron Rune") || !strings.Contains(hint, "521 →") {
		t.Fatal(title, hint)
	}
}
