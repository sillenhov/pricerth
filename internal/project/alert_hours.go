package project

import (
	"errors"
	"time"
)

// Local wall-clock hours. Disabled categories stay in the unread inbox.
type AlertHours struct {
	Enabled                                          bool
	Start, End                                       int
	MuteGear, MuteExchange, MuteSearch, MuteSupplies bool
}

func (a AlertHours) valid() bool {
	return a.Start >= 0 && a.Start < 24 && a.End >= 0 && a.End < 24 && (!a.Enabled || a.Start != a.End)
}
func (a AlertHours) allows(w Watch, t time.Time) bool {
	h := t.Hour()
	if a.Enabled && (a.Start < a.End && h >= a.Start && h < a.End || a.Start > a.End && (h >= a.Start || h < a.End)) {
		return false
	}
	switch {
	case w.Offer != nil:
		return !a.MuteGear
	case w.SearchKey != "":
		return !a.MuteSearch
	case len(w.Basket) > 0:
		return !a.MuteSupplies
	}
	return !a.MuteExchange
}
func (s Store) SetAlertHours(a AlertHours) (Watchlist, error) {
	return s.watches(func(w *Watchlist) (bool, error) {
		if !a.valid() {
			return false, errors.New("choose two different hours from 0 to 23")
		}
		w.Hours = a
		return true, nil
	})
}
