package runeshape

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"pricerth/config"

	"pricerth/internal/numfmt"

	"pricerth/internal/sources"
)

var stackLine = regexp.MustCompile(`(?i)^([1-9][0-9]{0,3}|[il|])\s*(?:x{1,2}|×)\s*(.+)$`)

type reward struct {
	name  string
	count int
	gem   string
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
	return reward{name: strings.ReplaceAll(name, "''", "'"), count: count}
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
	league   string
	get      overview
	byType   map[string]map[string]unit
	scout    *sources.Scout
	snapshot map[string]unit
}

func newMarket(ctx context.Context) (*market, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return openMarket(ctx, cfg, sources.NewFetcher(client, cfg.UserAgent(), config.CacheDir()))
}

// Runeshape uses only public aggregator data, including league discovery.
// It never loads an account, game trade metadata or past listing searches.
func openMarket(ctx context.Context, cfg *config.Config, fetcher *sources.Fetcher) (*market, error) {
	m := &market{league: cfg.League, byType: make(map[string]map[string]unit)}
	if config.Enabled(cfg.Sources.PoeNinja) {
		n := &sources.Ninja{Fetcher: fetcher}
		m.get = n.ExchangeOverview
		if m.league == "" {
			m.league, _ = n.CurrentLeague(ctx)
		}
	}
	if config.Enabled(cfg.Sources.Poe2Scout) {
		m.scout = &sources.Scout{Fetcher: fetcher}
		if m.league == "" {
			m.league, _ = m.scout.CurrentLeague(ctx)
		}
	}
	if m.get == nil && m.scout == nil {
		return nil, fmt.Errorf("enable poe.ninja or poe2scout for Runeshape prices")
	}
	// If neither provider knows the league we can still label the rows.
	return m, nil
}

func (r reward) category() string {
	switch r.gem {
	case "skill":
		return "" // no named skill category on the Ninja exchange
	case "support":
		return "LineageSupportGems"
	}
	return category(r.name)
}

// Fetch Scout once on the first missing or stale Ninja quote. Only exact
// names in the same reward class qualify. Never price a named skill as an
// uncut gem, or use a price for a different level.
func (m *market) fallback(ctx context.Context, r reward) unit {
	if m.scout == nil || m.league == "" {
		return unit{}
	}
	if m.snapshot == nil {
		m.snapshot = make(map[string]unit)
		items, _ := m.scout.ExchangeQuotes(ctx, m.league)
		ambiguous := make(map[string]bool)
		for _, q := range items {
			group := ""
			switch q.Category {
			case "skillgems":
				group = "skill"
			case "supportgems", "lineagesupportgems":
				group = "support"
			}
			key := group + ":" + strings.ToLower(q.Name)
			if prev, ok := m.snapshot[key]; ok && prev.divine != q.Divine {
				ambiguous[key] = true
			}
			m.snapshot[key] = unit{q.Divine, q.ExaltedPerDivine, q.Stale}
		}
		for k := range ambiguous {
			delete(m.snapshot, k)
		}
	}
	return m.snapshot[r.gem+":"+strings.ToLower(r.name)]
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
			out[lines[i].key()] = q
			continue
		}
		typ := r.category()
		if typ == "" || m.get == nil || m.league == "" {
			continue
		}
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
		u, present := m.byType[r.category()][key]
		if !present && r.gem == "" && strings.Contains(r.name, "'s ") {
			u = m.byType["Runes"][key]
		}
		if u.divine <= 0 || u.stale {
			if alt := m.fallback(ctx, r); alt.divine > 0 && (u.divine <= 0 || !alt.stale) {
				u = alt
			}
		}
		out[lines[i].key()] = quote{text: u.label(r.count), value: u.divine * float64(r.count)}
	}
	return out
}
