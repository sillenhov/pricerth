package ui

import (
	"math"
	"testing"
	"time"

	"pricerth/internal/price"
)

// Spec §5: estimates have two significant digits, quoted prices up to
// three; trailing zeros dropped; thousands separators; never an exponent.
func TestFmtNum(t *testing.T) {
	tests := []struct {
		v                float64
		estimate, quoted string
	}{
		{7.0, "7", "7"},
		{7.44, "7.4", "7.44"},
		{12.3, "12", "12.3"},
		{137, "140", "137"},
		{1371, "1,400", "1,371"},
		{1375, "1,400", "1,375"},
		{1375.5, "1,400", "1,380"},
		{1375.0000000001, "1,400", "1,375"},
		{99999, "100,000", "99,999"},
		{100000, "100,000", "100,000"},
		{123456, "120,000", "123,000"},
		{30.8, "31", "30.8"},
		{4.24, "4.2", "4.24"},
		{0.0513, "0.051", "0.0513"},
		{0.65, "0.65", "0.65"},
		{100, "100", "100"},
		{0.999, "1", "0.999"},
		{5.5, "5.5", "5.5"},
		{42, "42", "42"},
		{196, "200", "196"},
		{228.3, "230", "228"},
		{0.035, "0.035", "0.035"},
		{9.996, "10", "10"},
		{99.96, "100", "100"},
		{1234567, "1,200,000", "1,230,000"},
		{195.8, "200", "196"},
		{0, "0", "0"},
		{math.NaN(), "–", "–"},
		{math.Inf(1), "–", "–"},
		{math.Inf(-1), "–", "–"},
		{-2.5, "–", "–"},
		{1e15, "–", "–"},
		{9.3e18, "–", "–"},
		{5e-324, "–", "–"},
	}
	for _, tt := range tests {
		if got := fmtNum(tt.v, sigEstimate); got != tt.estimate {
			t.Errorf("estimate %v = %q, want %q", tt.v, got, tt.estimate)
		}
		if got := fmtNum(tt.v, sigQuoted); got != tt.quoted {
			t.Errorf("quoted %v = %q, want %q", tt.v, got, tt.quoted)
		}
	}
}

// A value under 0.01 of its unit moves to the next smaller unit that reaches
// 0.01 (divine, chaos, exalted); under 0.01 exalted it reads the other way
// round.
func TestToMoney(t *testing.T) {
	chaos := func(v float64) price.Amount { return price.Amount{Value: v, Unit: price.UnitChaos} }
	tests := []struct {
		name  string
		a     price.Amount
		sig   int
		rates price.Rates
		want  string
		word  string
	}{
		{"plain", div(7), sigEstimate, testRates, "7 div", "divine"},
		{"quoted", div(5.5), sigQuoted, testRates, "5.5 div", "divine"},
		{"thousands", ex(1371), sigEstimate, testRates, "1,400 ex", "exalted"},
		{"a whole ask in full", ex(1375), sigQuoted, testRates, "1,375 ex", "exalted"},
		{"a fractional ask: three digits", ex(1375.5), sigQuoted, testRates, "1,380 ex", "exalted"},
		{"from 100,000: three digits", ex(123456), sigQuoted, testRates, "123,000 ex", "exalted"},
		{"divine to chaos", div(0.004), sigEstimate, testRates, "0.12 chaos", "chaos"},
		{"divine past chaos to exalted", div(0.0002), sigEstimate, testRates, "0.039 ex", "exalted"},
		{"chaos to exalted", chaos(0.005), sigEstimate, testRates, "0.032 ex", "exalted"},
		{"exalted: the other way round", ex(0.00438), sigQuoted, testRates, "228 per ex", "per exalted"},
		{"estimate the other way round", ex(0.00438), sigEstimate, testRates, "230 per ex", "per exalted"},
		{"divine all the way down", div(0.0000001), sigQuoted, testRates, "51,100 per ex", "per exalted"},
		{"no rates: the other way round in its own unit", div(0.004), sigEstimate, price.Rates{}, "250 per div", "per divine"},
		{"exactly 0.01 stays", ex(0.01), sigQuoted, testRates, "0.01 ex", "exalted"},
	}
	for _, tt := range tests {
		m := toMoney(tt.a, tt.sig, tt.rates)
		if got := m.String(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
		if got := m.word(); got != tt.word {
			t.Errorf("%s: word %q, want %q", tt.name, got, tt.word)
		}
	}
}

func TestJoinMoney(t *testing.T) {
	same := []money{{Num: "7", Unit: price.UnitDivine}, {Num: "8", Unit: price.UnitDivine}, {Num: "10", Unit: price.UnitDivine}}
	if got := joinMoney(same); got != "7, 8 and 10 div" {
		t.Errorf("same unit: %q", got)
	}
	mixed := []money{{Num: "0.12", Unit: price.UnitChaos}, {Num: "0.02", Unit: price.UnitDivine}}
	if got := joinMoney(mixed); got != "0.12 chaos and 0.02 div" {
		t.Errorf("mixed: %q", got)
	}
}

func TestCount(t *testing.T) {
	tests := map[int]string{0: "0", 7: "7", 1379: "1,379", 12345: "12,345"}
	for n, want := range tests {
		if got := count(n); got != want {
			t.Errorf("count(%d) = %q, want %q", n, got, want)
		}
	}
	if got := plural(1379, "listing", "listings"); got != "1,379 listings" {
		t.Errorf("plural: %q", got)
	}
}

func TestShortUnit(t *testing.T) {
	tests := map[price.Unit]string{
		price.UnitDivine: "div", price.UnitExalted: "ex", price.UnitChaos: "chaos", "mirror": "mirror", "": "",
	}
	for u, want := range tests {
		if got := shortUnit(u); got != want {
			t.Errorf("shortUnit(%q) = %q, want %q", u, got, want)
		}
	}
}

func TestAgeShort(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "now"},
		{-time.Minute, "now"},
		{12 * time.Minute, "12 min"},
		{14 * time.Hour, "14 h"},
		{26 * time.Hour, "26 h"},
		{47 * time.Hour, "47 h"},
		{50 * time.Hour, "2 d"},
		{3 * 24 * time.Hour, "3 d"},
	}
	for _, tt := range tests {
		if got := ageShort(tt.d); got != tt.want {
			t.Errorf("ageShort(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestOtherUnits(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 195.8, ChaosPerDivine: 30.8, Source: "poe.ninja"}
	got := otherUnits(div(7), sigEstimate, rates)
	if len(got) != 2 || got[0].Text != "1,400 ex" || got[0].Unit != price.UnitExalted ||
		got[1].Text != "220 chaos" || got[1].Unit != price.UnitChaos {
		t.Errorf("divine: %+v", got)
	}
	// Quoted (a market price): three digits.
	got = otherUnits(ex(196), sigQuoted, rates)
	if len(got) != 2 || got[0].Text != "1 div" || got[1].Text != "30.8 chaos" {
		t.Errorf("quoted: %+v", got)
	}
	// A line is left out when its value would be under 0.01.
	if got := otherUnits(ex(0.00438), sigQuoted, rates); got != nil {
		t.Errorf("cheap: both conversions are under 0.01: %+v", got)
	}
	got = otherUnits(ex(0.5), sigEstimate, rates)
	if len(got) != 1 || got[0].Unit != price.UnitChaos || got[0].Text != "0.079 chaos" {
		t.Errorf("0.5 ex: divine is under 0.01 and must be left out: %+v", got)
	}
	if got := otherUnits(div(7), sigEstimate, price.Rates{}); got != nil {
		t.Errorf("no rates: %+v", got)
	}
	if got := otherUnits(price.Amount{}, sigEstimate, rates); got != nil {
		t.Errorf("zero: %+v", got)
	}
	// An infinite rate gives nothing, not "– ex".
	if got := otherUnits(div(7), sigEstimate, price.Rates{ExaltedPerDivine: math.Inf(1), ChaosPerDivine: 30.8}); len(got) != 1 || got[0].Unit != price.UnitChaos {
		t.Errorf("infinite rate: %+v", got)
	}
}

func TestJoinPrices(t *testing.T) {
	tests := []struct {
		in   []string
		want string
	}{
		{[]string{"7"}, "7"},
		{[]string{"7", "8"}, "7 and 8"},
		{[]string{"7", "8", "10"}, "7, 8 and 10"},
		{nil, ""},
	}
	for _, tt := range tests {
		if got := joinAnd(tt.in); got != tt.want {
			t.Errorf("joinAnd(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSentence(t *testing.T) {
	tests := map[string]string{
		"2 mods could not be matched":   "2 mods could not be matched.",
		"already a sentence.":           "Already a sentence.",
		"poe.ninja is down":             "poe.ninja is down.",
		"Ends with a question?":         "Ends with a question?",
		"  trailing space  ":            "Trailing space.",
		"":                              "",
		"corrupted: compared with only": "Corrupted: compared with only.",
	}
	for in, want := range tests {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestThousands(t *testing.T) {
	tests := map[int64]string{0: "0", 7: "7", 228: "228", 1000: "1,000", 12345: "12,345", 1234567: "1,234,567", -4500: "-4,500",
		-1: "-1", math.MaxInt64: "9,223,372,036,854,775,807", math.MinInt64: "-9,223,372,036,854,775,808"}
	for in, want := range tests {
		if got := thousands(in); got != want {
			t.Errorf("thousands(%d) = %q, want %q", in, got, want)
		}
	}
}
