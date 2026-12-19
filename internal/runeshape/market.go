package runeshape

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"pricerth/config"
	"pricerth/internal/gamedata"
	"pricerth/internal/numfmt"
	"pricerth/internal/price"
	"pricerth/internal/sources"
)

var stackLine = regexp.MustCompile(`(?i)^([1-9][0-9]{0,3}|[il|])\s*(?:x{1,2}|×)\s*(.+)$`)

type reward struct {
	name  string
	count int
}

func parse(text string) reward {
	m := stackLine.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return reward{}
	}
	count, err := strconv.Atoi(m[1])
	if err != nil {
		// The 1 glyph can be read as a vertical stroke.
		count = 1
	}
	name := strings.ReplaceAll(m[2], "’", "'")
	return reward{strings.ReplaceAll(name, "''", "'"), count}
}

func category(name string) string {
	// The exchange lists expedition sagas with Ritual items.
	switch n := strings.ToLower(name); {
	case strings.HasSuffix(n, " saga"):
		return "Ritual"
	case strings.HasSuffix(n, " of aldur"):
		return "Runes"
	case strings.HasSuffix(n, " alloy"):
		return "Verisium"
	case strings.HasSuffix(n, " flux"), strings.Contains(n, " flux (level "):
		return "Expedition"
	}
	return sources.MaterialCategory(name)
}

type unit struct {
	divine, exPerDivine float64
	stale               bool
}

func (u unit) label(n int) string {
	total := u.divine * float64(n)
	if total <= 0 {
		return "No quote"
	}
	suffix := " div"
	if total < 1 && u.exPerDivine > 0 {
		total *= u.exPerDivine
		suffix = " ex"
	}
	prefix := ""
	if u.stale {
		prefix = "~"
	}
	return prefix + numfmt.Num(total, 3) + suffix
}

type overview func(context.Context, string, string) (*sources.NinjaExchangeOverview, *sources.Response, error)
type market struct {
	league    string
	get       overview
	byType    map[string]map[string]unit
	cachedAsk func(Gem) string
}

func newMarket(ctx context.Context) (*market, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	if !config.Enabled(cfg.Sources.PoeNinja) {
		return nil, fmt.Errorf("enable poe.ninja for Runeshape prices")
	}
	league := cfg.League
	if league == "" {
		league, err = gamedata.New(config.CacheDir()).DefaultLeague(ctx)
		if err != nil {
			return nil, err
		}
	}
	api := &sources.Ninja{Fetcher: sources.NewFetcher(nil, cfg.UserAgent(), config.CacheDir())}
	rates := sync.OnceValue(func() *sources.Rates {
		r, _ := api.Rates(ctx, league)
		return r
	})
	cachedAsk := func(g Gem) string {
		if d := price.CachedGemAsk(config.CacheDir(), league, g.Name, g.Level, rates); d > 0 {
			return "≈" + (unit{divine: d, exPerDivine: rates().ExaltedPerDivine}).label(1)
		}
		return ""
	}
	return &market{league: league, get: api.ExchangeOverview, byType: make(map[string]map[string]unit), cachedAsk: cachedAsk}, nil
}

func quotes(ov *sources.NinjaExchangeOverview, stale bool) map[string]unit {
	values := make(map[string]float64)
	for _, line := range ov.Lines {
		if d, ok := ov.Core.ToDivine(line.PrimaryValue); ok && d > 0 {
			values[line.ID] = d
		}
	}
	prices := make(map[string]unit)
	ambiguous := make(map[string]bool)
	add := func(item sources.NinjaItem, d float64) {
		if d <= 0 {
			return
		}
		name := strings.ToLower(item.Name)
		if previous, ok := prices[name]; ok && previous.divine != d {
			ambiguous[name] = true
		}
		prices[name] = unit{d, ov.Core.PerDivine("exalted"), stale}
	}
	for _, item := range ov.Core.Items {
		if per := ov.Core.PerDivine(item.ID); per > 0 {
			add(item, 1/per)
		}
	}
	for _, item := range ov.Items {
		// Primary values can be rounded independently of the exchange
		// rate. Use the same reference for both copies of a core currency.
		if per := ov.Core.PerDivine(item.ID); per > 0 {
			add(item, 1/per)
		} else {
			add(item, values[item.ID])
		}
	}
	for name := range ambiguous {
		delete(prices, name)
	}
	return prices
}

// Load at most one overview per newly encountered category per session.
// No screenshot, OCR text or item name goes to the exchange.
func (m *market) lookup(ctx context.Context, lines []strip, text []string) map[string]quote {
	need := make(map[string]bool)
	rewards := make([]reward, len(text))
	out := make(map[string]quote, len(text))
	for i, line := range text {
		r, q := identify(line)
		rewards[i] = r
		if r.count == 0 {
			if q.gem.Name != "" && m.cachedAsk != nil {
				if ask := m.cachedAsk(q.gem); ask != "" {
					q.text = ask
				}
			}
			out[lines[i].key()] = q
			continue
		}
		typ := category(r.name)
		need[typ] = true
		// Named runes such as Aldur's Legacy lack a "Rune" suffix.
		if typ == "Currency" && strings.Contains(r.name, "'s ") {
			need["Runes"] = true
		}
	}
	var wg sync.WaitGroup
	type result struct {
		typ    string
		prices map[string]unit
	}
	results := make(chan result, len(need))
	for typ := range need {
		if _, ok := m.byType[typ]; ok {
			continue
		}
		wg.Go(func() {
			ov, resp, err := m.get(ctx, m.league, typ)
			if err == nil {
				results <- result{typ, quotes(ov, resp.Stale)}
			} else {
				results <- result{typ, nil}
			}
		})
	}
	wg.Wait()
	close(results)
	for res := range results {
		m.byType[res.typ] = res.prices
	}
	for i, r := range rewards {
		if r.count == 0 {
			continue
		}
		key := strings.ToLower(r.name)
		u, present := m.byType[category(r.name)][key]
		if !present && strings.Contains(r.name, "'s ") {
			u = m.byType["Runes"][key]
		}
		out[lines[i].key()] = quote{text: u.label(r.count), value: u.divine * float64(r.count)}
	}
	return out
}
