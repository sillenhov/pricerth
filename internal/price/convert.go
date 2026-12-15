package price

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

// converter turns prices in trade currencies into divines and back.
type converter struct {
	ExaltedPerDivine float64
	ChaosPerDivine   float64
	values           map[string]float64 // divines per unit, by trade currency id
}

// normalizeCurrency maps trade currency spellings to ids ("exalt" → "exalted").
func normalizeCurrency(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	switch c {
	case "exalt", "exalts", "exa", "ex", "exalted-orb", "exalted orb":
		return "exalted"
	case "div", "divines", "divine-orb", "divine orb":
		return "divine"
	case "c", "chaos-orb", "chaos orb":
		return "chaos"
	}
	return c
}

// toDivine converts amount of currency to divines.
func (c converter) toDivine(amount float64, currency string) (float64, bool) {
	switch cur := normalizeCurrency(currency); cur {
	case "divine":
		return amount, true
	case "exalted":
		if c.ExaltedPerDivine > 0 {
			return amount / c.ExaltedPerDivine, true
		}
	case "chaos":
		if c.ChaosPerDivine > 0 {
			return amount / c.ChaosPerDivine, true
		}
	default:
		if v := c.values[cur]; v > 0 {
			return amount * v, true
		}
	}
	return 0, false
}

// fromDivine converts divines to unit.
func (c converter) fromDivine(d float64, u Unit) (float64, bool) {
	switch u {
	case UnitDivine:
		return d, true
	case UnitExalted:
		if c.ExaltedPerDivine > 0 {
			return d * c.ExaltedPerDivine, true
		}
	case UnitChaos:
		if c.ChaosPerDivine > 0 {
			return d * c.ChaosPerDivine, true
		}
	}
	return 0, false
}

// amount returns d divines as an Amount in unit (falling back to divine when
// the unit's rate is unknown).
func (c converter) amount(d float64, u Unit) Amount {
	if d <= 0 {
		return Amount{}
	}
	if v, ok := c.fromDivine(d, u); ok {
		return Amount{Value: v, Unit: u}
	}
	return Amount{Value: d, Unit: UnitDivine}
}

// validUnit reports whether u is a known unit ("" = auto is valid).
func validUnit(u Unit) bool {
	switch u {
	case "", UnitDivine, UnitExalted, UnitChaos:
		return true
	}
	return false
}

// chooseUnit picks the display unit for a value of d divines: the preferred
// unit if set, else exalted below 1 divine and divine at or above. Divine and
// Exalted Orbs are shown in the other unit (a divine priced "1 divine" says
// nothing).
func chooseUnit(d float64, prefer Unit, exchangeID string, c converter) Unit {
	if prefer != "" {
		if _, ok := c.fromDivine(1, prefer); ok {
			return prefer
		}
	}
	switch exchangeID {
	case trade.CurrencyDivine:
		if c.ExaltedPerDivine > 0 {
			return UnitExalted
		}
	case trade.CurrencyExalted:
		return UnitDivine
	}
	if d < 1 && c.ExaltedPerDivine > 0 {
		return UnitExalted
	}
	return UnitDivine
}

// ---- rates ---------------------------------------------------------------------

// rateFunc fetches rates from one source.
type rateFunc struct {
	name string
	get  func(ctx context.Context) (*sources.Rates, error)
}

// rateResolver resolves conversion rates once per Run, trying poe.ninja, then
// poe2scout, then the bulk exchange's exalted→divine market.
type rateResolver struct {
	chain []rateFunc

	mu    sync.Mutex
	done  bool
	rates Rates
	conv  converter
	stale bool
	err   error
}

// get returns the rates, resolving them on first use. A failure caused by ctx
// is not remembered, so a later caller with a live context can retry.
func (r *rateResolver) get(ctx context.Context) (converter, Rates, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		return r.conv, r.rates, r.err
	}
	var errs []error
	for _, f := range r.chain {
		sr, err := f.get(ctx)
		if err == nil && sr != nil && sr.ExaltedPerDivine > 0 {
			r.done = true
			r.rates = Rates{ExaltedPerDivine: sr.ExaltedPerDivine, ChaosPerDivine: sr.ChaosPerDivine, Source: sr.Source}
			r.conv = converter{ExaltedPerDivine: sr.ExaltedPerDivine, ChaosPerDivine: sr.ChaosPerDivine, values: sr.Values}
			r.stale = sr.Stale
			return r.conv, r.rates, nil
		}
		if err == nil {
			err = errors.New("no exalted rate")
		}
		if ctx.Err() != nil {
			return converter{}, Rates{}, ctx.Err()
		}
		errs = append(errs, fmt.Errorf("%s: %w", f.name, err))
	}
	r.done = true
	if len(errs) == 0 {
		r.err = errors.New("no rate sources enabled")
	} else {
		r.err = errors.Join(errs...)
	}
	return converter{}, Rates{}, r.err
}

// resolved returns the converter once rates were resolved successfully,
// without resolving them.
func (r *rateResolver) resolved() (converter, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.conv, r.done && r.err == nil
}

// state reports the outcome of resolution so far: ok when rates were
// resolved, failed when every source was tried and failed.
func (r *rateResolver) state() (rates Rates, ok, stale, failed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rates, r.done && r.err == nil, r.stale, r.done && r.err != nil
}
