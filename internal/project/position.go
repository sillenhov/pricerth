package project

import (
	"errors"
	"strings"
	"time"
)

// Investment keeps the original purchase separate from the confirmed
// material ledger. Recompute the total instead of appending a delta twice.
type Investment struct {
	Session, Base, Strategy string
	Purchased               time.Time
	Price                   float64
	Known                   bool
	Steps                   []Expense
}
type Expense struct {
	Action string
	Cost   float64
	Known  bool
	At     time.Time
}

func (x Investment) Cost() (float64, bool) {
	total, known := x.Price, x.Known
	for _, s := range x.Steps {
		total += s.Cost
		known = known && s.Known
	}
	return total, known
}
func (x Investment) Matches(s CraftSession) bool {
	if x.Session != s.ID || len(x.Steps) != len(s.History) {
		return false
	}
	for i, e := range x.Steps {
		c := s.History[i]
		if !c.At.Equal(e.At) || c.Action != e.Action || c.Cost != e.Cost || c.Known != e.Known {
			return false
		}
	}
	return true
}
func (l Library) validateInvestments() error {
	seen := map[string]bool{}
	check := func(x *Investment, price float64, known bool) error {
		if x == nil {
			return nil
		}
		sum, ok := x.Cost()
		if x.Session == "" || seen[x.Session] || x.Purchased.IsZero() || !money(x.Price) || !x.Known && x.Price != 0 || !money(sum) || ok != known || ok && sum != price || !libraryLabel(x.Base) || !libraryLabel(x.Strategy) {
			return errors.New("invalid or duplicate project investment")
		}
		for _, s := range x.Steps {
			if !money(s.Cost) || !s.Known && s.Cost != 0 || strings.TrimSpace(s.Action) == "" || s.At.IsZero() {
				return errors.New("invalid project expense")
			}
		}
		seen[x.Session] = true
		return nil
	}
	for _, h := range l.Owned {
		if h.Investment != nil && (h.Quantity != 1 || h.Item == nil) {
			return errors.New("a craft requires one piece of equipment")
		}
		if e := check(h.Investment, h.Paid, h.PaidKnown); e != nil {
			return e
		}
	}
	for _, s := range l.Sales {
		if e := check(s.Investment, s.Spent, s.SpentKnown); e != nil {
			return e
		}
	}
	return nil
}
