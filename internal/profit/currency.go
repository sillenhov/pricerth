package profit

import (
	"fmt"

	"pricerth/internal/price"
)

// Keep the player's denominations in saved searches. Bare amounts use
// Default, with divine as the default for an empty selection.
type LimitUnits struct {
	Default, Budget, MaxBuy, MaxCraft, MinProfit price.Unit
}

func (u LimitUnits) Unit(override price.Unit) price.Unit {
	if override != "" {
		return override
	}
	if u.Default != "" {
		return u.Default
	}
	return price.UnitDivine
}

func inDivines(r price.Rates, a price.Amount) (float64, error) {
	n, ok := r.ToDivine(a)
	if !ok || !valid(n) {
		return 0, fmt.Errorf("No current %s rate for this league. Refresh prices or enter an amount in divine.", a.Unit)
	}
	return n, nil
}

// Divines normalizes a copy once for comparisons, route costs and ranking.
// Retain the binding buy cap in its original unit for trade queries, so a
// 5 exalted limit searches that market without rounding to fractional divines.
func (f Filters) Divines(r price.Rates) (Filters, error) {
	u := f.Units
	if u == (LimitUnits{}) {
		return f, nil
	}
	f.Units = LimitUnits{}
	budget, buy := f.Budget, f.MaxBuy
	for _, field := range []struct {
		n    *float64
		unit price.Unit
	}{{&f.Budget, u.Budget}, {&f.MaxBuy, u.MaxBuy}, {&f.MaxCraft, u.MaxCraft}, {&f.MinProfit, u.MinProfit}} {
		if *field.n == 0 {
			continue
		}
		v, err := inDivines(r, price.Amount{Value: *field.n, Unit: u.Unit(field.unit)})
		if err != nil {
			return Filters{}, err
		}
		*field.n = v
	}
	if f.MaxBuy > 0 && f.MaxBuy == f.purchaseCap() {
		f.tradeCap = price.Amount{Value: buy, Unit: u.Unit(u.MaxBuy)}
	} else if f.Budget > 0 {
		f.tradeCap = price.Amount{Value: budget, Unit: u.Unit(u.Budget)}
	}
	return f, nil
}

func (f Filters) tradeLimit() price.Amount {
	if f.purchaseCap() > 0 && !f.tradeCap.IsZero() {
		return f.tradeCap
	}
	return price.Amount{Value: f.purchaseCap(), Unit: price.UnitDivine}
}

// A browser search only compares the two purchase caps. If they share a
// denomination the link needs no exchange rate, even before a first scan.
func (p Probe) PurchaseURL(league string, f Filters, rates price.Rates) (string, error) {
	budget, buy := f.Units.Unit(f.Units.Budget), f.Units.Unit(f.Units.MaxBuy)
	if f.MaxBuy == 0 || f.Budget == 0 || budget == buy {
		if f.Budget == 0 {
			budget = buy
		}
		f.tradeCap = price.Amount{Value: f.purchaseCap(), Unit: budget}
	} else {
		f.MaxCraft, f.MinProfit = 0, 0
		var err error
		f, err = f.Divines(rates)
		if err != nil {
			return "", fmt.Errorf("Scan first to compare purchase limits in different currencies.")
		}
	}
	return p.URL(league, f), nil
}

// Resolve each saved preset before combining limits in different currencies.
type PresetBatch struct {
	Saved    []Strategy
	Previous []PresetResult
}

func (b PresetBatch) resolve(shared Filters, rates price.Rates) ([]Strategy, error) {
	cat := shared.Category
	if !cat.Valid() {
		return nil, fmt.Errorf("Choose a valid scan category.")
	}
	if cat == Exchange || cat == Recipes {
		return nil, nil
	}
	var saved []Strategy
	for _, original := range b.Saved {
		s, ok := cat.narrow(original)
		if !ok {
			continue
		}
		f, err := s.Filters.Divines(rates)
		if err != nil {
			return nil, fmt.Errorf("%s · %w", s.Name, err)
		}
		s.Filters = f
		saved = append(saved, s)
	}
	list := AllPresets(shared, saved)
	if cat != "" {
		scoped := list[:0]
		for _, s := range list {
			if target, ok := cat.narrow(s); ok {
				scoped = append(scoped, target)
			}
		}
		list = scoped
		if len(list) == 0 {
			f := shared
			f.Criteria, f.Others = Criteria{Class: string(cat)}, nil
			f.Quality, f.Sockets, f.Runes, f.Slams = false, false, false, false
			list = []Strategy{{cat.Label() + " resale", f}}
		}
	}
	if len(b.Previous) > 0 {
		Report{Presets: b.Previous}.PrioritizeUnseen(list)
	}
	return list, nil
}
