package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"
	"time"

	"pricerth/config"
	"pricerth/internal/gamedata"
	"pricerth/internal/htc"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"pricerth/internal/stats"
	"pricerth/internal/ui"
)

// A desktop session owns immutable indexes and one lazy, serialized engine.
// Authentication, pricing settings, filters and item state belong to each check.
type checkRuntime struct {
	engine func() (*htc.Engine, error)
	mu     sync.Mutex
	data   *checkData
	recent map[[32]byte]ui.RecentQuote
}

type checkData struct {
	born  time.Time
	game  *gamedata.Data
	mu    sync.Mutex
	index *stats.Index
}

func newCheckRuntime() *checkRuntime {
	return &checkRuntime{engine: sync.OnceValues(htc.New), recent: make(map[[32]byte]ui.RecentQuote)}
}

func (r *checkRuntime) dataFor(dir, agent string) *checkData {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.data
	if d == nil || d.game.UserAgent != agent || d.game.CacheDir != dir || time.Since(d.born) >= time.Hour {
		d = &checkData{born: time.Now(), game: newGameData(dir, agent)}
		r.data = d
	}
	return d
}

func (d *checkData) stats(ctx context.Context) (*stats.Index, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.index != nil {
		return d.index, nil
	}
	idx, err := stats.LoadForAgent(ctx, d.game.CacheDir, d.game.UserAgent)
	if err == nil {
		d.index = idx
	}
	return idx, err
}

// Include the exact input (even price notes), league, source toggles and custom
// weighting. Retain only the digest and a display amount, never the clipboard.
func recentKey(text string, cfg *config.Config, opts price.Options) [32]byte {
	b, _ := json.Marshal([]any{cfg, opts.League, opts.ExcludeItems})
	return sha256.Sum256(append(append(b, 0), text...))
}

func (r *checkRuntime) recall(k [32]byte) ui.RecentQuote {
	r.mu.Lock()
	defer r.mu.Unlock()
	q := r.recent[k]
	if time.Since(q.At) >= price.ResultTTL {
		return ui.RecentQuote{}
	}
	return q
}

func (r *checkRuntime) remember(k [32]byte, res *price.Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.recent, k)
	if res == nil || res.Headline.IsZero() || len(res.Cautions) > 0 || res.BoundKind != price.BoundNone ||
		(res.Basis != price.BasisSimilar && res.Basis != price.BasisMarket && res.Basis != price.BasisAsks) {
		return
	}
	if len(r.recent) >= 64 {
		var oldest [32]byte
		var at time.Time
		for key, q := range r.recent {
			if at.IsZero() || q.At.Before(at) {
				oldest, at = key, q.At
			}
		}
		delete(r.recent, oldest)
	}
	r.recent[k] = ui.RecentQuote{Amount: res.Headline, At: time.Now()}
}

// Only workbench entries can use this path. The saved league means start
// can return the check immediately, without a clipboard or league lookup.
func (r *checkRuntime) reopen(ctx context.Context, w project.WorkItem) (c ui.Check) {
	if w.Practice {
		return practiceCheck()
	}
	r.start(ctx, checkFlags{stored: &w}, "", func(check ui.Check) { c = check })
	c.Options.Review = w.Review
	c.Options.Asks = w.Asks
	return
}

func (r *checkRuntime) check(ctx context.Context, text string, show func(ui.Check)) {
	r.start(ctx, checkFlags{}, text, show)
}
