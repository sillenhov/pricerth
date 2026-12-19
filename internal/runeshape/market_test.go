package runeshape

import (
	"context"
	"sync/atomic"
	"testing"

	"pricerth/internal/sources"
)

func TestRewardNamesAndCounts(t *testing.T) {
	for _, tc := range []struct {
		text, name, category string
		count                int
	}{
		{"1Xx Medved’s Saga", "Medved's Saga", "Ritual", 1},
		{"3x Artificer’'s Orb", "Artificer's Orb", "Currency", 3},
		{"Ix Greater Resolve Rune", "Greater Resolve Rune", "Runes", 1},
		{"2 × Adaptive Alloy", "Adaptive Alloy", "Verisium", 2},
		{"1x Thaumaturgic Flux (Level 20)", "Thaumaturgic Flux (Level 20)", "Expedition", 1},
		{"10x Divine Orb", "Divine Orb", "Currency", 10},
	} {
		r := parse(tc.text)
		if r.name != tc.name || r.count != tc.count || category(r.name) != tc.category {
			t.Error(tc, r, category(r.name))
		}
	}
	for _, text := range []string{"", "x Orb", "Artificer's Orb", "0x Orb", "-2x Orb", "3.5x Orb", "1x", "10000x Orb"} {
		if r := parse(text); r.count != 0 {
			t.Errorf("%q became %+v", text, r)
		}
	}
}

func TestPriceWholeStackOncePerCategory(t *testing.T) {
	m, _ := fakeMarket(t.Context())
	fetch := m.get
	var requests atomic.Int32
	m.get = func(ctx context.Context, league, typ string) (*sources.NinjaExchangeOverview, *sources.Response, error) {
		requests.Add(1)
		if league != "Test" {
			t.Errorf("wrong league %s", league)
		}
		return fetch(ctx, league, typ)
	}
	rows := inspect(sample(1385, true, [2]int{255, 0}, [2]int{353, 2}, [2]int{453, 4}, [2]int{550, 6}), 1385).rows
	for range 2 {
		q := m.lookup(t.Context(), rows, []string{"3x Artificer’s Orb", "2x Artificer's Orb", "10x Divine Orb", "1x Random Currency"})
		for i, want := range []string{"3 ex", "2 ex", "10 div", "Varies"} {
			if got := q[rows[i].key()].text; got != want {
				t.Errorf("row %d: %s want %s", i, got, want)
			}
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("expected two distinct overview requests, got %d", requests.Load())
	}
}

func TestQuotesConvertPrimaryUnitsAndRejectAmbiguousRewards(t *testing.T) {
	ov := &sources.NinjaExchangeOverview{
		Core:  sources.NinjaCore{Primary: "exalted", Rates: map[string]float64{"divine": 0.005}},
		Items: []sources.NinjaItem{{ID: "a", Name: "Adept Rune"}, {ID: "b", Name: "Unknown"}, {ID: "c", Name: "Unknown"}},
		Lines: []sources.NinjaExchangeLine{{ID: "a", PrimaryValue: 3}, {ID: "b", PrimaryValue: 1}, {ID: "c", PrimaryValue: 30}},
	}
	q := quotes(ov, true)
	if len(q) != 1 || q["adept rune"].label(2) != "~6 ex" {
		t.Fatal(q)
	}
}

func TestQuotesPreferCoreRateForDuplicatedCurrency(t *testing.T) {
	ex := sources.NinjaItem{ID: "exalted", Name: "Exalted Orb"}
	ov := &sources.NinjaExchangeOverview{
		Core: sources.NinjaCore{
			Primary: "divine",
			Rates:   map[string]float64{"exalted": 276.7},
			Items:   []sources.NinjaItem{ex},
		},
		Items: []sources.NinjaItem{ex},
		Lines: []sources.NinjaExchangeLine{{ID: "exalted", PrimaryValue: 0.003614}},
	}
	for stale, want := range map[bool]string{false: "2 ex", true: "~2 ex"} {
		if got := quotes(ov, stale)["exalted orb"].label(2); got != want {
			t.Errorf("rounded duplicate produced %q, want %q", got, want)
		}
	}
}

func TestRandomUniqueAndUndiscoveredNeverGetExchangePrices(t *testing.T) {
	m, _ := fakeMarket(t.Context())
	m.get = func(context.Context, string, string) (*sources.NinjaExchangeOverview, *sources.Response, error) {
		t.Error("requested prices for a random or undiscovered reward")
		return nil, nil, context.Canceled
	}
	rows := inspect(sample(1385, true, [2]int{255, 0}, [2]int{353, 2}), 1385).rows
	for _, text := range []string{"Rare Unique Item", "Rare Unique ltem", "Rare Umque Item", "Rare Uniquc ltem"} {
		prices := readings(m.lookup(t.Context(), rows, []string{text, "8 Undiscovered"}))
		labels, missing := prices.visible(rows)
		if len(missing) != 0 || len(labels) != 1 || labels[0].Text != "Varies" || labels[0].Y != rows[0].y || labels[0].Best {
			t.Errorf("%s got %v", text, labels)
		}
	}
}
