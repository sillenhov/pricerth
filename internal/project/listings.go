package project

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"time"
)

// Listing prices are per unit. Proceeds and expenses on a Sale are totals.
type AskChange struct {
	At   time.Time
	Unit float64
}
type ListingLog struct {
	Strategy string
	Changes  []AskChange
}
type Withdrawal struct {
	League, Name string
	Log          ListingLog
	At           time.Time
}

func (a *ListingLog) valid() bool {
	if a == nil {
		return true
	}
	if len(a.Changes) < 1 || len(a.Changes) > 200 || !libraryLabel(a.Strategy) {
		return false
	}
	for i, x := range a.Changes {
		if !money(x.Unit) || x.Unit == 0 || x.At.IsZero() || i > 0 && x.At.Before(a.Changes[i-1].At) {
			return false
		}
	}
	return true
}
func (a *ListingLog) Latest() float64 { return a.Changes[len(a.Changes)-1].Unit }
func (l Library) checkListings() error {
	if len(l.Withdrawals) > 2000 {
		return errors.New("too many withdrawn listings")
	}
	for _, w := range l.Withdrawals {
		if !w.Log.valid() || !libraryLabel(w.Name) || !libraryLabel(w.League) || w.At.Before(w.Log.Changes[len(w.Log.Changes)-1].At) {
			return errors.New("invalid withdrawal")
		}
	}
	return nil
}

func (l Library) ListAt(league, key, strategy string, unit float64, when time.Time) (Library, error) {
	i := l.position(league, key)
	if i < 0 || !money(unit) || unit <= 0 || when.IsZero() {
		return l, errors.New("select a holding and enter a positive price per unit")
	}
	entry := &ListingLog{Strategy: strings.TrimSpace(strategy)}
	if was := l.Owned[i].Listing; was != nil {
		entry.Changes = slices.Clone(was.Changes)
		if was.Latest() == unit && entry.Strategy == was.Strategy {
			return l, errors.New("the price and strategy are unchanged")
		}
	}
	if len(entry.Changes) == 0 || entry.Latest() != unit {
		entry.Changes = append(entry.Changes, AskChange{when.UTC(), unit})
	}
	if !entry.valid() {
		return l, errors.New("check the price, date and strategy label (up to 200 price changes)")
	}
	l.Owned = slices.Clone(l.Owned)
	l.Owned[i].Listing = entry
	return l, nil
}
func (l Library) Withdraw(league, key string, at time.Time) (Library, error) {
	i := l.position(league, key)
	if i < 0 || l.Owned[i].Listing == nil {
		return l, errors.New("no active listing")
	}
	h := l.Owned[i]
	l.Withdrawals = append(slices.Clone(l.Withdrawals), Withdrawal{league, h.Name, *h.Listing, at.UTC()})
	if len(l.Withdrawals) > 2000 {
		l.Withdrawals = l.Withdrawals[1:]
	}
	l.Owned = slices.Clone(l.Owned)
	l.Owned[i].Listing = nil
	return l, l.checkListings()
}

func (h Holding) ListingAdvice(now time.Time) string {
	if h.Listing == nil {
		return ""
	}
	last := h.Listing.Changes[len(h.Listing.Changes)-1]
	if h.Unit <= 0 || now.Sub(h.Quoted) > 24*time.Hour {
		return "Refresh the valuation before changing price."
	}
	if last.Unit < .8*h.Unit {
		return "Recheck the ask. It is well below your latest valuation."
	}
	if now.Sub(last.At) < 24*time.Hour {
		return "Hold for now. This price is less than a day old."
	}
	if last.Unit > 1.1*h.Unit {
		if h.PaidKnown && h.Unit < h.Paid {
			return "Reconsider. Matching the valuation would realize a loss."
		}
		return "Consider a cut toward the latest valuation. Confirm current offers first."
	}
	if now.Sub(last.At) > 72*time.Hour {
		return "Reconsider demand. This ask has been open for over three days."
	}
	return "Hold and recheck after three days at this price."
}

type Liquidity struct {
	Strategy                                            string
	Sold, Open, Withdrawn, Within48, Observed, WithCost int
	Net, MedianHours, UnsoldCost                        float64
}

// Open lots enter the 48-hour denominator only after two full days.
// Short withdrawals are reported separately because the outcome is unknown.
func (l Library) Liquidity(league string, now time.Time) []Liquidity {
	data := map[string]*Liquidity{}
	hours := map[string][]float64{}
	group := func(a *ListingLog, at time.Time, sold bool) *Liquidity {
		k := a.Strategy
		if data[k] == nil {
			data[k] = &Liquidity{Strategy: k}
		}
		v := data[k]
		age := max(0, at.Sub(a.Changes[0].At).Hours())
		if sold || age >= 48 {
			v.Observed++
		}
		if sold {
			v.Sold++
			if age <= 48 {
				v.Within48++
			}
			hours[k] = append(hours[k], age)
		}
		return v
	}
	for _, s := range l.Sales {
		if s.League == league && s.Listing != nil {
			v := group(s.Listing, s.At, true)
			if s.SpentKnown {
				v.WithCost++
				v.Net += s.Received - s.Spent
			}
		}
	}
	for _, h := range l.Owned {
		if h.League == league && h.Listing != nil {
			v := group(h.Listing, now, false)
			v.Open++
			if h.PaidKnown {
				v.UnsoldCost += h.Paid * float64(h.Quantity)
			}
		}
	}
	for _, w := range l.Withdrawals {
		if w.League == league {
			group(&w.Log, w.At, false).Withdrawn++
		}
	}
	var result []Liquidity
	for k, v := range data {
		if len(hours[k]) > 0 {
			v.MedianHours = median(hours[k])
		}
		result = append(result, *v)
	}
	slices.SortFunc(result, func(a, b Liquidity) int { return cmp.Compare(a.Strategy, b.Strategy) })
	return result
}
