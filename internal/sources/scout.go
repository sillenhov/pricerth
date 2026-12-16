package sources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ScoutBaseURL is the poe2scout API.
const ScoutBaseURL = "https://api.poe2scout.com"

// ScoutSite is poe2scout's website (for "open in browser").
const ScoutSite = "https://poe2scout.com"

// Scout reads poe2scout (fallback for currency, uniques and rates). Its
// prices are in exalted orbs.
type Scout struct {
	Fetcher *Fetcher
	BaseURL string // ScoutBaseURL if empty
}

func (s *Scout) base() string {
	if s.BaseURL != "" {
		return strings.TrimRight(s.BaseURL, "/")
	}
	return ScoutBaseURL
}

// ScoutLeague is one entry of /poe2/Leagues.
type ScoutLeague struct {
	Value             string    `json:"Value"`
	IsCurrent         bool      `json:"IsCurrent"`
	DivinePrice       flexFloat `json:"DivinePrice"`      // exalted per divine
	ChaosDivinePrice  flexFloat `json:"ChaosDivinePrice"` // chaos per divine
	BaseCurrencyApiID string    `json:"BaseCurrencyApiId"`
}

type scoutCurrency struct {
	ApiID        string    `json:"ApiId"`
	Text         string    `json:"Text"`
	CurrentPrice flexFloat `json:"CurrentPrice"`
}

type scoutCurrencyPage struct {
	Items []scoutCurrency `json:"Items"`
}

type scoutUnique struct {
	Name            string    `json:"Name"`
	Type            string    `json:"Type"`
	Text            string    `json:"Text"`
	CategoryApiID   string    `json:"CategoryApiId"`
	CurrentPrice    flexFloat `json:"CurrentPrice"`
	CurrentQuantity flexFloat `json:"CurrentQuantity"`
}

type scoutUniquePage struct {
	Items []scoutUnique `json:"Items"`
}

func (s *Scout) leaguePath(league string) string {
	return fmt.Sprintf("%s/poe2/Leagues/%s", s.base(), url.PathEscape(league))
}

// league returns the league entry with its exalted and chaos rates.
func (s *Scout) league(ctx context.Context, league string) (*ScoutLeague, bool, error) {
	var ls []ScoutLeague
	r, err := s.Fetcher.GetJSON(ctx, s.base()+"/poe2/Leagues", &ls)
	if err != nil {
		return nil, false, err
	}
	for i := range ls {
		if ls[i].Value == league {
			l := &ls[i]
			if l.BaseCurrencyApiID != "" && l.BaseCurrencyApiID != "exalted" {
				return nil, false, fmt.Errorf("poe2scout: unexpected base currency %q", l.BaseCurrencyApiID)
			}
			if l.DivinePrice <= 0 {
				return nil, false, fmt.Errorf("poe2scout: no divine price for %s", league)
			}
			return l, r.Stale, nil
		}
	}
	return nil, false, fmt.Errorf("poe2scout: league %q: %w", league, ErrNotFound)
}

// Rates reads exalted/chaos per divine for league, plus the divine value of
// each currency in the "currency" category (best effort).
func (s *Scout) Rates(ctx context.Context, league string) (*Rates, error) {
	l, stale, err := s.league(ctx, league)
	if err != nil {
		return nil, err
	}
	ex := float64(l.DivinePrice)
	r := &Rates{
		Source:           NameScout,
		ExaltedPerDivine: ex,
		ChaosPerDivine:   float64(l.ChaosDivinePrice),
		Values:           map[string]float64{"divine": 1, "exalted": 1 / ex},
		Stale:            stale,
	}
	if r.ChaosPerDivine > 0 {
		r.Values["chaos"] = 1 / r.ChaosPerDivine
	}
	var page scoutCurrencyPage
	u := s.leaguePath(league) + "/Currencies/ByCategory?category=currency&page=1&perPage=100"
	if _, err := s.Fetcher.GetJSON(ctx, u, &page); err == nil {
		for _, c := range page.Items {
			if _, have := r.Values[c.ApiID]; !have && c.ApiID != "" && c.CurrentPrice > 0 {
				r.Values[c.ApiID] = float64(c.CurrentPrice) / ex
			}
		}
	}
	return r, nil
}

// Currency prices one currency by its exchange id.
func (s *Scout) Currency(ctx context.Context, league, apiID string) (*Quote, error) {
	if apiID == "" {
		return nil, ErrNotFound
	}
	l, _, err := s.league(ctx, league)
	if err != nil {
		return nil, err
	}
	var c scoutCurrency
	resp, err := s.Fetcher.GetJSON(ctx, s.leaguePath(league)+"/Currencies/"+url.PathEscape(apiID), &c)
	if err != nil {
		return nil, notFound(err)
	}
	if c.CurrentPrice <= 0 {
		return nil, ErrNotFound
	}
	return &Quote{
		Source:           NameScout,
		Divine:           float64(c.CurrentPrice) / float64(l.DivinePrice),
		ExaltedPerDivine: float64(l.DivinePrice),
		ChaosPerDivine:   float64(l.ChaosDivinePrice),
		Name:             c.Text,
		URL:              ScoutSite,
		Stale:            resp.Stale,
		StaleAge:         resp.Age,
	}, nil
}

// Unique prices a unique by name and exact base type.
func (s *Scout) Unique(ctx context.Context, league, name, baseType, class string) (*Quote, error) {
	cat := scoutUniqueCategory(class)
	if cat == "" || name == "" {
		return nil, ErrNotFound
	}
	l, _, err := s.league(ctx, league)
	if err != nil {
		return nil, err
	}
	u := fmt.Sprintf("%s/Uniques/ByCategory?category=%s&search=%s&page=1&perPage=25",
		s.leaguePath(league), url.QueryEscape(cat), url.QueryEscape(name))
	var page scoutUniquePage
	resp, err := s.Fetcher.GetJSON(ctx, u, &page)
	if err != nil {
		return nil, notFound(err)
	}
	var pick *scoutUnique
	bases := map[string]bool{}
	for i, it := range page.Items {
		if fold(it.Name) != fold(name) || it.CurrentPrice <= 0 {
			continue
		}
		bases[fold(it.Type)] = true
		if pick == nil && (baseType == "" || fold(it.Type) == fold(baseType)) {
			pick = &page.Items[i]
		}
	}
	if pick == nil || (baseType == "" && len(bases) > 1) {
		return nil, ErrNotFound // no line for this base, or several bases and none to choose by
	}
	return &Quote{
		Source:           NameScout,
		Divine:           float64(pick.CurrentPrice) / float64(l.DivinePrice),
		ExaltedPerDivine: float64(l.DivinePrice),
		ChaosPerDivine:   float64(l.ChaosDivinePrice),
		Listings:         int(pick.CurrentQuantity),
		Name:             pick.Name + ", " + pick.Type,
		URL:              ScoutSite,
		Stale:            resp.Stale,
		StaleAge:         resp.Age,
	}, nil
}

func notFound(err error) error {
	var he *HTTPError
	if errors.As(err, &he) && (he.Status == http.StatusNotFound || he.Status == http.StatusBadRequest) {
		return ErrNotFound
	}
	return err
}

// scoutUniqueCategory maps an item class to a poe2scout unique category.
func scoutUniqueCategory(class string) string {
	c := fold(class)
	switch {
	case c == "rings" || c == "amulets" || c == "belts":
		return "accessory"
	case strings.Contains(c, "flask") || c == "charms":
		return "flask"
	case c == "jewels":
		return "jewel"
	case c == "relics":
		return "sanctum"
	case strings.Contains(c, "tablet") || c == "waystones":
		return "map"
	case armourClasses[c]:
		return "armour"
	case weaponClasses[c]:
		return "weapon"
	}
	return ""
}
