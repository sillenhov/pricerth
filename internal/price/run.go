package price

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pricerth/config"
	"pricerth/internal/gamedata"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/sources"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

const (
	defaultTimeout   = 15 * time.Second
	defaultUserAgent = "pricerth/2.0 (PoE2 price checker for Linux)"
	// maxFetch is how many search results are fetched (two fetch calls).
	maxFetch = 2 * trade.FetchBatch
)

// sourceOrder is the order of Result.Sources.
var sourceOrder = map[string]int{SourceTrade: 0, SourceExchange: 1, SourceNinja: 2, SourceScout: 3}

// outcome is one source's answer plus its estimate in divines for combining.
type outcome struct {
	res     SourceResult
	divine  float64 // 0 if unknown
	warning string  // added to Result.Warnings ("" = none)
}

type runner struct {
	item   *parser.Item
	opts   Options
	prefer Unit
	league string
	game   GameLookup
	plan   *trade.Plan
	client *trade.Client
	ninja  *sources.Ninja
	scout  *sources.Scout
	cache  *resultCache
	rates  *rateResolver
	// matcher maps mods to trade stats for the item summaries; may be nil.
	matcher stats.Matcher
	rules   *modvalue.Rules // key / trash mod rules; nil = defaults
	mine    *ItemSummary    // the user's item, to compare listings with
}

func withDefaults(d Deps) Deps {
	if d.CacheDir == "" {
		d.CacheDir = config.CacheDir()
	}
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	if d.UserAgent == "" {
		d.UserAgent = defaultUserAgent
	}
	if d.Game == nil {
		d.Game = gamedata.New(d.CacheDir)
		d.Game.UserAgent = d.UserAgent
	}
	return d
}

// noStatData reports whether m matches nothing because there is no stat data:
// nil, or an empty *stats.Index (a failed load). A caller whose load failed
// passes the empty index so Run does not load again.
func noStatData(m stats.Matcher) bool {
	if m == nil {
		return true
	}
	ix, ok := m.(*stats.Index)
	return ok && ix.Len() == 0
}

// needsStats reports whether item is priced with stat filters.
func needsStats(item *parser.Item) bool {
	if item.IsUnique() {
		return !item.IsCurrency() && len(item.Mods) > 0 // key mods of a unique are required in its search
	}
	return !item.IsCurrency() && !item.IsWaystone() && !item.IsGem()
}

func run(ctx context.Context, item *parser.Item, opts Options, deps Deps, updates chan<- Update) *Result {
	res := &Result{Item: item}
	if item == nil {
		res.Warnings = append(res.Warnings, "no item to price")
		return res
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deps = withDefaults(deps)

	r := &runner{item: item, opts: opts, prefer: opts.PreferUnit}
	if !validUnit(r.prefer) {
		res.Warnings = append(res.Warnings, fmt.Sprintf("unknown unit %q, using automatic unit", r.prefer))
		r.prefer = ""
	}
	r.league = opts.League
	if r.league == "" {
		l, err := deps.Game.DefaultLeague(ctx)
		if err != nil || l == "" {
			res.Warnings = append(res.Warnings, "no league set and league auto-detection failed")
			return res
		}
		r.league = l
		res.Warnings = append(res.Warnings, "league auto-detected: "+l)
	}

	var lookup GameLookup = deps.Game
	if deps.GameLookup != nil {
		lookup = deps.GameLookup
	}
	r.game = lookup
	matcher := deps.Stats
	if matcher == nil && needsStats(item) {
		idx, err := stats.LoadContext(ctx, deps.CacheDir)
		if err != nil {
			res.Warnings = append(res.Warnings, "trade stat data unavailable: "+err.Error())
		}
		if idx != nil {
			matcher = idx
		}
	}
	r.matcher, r.rules = matcher, deps.Mods
	r.plan = trade.BuildQueryWith(item, matcher, lookup, deps.Mods)
	res.Warnings = append(res.Warnings, r.plan.Warnings...)
	if r.plan.Kind != trade.KindExchange {
		res.Mine = mineSummaryWith(item, matcher, deps.Mods)
		r.mine = res.Mine
	}
	// Without stat data every mod is unmatched; the warning about the failed
	// load (above, or the caller's when it passes an empty index) says so once.
	if w := unmatchedWarning(r.plan.Unmatched); w != "" && !noStatData(matcher) {
		res.Warnings = append(res.Warnings, w)
	}

	r.client = trade.NewClient(deps.HTTP, deps.UserAgent, deps.POESESSID, trade.NewLimiter(deps.CacheDir, nil))
	// Third-party sources never get the POESESSID.
	fetcher := sources.NewFetcher(deps.HTTP, deps.UserAgent, deps.CacheDir)
	r.ninja = &sources.Ninja{Fetcher: fetcher}
	r.scout = &sources.Scout{Fetcher: fetcher}
	r.cache = newResultCache(deps.CacheDir, nil)
	r.rates = &rateResolver{chain: r.rateChain()}

	outs := r.runSources(ctx, updates)
	r.combine(res, outs)
	return res
}

// runSources runs the applicable sources concurrently and emits an Update
// for each as it finishes.
func (r *runner) runSources(ctx context.Context, updates chan<- Update) []outcome {
	var mu sync.Mutex
	var outs []outcome
	emit := func(o outcome) {
		mu.Lock()
		outs = append(outs, o)
		mu.Unlock()
		if updates != nil {
			select {
			case updates <- Update{Source: o.res}:
			case <-ctx.Done():
			}
		}
	}

	var jobs []func()
	switch {
	case r.plan.Kind == trade.KindExchange:
		jobs = append(jobs, func() { emit(r.exchangeSource(ctx)) })
		jobs = append(jobs, func() { r.thirdParty(ctx, emit) })
	case r.item.IsCurrency() || (r.item.IsUnique() && r.item.Name != "" && !r.item.Unidentified):
		jobs = append(jobs, func() { emit(r.tradeSource(ctx)) })
		jobs = append(jobs, func() { r.thirdParty(ctx, emit) })
	default:
		jobs = append(jobs, func() { emit(r.tradeSource(ctx)) })
	}
	// Resolve conversion rates while the sources run (poe.ninja's answer is
	// usually cached on disk); sources that need them wait for this.
	jobs = append(jobs, func() { r.rates.get(ctx) })
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j()
		}()
	}
	wg.Wait()
	sort.SliceStable(outs, func(i, j int) bool { return sourceOrder[outs[i].res.Source] < sourceOrder[outs[j].res.Source] })
	return outs
}

// combine picks the headline and records its source in HeadlineSource.
//   - Item searches: the trade search when it has at least
//     MediumConfidenceListings listings, else poe.ninja, else poe2scout, else
//     whatever the trade search found.
//   - Exchange items (currency): poe.ninja (any listings), else poe2scout,
//     else the bulk exchange with at least MediumConfidenceListings offers,
//     else whatever the exchange found.
//
// Sources that failed or found no price are never picked.
func (r *runner) combine(res *Result, outs []outcome) {
	primary := SourceTrade
	if r.plan.Kind == trade.KindExchange {
		primary = SourceExchange
	}
	by := map[string]*outcome{}
	for i := range outs {
		res.Sources = append(res.Sources, outs[i].res)
		by[outs[i].res.Source] = &outs[i]
		if w := outs[i].warning; w != "" {
			res.Warnings = append(res.Warnings, w)
		}
	}
	usable := func(name string, minListings int) *outcome {
		o := by[name]
		if o == nil || o.res.Err != nil || o.res.Estimate.IsZero() || o.res.Listings < minListings {
			return nil
		}
		return o
	}
	type choice struct {
		name string
		min  int
	}
	// Item searches: the trade site leads when it has enough listings; its
	// asks are the market for gear and uniques.
	order := []choice{{primary, MediumConfidenceListings}, {SourceNinja, 0}, {SourceScout, 0}, {primary, 0}}
	if r.plan.Kind == trade.KindExchange {
		// Currency: poe.ninja reflects trades that happened on the in-game
		// Currency Exchange; trade-site bulk asks often differ 2–5× from it.
		order = []choice{{SourceNinja, 0}, {SourceScout, 0}, {primary, MediumConfidenceListings}, {primary, 0}}
	}
	var pick *outcome
	for _, c := range order {
		if pick = usable(c.name, c.min); pick != nil {
			break
		}
	}
	if pick != nil {
		res.Headline, res.Low, res.High = pick.res.Estimate, pick.res.Low, pick.res.High
		res.Confidence, res.Listings = pick.res.Confidence, pick.res.Listings
		res.HeadlineSource = pick.res.Source
		if r.plan.Kind == trade.KindExchange && pick.res.Source != primary {
			r.flagAskGap(res, primary)
		}
	} else {
		res.Warnings = append(res.Warnings, "no source could price this item")
	}

	if o := by[primary]; o != nil {
		res.TradeURL = o.res.URL
	}
	if res.TradeURL == "" && r.plan.Kind == trade.KindSearch {
		res.TradeURL = trade.SearchURLForQuery(r.league, r.plan.Search)
	}

	rates, ok, stale, failed := r.rates.state()
	switch {
	case ok:
		res.Rates = rates
		if stale {
			res.Warnings = append(res.Warnings, "currency rates from cached "+rates.Source+" data")
		}
	case failed:
		res.Warnings = append(res.Warnings, "no currency rates (poe.ninja, poe2scout and the exchange all failed)")
	}
}

// askGapFactor is how far trade-site asks must sit above the realized trade
// price before the exchange row says so.
const askGapFactor = 5

// flagAskGap notes on the bulk-exchange row when its asks are far above the
// headline, which for currency comes from realized Currency Exchange trades.
// Cheap currency is often listed on the trade site at 1 exalted each, a price
// nobody pays; without the note that row reads like a second opinion.
func (r *runner) flagAskGap(res *Result, primary string) {
	conv, ok := r.rates.resolved()
	if !ok {
		return
	}
	traded, ok := conv.toDivine(res.Headline.Value, string(res.Headline.Unit))
	if !ok || traded <= 0 {
		return
	}
	for i := range res.Sources {
		s := &res.Sources[i]
		if s.Source != primary || s.Err != nil || s.Estimate.IsZero() {
			continue
		}
		ask, ok := conv.toDivine(s.Estimate.Value, string(s.Estimate.Unit))
		if !ok || ask/traded < askGapFactor {
			continue
		}
		s.Note = joinNotes([]string{"asks are ~" + roundSig(ask/traded, 2) + "× what it trades for", s.Note})
	}
}

// roundSig formats v rounded to n significant digits (194.2 → "190", 37.1 → "37").
func roundSig(v float64, n int) string {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	p := math.Pow(10, float64(n)-math.Ceil(math.Log10(v)))
	return strconv.FormatFloat(math.Round(v*p)/p, 'f', -1, 64)
}

// unmatchedWarning summarises mods that no trade stat matched.
func unmatchedWarning(mods []parser.Mod) string {
	if len(mods) == 0 {
		return ""
	}
	var texts []string
	for i, m := range mods {
		if i == 2 {
			texts = append(texts, "…")
			break
		}
		texts = append(texts, fmt.Sprintf("%q", m.Text))
	}
	noun := "mods"
	if len(mods) == 1 {
		noun = "mod"
	}
	return fmt.Sprintf("%d %s not matched to trade stats (price ignores them): %s", len(mods), noun, strings.Join(texts, ", "))
}
