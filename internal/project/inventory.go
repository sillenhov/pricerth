package project

import (
	"errors"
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

func (h Holding) Key() string {
	if h.Item == nil {
		return "stock/" + normalized(h.Name)
	}
	return WorkKey(h.League, h.Item)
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
