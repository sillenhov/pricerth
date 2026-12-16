package ui

import (
	"math"
	"time"

	"pricerth/internal/numfmt"
	"pricerth/internal/price"
)

// Number, unit and age formatting (overlay spec §5): thin wrappers over
// internal/numfmt, which holds the rules for the overlay and the craft
// advisor alike. Pure; no GTK.

// Precisions (spec §5): an estimate (a price worked out from listings) has
// two significant digits, a quoted price (an ask, a market price, a rate)
// three, and a whole one below 100,000 is printed in full; a quoted price
// shown in another currency than it was quoted in is converted, three
// digits and never in full.
const (
	sigEstimate  = numfmt.SigEstimate
	sigQuoted    = numfmt.SigQuoted
	sigConverted = numfmt.SigConverted
)

// shownSig is the precision of an amount of precision sig that was, or was
// not, converted from the currency it was quoted in: a converted quoted
// price is an estimate of it, never printed in full (spec §5).
func shownSig(sig int, converted bool) int {
	if converted && sig == sigQuoted {
		return sigConverted
	}
	return sig
}

// fmtNum formats v with sig significant digits (numfmt.Num): fmtNum(1371, 2)
// is "1,400", fmtNum(1375, 3) "1,375", fmtNum(7.44, 3) "7.44".
func fmtNum(v float64, sig int) string { return numfmt.Num(v, sig) }

// percentNarrow is a match for a narrow column: "61%", never "100%" below a
// full match nor "0%" above none (numfmt.PercentNarrow).
func percentNarrow(p float64) string { return numfmt.PercentNarrow(p) }

// count is a count with thousands separators: "1,379".
func count(n int) string { return numfmt.Count(n) }

// thousands formats n with "," separators: 1234567 -> "1,234,567".
func thousands(n int64) string { return numfmt.Thousands(n) }

// shortUnit is the unit as written in rows and sentences: "div", "ex", "chaos".
func shortUnit(u price.Unit) string { return numfmt.Short(numfmt.Unit(u)) }

// unitOrder is the order of the units in the "other units" column.
var unitOrder = []price.Unit{price.UnitDivine, price.UnitExalted, price.UnitChaos}

// smallerUnit is the next smaller unit (spec §5: divine, then chaos, then
// exalted), as numfmt applies it.
var smallerUnit = map[price.Unit]price.Unit{price.UnitDivine: price.UnitChaos, price.UnitChaos: price.UnitExalted}

// minShown is the smallest value of a unit that is printed in it (spec §5).
const minShown = numfmt.MinShown

// money is an amount as printed: the number and the unit it is in, after
// the 0.01 rule. Per says the number reads the other way round ("228 per
// exalted").
type money struct {
	Num  string
	Unit price.Unit
	Per  bool
}

func (m money) nf() numfmt.Money {
	return numfmt.Money{Num: m.Num, Unit: numfmt.Unit(m.Unit), Per: m.Per}
}

func fromNF(m numfmt.Money) money { return money{Num: m.Num, Unit: price.Unit(m.Unit), Per: m.Per} }

// String is the short form for rows and sentences: "7 div", "228 per ex".
func (m money) String() string { return m.nf().String() }

// unitShort is the unit as written in a row's unit column.
func (m money) unitShort() string { return m.nf().UnitShort() }

// word is the unit word next to the headline numeral: "divine", "per
// exalted".
func (m money) word() string { return m.nf().Word() }

// converter is r as a numfmt.Converter.
func converter(r price.Rates) numfmt.Converter {
	return func(v float64, from, to numfmt.Unit) (float64, bool) {
		c, ok := r.Convert(price.Amount{Value: v, Unit: price.Unit(from)}, price.Unit(to))
		return c.Value, ok
	}
}

// toMoney formats a with precision sig (numfmt.ToMoney): under 0.01 of its
// unit it moves to a smaller one, or reads the other way round.
func toMoney(a price.Amount, sig int, r price.Rates) money {
	return fromNF(numfmt.ToMoney(a.Value, numfmt.Unit(a.Unit), sig, converter(r)))
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// joinMoney joins prices for a sentence: "7, 8 and 10 div" when they share a
// unit, else each with its own ("0.12 chaos and 0.02 div").
func joinMoney(ms []money) string {
	nf := make([]numfmt.Money, len(ms))
	for i, m := range ms {
		nf[i] = m.nf()
	}
	return numfmt.JoinMoney(nf)
}

// unitLink is one line of the other units: "1,400 ex", clickable to switch.
type unitLink struct {
	Text string
	Unit price.Unit
}

// otherUnits is a in the two other units, divine, exalted, chaos order
// (numfmt.OtherUnits). A unit without a usable rate, or whose value would be
// under 0.01, is left out.
func otherUnits(a price.Amount, sig int, r price.Rates) []unitLink {
	var out []unitLink
	for _, m := range numfmt.OtherUnits(a.Value, numfmt.Unit(a.Unit), sig, converter(r)) {
		out = append(out, unitLink{Text: m.String(), Unit: price.Unit(m.Unit)})
	}
	return out
}

// ageShort is a listing's age: "now", "12 min", "14 h", "3 d".
func ageShort(d time.Duration) string { return numfmt.Age(d) }

// joinAnd joins "7", "8", "10" as "7, 8 and 10".
func joinAnd(items []string) string { return numfmt.JoinAnd(items) }

// sentence makes s a sentence: trimmed, first letter capitalised (names like
// poe.ninja excepted), ending in a full stop unless it already ends one.
func sentence(s string) string { return numfmt.Sentence(s) }

// capitalise upper-cases the first letter of s.
func capitalise(s string) string { return numfmt.Capitalise(s) }

// plural is "1 listing" / "1,379 listings".
func plural(n int, one, many string) string { return numfmt.Plural(n, one, many) }
