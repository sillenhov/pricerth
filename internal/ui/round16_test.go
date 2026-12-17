package ui

import (
	"reflect"
	"slices"
	"testing"

	"pricerth/internal/price"
)

// Why a headline is a bound comes from its own field, Result.BoundKind / BoundReason (and the
// same on an Update); every string in Result.Cautions is an ordinary caution. Nothing is
// inferred from a caution's position, its text, BetterBound or the headline's source.

const (
	r16Better     = "A clearly better item is listed at 3 divine."
	r16Floor      = "None is listed with 3 sockets: priced from ones with fewer."
	r16Ceiling    = "None is listed at level 19: priced from higher-level gems."
	r16Aggregator = "poe.ninja prices this item without its extra socket: treat it as a floor."
	r16NoListing  = "The closest items are weaker than yours."
	r16Closest    = "The closest items are stronger than yours."
)

// Six independent cautions.
var r16Cautions = []string{
	`1 mod is not in the price: "Grants 1 additional Skill Slot".`,
	"Mod data could not be loaded: no mod is in the price.",
	"Closer searches were skipped (rate limit). Try again in a minute.",
	"The trade search did not finish in time.",
	"A similar item has sat unsold for 3 d at 4 divine.",
	"config.json has a mistake; see Details.",
}

// r16Kinds are the bounds as the backend sends them, and none.
var r16Kinds = []struct {
	name   string
	kind   price.BoundKind
	reason string
	basis  price.Basis
	source string
}{
	{"better", price.BoundBetter, r16Better, price.BasisBelow, price.SourceTrade},
	{"search floor", price.BoundSearch, r16Floor, price.BasisAbove, price.SourceTrade},
	{"search ceiling", price.BoundSearch, r16Ceiling, price.BasisBelow, price.SourceTrade},
	{"aggregator", price.BoundAggregator, r16Aggregator, price.BasisAbove, price.SourceNinja},
	{"none, under", price.BoundNone, "", price.BasisBelow, price.SourceTrade},
	{"none, over", price.BoundNone, "", price.BasisAbove, price.SourceTrade},
}

// r16Result is a final result for the rare ring at head.
func r16Result(head price.Amount, kind price.BoundKind, reason string, basis price.Basis, source string, cautions []string) *price.Result {
	return &price.Result{Headline: head, Basis: basis, HeadlineSource: source, Confidence: price.ConfidenceLow,
		ConfidenceReason: "few listings like yours", Listings: 4, BoundKind: kind, BoundReason: reason,
		Cautions: cautions, Rates: testRates,
		Sources: []price.SourceResult{{Source: source, Estimate: head, Listings: 4, Confidence: price.ConfidenceLow}}}
}

// detailsCautions are the lines of Details' Cautions section.
func detailsCautions(vm *viewModel) []string {
	var out []string
	for _, s := range vm.details() {
		if s.Heading == "Cautions" {
			for _, l := range s.Lines {
				out = append(out, l.Cells...)
			}
		}
	}
	return out
}

// Every caution is shown, in the answer or in Details, whatever the bound
// and whatever the price (I1: under 1 exalted the first one was lost).
func TestEveryCautionShown(t *testing.T) {
	for _, k := range r16Kinds {
		for _, head := range []price.Amount{ex(0.6), ex(5)} {
			for _, c := range r16Cautions {
				vm := final(r16Result(head, k.kind, k.reason, k.basis, k.source, []string{c}))
				a := vm.answer()
				if !slices.Contains(a.Cautions, c) && !slices.Contains(detailsCautions(vm), c) {
					t.Errorf("%s at %v: %q shown nowhere (answer %q)", k.name, head, c, a.Cautions)
				}
			}
			// All six: the answer shows the first and folds the rest; Details
			// lists all of them; the bound's sentence is in neither list.
			vm := final(r16Result(head, k.kind, k.reason, k.basis, k.source, r16Cautions))
			a := vm.answer()
			if want := []string{r16Cautions[0], "5 more in Details."}; !reflect.DeepEqual(a.Cautions, want) {
				t.Errorf("%s at %v: answer cautions %q", k.name, head, a.Cautions)
			}
			if got := detailsCautions(vm); !reflect.DeepEqual(got, r16Cautions) {
				t.Errorf("%s at %v: Details cautions %q", k.name, head, got)
			}
		}
	}
}

// Each kind of bound at 5 exalted and under 1 exalted.
func TestBoundKinds(t *testing.T) {
	tests := []struct {
		kind                       int // index in r16Kinds
		head                       price.Amount
		qualifier, numeral         string
		meaning, meaningNext, line string
	}{
		{0, ex(5), "under", "5", r16Better, "", ""},
		{0, ex(0.6), "under", "1", textReviewFloor, r16Better, ""},
		{1, ex(5), "over", "5", r16NoListing, "", r16Floor},
		{1, ex(0.6), "over", "0.6", r16NoListing, "", r16Floor}, // "over" is never floored
		{2, ex(5), "under", "5", r16Closest, "", r16Ceiling},
		{2, ex(0.6), "under", "1", textReviewFloor, r16Closest, ""}, // no price to bound
		{3, ex(5), "over", "5", r16Aggregator, "", ""},
		{3, ex(0.6), "over", "0.6", r16Aggregator, "", ""},
		{4, ex(5), "under", "5", r16Closest, "", ""},
		{4, ex(0.6), "under", "1", textReviewFloor, r16Closest, ""},
		{5, ex(5), "over", "5", r16NoListing, "", ""},
	}
	for _, tt := range tests {
		k := r16Kinds[tt.kind]
		a := final(r16Result(tt.head, k.kind, k.reason, k.basis, k.source, []string{r16Cautions[0]})).answer()
		if a.Qualifier != tt.qualifier || a.Numeral != tt.numeral || a.Meaning != tt.meaning ||
			a.MeaningNext != tt.meaningNext || a.Bound != tt.line {
			t.Errorf("%s at %v:\n got %q %q / %q / next %q / line %q\nwant %q %q / %q / next %q / line %q", k.name, tt.head,
				a.Qualifier, a.Numeral, a.Meaning, a.MeaningNext, a.Bound,
				tt.qualifier, tt.numeral, tt.meaning, tt.meaningNext, tt.line)
		}
		if !reflect.DeepEqual(a.Cautions, []string{r16Cautions[0]}) {
			t.Errorf("%s at %v: cautions %q", k.name, tt.head, a.Cautions)
		}
	}
}

// Nothing is inferred without a BoundKind: not from BetterBound, the
// headline's source or a caution worded like a bound (rule 6).
func TestBoundNotInferred(t *testing.T) {
	res := r16Result(ex(5), price.BoundNone, "", price.BasisBelow, price.SourceTrade, []string{r16Better, r16Cautions[0]})
	res.BetterBound = true
	a := final(res).answer()
	if a.Meaning != r16Closest || a.Bound != "" || !reflect.DeepEqual(a.Cautions, []string{r16Better, r16Cautions[0]}) {
		t.Errorf("better without a kind: %q / %q / %q", a.Meaning, a.Bound, a.Cautions)
	}
	res = r16Result(ex(5), price.BoundNone, "", price.BasisAbove, price.SourceNinja, []string{r16Aggregator})
	a = final(res).answer()
	if a.Meaning != r16NoListing || a.Bound != "" || !reflect.DeepEqual(a.Cautions, []string{r16Aggregator}) {
		t.Errorf("aggregator without a kind: %q / %q / %q", a.Meaning, a.Bound, a.Cautions)
	}
	res = r16Result(ex(5), price.BoundNone, "", price.BasisAbove, price.SourceTrade, []string{r16Floor})
	a = final(res).answer()
	if a.Meaning != r16NoListing || a.Bound != "" || !reflect.DeepEqual(a.Cautions, []string{r16Floor}) {
		t.Errorf("floor text without a kind: %q / %q / %q", a.Meaning, a.Bound, a.Cautions)
	}
}

// While the check runs, an update with a bound reads as the final result
// would (rule 5).
func TestBoundOnUpdate(t *testing.T) {
	for _, k := range r16Kinds {
		for _, head := range []price.Amount{ex(0.6), ex(5)} {
			vm := newViewModel(rareRing(), "")
			vm.applyUpdate(price.Update{Source: price.SourceResult{Source: k.source, Pending: true, Estimate: head, Listings: 4,
				Confidence: price.ConfidenceMedium}, Basis: k.basis, BoundKind: k.kind, BoundReason: k.reason})
			vm.Rates = testRates
			a := vm.answer()
			f := final(r16Result(head, k.kind, k.reason, k.basis, k.source, nil)).answer()
			if a.Kind != answerPrice || a.Qualifier != f.Qualifier || a.Meaning != f.Meaning || a.MeaningNext != f.MeaningNext ||
				a.Bound != f.Bound {
				t.Errorf("%s at %v: update %q / %q / next %q / line %q, final %q / %q / next %q / line %q", k.name, head,
					a.Qualifier, a.Meaning, a.MeaningNext, a.Bound, f.Qualifier, f.Meaning, f.MeaningNext, f.Bound)
			}
		}
	}
	// A later update that cannot be shown keeps the bound of the one shown.
	vm := newViewModel(rareRing(), "")
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: ex(5), Listings: 4,
		Confidence: price.ConfidenceMedium}, Basis: price.BasisAbove, BoundKind: price.BoundSearch, BoundReason: r16Floor})
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Note: "exact: 0 listings"}})
	vm.Rates = testRates
	if a := vm.answer(); a.Bound != r16Floor {
		t.Errorf("kept: %+v", a)
	}
}
