package price

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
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
	defaultTimeout = 25 * time.Second
	// maxFetch is how many search results are fetched (two fetch calls).
	maxFetch = 2 * trade.FetchBatch
)

// sourceOrder is the order of Result.Sources.
var sourceOrder = map[string]int{SourceTrade: 0, SourceExchange: 1, SourceNinja: 2, SourceScout: 3}

// outcome is one source's answer plus its estimate in divines for combining.
type outcome struct {
	res      SourceResult
	divine   float64  // 0 if unknown
	warnings []string // added to Result.Diagnostics

	// The trade source's pool (estimator spec 8.4–8.6).
	basis     Basis     // what its estimate means; "" without one
	reason    string    // ConfidenceReason
	like      int       // listings like the user's item
	compared  []Listing // the pooled listings compared with the user's item, cheapest first
	stuck     string    // the stuck-listing caution; "" = none
	better    string    // the clearly-better-listing caution; "" = none
	bound     string    // the bound's sentence of a price from a search that cannot find the item itself (kindBound); "" = none
	staleCopy string    // an aggregator's caution when its price is an expired copy; "" = none
	kind      string    // the kind warning of the search it is priced from, as in warnings (with floorTail); "" = none
	fresh     string    // the diagnostic for listings left out as about to sell; "" = none
	skipped   bool      // a closer search was skipped for the rate limit
	timedOut  bool      // the check ended before the trade search finished
	sent      []string  // the Tried labels of the ladder searches whose listings it has (Result.LadderSent)
	at        time.Time // when the pool estimate was made (Result.EstimatedAt); zero = none
}

type runner struct {
	snapshot marketSnapshot
	required []FilterRow
	item     *parser.Item
	opts     Options
	prefer   Unit
	league   string
	game     GameLookup
	plan     *trade.Plan
	client   *trade.Client
	ninja    *sources.Ninja
	scout    *sources.Scout
	cache    *resultCache
	rates    *rateResolver
	// matcher maps mods to trade stats for the item summaries; may be nil.
	matcher stats.Matcher
	rules   *modvalue.Rules // key / trash mod rules; nil = defaults
	mine    *ItemSummary    // the user's item, to compare listings with
	// unmatched are the texts of the user's mods no trade stat matched (the
	// "not in the price" caution); nil without stat data.
	unmatched []string
	// noModData: the stat data could not be loaded, so no mod of an item
	// priced by its mods is in the price (that caution replaces the list).
	noModData bool
	// extraSocket: an item search for an item with a socket above its class maximum; the
	// aggregators price the ordinary item, so their price is a floor, in the updates too.
	extraSocket bool
	beltSlots   int      // the unique belt's roll, which aggregators do not distinguish
	own         *Listing // one matching id across all searches of this check
}

func withDefaults(d Deps) Deps {
	if d.CacheDir == "" {
		d.CacheDir = config.CacheDir()
	}
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	if d.UserAgent == "" {
		d.UserAgent = gamedata.DefaultUserAgent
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

// questDiagnostic is the diagnostic of a quest item.
const questDiagnostic = "Quest items cannot be traded."

// IsQuestItem reports whether item is a quest item ("Rarity: Quest", or the
// class "Quest Items"): it cannot be traded, so it is never searched.
func IsQuestItem(item *parser.Item) bool {
	return item != nil && (item.Rarity == parser.Rarity("Quest") || item.Class == "Quest Items")
}

// needsStats reports whether item is priced with stat filters.
func needsStats(item *parser.Item) bool {
	if item.IsUnique() {
		return !item.IsCurrency() && len(item.Mods) > 0 // key mods of a unique are required in its search
	}
	return !item.IsCurrency() && !item.IsWaystone() && !item.IsGem()
}

func run(ctx context.Context, item *parser.Item, opts Options, deps Deps, updates chan<- Update) *Result {
	res := &Result{Item: item, filterChoices: slices.Clone(opts.Filters)}
	// Until here Warnings collects the diagnostics; the cautions come first.
	defer func() {
		res.Diagnostics = res.Warnings
		res.Warnings = append(slices.Clone(res.Cautions), res.Diagnostics...)
	}()
	if item == nil {
		res.Warnings = append(res.Warnings, "no item to price")
		return res
	}
	if IsQuestItem(item) {
		// Nothing is sent, not even the league lookup.
		res.Untradeable = true
		res.Warnings = append(res.Warnings, questDiagnostic)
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
	res.League = r.league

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
	// Only an item searched by its stats is compared with the listings stat by stat (estimator
	// spec section 8); any other (a waystone, a gem) is priced from the asks (section 5), its
	// listings plain.
	if needsStats(item) {
		res.Mine = mineSummaryWith(item, matcher, deps.Mods)
		r.mine = res.Mine
		res.Filters = filtersFor(item, r.mine)
	}
	tuning, problem := r.tune(res.Filters)
	if problem != "" {
		res.FilterError = problem
		res.Warnings = append(res.Warnings, problem)
		return res
	}
	r.plan = trade.BuildQueryAdjusted(item, matcher, lookup, deps.Mods, tuning)
	if len(opts.Filters) > 0 && len(r.plan.Mods.Required) > trade.MaxStatFilters {
		res.FilterError = "Too many required stats. Release a requirement and try again."
		res.Warnings = append(res.Warnings, res.FilterError)
		return res
	}
	r.extraSocket = r.plan.Kind == trade.KindSearch && trade.ExtraSockets(item.Class, item.RuneSockets) > 0
	if item.IsUnique() {
		r.beltSlots = trade.BeltCharmSlots(item)
	}
	res.Warnings = append(res.Warnings, r.plan.Warnings...)
	// Without stat data every mod is unmatched; the warning about the failed
	// load (above, or the caller's when it passes an empty index) says so once.
	if !noStatData(matcher) {
		for _, m := range r.plan.Unmatched {
			r.unmatched = append(r.unmatched, m.Text)
		}
		// Lines the parser set aside (an unrevealed desecrated modifier) are not in the price
		// either: the caution names them.
		r.unmatched = append(r.unmatched, item.Dropped...)
	} else {
		r.noModData = needsStats(item) && len(item.Mods) > 0
	}

	r.connect(deps)

	outs := r.runSources(ctx, updates)
	r.combine(res, outs)
	if len(opts.Filters) == 0 && len(opts.ExcludeItems) == 0 {
		res.checkCohort()
	} else if c := res.Cohort(); c.Warning != "" && res.Basis == BasisSimilar && res.BoundKind == BoundNone {
		res.Cautions = append(res.Cautions, c.Warning)
		res.Confidence = ConfidenceLow
	}
	res.checkRange()
	res.Suggestions = listingPrices(res)
	if opts.RecordHistory && (len(opts.Filters) == 0 || opts.RecordSearches) && len(opts.ExcludeItems) == 0 && ctx.Err() == nil {
		if err := recordSnapshots(res, deps.CacheDir, r.now(), opts.HistoryDays, r.snapshot); err != nil {
			res.Warnings = append(res.Warnings, "Local price history is unavailable.")
		}
	}
	return res
}

// connect sets up r's clients from deps (withDefaults applied): the trade
// client with its limiter, poe.ninja and poe2scout, the result cache and the
// rate resolver. r.opts and r.league must be set.
func (r *runner) connect(deps Deps) {
	r.client = trade.NewClient(deps.HTTP, deps.UserAgent, deps.POESESSID, trade.NewLimiter(deps.CacheDir, deps.Clock))
	// Third-party sources never get the POESESSID.
	fetcher := sources.NewFetcher(deps.HTTP, deps.UserAgent, deps.CacheDir)
	r.ninja = &sources.Ninja{Fetcher: fetcher}
	r.scout = &sources.Scout{Fetcher: fetcher}
	r.cache = newResultCache(deps.CacheDir, nil)
	if r.opts.FreshOffers {
		r.cache.after = time.Now()
	}
	r.rates = &rateResolver{chain: r.rateChain()}
}

// runSources runs the applicable sources concurrently and emits an Update
// for each as it finishes (the trade source also emits interim ones while its
// fallback ladder searches).
func (r *runner) runSources(ctx context.Context, updates chan<- Update) []outcome {
	var mu sync.Mutex
	var outs []outcome
	// send delivers an update; once the check's context is done it still
	// delivers it when the channel has room (the final trade update after
	// the deadline), but never blocks.
	send := func(u Update) {
		if updates == nil {
			return
		}
		select {
		case updates <- u:
			return
		default:
		}
		select {
		case updates <- u:
		case <-ctx.Done():
		}
	}
	emit := func(o outcome) {
		mu.Lock()
		outs = append(outs, o)
		mu.Unlock()
		u := Update{Source: o.res, Basis: o.basis, Like: o.like, ConfidenceReason: o.reason}
		u.BoundKind, u.BoundReason = o.boundOf()
		if r.extraSocket && o.res.Source != SourceTrade && o.res.Err == nil && !o.res.Estimate.IsZero() {
			// An aggregator's price while the check runs is the floor the final result will say
			// it is; an update without a price says nothing of the kind.
			u.Basis, u.ConfidenceReason = BasisAbove, extraSocketReason
			u.BoundKind, u.BoundReason = BoundAggregator, fmt.Sprintf(extraSocketCaution, o.res.Source)
			u.Source.Confidence = capConfidence(u.Source.Confidence, ConfidenceLow)
		} else if r.beltSlots > 0 && o.res.Source != SourceTrade && !o.res.Estimate.IsZero() {
			u.ConfidenceReason = beltSlotReason
			u.Source.Confidence = capConfidence(u.Source.Confidence, ConfidenceLow)
		}
		send(u)
	}

	var jobs []func()
	switch {
	case r.plan.Kind == trade.KindExchange:
		jobs = append(jobs, func() { emit(r.exchangeSource(ctx)) })
		jobs = append(jobs, func() { r.thirdParty(ctx, emit) })
	case r.item.IsCurrency() || (r.item.IsUnique() && r.item.Name != "" && !r.item.Unidentified):
		jobs = append(jobs, func() { emit(r.tradeSource(ctx, send)) })
		jobs = append(jobs, func() { r.thirdParty(ctx, emit) })
	default:
		jobs = append(jobs, func() { emit(r.tradeSource(ctx, send)) })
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
// - Item searches: the trade search when it has at least
// MediumConfidenceListings listings, else poe.ninja, else poe2scout, else
// whatever the trade search found. An item with a socket above its
// class maximum: the trade search with any estimate first, and an
// aggregator's price (the ordinary item's) is a floor. A unique belt
// also prefers a slot-matched estimate over a mixed aggregate.
// - Exchange items (currency): poe.ninja (any listings), else poe2scout,
// else the bulk exchange with at least MediumConfidenceListings offers,
// else whatever the exchange found.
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
	extraSocket := r.extraSocket
	if extraSocket || r.beltSlots > 0 {
		order = []choice{{primary, 0}, {SourceNinja, 0}, {SourceScout, 0}}
	}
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
	for i := range outs {
		o := &outs[i]
		for _, w := range o.warnings {
			if w != "" && w == o.kind && o == pick && o.better != "" {
				// Drop the floor advice only when a better listing caps the chosen trade estimate.
				w = strings.TrimSuffix(w, floorTail)
			}
			if w != "" {
				res.Warnings = append(res.Warnings, w)
			}
		}
	}
	if pick != nil {
		res.Headline, res.Low, res.High = pick.res.Estimate, pick.res.Low, pick.res.High
		res.Confidence, res.Listings = pick.res.Confidence, pick.res.Listings
		res.HeadlineSource = pick.res.Source
		res.Basis, res.ConfidenceReason = pick.basis, pick.reason
		if pick.res.Source != SourceTrade {
			res.Basis = BasisMarket // an aggregator or the bulk exchange
		}
		if extraSocket && pick.res.Source != primary {
			res.Basis, res.ConfidenceReason = BasisAbove, extraSocketReason
			res.Confidence = capConfidence(res.Confidence, ConfidenceLow)
		}
		if r.plan.Kind == trade.KindExchange && pick.res.Source != primary {
			r.flagAskGap(res, primary)
		}
	} else {
		res.Warnings = append(res.Warnings, "no source could price this item")
	}
	facts := cautionFacts{Unmatched: r.unmatched, NoModData: r.noModData}
	if pick != nil && extraSocket && pick.res.Source != primary {
		res.BoundKind, res.BoundReason = BoundAggregator, fmt.Sprintf(extraSocketCaution, pick.res.Source)
	}
	if pick != nil {
		facts.Stale = pick.staleCopy // the headline's own source only
	}
	if o := by[SourceTrade]; o != nil {
		res.Compared, res.Like = o.compared, o.like
		res.LadderSent, res.EstimatedAt = o.sent, o.at
		if len(o.compared) > 0 {
			res.Drivers = driversOf(r.mine, r.item.Class)
		}
		if o == pick {
			facts.Stuck, facts.Better = o.stuck, o.better
			res.BoundKind, res.BoundReason = o.boundOf()
			if res.BoundKind == BoundBetter {
				facts.Better = "" // the bound's sentence is not repeated as a caution
			}
			res.BetterBound = o.better != ""
			if o.fresh != "" {
				res.Warnings = append(res.Warnings, o.fresh)
			}
		}
		facts.Skipped, facts.TimedOut = o.skipped, o.timedOut
	}
	if r.own != nil && res.EstimatedAt.IsZero() {
		res.EstimatedAt = r.now()
	}
	res.OwnListing = r.ownAt(res.Headline)
	if l := res.OwnListing; l != nil && l.Stuck {
		res.Confidence, res.ConfidenceReason = capConfidence(res.Confidence, ConfidenceLow), ownStuckReason
	}
	res.Cautions = facts.cautions()
	if pick != nil && r.beltSlots > 0 && pick.res.Source != primary {
		res.Confidence = capConfidence(res.Confidence, ConfidenceLow)
		if !extraSocket {
			res.ConfidenceReason = beltSlotReason
		}
		res.Cautions = append(res.Cautions, fmt.Sprintf("%s groups belts with different charm slot counts.", pick.res.Source))
	}

	if o := by[primary]; o != nil {
		res.TradeURL = o.res.URL
	}
	if res.TradeURL == "" && r.plan.Kind == trade.KindSearch {
		res.TradeURL = trade.SearchURLForQuery(r.league, r.plan.Search)
	}

	if r.client != nil && r.client.Limiter != nil {
		if err := r.client.Limiter.StoreError(); err != nil {
			// Each check has its own limiter: once per check.
			res.Warnings = append(res.Warnings, fmt.Sprintf("rate-limit state could not be saved (%v): checks do not share it", err))
		}
	}

	rates, ok, stale, failed := r.rates.state()
	switch {
	case ok:
		res.Rates = rates
		res.StaleRates = stale
		if stale {
			res.Warnings = append(res.Warnings, "currency rates from cached "+rates.Source+" data")
		}
	case failed:
		res.Warnings = append(res.Warnings, "no currency rates (poe.ninja, poe2scout and the exchange all failed)")
	}
}

// boundOf is why o's price is a bound and not the item's own price (Result.BoundKind and
// BoundReason): a price from a search that cannot find the item itself (kindBound), else a
// clearly better listing that bounds it; none without a price.
func (o *outcome) boundOf() (BoundKind, string) {
	switch {
	case o.res.Err != nil || o.res.Estimate.IsZero():
		return BoundNone, ""
	case o.bound != "":
		return BoundSearch, o.bound
	case o.better != "":
		return BoundBetter, o.better
	}
	return BoundNone, ""
}

// The reason and the bound's sentence of an aggregator's price for an item with a socket above
// its class maximum; the sentence takes the source's name ("poe.ninja", "poe2scout").
const (
	beltSlotReason     = "charm slot count not matched"
	extraSocketReason  = "priced without its extra socket"
	extraSocketCaution = "%s prices this item without its extra socket: treat it as a floor."
)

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
