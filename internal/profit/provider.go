package profit

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/craft"
	"pricerth/internal/gamedata"
	"pricerth/internal/htc"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

type Local struct {
	Check   *price.Result
	Imports Snapshot
	League  string
	Dir     string
	Rates   price.Rates
	Now     time.Time
}

func (p Local) Offers(ctx context.Context, f Filters) ([]Offer, error) {
	list := append(Snapshot(nil), p.Imports...)
	if r := p.Check; r != nil && r.League == p.League {
		if r.OwnListing != nil {
			own := *r.OwnListing
			own.Status = price.ListingOwn
			list = append(list, Offer{Listing: own, Seen: p.Now})
		}
		for _, l := range r.MarketListings() {
			if r.IsOwn(l) {
				l.Status = price.ListingOwn
			}
			list = append(list, Offer{Listing: l, Seen: r.EstimatedAt})
		}
	}
	for _, l := range price.CachedOffers(ctx, p.Dir, p.League, f.Class, f.Base, p.Now, p.Rates) {
		list = append(list, Offer{Listing: l, Seen: p.Now})
	}
	return list, ctx.Err()
}

// Load is invoked only by explicit searches. A checked item's exchange rates
// stay fixed throughout the evaluation, including every simulated outcome.
func Load(ctx context.Context, local Local, f Filters) (Finder, error) {
	cfg, err := config.Load()
	if err != nil {
		return Finder{}, err
	}
	dir := config.CacheDir()
	game := gamedata.New(dir)
	game.UserAgent = cfg.UserAgent()
	if local.League == "" {
		local.League = cfg.League
	}
	if local.League == "" {
		local.League, err = game.DefaultLeague(ctx)
		if err != nil {
			return Finder{}, fmt.Errorf("Choose a league to search cached offers.")
		}
	}
	rules, _ := modvalue.NewFromLists(modvalue.Lists{Key: cfg.Mods.Key, Valuable: cfg.Mods.Valuable, Minor: cfg.Mods.Minor, Trash: cfg.Mods.Trash, Normal: cfg.Mods.Normal, OpenSlotValue: cfg.Mods.OpenSlotValue})
	deps := price.Deps{Game: game, CacheDir: dir, UserAgent: cfg.UserAgent(), Mods: rules}
	if idx, e := stats.LoadFile(filepath.Join(dir, "data", "stats.json")); e == nil {
		deps.Stats = idx
	}
	opts := price.Options{League: local.League, DisableNinja: !config.Enabled(cfg.Sources.PoeNinja), DisableScout: !config.Enabled(cfg.Sources.Poe2Scout)}
	local.Now = time.Now()
	if local.Check != nil && local.Check.League == local.League {
		local.Rates = local.Check.Rates
	}
	if local.Rates.ExaltedPerDivine == 0 {
		local.Rates = price.ExchangeSnapshot(ctx, deps, opts)
	}
	if !opts.DisableNinja {
		_ = game.LoadStatic(ctx)
	}
	var engine craft.Engine
	if f.Slams {
		e, err := htc.New()
		if err != nil {
			return Finder{}, err
		}
		engine = e
	}
	snapshot := &price.Result{Rates: local.Rates, League: local.League}
	return Finder{Now: local.Now, League: local.League, Source: local, Engine: engine, Rates: local.Rates, Summarize: func(it *parser.Item) *price.ItemSummary { return price.CandidateSummary(it, deps) }, Cost: func(ctx context.Context, name string) (float64, bool) {
		return price.CheckedCost(ctx, deps, opts, snapshot, name)
	}}, ctx.Err()
}

// TradeURL opens the site's search editor. Profit Maker never polls a trade
// endpoint. Unsupported local constraints stay in the results filter.
func TradeURL(league string, f Filters, it *parser.Item) string {
	if league == "" || gamedata.ClassCategory(f.Class) == "" {
		return ""
	}
	q := trade.Query{Type: f.Base, Status: &trade.Option{Option: trade.StatusSecurable}}
	if it != nil {
		q.Type = htc.BaseName(it)
		f.Rarity = string(it.Rarity)
		q.SetFilter(trade.GroupType, "quality", trade.RangeFilter(trade.F(float64(it.Quality)), trade.F(float64(it.Quality))))
		if trade.ClassMaxSockets(it.Class) > 0 {
			q.SetFilter(trade.GroupEquipment, "total_augment_sockets", trade.RangeFilter(trade.F(float64(it.RuneSockets)), trade.F(float64(it.RuneSockets))))
		}
		for _, key := range []struct{ name, id string }{{"Energy Shield", "es"}, {"Evasion Rating", "ev"}, {"Armour", "ar"}} {
			if v := it.Properties[key.name]; v > 0 {
				q.SetFilter(trade.GroupEquipment, key.id, trade.RangeFilter(trade.F(v*.9), nil))
			}
		}
	} else {
		max := f.MaxBuy
		if f.Budget > 0 && (max == 0 || max > f.Budget) {
			max = f.Budget
		}
		if max > 0 {
			q.SetFilter(trade.GroupTrade, "price", trade.Filter{Option: "divine", Max: trade.F(max)})
		}
	}
	q.SetFilter(trade.GroupType, "category", trade.OptionFilter(gamedata.ClassCategory(f.Class)))
	if f.Level > 0 {
		q.SetFilter(trade.GroupType, "ilvl", trade.RangeFilter(trade.F(float64(f.Level)), nil))
	}
	if f.Rarity != "" {
		q.SetFilter(trade.GroupType, "rarity", trade.OptionFilter(strings.ToLower(f.Rarity)))
	}
	for _, k := range []string{"corrupted", "mirrored"} {
		q.SetFilter(trade.GroupMisc, k, trade.BoolFilter(false))
	}
	group := trade.StatGroup{Type: "and"}
	for _, def := range price.TotalStats {
		v := f.Totals[def.ID]
		if v > 0 && strings.HasPrefix(def.ID, "pseudo.") {
			group.Filters = append(group.Filters, trade.StatFilter{ID: def.ID, Value: &trade.StatValue{Min: trade.F(v)}})
		}
	}
	if len(group.Filters) > 0 {
		q.Stats = []trade.StatGroup{group}
	}
	return trade.SearchURLForQuery(league, &trade.SearchRequest{Query: q})
}
