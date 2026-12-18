package project

import (
	"errors"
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
