package project

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/parser"
)

// CheckedValue is evidence from a direct comparison, separate from a
// manually edited inventory value. Only a confirmed single-item sale uses it.
type CheckedValue struct {
	Fair, Quick, Patient float64
	Features             string
}

func (v *CheckedValue) valid() bool {
	return v == nil || v.Fair > 0 && money(v.Fair) && money(v.Quick) && money(v.Patient) && libraryLabel(v.Features)
}

// A nil Item identifies fungible material stock. A checked equipment copy
// is identified by its complete rolls. Saving a row sets the total held.
type Holding struct {
	Check        *CheckedValue `json:",omitempty"`
	Acquired     time.Time     `json:",omitzero"`
	Strategy     string        `json:",omitempty"`
	Investment   *Investment   `json:",omitempty"`
	Listing      *ListingLog   `json:",omitempty"`
	League, Name string
	Item         *parser.Item `json:",omitempty"`
	Quantity     int
	Unit, Paid   float64
	PaidKnown    bool
	Quoted       time.Time
}
type WealthPoint struct {
	League  string
	At      time.Time
	Value   float64
	Missing int
}
type Balance struct {
	Value, Cost, KnownValue, Proceeds, Profit                float64
	Entries, Unpriced, UnknownCost, Old, Sales, UnknownSales int
}

func (h Holding) Key() string {
	if h.Item == nil {
		return "stock/" + normalized(h.Name)
	}
	return WorkKey(h.League, h.Item)
}

func (l Library) Stock(league, name string) int {
	for _, h := range l.Owned {
		if h.Item == nil && h.League == league && normalized(h.Name) == normalized(name) {
			return h.Quantity
		}
	}
	return 0
}

func (l Library) Balance(league string, now time.Time) Balance {
	var b Balance
	for _, h := range l.Owned {
		if h.League != league {
			continue
		}
		b.Entries++
		if h.Unit == 0 || h.Quantity != 1 || h.Item == nil {
			h.Check = nil
		}
		if h.Unit == 0 {
			b.Unpriced++
			continue
		}
		v := h.Unit * float64(h.Quantity)
		b.Value += v
		if now.Sub(h.Quoted) > 24*time.Hour {
			b.Old++
		}
		if !h.PaidKnown {
			b.UnknownCost++
			continue
		}
		b.Cost += h.Paid * float64(h.Quantity)
		b.KnownValue += v
	}
	for _, s := range l.Sales {
		if s.League != league {
			continue
		}
		b.Sales++
		b.Proceeds += s.Received
		if s.SpentKnown {
			b.Profit += s.Received - s.Spent
		} else {
			b.UnknownSales++
		}
	}
	return b
}

func (l Library) checkInventory() error {
	if len(l.Owned) > 500 || len(l.Wealth) > 720 {
		return errors.New("inventory limit reached")
	}
	seen := map[[2]string]bool{}
	for _, h := range l.Owned {
		k := [2]string{h.League, h.Key()}
		n := float64(h.Quantity)
		if !h.Check.valid() || (h.Check != nil && (h.Item == nil || h.Quantity != 1 || h.Unit <= 0)) || !libraryLabel(h.Strategy) || !h.Listing.valid() || seen[k] || strings.TrimSpace(h.Name) == "" || !libraryLabel(h.Name) || strings.TrimSpace(h.League) == "" || !libraryLabel(h.League) || h.Quantity < 1 || h.Quantity > 1000000 || !money(h.Unit*n) || h.Unit > 0 && h.Quoted.IsZero() || !money(h.Paid*n) || !h.PaidKnown && h.Paid != 0 || h.Item != nil && (h.Item.Class == "" || h.Item.BaseType == "" || h.Name != h.Item.DisplayName() || h.Item.Raw != "" || h.Item.Note != nil || len(h.Item.Dropped) > 0) {
			return errors.New("invalid or duplicate inventory entry")
		}
		seen[k] = true
	}
	for _, w := range l.Wealth {
		if !libraryLabel(w.League) || w.League == "" || w.At.IsZero() || w.Missing < 0 || !money(w.Value) {
			return errors.New("invalid portfolio snapshot")
		}
	}
	return nil
}

// Mutations clone the affected slice so an unsuccessful save, including a
// stale revision, leaves the displayed library untouched.
func (l Library) SetHolding(h Holding) (Library, error) {
	h.Name = strings.TrimSpace(h.Name)
	h.Item = snapshot(h.Item)
	if h.Item != nil {
		h.Name = h.Item.DisplayName()
	}
	if h.Unit > 0 && h.Quoted.IsZero() {
		h.Quoted = time.Now().UTC()
	}
	if h.Unit == 0 {
		h.Quoted = time.Time{}
	}
	l.Owned = slices.Clone(l.Owned)
	i := l.position(h.League, h.Key())
	if i < 0 {
		if h.Acquired.IsZero() {
			h.Acquired = time.Now().UTC()
		}
		l.Owned = append(l.Owned, h)
	} else {
		if prior := l.Owned[i].Investment; prior != nil {
			if h.Investment == nil || h.Investment.Session != prior.Session || h.Quantity != 1 {
				return l, errors.New("open the linked project holding to edit it")
			}
		}
		old := l.Owned[i]
		if h.Check != nil && old.Check != nil && *h.Check == *old.Check && old.Unit != h.Unit && !h.Quoted.After(old.Quoted) {
			h.Check = nil
		}
		h.Acquired = old.Acquired
		h.Listing = l.Owned[i].Listing
		l.Owned[i] = h
	}
	return l, l.checkInventory()
}
func (l Library) position(league, key string) int {
	return slices.IndexFunc(l.Owned, func(h Holding) bool { return h.League == league && h.Key() == key })
}
func (l Library) RemoveHolding(league, key string) (Library, error) {
	i := l.position(league, key)
	if i < 0 {
		return l, errors.New("reload the inventory first")
	}
	if l.Owned[i].Listing != nil {
		var err error
		l, err = l.Withdraw(league, key, time.Now().UTC())
		if err != nil {
			return l, err
		}
	}
	l.Owned = slices.Delete(slices.Clone(l.Owned), i, i+1)
	return l, nil
}

// SellHolding changes stock and records one confirmed sale in the same
// library revision. Prices here are totals for the quantity actually sold.
func (l Library) SellHolding(league, key string, n int, total float64) (Library, error) {
	i := l.position(league, key)
	if i < 0 || n <= 0 || n > l.Owned[i].Quantity || !money(total) || total <= 0 {
		return l, errors.New("check the quantity sold and total received")
	}
	h := l.Owned[i]
	sale := Sale{Acquired: h.Acquired, Investment: h.Investment, Name: h.Name, League: h.League, Received: total, SpentKnown: h.PaidKnown, Spent: float64(n) * h.Paid, At: time.Now().UTC()}
	if n > 1 {
		sale.Name = fmt.Sprintf("%d × %s", n, h.Name)
	}
	// Manual inventory marks must never train personal price calibration.
	if h.Item != nil && n == 1 {
		if v := h.Check; v != nil && !h.Quoted.After(sale.At) && sale.At.Sub(h.Quoted) <= 24*time.Hour {
			sale.Estimated, sale.Quick, sale.Patient, sale.Features = v.Fair, v.Quick, v.Patient, v.Features
		}
		sale.Base, sale.Rarity, sale.Class, sale.Corrupted = h.Item.BaseType, string(h.Item.Rarity), h.Item.Class, h.Item.Corrupted
		if h.Item.Rarity == parser.RarityMagic {
			sale.Base = h.Item.MagicBaseType()
		}
	}
	if log := h.Listing; log != nil {
		sale.Listing = log
		sale.Hours = max(0, sale.At.Sub(log.Changes[0].At).Hours())
		sale.Asking = log.Latest() * float64(n)
	}
	l.Sales = append(slices.Clone(l.Sales), sale)
	if n == h.Quantity {
		l.Owned = slices.Delete(slices.Clone(l.Owned), i, i+1)
		return l, nil
	}
	l.Owned = slices.Clone(l.Owned)
	l.Owned[i].Quantity -= n
	return l, nil
}

func (l Library) SnapshotWealth(league string, at time.Time) (Library, error) {
	b := l.Balance(league, at)
	if b.Entries == 0 || b.Unpriced == b.Entries {
		return l, errors.New("price at least one holding first")
	}
	l.Wealth = append(slices.Clone(l.Wealth), WealthPoint{League: league, At: at.UTC(), Value: b.Value, Missing: b.Unpriced})
	if len(l.Wealth) > 720 {
		l.Wealth = l.Wealth[len(l.Wealth)-720:]
	}
	return l, l.checkInventory()
}
