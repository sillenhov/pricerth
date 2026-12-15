package price

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// MostlyListedPercent is the share of the estimate window that must be listed
// in one currency other than the shown unit for the "mostly listed at" note
// (e.g. every listing at "1 alch" shown as "0.68 exalted").
const MostlyListedPercent = 60

// pricedListing is a listing with its value in the estimate's unit.
type pricedListing struct {
	value float64       // in the unit the estimate is computed in
	raw   listing       // amount and currency as listed (per unit for stacks)
	skip  ListingStatus // set when the listing is excluded before the estimate (incomparable)
}

// usedListings returns the listings whose status is used (the estimate
// window), cheapest first by value.
func usedListings(ls []pricedListing, status []ListingStatus) []listing {
	var used []pricedListing
	for i, l := range ls {
		if status[i] == ListingUsed {
			used = append(used, l)
		}
	}
	sort.SliceStable(used, func(i, j int) bool { return used[i].value < used[j].value })
	out := make([]listing, len(used))
	for i, l := range used {
		out[i] = l.raw
	}
	return out
}

// mostlyListedNote is "mostly listed at A–B <name>" (or "… at A <name>")
// when at least MostlyListedPercent of win is listed in one currency other
// than unit; otherwise "".
func (r *runner) mostlyListedNote(win []listing, unit Unit) string {
	by := map[string][]float64{}
	best := ""
	for _, l := range win {
		c := normalizeCurrency(l.Currency)
		by[c] = append(by[c], l.Amount)
		if len(by[c]) > len(by[best]) {
			best = c
		}
	}
	n := len(by[best])
	if n == 0 || best == string(unit) || n*100 < MostlyListedPercent*len(win) {
		return ""
	}
	a, b := plainNumber(slices.Min(by[best])), plainNumber(slices.Max(by[best]))
	name := r.currencyName(best)
	if a == b {
		return fmt.Sprintf("mostly listed at %s %s", a, name)
	}
	return fmt.Sprintf("mostly listed at %s–%s %s", a, b, name)
}

// currencyName is the display name of a trade currency id, or the id.
func (r *runner) currencyName(id string) string {
	if r.game != nil {
		if n := r.game.CurrencyName(id); n != "" {
			return n
		}
	}
	return id
}

// plainNumber formats a listed amount compactly: "1", "8", "2.5", "0.05".
func plainNumber(v float64) string {
	switch {
	case v >= 100:
		return strconv.FormatFloat(math.Round(v), 'f', 0, 64)
	case v >= 0.1:
		s := strings.TrimRight(strconv.FormatFloat(v, 'f', 2, 64), "0")
		return strings.TrimSuffix(s, ".")
	}
	return smallNumber(v)
}
