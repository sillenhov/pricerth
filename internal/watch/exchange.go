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
	groups := map[category][]project.Watch{}
	for _, w := range l.Rules {
		if w.Paused || w.Offer != nil || !manual && now.Sub(w.Checked) < Interval {
			continue
		}
		k := category{w.League, w.Category}
		groups[k] = append(groups[k], w)
	}
	if len(groups) == 0 {
		return nil
	}
	n, setupErr := load()
	for k, rules := range groups {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var items []Quote
		err = setupErr
		if err == nil {
			items, err = quotes(ctx, n, k)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var updates []project.WatchUpdate
		for _, r := range rules {
			u := project.WatchUpdate{ID: r.ID, At: now}
			if err != nil {
				u.Problem = err.Error()
			} else {
				idx := slices.IndexFunc(items, func(q Quote) bool { return q.ID == r.ExchangeID && q.Name == r.Name })
				if idx < 0 {
					u.Problem = "No current quote for this item"
				} else {
					q := items[idx]
					u.Point = project.WatchPoint{Source: "poe.ninja", Price: q.Unit * float64(r.Quantity), At: q.At}
				}
			}
			updates = append(updates, u)
		}
		if _, e := s.UpdateWatches(updates); e != nil {
			return e
		}
		if err != nil && setupErr == nil {
			return err
		}
	}
	return setupErr
}

var wake = make(chan struct{}, 1)

func Changed() {
	select {
	case wake <- struct{}{}:
	default:
	}
}

func alerts(s project.Store, notify func(string)) {
	l, err := s.Watches()
	if err != nil || !slices.ContainsFunc(l.Rules, func(w project.Watch) bool { return w.Pending }) {
		return
	}
	batch, err := s.TakeAlerts()
	if err != nil || len(batch) == 0 {
		return
	}
	first := batch[0]
	msg := fmt.Sprintf("%d × %s · %.5g div · %s", first.Quantity, first.Name, first.Alert.Price, first.League)
	if len(batch) > 1 {
		msg += fmt.Sprintf(" and %d more", len(batch)-1)
	}
	notify(msg + " · Open Watch")
}

// Run is owned by the resident app. Checking for due rules does no network
// work until an active exchange watch exists.
func Run(ctx context.Context, notify func(string)) {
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
