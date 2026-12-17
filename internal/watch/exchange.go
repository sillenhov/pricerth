// Package watch refreshes only the exchange categories explicitly saved by
// the player. Gear watches run locally when a check or an import completes.
package watch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/project"
	"pricerth/internal/sources"
)

const Interval = time.Hour

type Quote struct {
	ID, Name string
	Unit     float64
	At       time.Time
}

type category struct{ league, kind string }

func client() (*sources.Ninja, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, errors.New("check config.json before refreshing watches")
	}
	if !config.Enabled(cfg.Sources.PoeNinja) {
		return nil, errors.New("poe.ninja is disabled in config.json")
	}
	return &sources.Ninja{Fetcher: sources.NewFetcher(nil, cfg.UserAgent(), config.CacheDir())}, nil
}

func quotes(ctx context.Context, n *sources.Ninja, key category) ([]Quote, error) {
	if strings.TrimSpace(key.league) == "" || len(key.league) > 100 || !slices.Contains(sources.NinjaExchangeTypes, key.kind) {
		return nil, errors.New("choose a league and an exchange category")
	}
	ov, resp, err := n.ExchangeOverview(ctx, key.league, key.kind)
	if err != nil {
		return nil, errors.New("poe.ninja is unavailable. Try again later")
	}
	if resp.Stale || resp.Fetched.IsZero() {
		return nil, errors.New("stale data skipped. Waiting for fresh quotes")
	}
	names := make(map[string]string)
	for _, list := range [][]sources.NinjaItem{ov.Core.Items, ov.Items} {
		for _, item := range list {
			if item.Name != "" {
				names[item.ID] = item.Name
			}
		}
	}
	var out []Quote
	for _, l := range ov.Lines {
		amount, ok := ov.Core.ToDivine(l.PrimaryValue)
		if l.ID != "" && names[l.ID] != "" && ok && amount > 0 && !math.IsInf(amount, 0) {
			out = append(out, Quote{l.ID, names[l.ID], amount, resp.Fetched.UTC()})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no usable quotes for this league and category")
	}
	return out, nil
}

func Find(ctx context.Context, league, kind, query string) ([]Quote, error) {
	n, err := client()
	if err != nil {
		return nil, err
	}
	items, err := quotes(ctx, n, category{league, kind})
	if err != nil {
		return nil, err
	}
	terms := strings.Fields(strings.ToLower(query))
	items = slices.DeleteFunc(items, func(q Quote) bool {
		name := strings.ToLower(q.Name)
		for _, t := range terms {
			if !strings.Contains(name, t) {
				return true
			}
		}
		return false
	})
	if len(items) == 0 {
		return nil, errors.New("no matches. Shorten the search or choose a different category")
	}
	return items, nil
}

// The disk cache and its validators still apply to a manual refresh.
func Refresh(ctx context.Context, s project.Store, manual bool) error {
	return refresh(ctx, s, manual, client, time.Now().UTC())
}
func refresh(ctx context.Context, s project.Store, manual bool, load func() (*sources.Ninja, error), now time.Time) error {
	l, err := s.Watches()
	if err != nil {
		return err
	}
	var due []project.Watch
	for _, w := range l.Rules {
		if !w.Paused && w.UsesExchange() && (manual || now.Sub(w.Checked) >= Interval) {
			due = append(due, w)
		}
	}
	if len(due) == 0 {
		return nil
	}
	n, setupErr := load()
	type overview struct {
		items []Quote
		err   error
	}
	cache := map[category]overview{}
	var firstErr error
	lookup := func(k category) ([]Quote, error) {
		if v, ok := cache[k]; ok {
			return v.items, v.err
		}
		var items []Quote
		e := setupErr
		if e == nil {
			items, e = quotes(ctx, n, k)
		}
		if e != nil && firstErr == nil {
			firstErr = e
		}
		cache[k] = overview{items, e}
		return items, e
	}
	var updates []project.WatchUpdate
	for _, w := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p, problem := observation(w, lookup)
		updates = append(updates, project.WatchUpdate{ID: w.ID, At: now, Point: p, Problem: problem})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, err := s.UpdateWatches(updates); err != nil {
		return err
	}
	return firstErr
}

// A partial basket is never cheaper. Reject the entire observation if one
// currency is missing, ambiguous or stale, even across multiple categories.
func observation(w project.Watch, lookup func(category) ([]Quote, error)) (project.WatchPoint, string) {
	p := project.WatchPoint{Source: "poe.ninja"}
	add := func(kind, name, id string, qty float64) string {
		items, err := lookup(category{w.League, kind})
		if err != nil {
			return err.Error()
		}
		var found Quote
		for _, q := range items {
			if q.Name == name && (id == "" || q.ID == id) {
				if found.ID != "" {
					return "Multiple prices for " + name
				}
				found = q
			}
		}
		if found.ID == "" || found.At.IsZero() || !(found.Unit > 0) {
			return "No current quote for " + name
		}
		if found.At.After(p.At) {
			p.At = found.At
		}
		p.Price += qty * found.Unit
		return ""
	}
	if len(w.Basket) == 0 {
		if e := add(w.Category, w.Name, w.ExchangeID, float64(w.Quantity)); e != "" {
			return project.WatchPoint{}, e
		}
	} else {
		for _, m := range w.Basket {
			qty := float64(m.Quantity)
			if w.Compare != nil {
				qty = m.Mean
			}
			if e := add(sources.MaterialCategory(m.Name), m.Name, "", qty); e != "" {
				return project.WatchPoint{}, e
			}
		}
		if c := w.Compare; c != nil {
			p.Source = "Avg. craft"
			p.Price = c.Initial + (p.Price+(1-c.Chance)*c.Replacement)/c.Chance
		}
	}
	return p, ""
}

var wake = make(chan struct{}, 1)

func Changed() {
	select {
	case wake <- struct{}{}:
	default:
	}
}

type Notice struct {
	ID      uint64
	Message string
}

func alerts(s project.Store, notify func(Notice)) {
	l, err := s.Watches()
	if err != nil || !slices.ContainsFunc(l.Rules, func(w project.Watch) bool { return w.Pending && w.Visible(time.Now()) }) {
		return
	}
	batch, err := s.TakeAlerts()
	if err != nil || len(batch) == 0 {
		return
	}
	groups := project.GroupAlerts(batch, time.Now())
	if len(groups) == 0 {
		return
	}
	first := groups[0][0]
	msg := fmt.Sprintf("%d × %s · %.5g div · %s", first.Quantity, first.Name, first.Alert.Price, first.League)
	if first.BelowOthers > 0 && first.Alert.Reference > 0 {
		msg += fmt.Sprintf(" · %.0f%% below other sellers", 100*(1-first.Alert.Price/first.Alert.Reference))
	} else if first.DropFrom > 0 {
		msg += fmt.Sprintf(" · down %.0f%%", 100*(1-first.Alert.Price/first.DropFrom))
	} else if first.Upgrade {
		msg += " · upgrade"
	}
	if len(groups) > 1 {
		msg += fmt.Sprintf(" and %d more", len(groups)-1)
	}
	action := "Open Watch"
	if first.ProjectID != "" {
		action = "Open project"
	}
	notify(Notice{first.ID, msg + " · " + action})
}

// Run is owned by the resident app. Checking for due rules does no network
// work until an active exchange watch exists.
func Run(ctx context.Context, notify func(Notice)) {
	s := project.Store{Dir: filepath.Join(filepath.Dir(config.Path()), "projects")}
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		alerts(s, notify)
		sub, cancel := context.WithTimeout(ctx, 45*time.Second)
		_ = Refresh(sub, s, false)
		cancel()
		if ctx.Err() != nil {
			return
		}
		alerts(s, notify)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-wake:
		}
	}
}
