package craft

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"pricerth/internal/htc"
)

// slotRe is a numeric slot of an upstream template: a "#", or a number upstream baked in from the
// modifier's first tier ("Adds 1 to # Lightning damage to Attacks"), with its written sign.
var slotRe = regexp.MustCompile(`[+-]?(?:#|\d+(?:\.\d+)?)`)

// slotsFor picks the slots of template that take the ranges, by the first case of spec §4.5 that fits:
//  1. one "#" per range: the "#" slots;
//  2. as many numeric slots as ranges: every slot, so a baked number is replaced too;
//  3. no "#" and every range fixed: none (the text is printed as it is).
//
// ok is false otherwise (case 4: the text is not known).
func slotsFor(template string, ranges [][2]float64) (slots [][]int, ok bool) {
	all := slotRe.FindAllStringIndex(template, -1)
	var hashes [][]int
	for _, s := range all {
		if strings.Contains(template[s[0]:s[1]], "#") {
			hashes = append(hashes, s)
		}
	}
	switch {
	case len(hashes) == len(ranges):
		return hashes, true
	case len(all) == len(ranges):
		return all, true
	case len(hashes) == 0:
		for _, r := range ranges {
			if r[0] != r[1] {
				return nil, false
			}
		}
		return nil, true
	}
	return nil, false
}

// fill writes template with each chosen slot replaced by write(sign, range), sign being the "+" or "-"
// written before the slot (0 for none).
func fill(template string, ranges [][2]float64, write func(sign byte, lo, hi float64) string) (string, bool) {
	slots, ok := slotsFor(template, ranges)
	if !ok {
		return "", false
	}
	var b strings.Builder
	last := 0
	for i, s := range slots {
		b.WriteString(template[last:s[0]])
		var sign byte
		if c := template[s[0]]; c == '+' || c == '-' {
			sign = c
		}
		lo, hi := ranges[i][0], ranges[i][1]
		if lo > hi {
			lo, hi = hi, lo
		}
		b.WriteString(write(sign, lo, hi))
		last = s[1]
	}
	b.WriteString(template[last:])
	return b.String(), true
}

// rollLines renders a roll's lines as the game's advanced copy writes them: each value as
// "{mid}({min}-{max})", a fixed range as its number alone ("+28(26-30)% to Fire Resistance").
func rollLines(r *htc.Roll) (lines []string, ok bool) { return rolledLines(r, middle) }

type rollValue func(lo, hi float64) float64

func rolledLines(r *htc.Roll, pick rollValue) ([]string, bool) {
	s, ok := fill(r.Text, r.Ranges, func(sign byte, lo, hi float64) string {
		v := pick(lo, hi)
		if lo == hi {
			return signed(sign, v)
		}
		return signed(sign, v) + "(" + hint(lo, hi, "-") + ")"
	})
	if !ok {
		return nil, false
	}
	return strings.Split(s, "\n"), true
}

// rollText renders a roll as the parser normalises it: the middle values, no ranges, "\n" between the
// lines of a hybrid ("+28% to Fire Resistance").
func rollText(r *htc.Roll) (string, bool) {
	return fill(r.Text, r.Ranges, func(sign byte, lo, hi float64) string {
		if lo == hi {
			return signed(sign, lo)
		}
		return signed(sign, middle(lo, hi))
	})
}

// rangeText renders a template with each slot's range ("+(26–30)% to Fire Resistance", en dash), for
// the most likely gain whose tiers merge into one range.
func rangeText(template string, ranges [][2]float64) (string, bool) {
	return fill(template, ranges, func(sign byte, lo, hi float64) string {
		if lo == hi {
			return signed(sign, lo)
		}
		s := "(" + hint(lo, hi, "–") + ")"
		if sign != 0 {
			if hi > 0 {
				return "+" + s
			}
			return "-" + s
		}
		return s
	})
}

// signed writes |v|, with the value's sign when the template wrote one before the slot.
func signed(sign byte, v float64) string {
	s := num(math.Abs(v))
	switch {
	case sign == 0:
		return s
	case v < 0:
		return "-" + s
	}
	return "+" + s
}

// hint writes a range: a negative one (all "reduced" or "faster" texts) as its absolute values,
// smallest first ([-10,-8] → "8-10").
func hint(lo, hi float64, dash string) string {
	if hi <= 0 && lo < 0 {
		lo, hi = -hi, -lo
	}
	return num(lo) + dash + num(hi)
}

// middle is (lo+hi)/2 rounded toward zero at the precision of the range ends (spec §4.5).
func middle(lo, hi float64) float64 {
	p := math.Pow(10, float64(max(decimals(lo), decimals(hi))))
	x := (lo + hi) / 2 * p
	return math.Trunc(x+math.Copysign(1e-9, x)) / p
}

// decimals is how many decimal places v is written with.
func decimals(v float64) int {
	s := num(v)
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return len(s) - i - 1
	}
	return 0
}

func num(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
