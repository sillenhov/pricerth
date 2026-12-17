package price

import (
	"pricerth/internal/parser"
	"testing"
	"time"
)

func TestLocalQuotesAndCraftAttribution(t *testing.T) {
	dir := t.TempDir()
	r := historicalResult()
	r.Item.Mods = []parser.Mod{{Raw: "copied clipboard", Text: "10 life"}}
	at := time.Unix(1800000000, 0)
	if e := recordHistory(r, dir, at); e != nil {
		t.Fatal(e)
	}
	r.Item.Mods[0].Raw = ""
	q, e := LocalQuotes(dir, r.League, map[string]*parser.Item{"a": r.Item}, at)
	if e != nil || q["a"].Divine != .5 {
		t.Fatal(e, q)
	}
	if other, _ := LocalQuotes(dir, "B", map[string]*parser.Item{"a": r.Item}, at); len(other) > 0 {
		t.Fatal(other)
	}
	if old, _ := LocalQuotes(dir, r.League, map[string]*parser.Item{"a": r.Item}, at.Add(25*time.Hour)); len(old) > 0 {
		t.Fatal(old)
	}
	after := at.Add(2 * time.Hour)
	first := Trends{Query: "a", Estimates: []TrendPoint{{At: at, Divine: 10, query: "a", Confidence: ConfidenceHigh}}}
	last := Trends{Query: "a", Estimates: []TrendPoint{{At: after, Divine: 12, query: "a", Confidence: ConfidenceMedium}}, Asks: []TrendPoint{{At: after, Divine: 9, Sellers: 3}, {At: at, Divine: 10, Sellers: 4}}}
	a, b, delta, ok := first.CraftMovement(last, at, after, after)
	if !ok || a.Divine != 10 || b.Divine != 12 || delta < -1.001 || delta > -.999 {
		t.Fatal(a, b, delta, ok)
	}
	last.Estimates[0].query = "other"
	if _, _, _, ok = first.CraftMovement(last, at, after, after); ok {
		t.Fatal("different queries cannot explain a market move")
	}
}
