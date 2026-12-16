package price

import (
	"context"
	"errors"
	"fmt"
	"time"

	"pricerth/internal/sources"
)

// rateChain is poe.ninja → poe2scout → bulk exchange (divine↔exalted).
func (r *runner) rateChain() []rateFunc {
	var chain []rateFunc
	if !r.opts.DisableNinja {
		chain = append(chain, rateFunc{SourceNinja, func(ctx context.Context) (*sources.Rates, error) {
			return r.ninja.Rates(ctx, r.league)
		}})
	}
	if !r.opts.DisableScout {
		chain = append(chain, rateFunc{SourceScout, func(ctx context.Context) (*sources.Rates, error) {
			return r.scout.Rates(ctx, r.league)
		}})
	}
	return append(chain, rateFunc{SourceExchange, r.exchangeRates})
}

// thirdParty asks poe.ninja and, only if it has no usable price, poe2scout.
func (r *runner) thirdParty(ctx context.Context, emit func(outcome)) {
	priced := false
	if !r.opts.DisableNinja {
		o := r.quoteSource(ctx, SourceNinja)
		emit(o)
		priced = o.res.Err == nil && !o.res.Estimate.IsZero()
	}
	if !priced && !r.opts.DisableScout {
		emit(r.quoteSource(ctx, SourceScout))
	}
}

// quoteSource prices the item with poe.ninja or poe2scout.
func (r *runner) quoteSource(ctx context.Context, name string) (o outcome) {
	start := time.Now()
	o = outcome{res: SourceResult{Source: name}}
	defer func() { o.res.Elapsed = time.Since(start) }()

	it := r.item
	unique := it.IsUnique()
	var q *sources.Quote
	var err error
	switch {
	case unique && name == SourceNinja:
		q, err = r.ninja.Unique(ctx, r.league, it.Name, it.BaseType, it.Class, it.Corrupted || it.TwiceCorrupted)
	case unique:
		q, err = r.scout.Unique(ctx, r.league, it.Name, it.BaseType, it.Class)
	case name == SourceNinja:
		var category string
		if r.plan.ExchangeID != "" {
			category = r.game.ExchangeCategory(r.plan.ExchangeID)
		}
		q, err = r.ninja.Currency(ctx, r.league, r.plan.ExchangeID, it.BaseType, it.Class, category)
	default:
		q, err = r.scout.Currency(ctx, r.league, r.plan.ExchangeID)
	}
	if err != nil {
		if errors.Is(err, sources.ErrNotFound) {
			// Not a failure: the source just has no price for this item.
			o.res.Note = "no price for this item"
			return o
		}
		o.res.Err, o.res.Note = err, errNote(err)
		return o
	}

	conv := converter{ExaltedPerDivine: q.ExaltedPerDivine, ChaosPerDivine: q.ChaosPerDivine}
	u := chooseUnit(q.Divine, r.prefer, r.plan.ExchangeID, conv)
	o.res.Estimate = conv.amount(q.Divine, u)
	o.res.Listings = q.Listings
	o.res.URL = q.URL
	o.divine = q.Divine
	if unique {
		o.res.Confidence = confidenceFor(q.Listings)
		if o.res.Confidence == ConfidenceNone {
			o.res.Confidence = ConfidenceLow
		}
	} else {
		o.res.Confidence = currencyConfidence(q)
	}
	var notes []string
	if unique {
		notes = append(notes, q.Name)
	}
	if q.Stale {
		notes = append(notes, "cached data, source unreachable")
		o.staleCopy = staleCopyCaution(o.res.Source, q.StaleAge)
	}
	o.res.Note = joinNotes(notes)
	return o
}

// staleCopyCaution is the caution of an aggregator's headline served from an expired copy
// because the source could not be reached: its age, or "up to 24 h old" (sources.StaleIfError)
// when unknown.
func staleCopyCaution(source string, age time.Duration) string {
	if age <= 0 {
		return fmt.Sprintf("%s could not be reached: this price is up to %s old.", source, ageText(sources.StaleIfError))
	}
	return fmt.Sprintf("%s could not be reached: this price is %s old.", source, ageText(age))
}

// currencyConfidence rates an aggregated currency price. poe.ninja exchange
// lines carry the volume traded on the in-game Currency Exchange (Volume, in
// divines); units = Volume / Divine is the number of items traded, so cheap
// items are not punished: high if units ≥ 50 or volume ≥ 10 divine, medium
// if units ≥ 5 or volume ≥ 1 divine, else low. poe2scout gives no volume:
// medium.
func currencyConfidence(q *sources.Quote) Confidence {
	if q.Source == sources.NameScout {
		return ConfidenceMedium
	}
	units := 0.0
	if q.Divine > 0 {
		units = q.Volume / q.Divine
	}
	switch {
	case units >= 50 || q.Volume >= 10:
		return ConfidenceHigh
	case units >= 5 || q.Volume >= 1:
		return ConfidenceMedium
	}
	return ConfidenceLow
}
