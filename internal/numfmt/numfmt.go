// Package numfmt holds the overlay's number, money, count and age rules
// (overlay spec §5), shared by the overlay and the craft advisor. It imports
// no pricerth package: amounts are a value and a unit, and conversions come
// from the caller as a Converter.
package numfmt

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Precisions (spec §5): the sig argument of Num, ToMoney and OtherUnits.
const (
	// SigEstimate is a price worked out from listings (an estimate, a value,
	// a net): two significant digits.
	SigEstimate = 2
	// SigQuoted is a price as quoted (a listing's ask, a market price, a
	// rate, a cost), shown in the currency it was quoted in: up to three
	// significant digits, and a whole number below 100,000 in full, as the
	// trade site shows it ("1,375 ex").
	SigQuoted = 3
	// SigConverted is a quoted price shown in another currency than it was
	// quoted in: three significant digits, never in full; converted, it is
	// an estimate ("1,960 ex" for 10 div at 195.8). A precision class, not a
	// digit count.
	SigConverted = -SigQuoted
)

// MinShown is the smallest value of a unit that is printed in it.
const MinShown = 0.01

// wholeQuotedMax is where a whole quoted price stops being printed in full.
const wholeQuotedMax = 100000

// Bounds of a printable number: anything outside is not a price ("–").
const (
	minPrintable = 1e-9
	maxPrintable = 1e15
)

// Unit is a currency.
type Unit string

// The currencies prices are shown in.
const (
	Divine  Unit = "divine"
	Exalted Unit = "exalted"
	Chaos   Unit = "chaos"
)

// order is the order of the units in the "other units" column.
var order = []Unit{Divine, Exalted, Chaos}

// smaller is the next smaller unit (divine, then chaos, then exalted).
var smaller = map[Unit]Unit{Divine: Chaos, Chaos: Exalted}

// Converter converts v from one unit to another; ok is false without a rate.
// A nil Converter has no rates.
type Converter func(v float64, from, to Unit) (float64, bool)

func (c Converter) convert(v float64, from, to Unit) (float64, bool) {
	if c == nil {
		return 0, false
	}
	r, ok := c(v, from, to)
	return r, ok && finite(r)
}

// Num formats v with sig significant digits (SigEstimate, SigQuoted or
// SigConverted; another positive sig is that many digits), trailing zeros
// dropped, thousands separators and never an exponent: Num(1371, 2) is
// "1,400", Num(7.44, 3) "7.44", Num(7, 2) "7". A whole number below 100,000
// at SigQuoted is printed in full: Num(1375, 3) is "1,375". Negative,
// non-finite, vanishingly small and absurdly large values print as "–".
//
// SigConverted is a sentinel, -SigQuoted: a negative sig is not a digit
// count but "converted", |sig| digits never printed in full. Pass one of
// the three constants; a count computed by the caller that turns out
// negative is silently read as converted.
func Num(v float64, sig int) string {
	switch {
	case v == 0:
		return "0"
	case math.IsNaN(v) || math.IsInf(v, 0) || v < minPrintable || v >= maxPrintable:
		return "–"
	}
	if sig == SigQuoted && v < wholeQuotedMax {
		if r := math.Round(v); r >= 1 && math.Abs(v-r) < 1e-9*r {
			return groupThousands(strconv.FormatInt(int64(r), 10))
		}
	}
	if sig < 0 {
		sig = -sig
	}
	if sig < 1 {
		sig = 1
	}
	// The 'e' format rounds to sig digits with the carry done right
	// (9.996 → "1.00e+01"); the digits are then placed without float maths.
	e := strconv.FormatFloat(v, 'e', sig-1, 64)
	mant, expPart, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	exp, _ := strconv.Atoi(expPart)
	var intPart, frac string
	switch {
	case exp >= len(digits)-1:
		intPart = digits + strings.Repeat("0", exp-(len(digits)-1))
	case exp >= 0:
		intPart, frac = digits[:exp+1], digits[exp+1:]
	default:
		intPart, frac = "0", strings.Repeat("0", -exp-1)+digits
	}
	frac = strings.TrimRight(frac, "0")
	intPart = groupThousands(intPart)
	if frac == "" {
		return intPart
	}
	return intPart + "." + frac
}

// converted is sig for a value that is no longer as quoted.
func converted(sig int) int {
	if sig == SigQuoted {
		return SigConverted
	}
	return sig
}

// groupThousands puts "," between groups of three digits.
func groupThousands(digits string) string {
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}

// Count is a count with thousands separators: "1,379".
func Count(n int) string { return Thousands(int64(n)) }

// Thousands formats n with "," separators: 1234567 -> "1,234,567". Safe for
// every int64, including math.MinInt64.
func Thousands(n int64) string {
	sign, u := "", uint64(n)
	if n < 0 {
		sign, u = "-", uint64(-(n+1))+1 // |n| without overflowing for MinInt64
	}
	s := strconv.FormatUint(u, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// Short is the unit as written in rows and sentences: "div", "ex", "chaos";
// another unit as it is.
func Short(u Unit) string {
	switch u {
	case Divine:
		return "div"
	case Exalted:
		return "ex"
	case Chaos:
		return "chaos"
	}
	return string(u)
}

// Money is an amount as printed: the number and the unit it is in, after
// the 0.01 rule. Per says the number reads the other way round ("228 per
// exalted").
type Money struct {
	Num  string
	Unit Unit
	Per  bool
}

// String is the short form for rows and sentences: "7 div", "228 per ex".
func (m Money) String() string {
	u := m.UnitShort()
	if u == "" {
		return m.Num
	}
	return m.Num + " " + u
}

// UnitShort is the unit as written in a row's unit column: "div", "per ex".
func (m Money) UnitShort() string {
	if m.Per {
		return "per " + Short(m.Unit)
	}
	return Short(m.Unit)
}

// Word is the unit word next to a headline numeral: "divine", "per
// exalted".
func (m Money) Word() string {
	if m.Per {
		return "per " + string(m.Unit)
	}
	return string(m.Unit)
}

// ToMoney formats v of unit u with precision sig. A value under 0.01 of its
// unit is given in the next smaller unit that reaches 0.01 (with conv);
// when even exalted (or, without a rate, its own unit) is under 0.01, it
// reads the other way round. A value moved to another unit, or turned round,
// is no longer as quoted: SigQuoted becomes SigConverted. sig is one of
// SigEstimate, SigQuoted and SigConverted; a negative sig is read as
// converted, as in Num.
func ToMoney(v float64, u Unit, sig int, conv Converter) Money {
	moved := false
	for v > 0 && v < MinShown {
		next, ok := smaller[u]
		if !ok {
			break
		}
		c, ok := conv.convert(v, u, next)
		if !ok {
			break
		}
		v, u, moved = c, next, true
	}
	if moved {
		sig = converted(sig)
	}
	if v > 0 && v < MinShown {
		return Money{Num: Num(1/v, converted(sig)), Unit: u, Per: true}
	}
	return Money{Num: Num(v, sig), Unit: u}
}

// JoinMoney joins prices for a sentence: "7, 8 and 10 div" when they share a
// unit, else each with its own ("0.12 chaos and 0.02 div").
func JoinMoney(ms []Money) string {
	same := len(ms) > 0
	for _, m := range ms {
		same = same && !m.Per && m.Unit == ms[0].Unit
	}
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = m.String()
		if same {
			parts[i] = m.Num
		}
	}
	s := JoinAnd(parts)
	if same && Short(ms[0].Unit) != "" {
		s += " " + Short(ms[0].Unit)
	}
	return s
}

// OtherUnits is v of unit u in the two other units, divine, exalted, chaos
// order. They are conversions, so a SigQuoted value is shown at
// SigConverted. A unit without a usable rate, or whose value would be under
// 0.01, is left out.
func OtherUnits(v float64, u Unit, sig int, conv Converter) []Money {
	if v == 0 {
		return nil
	}
	var out []Money
	for _, to := range order {
		if to == u {
			continue
		}
		c, ok := conv.convert(v, u, to)
		if !ok || c < MinShown {
			continue
		}
		out = append(out, Money{Num: Num(c, converted(sig)), Unit: to})
	}
	return out
}

// Percent is a share p (0..1) as a whole percentage: "34%". A share above 0
// is never "0%" ("under 1%") and one below 1 never "100%" ("over 99%").
// NaN prints as "–".
func Percent(p float64) string {
	switch {
	case math.IsNaN(p):
		return "–"
	case p <= 0:
		return "0%"
	case p < 0.005:
		return "under 1%"
	case p >= 0.995 && p < 1:
		return "over 99%"
	}
	return strconv.FormatFloat(math.Round(p*100), 'f', 0, 64) + "%"
}

// PercentNarrow is Percent for a narrow column (a listing's match), in
// plain numbers: a share below 1 that would round to "100%" reads "99%", one
// above 0 that would round to "0%" reads "1%". NaN prints as "–".
func PercentNarrow(p float64) string {
	switch {
	case math.IsNaN(p):
		return "–"
	case p <= 0:
		return "0%"
	case p < 0.01:
		return "1%"
	case p > 0.99 && p < 1:
		return "99%"
	}
	return strconv.FormatFloat(math.Round(p*100), 'f', 0, 64) + "%"
}

// Age is a listing's age: "now", "12 min", "14 h", "3 d". Hours run up to
// two days, so "26 h" reads as just over a day.
func Age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d/time.Hour))
	}
	return fmt.Sprintf("%d d", int(d/(24*time.Hour)))
}

// JoinAnd joins "7", "8", "10" as "7, 8 and 10".
func JoinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// lowerNames are names that keep their lower-case first letter at the start
// of a sentence.
var lowerNames = []string{"poe.ninja", "poe2scout"}

// Sentence makes s a sentence: trimmed, first letter capitalised (names like
// poe.ninja excepted), ending in a full stop unless it already ends a
// sentence. "" stays "".
func Sentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	keep := false
	for _, n := range lowerNames {
		keep = keep || strings.HasPrefix(s, n)
	}
	if !keep {
		s = Capitalise(s)
	}
	if !strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "?") && !strings.HasSuffix(s, "!") && !strings.HasSuffix(s, "…") {
		s += "."
	}
	return s
}

// Capitalise upper-cases the first letter of s.
func Capitalise(s string) string {
	if s == "" {
		return s
	}
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

// Plural is "1 listing" / "1,379 listings".
func Plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return Count(n) + " " + many
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
