package project

import (
	"errors"
	"fmt"
	"slices"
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
func (l Library) Linked(id string) (Holding, *Sale) {
	for _, h := range l.Owned {
		if x := h.Investment; x != nil && x.Session == id {
			return h, nil
		}
	}
	for _, s := range l.Sales {
		if x := s.Investment; x != nil && x.Session == id {
			return Holding{}, &s
		}
	}
	return Holding{}, nil
}

func (h Holding) MatchesBase(s CraftSession) bool {
	if h.Quantity != 1 || h.Item == nil || s.Start == nil || h.League != s.League || h.Investment != nil {
		return false
	}
	return h.Item.Class == s.Start.Class && base(h.Item) == base(s.Start) && h.Item.ItemLevel == s.Start.ItemLevel
}
func (h Holding) Purchase(n float64, known bool) Holding {
	if h.Investment == nil {
		h.Paid, h.PaidKnown = n, known
		return h
	}
	x := *h.Investment
	x.Price, x.Known = n, known
	h.Investment = &x
	h.Paid, h.PaidKnown = x.Cost()
	if !h.PaidKnown {
		h.Paid = 0
	}
	return h
}

// Attach consumes exactly one selected inventory record, or creates one
// from the original base. The updated item must not replace another lot.
func (l Library) Attach(s CraftSession, key string, paid float64, known bool, strategy string) (Library, error) {
	if s.ID == "" || s.Start == nil || s.Current == nil || s.CreatedAt.IsZero() || !money(paid) {
		return l, errors.New("save a valid project before linking inventory")
	}
	old, sold := l.Linked(s.ID)
	if sold != nil {
		return l, errors.New("this project already has a confirmed sale")
	}
	var x Investment
	i := -1
	if old.Investment != nil {
		x = *old.Investment
		i = l.position(old.League, old.Key())
		if len(s.History) < len(x.Steps) {
			return l, ErrStale
		}
	} else {
		if key != "" {
			i = l.position(s.League, key)
			if i < 0 || !l.Owned[i].MatchesBase(s) {
				return l, errors.New("choose one unlinked matching base")
			}
			old = l.Owned[i]
			paid, known = old.Paid, old.PaidKnown
		} else if l.position(s.League, WorkKey(s.League, s.Start)) >= 0 {
			return l, errors.New("the starting roll already exists in inventory, select it to avoid double counting")
		}
		if !known {
			paid = 0
		}
		if strategy == "" {
			strategy = old.Strategy
		}
		x = Investment{Session: s.ID, Base: s.Start.DisplayName(), Purchased: s.CreatedAt.UTC(), Price: paid, Known: known, Strategy: strings.TrimSpace(strategy)}
		if !old.Acquired.IsZero() {
			x.Purchased = old.Acquired
		}
	}
	if x.Strategy == "" && len(s.History) > 0 {
		first, _, _ := strings.Cut(s.History[0].Action, "\n")
		if libraryLabel(first) {
			x.Strategy = first
		}
	}
	x.Steps = make([]Expense, len(s.History))
	for j, c := range s.History {
		x.Steps[j] = Expense{c.Action, c.Cost, c.Known, c.At}
	}
	h := Holding{Acquired: x.Purchased, Strategy: x.Strategy, Investment: &x, League: s.League, Name: s.Current.DisplayName(), Item: snapshot(s.Current), Quantity: 1}
	h = h.Purchase(x.Price, x.Known)
	if j := l.position(h.League, h.Key()); j >= 0 && j != i {
		return l, errors.New("the new roll overlaps another holding, review inventory before syncing")
	}
	next := l
	if i >= 0 {
		if old.Key() == h.Key() {
			h.Listing, h.Unit, h.Quoted, h.Check = old.Listing, old.Unit, old.Quoted, old.Check
		} else if old.Listing != nil {
			var e error
			next, e = next.Withdraw(old.League, old.Key(), time.Now().UTC())
			if e != nil {
				return l, e
			}
		}
		next.Owned = slices.Clone(next.Owned)
		next.Owned[i] = h
	} else {
		next.Owned = append(slices.Clone(l.Owned), h)
	}
	if err := next.validate(); err != nil {
		return l, err
	}
	return next, nil
}

type Purchase struct {
	Key, Strategy   string
	Paid            float64
	Known           bool
	LibraryRevision uint64
}

// Take the project lock first, in backup order. A stale UI cannot attach
// a different item or overwrite a purchase modified in another window.
func (s Store) SyncInvestment(id string, revision uint64, p *Purchase) (lib Library, err error) {
	err = s.access(false, func(state *diskState) error {
		i := slices.IndexFunc(state.Sessions, func(c CraftSession) bool { return c.ID == id })
		if i < 0 || state.Sessions[i].Revision != revision {
			return ErrStale
		}
		c := state.Sessions[i]
		lib, err = s.LoadLibrary()
		if err != nil {
			return err
		}
		h, sale := lib.Linked(id)
		if p == nil {
			if sale != nil {
				return errors.New("this project was already sold")
			}
			if h.Investment == nil || h.Investment.Matches(c) && h.Key() == WorkKey(c.League, c.Current) {
				return nil
			}
			p = &Purchase{}
		} else if p.LibraryRevision != lib.Revision || h.Investment != nil {
			return ErrLibraryStale
		}
		lib, err = lib.Attach(c, p.Key, p.Paid, p.Known, p.Strategy)
		if err != nil {
			return err
		}
		return s.SaveLibrary(&lib)
	})
	return
}
func (s Store) SellLinked(l Library, h Holding, total float64) (Library, error) {
	if h.Investment == nil {
		return l, errors.New("missing investment")
	}
	saved := false
	err := s.access(true, func(d *diskState) error {
		for i, session := range d.Sessions {
			if session.ID == h.Investment.Session && (!h.Investment.Matches(session) || WorkKey(h.League, session.Current) != h.Key()) {
				return fmt.Errorf("sync the latest confirmed craft before recording this sale")
			}
			if session.ID == h.Investment.Session {
				session.Status = Finished
				session.Revision++
				session.UpdatedAt = time.Now().UTC()
				session.Next = ""
				session.Recipe = nil
				session.NextKnown = false
				session.NextCost = 0
				d.Sessions[i] = session
			}
		}
		next, e := l.SellHolding(h.League, h.Key(), 1, total)
		if e != nil {
			return e
		}
		if e = s.SaveLibrary(&next); e != nil {
			return e
		}
		l = next
		saved = true
		return nil
	})
	if err != nil && saved {
		return l, fmt.Errorf("sale saved but the session could not be closed. Refresh before continuing. %w", err)
	}
	return l, err
}
