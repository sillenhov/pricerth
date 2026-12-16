package numfmt

import (
	"math"
	"testing"
	"time"
)

// rates: 1 divine = 195.8 exalted = 30.8 chaos.
var perDivine = map[Unit]float64{Divine: 1, Exalted: 195.8, Chaos: 30.8}

func conv(v float64, from, to Unit) (float64, bool) {
	f, t := perDivine[from], perDivine[to]
	if f <= 0 || t <= 0 {
		return 0, false
	}
	return v / f * t, true
}

// noRates is a converter without rates.
func noRates(float64, Unit, Unit) (float64, bool) { return 0, false }

// infExalted has an infinite exalted rate.
func infExalted(v float64, from, to Unit) (float64, bool) {
	if from == Exalted || to == Exalted {
		return math.Inf(1), true
	}
	return conv(v, from, to)
}

// Spec §5: estimates have two significant digits, quoted prices up to
// three; trailing zeros dropped; thousands separators; never an exponent. A
// quoted price that is a whole number below 100,000 is printed in full.
func TestNum(t *testing.T) {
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
		if got := Num(tt.v, SigEstimate); got != tt.estimate {
			t.Errorf("estimate %v = %q, want %q", tt.v, got, tt.estimate)
		}
		if got := Num(tt.v, SigQuoted); got != tt.quoted {
			t.Errorf("quoted %v = %q, want %q", tt.v, got, tt.quoted)
		}
	}
}

// A quoted price shown in another currency than it was quoted in is never
// printed in full: three significant digits (spec §5).
func TestNumConverted(t *testing.T) {
	tests := map[float64]string{1958: "1,960", 1375: "1,380", 1371: "1,370", 196: "196", 5.5: "5.5", 123456: "123,000", 0.0513: "0.0513"}
	for v, want := range tests {
		if got := Num(v, SigConverted); got != want {
			t.Errorf("Num(%v, SigConverted) = %q, want %q", v, got, want)
		}
	}
}

// A value under 0.01 of its unit moves to the next smaller unit that reaches
// 0.01 (divine, chaos, exalted); under 0.01 exalted it reads the other way
// round.
func TestToMoney(t *testing.T) {
	tests := []struct {
		name string
		v    float64
		u    Unit
		sig  int
		conv Converter
		want string
		word string
	}{
		{"plain", 7, Divine, SigEstimate, conv, "7 div", "divine"},
		{"quoted", 5.5, Divine, SigQuoted, conv, "5.5 div", "divine"},
		{"thousands", 1371, Exalted, SigEstimate, conv, "1,400 ex", "exalted"},
		{"a whole ask in full", 1375, Exalted, SigQuoted, conv, "1,375 ex", "exalted"},
		{"a fractional ask: three digits", 1375.5, Exalted, SigQuoted, conv, "1,380 ex", "exalted"},
		{"from 100,000: three digits", 123456, Exalted, SigQuoted, conv, "123,000 ex", "exalted"},
		{"converted: three digits", 1958, Exalted, SigConverted, conv, "1,960 ex", "exalted"},
		{"divine to chaos", 0.004, Divine, SigEstimate, conv, "0.12 chaos", "chaos"},
		{"divine past chaos to exalted", 0.0002, Divine, SigEstimate, conv, "0.039 ex", "exalted"},
		{"chaos to exalted", 0.005, Chaos, SigEstimate, conv, "0.032 ex", "exalted"},
		{"exalted: the other way round", 0.00438, Exalted, SigQuoted, conv, "228 per ex", "per exalted"},
		{"estimate the other way round", 0.00438, Exalted, SigEstimate, conv, "230 per ex", "per exalted"},
		{"divine all the way down", 0.0000001, Divine, SigQuoted, conv, "51,100 per ex", "per exalted"},
		{"turned round: not as quoted, never in full", 1.0 / 1234, Exalted, SigQuoted, conv, "1,230 per ex", "per exalted"},
		{"no rates: the other way round in its own unit", 0.004, Divine, SigEstimate, noRates, "250 per div", "per divine"},
		{"nil converter: no rates", 0.004, Divine, SigEstimate, nil, "250 per div", "per divine"},
		{"exactly 0.01 stays", 0.01, Exalted, SigQuoted, conv, "0.01 ex", "exalted"},
	}
	for _, tt := range tests {
		m := ToMoney(tt.v, tt.u, tt.sig, tt.conv)
		if got := m.String(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
		if got := m.Word(); got != tt.word {
			t.Errorf("%s: word %q, want %q", tt.name, got, tt.word)
		}
	}
	if got := (Money{Num: "228", Unit: Exalted, Per: true}).UnitShort(); got != "per ex" {
		t.Errorf("UnitShort per: %q", got)
	}
	if got := (Money{Num: "7", Unit: Divine}).UnitShort(); got != "div" {
		t.Errorf("UnitShort: %q", got)
	}
	if got := (Money{Num: "3"}).String(); got != "3" {
		t.Errorf("no unit: %q", got)
	}
}

func TestJoinMoney(t *testing.T) {
	same := []Money{{Num: "7", Unit: Divine}, {Num: "8", Unit: Divine}, {Num: "10", Unit: Divine}}
	if got := JoinMoney(same); got != "7, 8 and 10 div" {
		t.Errorf("same unit: %q", got)
	}
	mixed := []Money{{Num: "0.12", Unit: Chaos}, {Num: "0.02", Unit: Divine}}
	if got := JoinMoney(mixed); got != "0.12 chaos and 0.02 div" {
		t.Errorf("mixed: %q", got)
	}
}

func TestCount(t *testing.T) {
	tests := map[int]string{0: "0", 7: "7", 1379: "1,379", 12345: "12,345"}
	for n, want := range tests {
		if got := Count(n); got != want {
			t.Errorf("Count(%d) = %q, want %q", n, got, want)
		}
	}
	if got := Plural(1379, "listing", "listings"); got != "1,379 listings" {
		t.Errorf("Plural: %q", got)
	}
	if got := Plural(1, "listing", "listings"); got != "1 listing" {
		t.Errorf("Plural one: %q", got)
	}
}

func TestShort(t *testing.T) {
	tests := map[Unit]string{Divine: "div", Exalted: "ex", Chaos: "chaos", "mirror": "mirror", "": ""}
	for u, want := range tests {
		if got := Short(u); got != want {
			t.Errorf("Short(%q) = %q, want %q", u, got, want)
		}
	}
}

func TestAge(t *testing.T) {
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
		if got := Age(tt.d); got != tt.want {
			t.Errorf("Age(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestOtherUnits(t *testing.T) {
	got := OtherUnits(7, Divine, SigEstimate, conv)
	if len(got) != 2 || got[0].String() != "1,400 ex" || got[0].Unit != Exalted ||
		got[1].String() != "220 chaos" || got[1].Unit != Chaos {
		t.Errorf("divine: %+v", got)
	}
	// Quoted (a market price): three digits.
	got = OtherUnits(196, Exalted, SigQuoted, conv)
	if len(got) != 2 || got[0].String() != "1 div" || got[1].String() != "30.8 chaos" {
		t.Errorf("quoted: %+v", got)
	}
	// The other units are conversions: a whole one is not printed in full.
	got = OtherUnits(10, Divine, SigQuoted, conv)
	if len(got) != 2 || got[0].String() != "1,960 ex" || got[1].String() != "308 chaos" {
		t.Errorf("converted: %+v", got)
	}
	// A line is left out when its value would be under 0.01.
	if got := OtherUnits(0.00438, Exalted, SigQuoted, conv); got != nil {
		t.Errorf("cheap: both conversions are under 0.01: %+v", got)
	}
	got = OtherUnits(0.5, Exalted, SigEstimate, conv)
	if len(got) != 1 || got[0].Unit != Chaos || got[0].String() != "0.079 chaos" {
		t.Errorf("0.5 ex: divine is under 0.01 and must be left out: %+v", got)
	}
	if got := OtherUnits(7, Divine, SigEstimate, noRates); got != nil {
		t.Errorf("no rates: %+v", got)
	}
	if got := OtherUnits(7, Divine, SigEstimate, nil); got != nil {
		t.Errorf("nil converter: %+v", got)
	}
	if got := OtherUnits(0, Divine, SigEstimate, conv); got != nil {
		t.Errorf("zero: %+v", got)
	}
	// An infinite rate gives nothing, not "– ex".
	if got := OtherUnits(7, Divine, SigEstimate, infExalted); len(got) != 1 || got[0].Unit != Chaos {
		t.Errorf("infinite rate: %+v", got)
	}
}

func TestJoinAnd(t *testing.T) {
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
		if got := JoinAnd(tt.in); got != tt.want {
			t.Errorf("JoinAnd(%q) = %q, want %q", tt.in, got, tt.want)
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
		if got := Sentence(in); got != want {
			t.Errorf("Sentence(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Capitalise("waiting 5 s"); got != "Waiting 5 s" {
		t.Errorf("Capitalise: %q", got)
	}
	if got := Capitalise(""); got != "" {
		t.Errorf("Capitalise empty: %q", got)
	}
}

func TestThousands(t *testing.T) {
	tests := map[int64]string{0: "0", 7: "7", 228: "228", 1000: "1,000", 12345: "12,345", 1234567: "1,234,567", -4500: "-4,500",
		-1: "-1", math.MaxInt64: "9,223,372,036,854,775,807", math.MinInt64: "-9,223,372,036,854,775,808"}
	for in, want := range tests {
		if got := Thousands(in); got != want {
			t.Errorf("Thousands(%d) = %q, want %q", in, got, want)
		}
	}
}

// Percent is a share (0..1) as a whole percentage; never "0%" for a share
// above 0 nor "100%" for one below 1.
func TestPercent(t *testing.T) {
	for p, want := range map[float64]string{0: "0%", 0.004: "under 1%", 0.0049: "under 1%", 0.005: "1%",
		0.0517866: "5%", 0.0858369: "9%", 0.34: "34%", 0.994: "99%", 0.995: "over 99%", 0.9999: "over 99%", 1: "100%"} {
		if got := Percent(p); got != want {
			t.Errorf("Percent(%v) = %q, want %q", p, got, want)
		}
	}
}

// PercentNarrow is Percent for a narrow column (a listing's match): plain
// numbers, a share below 1 never "100%" and one above 0 never "0%".
func TestPercentNarrow(t *testing.T) {
	for p, want := range map[float64]string{0: "0%", -0.1: "0%", 0.001: "1%", 0.003: "1%", 0.0049: "1%", 0.005: "1%",
		0.0149: "1%", 0.34: "34%", 0.61: "61%", 0.994: "99%", 0.995: "99%", 0.996: "99%", 0.9999: "99%", 1: "100%"} {
		if got := PercentNarrow(p); got != want {
			t.Errorf("PercentNarrow(%v) = %q, want %q", p, got, want)
		}
	}
	if got := PercentNarrow(math.NaN()); got != "–" {
		t.Errorf("NaN: %q", got)
	}
}

func TestNoTrailingZeros(t *testing.T) { // the craft demo's old strings (craft spec Revision 4 item 13)
	for v, want := range map[float64]string{1.1: "1.1", 0.9: "0.9", 1.2: "1.2", 0.3: "0.3", 0.07: "0.07"} {
		if got := Num(v, SigEstimate); got != want {
			t.Errorf("Num(%v) = %q, want %q", v, got, want)
		}
	}
}

func TestIndependentValuesAndRanges(t *testing.T) {
	for s, want := range map[string]string{
		"12% increased Speed for 8 seconds": "12% / 8",
		"+12% Fire, -8% Cold":               "+12% / −8%",
		"Adds 1.5 to 2 Fire Damage":         "1.5–2",
		"Cannot be Frozen":                  "",
	} {
		if got := ModValues(s); got != want {
			t.Errorf("%q: got %q want %q", s, got, want)
		}
	}
	if got := ModValues("Gain +5% for 2 seconds", "10", "4"); got != "+10% / 4" {
		t.Errorf("sums: %q", got)
	}
}
