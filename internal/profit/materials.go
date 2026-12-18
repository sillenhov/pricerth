package profit

import (
	"context"
	"strings"
	"sync"

	"pricerth/internal/gamedata"
	"pricerth/internal/price"
	"pricerth/internal/sources"
	"pricerth/internal/watch"
)

// One category snapshot per search. A listing preview can ask for more
// materials later, so concurrent previews share the same quotes safely.
type materials struct {
	mu         sync.Mutex
	league     string
	rates      price.Rates
	game       *gamedata.Data
	disabled   bool
	read       func(context.Context, string, string, string) ([]watch.Quote, error)
	categories map[string][]watch.Quote
}

func newMaterials(league string, rates price.Rates, game *gamedata.Data, disabled bool) *materials {
	return &materials{league: league, rates: rates, game: game, disabled: disabled, read: watch.Find, categories: map[string][]watch.Quote{}}
}

func (m *materials) lookup(ctx context.Context, name string) (float64, bool) {
	if name == "Divine Orb" {
		return 1, true
	}
	if m.disabled || ctx.Err() != nil {
		return 0, false
	}
	var unit price.Unit
	switch name {
	case "Exalted Orb":
		unit = price.UnitExalted
	case "Chaos Orb":
		unit = price.UnitChaos
	}
	if unit != "" {
		if v, ok := m.rates.ToDivine(price.Amount{Value: 1, Unit: unit}); ok && valid(v) {
			return v, true
		}
	}
	var id, kind string
	if m.game != nil {
		id, _ = m.game.ExchangeID(name)
		kind = sources.NinjaExchangeType(m.game.ExchangeCategory(id), id)
	}
	if kind == "" {
		kind = sources.MaterialCategory(name)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list, cached := m.categories[kind]
	if !cached {
		var err error
		// Find rejects expired feed responses. Keep failures for this search
		// so an unavailable feed is not retried for every grade of a material.
		list, err = m.read(ctx, m.league, kind, "")
		if ctx.Err() != nil {
			return 0, false
		}
		if err != nil {
			list = nil
		}
		m.categories[kind] = list
	}
	for _, q := range list {
		if (id != "" && q.ID == id || strings.EqualFold(name, q.Name)) && !q.At.IsZero() && valid(q.Unit) {
			return q.Unit, true
		}
	}
	return 0, false
}
