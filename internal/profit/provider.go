package profit

import (
	"context"
	"fmt"
	"net/http"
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
	"pricerth/internal/sources"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
	"pricerth/internal/watch"
)

type Local struct {
	CacheOnly  bool
	Check      *price.Result
	Market     Snapshot
	Markets    *MarketReview
	ringIndex  [4]float64
	Automatic  bool
	recipePlan []Criteria
	recipeIDs  map[recipeKey][]string
	Preview    func(MarketReview, price.Rates, string)
	Request    *Probe
	Band       int
	Batch      *PresetBatch
	Presets    []Strategy
	Reads      []Coverage
	Progress   func(Coverage)
	Reading    func(int, context.CancelFunc)
	Coverage   Coverage
	Imports    Snapshot
	League     string
	Dir        string
	Rates      price.Rates
	Now        time.Time
}

func (p Local) pricedImports() (Snapshot, error) {
	list := append(Snapshot(nil), p.Imports...)
	for i := range list {
		list[i].Origin = "Import"
		l := &list[i].Listing
		if l.Amount > 0 && l.Currency != "" {
			v, err := inDivines(p.Rates, price.Amount{Value: l.Amount, Unit: price.Unit(l.Currency)})
			if err != nil {
				return nil, fmt.Errorf("Imported ask · %w", err)
			}
			l.Divine = v
		}
	}
	return list, nil
}

func (p Local) Offers(ctx context.Context, f Filters) ([]Offer, error) {
	if f.Category == Exchange {
		return nil, nil
	}
	list, err := p.pricedImports()
	if err != nil {
		return nil, err
	}
	// A second scan can reuse recent stock with a newer exchange rate.
	// Keep the original amount so a later scan can value it again.
	revalue := func(l *price.Listing, stale bool) {
		if stale || l.Amount > 0 && (l.Currency == "exalted" || l.Currency == "chaos") {
			l.Divine, _ = p.Rates.ToDivine(price.Amount{Value: l.Amount, Unit: price.Unit(l.Currency)})
		}
	}
	for _, offer := range p.Market {
		revalue(&offer.Listing, false)
		list = append(list, offer)
	}
	if r := p.Check; r != nil && r.League == p.League {
		if r.OwnListing != nil {
			own := *r.OwnListing
			own.Status = price.ListingOwn
			list = append(list, Offer{Listing: own, Seen: p.Now})
		}
		for _, l := range r.MarketListings() {
			if r.IsOwn(l) {
				l.Status = price.ListingOwn
			} else {
				revalue(&l, r.StaleRates)
			}
			seen := r.EstimatedAt
			if !l.Observed.IsZero() && l.Observed.Before(seen) {
				seen = l.Observed
			}
			list = append(list, Offer{Origin: "Price check", Listing: l, Seen: seen})
		}
	}
	// Multi-search reads the league once. Candidate rules never constrain comparables.
	if len(p.Presets) > 0 || len(f.Others) > 0 || f.Class == AllTypes || isParent(f.Class) {
		f.Class, f.Base = "", ""
	}
	for _, l := range price.CachedOffers(ctx, p.Dir, p.League, f.Class, f.Base, p.Now, p.Rates) {
		list = append(list, Offer{Origin: "Cache", Listing: l, Seen: l.Observed})
	}
	return list, ctx.Err()
}

// The same rates price purchases, budgets and all simulated outcomes.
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
	if local.League == "" && local.CacheOnly {
		return Finder{}, fmt.Errorf("No local league selected.")
	}
	if local.League == "" {
		local.League, err = game.DefaultLeague(ctx)
		if err != nil {
			return Finder{}, fmt.Errorf("Choose a league to search cached offers.")
		}
	}
	rules, _ := modvalue.NewFromLists(modvalue.Lists{Key: cfg.Mods.Key, Valuable: cfg.Mods.Valuable, Minor: cfg.Mods.Minor, Trash: cfg.Mods.Trash, Normal: cfg.Mods.Normal, OpenSlotValue: cfg.Mods.OpenSlotValue})
	deps := price.Deps{Game: game, CacheDir: dir, UserAgent: cfg.UserAgent(), Mods: rules}
	if f.Category != Exchange {
		idx, e := stats.LoadFile(filepath.Join(dir, "data", "stats.json"))
		if e != nil && local.CacheOnly {
			return Finder{}, e
		}
		if e != nil {
			idx, e = stats.LoadForAgent(ctx, dir, cfg.UserAgent())
			if e != nil {
				return Finder{}, fmt.Errorf("No trade stat index. Run a price check online before comparing offers.")
			}
		}
		deps.Stats = idx
	}
	opts := price.Options{League: local.League, DisableNinja: !config.Enabled(cfg.Sources.PoeNinja), DisableScout: !config.Enabled(cfg.Sources.Poe2Scout)}
	if local.Check != nil && !local.Check.StaleRates && local.Check.League == local.League && time.Since(local.Check.EstimatedAt) < price.ResultTTL {
		local.Rates = local.Check.Rates
	}
	if !local.CacheOnly && (local.Rates.ExaltedPerDivine == 0 || local.Rates.ChaosPerDivine == 0) {
		if rates := price.ExchangeSnapshot(ctx, deps, opts); rates.ExaltedPerDivine > 0 && rates.ChaosPerDivine > 0 || local.Rates == (price.Rates{}) {
			local.Rates = rates
		}
	}
	f, err = f.Divines(local.Rates)
	if err != nil {
		return Finder{}, err
	}
	if f.Category == Exchange {
		local.Imports = nil
	}
	// Check imports before spending the player's live request allowance.
	if _, err := local.pricedImports(); err != nil {
		return Finder{}, err
	}
	if local.Batch != nil {
		local.Presets, err = local.Batch.resolve(f, local.Rates)
		if err != nil {
			return Finder{}, err
		}
		local.Batch = nil
		// Only a player-initiated all-presets scan reads external market
		// summaries. Specific searches, cache rechecks and watches skip them.
		if !local.CacheOnly {
			limits := exchangeLimits{filters: f, band: local.Band, fitLots: local.Automatic}
			var review MarketReview
			if f.Category.needsExchange() {
				review = recentExchange.check(ctx, http.DefaultClient, cfg.Contact, local.League, time.Now(), local.Rates, limits)
			}
			local.Markets = &review
			if !local.Automatic && local.Preview != nil && len(review.Leads) > 0 {
				local.Preview(review, local.Rates, local.League)
			}
			if !opts.DisableNinja && !f.HighOnly && f.MinChance == 0 {
				ninja := sources.Ninja{Fetcher: sources.NewFetcher(deps.HTTP, deps.UserAgent, dir)}
				if f.Category.recipe("Rings") {
					if ov, resp, err := ninja.ItemOverview(ctx, local.League, "UniqueAccessories"); err == nil {
						local.ringIndex = ringIndex(ov, resp)
					}
				}
				if review.hasForgeMaterials() {
					for _, source := range []struct{ group, index string }{{"Weapons", "UniqueWeapons"}, {"Armour", "UniqueArmours"}} {
						if !f.Category.forge(source.group) {
							continue
						}
						if ov, resp, err := ninja.ItemOverview(ctx, local.League, source.index); err == nil {
							review.indexForges(ov, resp)
						}
					}
				}
			}
			if ctx.Err() != nil {
				return Finder{}, ctx.Err()
			}
			if local.Automatic {
				estimate := local.withRecipes(nil, local.Rates, f)
				local.recipePlan = estimate.bestRecipe(maxPresetSearches - len(local.Presets))
				if local.Preview != nil && len(estimate.Leads) > 0 {
					local.Preview(estimate, local.Rates, local.League)
				}
			}
		}
		local.Preview = nil
	}
	if f.Category == Exchange {
		local.Now = time.Now()
		local.Progress, local.Reading = nil, nil
		return Finder{Now: local.Now, League: local.League, Source: local, Rates: local.Rates}, ctx.Err()
	}
	if !local.CacheOnly && !opts.DisableNinja {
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
	if !local.CacheOnly && (local.Request != nil || len(local.Presets) > 0 || len(local.recipePlan) > 0) {
		limiter := trade.NewLimiter(dir, nil)
		limiter.Reserve = 2
		limiter.MaxWait = 15 * time.Second
		client := trade.NewClient(deps.HTTP, deps.UserAgent, "", limiter)
		market := liveMarket{client: client, deps: deps, progress: local.Progress}
		if local.Request != nil {
			local.fetch(ctx, market, f)
		} else {
			limiter.MaxWait = time.Minute
			local.fetchPresets(ctx, market, local.Band)
		}
	}
	local.Progress, local.Reading = nil, nil
	local.Now = time.Now()
	materials := newMaterials(local.League, local.Rates, game, opts.DisableNinja)
	if local.CacheOnly {
		materials.game = nil
		materials.read = watch.Cached
	}
	return Finder{Now: local.Now, League: local.League, Source: local, Engine: engine, Rates: local.Rates, Summarize: func(it *parser.Item) *price.ItemSummary {
		s := price.CandidateSummary(it, deps)
		if s == nil {
			return nil
		}
		// An unknown rolled affix cannot be treated as a valueless addition.
		for _, m := range s.Mods {
			if m.Affix != "" && m.StatID == "" && !m.InProps {
				s.Uncertain = true
			}
		}
		return s
	}, Cost: materials.lookup}, ctx.Err()
}

// TradeURL and the explicit market probe share the same query. Always
// verify the remaining constraints against the item that was returned.
func TradeURL(league string, f Filters, it *parser.Item) string {
	if league == "" || f.Base == "" && f.Class != AllTypes && gamedata.ClassCategory(f.Class) == "" {
		return ""
	}
	return trade.SearchURLForQuery(league, marketRequest(f, it))
}

func marketRequest(f Filters, it *parser.Item) *trade.SearchRequest {
	q := trade.Query{Name: f.Name, Type: f.Base, Status: &trade.Option{Option: trade.StatusSecurable}}
	var comparable price.ItemTotals
	if it != nil {
		q.Type = htc.BaseName(it)
		f.Rarity = string(it.Rarity)
		q.SetFilter(trade.GroupType, "quality", trade.RangeFilter(trade.F(float64(it.Quality)), trade.F(float64(it.Quality))))
		if trade.ClassMaxSockets(it.Class) > 0 {
			q.SetFilter(trade.GroupEquipment, "total_augment_sockets", trade.RangeFilter(trade.F(float64(it.RuneSockets)), trade.F(float64(it.RuneSockets))))
		}
		comparable = price.Totals(price.CandidateSummary(it, price.Deps{}), true)
	} else {
		if f.NoQuality {
			q.SetFilter(trade.GroupType, "quality", trade.RangeFilter(nil, trade.F(0)))
		}
		if f.Unsocketed {
			q.SetFilter(trade.GroupEquipment, "total_augment_sockets", trade.RangeFilter(nil, trade.F(0)))
		}
		if cap := f.tradeLimit(); cap.Value > 0 {
			q.SetFilter(trade.GroupTrade, "price", trade.Filter{Option: string(cap.Unit), Max: trade.F(cap.Value)})
		}
	}
	// Uncut gems share the generic gem category on trade. Supply a
	// type as well so other gems cannot be tagged as uncut on fetch.
	if q.Type == "" && strings.HasPrefix(f.Class, "Uncut ") {
		q.Type = strings.TrimSuffix(f.Class, "s")
	}
	if cat := gamedata.ClassCategory(f.Class); cat != "" {
		q.SetFilter(trade.GroupType, "category", trade.OptionFilter(cat))
	}
	if f.Level > 0 {
		q.SetFilter(trade.GroupType, "ilvl", trade.RangeFilter(trade.F(float64(f.Level)), nil))
	}
	if f.Rarity == "Unique" || f.Rarity == "Normal" || f.Rarity == "Rare" || f.Rarity == "Magic" {
		q.SetFilter(trade.GroupType, "rarity", trade.OptionFilter(strings.ToLower(f.Rarity)))
	}
	if it != nil || f.NoQuality || f.Unaugmented || f.Unsocketed || f.Totals["Empty sockets"] > 0 || f.Prefixes > 0 || f.Suffixes > 0 || f.ModCount > 0 || len(f.Sequence) > 0 {
		for _, k := range []string{"corrupted", "mirrored"} {
			q.SetFilter(trade.GroupMisc, k, trade.BoolFilter(false))
		}
	}
	for _, v := range []struct{ key, group, id string }{
		{"Gem level", trade.GroupMisc, "gem_level"},
		{"Waystone tier", trade.GroupMap, "map_tier"},
		{"Quality", trade.GroupType, "quality"},
		{"Sockets", trade.GroupMisc, "gem_sockets"},
	} {
		n := f.Totals[v.key]
		if v.key == "Sockets" && !strings.Contains(f.Class, "Gem") {
			// Trade filters the total. Verify the empty count on the listing.
			n = max(n, f.Totals["Empty sockets"])
			v.group, v.id = trade.GroupEquipment, "total_augment_sockets"
		}
		if n > 0 && it == nil {
			q.SetFilter(v.group, v.id, trade.RangeFilter(trade.F(n), nil))
		}
	}
	// Equipment filters on the site use normalized defences and DPS. Keep
	// requested minimums and leave headroom for comparable finished rolls.
	for _, key := range []struct{ name, id string }{{"Energy Shield", "es"}, {"Evasion Rating", "ev"}, {"Armour", "ar"}, {price.PropTotalDPS, "dps"}, {price.PropPhysicalDPS, "pdps"}, {price.PropElementalDPS, "edps"}} {
		v := f.Totals[key.name]
		// The site indexes modifiable defences at 20% quality. Offline
		// validation still uses the actual number on the purchased item.
		if it == nil && f.NoQuality && (key.id == "es" || key.id == "ar" || key.id == "ev" || key.id == "pdps") {
			v = modvalue.QualityNorm(v, 0)
		}
		if v = max(v, comparable[key.name]*.9); v > 0 {
			q.SetFilter(trade.GroupEquipment, key.id, trade.RangeFilter(trade.F(v), nil))
		}
	}
	group := trade.StatGroup{Type: "and"}
	for _, def := range price.TotalStats {
		v := max(f.Totals[def.ID], comparable[def.ID]*.85)
		if v > 0 && strings.HasPrefix(def.ID, "pseudo.") {
			group.Filters = append(group.Filters, trade.StatFilter{ID: def.ID, Value: &trade.StatValue{Min: trade.F(v)}})
		}
	}
	if it == nil {
		// Apply selective filters before the site's price-ordered result
		// limit. Verify counts again against the actual affix identities.
		for _, n := range []struct {
			id    string
			min   float64
			exact bool
		}{
			{"number_of_empty_prefix_mods", max(float64(f.Prefixes), f.Totals["Open prefixes"]), false},
			{"number_of_empty_suffix_mods", max(float64(f.Suffixes), f.Totals["Open suffixes"]), false},
			{"number_of_affix_mods", float64(f.ModCount), true},
			{"number_of_uses_remaining", f.Totals["Uses remaining"], false},
			{"total_fire_resistance", f.Totals["Fire Resistance"], false},
			{"total_cold_resistance", f.Totals["Cold Resistance"], false},
			{"total_lightning_resistance", f.Totals["Lightning Resistance"], false},
		} {
			if n.min <= 0 {
				continue
			}
			v := &trade.StatValue{Min: trade.F(n.min)}
			if n.exact {
				v.Max = trade.F(n.min)
			}
			group.Filters = append(group.Filters, trade.StatFilter{ID: "pseudo.pseudo_" + n.id, Value: v})
		}
	}
	if len(group.Filters) > 0 {
		q.Stats = []trade.StatGroup{group}
	}
	return &trade.SearchRequest{Query: q, Sort: trade.Sort{Price: "asc"}}
}
