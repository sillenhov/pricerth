package sources

import (
	"context"
	"strings"
)

// CurrentLeague selects the indexed, public softcore challenge economy.
// Do not guess from the order of historical or permanent leagues.
func (n *Ninja) CurrentLeague(ctx context.Context) (string, error) {
	var state struct {
		EconomyLeagues []struct {
			Name                         string
			Hardcore, Indexed, IsPrivate bool
		}
	}
	if _, err := n.Fetcher.GetJSON(ctx, n.base()+"/poe2/api/data/index-state", &state); err != nil {
		return "", err
	}
	for _, l := range state.EconomyLeagues {
		if l.Indexed && !l.Hardcore && !l.IsPrivate && l.Name != "" && l.Name != "Standard" && l.Name != "Early Access" {
			return l.Name, nil
		}
	}
	return "", ErrNotFound
}

func (s *Scout) CurrentLeague(ctx context.Context) (string, error) {
	var leagues []ScoutLeague
	if _, err := s.Fetcher.GetJSON(ctx, s.base()+"/poe2/Leagues", &leagues); err != nil {
		return "", err
	}
	for _, l := range leagues {
		if l.IsCurrent && l.Value != "" && !strings.HasPrefix(l.Value, "HC ") && !strings.Contains(l.Value, "Hardcore") && l.Value != "Standard" {
			return l.Value, nil
		}
	}
	return "", ErrNotFound
}

// ScoutExchangeQuote retains the category to distinguish named gems from
// uncut gems, even if a future catalogue publishes both at the same level.
type ScoutExchangeQuote struct {
	Category string
	Quote
}

// ExchangeQuotes reads a single league-wide snapshot. Its exchange rows
// have an API id, while unique equipment rows in the same feed do not.
func (s *Scout) ExchangeQuotes(ctx context.Context, league string) ([]ScoutExchangeQuote, error) {
	l, stale, err := s.league(ctx, league)
	if err != nil {
		return nil, err
	}
	var items []struct {
		scoutCurrency
		Category string `json:"CategoryApiId"`
	}
	resp, err := s.Fetcher.GetJSON(ctx, s.leaguePath(league)+"/Items", &items)
	if err != nil {
		return nil, err
	}
	var result []ScoutExchangeQuote
	ex := float64(l.DivinePrice)
	for _, item := range items {
		if item.ApiID == "" || item.Text == "" || item.CurrentPrice <= 0 {
			continue
		}
		result = append(result, ScoutExchangeQuote{Category: item.Category, Quote: Quote{
			Source: NameScout, Name: item.Text, Divine: float64(item.CurrentPrice) / ex, ExaltedPerDivine: ex, Stale: stale || resp.Stale,
		}})
	}
	return result, nil
}
