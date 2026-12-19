package price

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"pricerth/internal/trade"
)

// The trade source's searches (spec docs/superpowers/specs/2026-12-15-hard-stat-fallback-design.md,
// sections 3 and 4, revision 4): the exact search, then, when it does not
// price the item and the plan has a fallback ladder, the near search (every
// stat at 80 % on any base), the searches without the stat with the fewest
// value units and without the two with the fewest (while they keep more
// stats than the core), the core (the first two stats, or only the first
// when at most one stat is not minor; then weaker rolls) and the stats added
// back one at a time while a search still prices. A search that cannot price
// (inside an earlier one that found fewer than 3 listings) is not sent.
// The tightest search that priced is the answer; the pool of every search's
// listings prices it (section 8).

// Notes and warnings of the fallback ladder.
const (
	ladderSkippedNote = "closer search skipped (rate limit)"
	// budgetNote: the ladder ended with a search still planned because MaxFallbackSearches went
	// out; the next check finds those cached and goes on.
	budgetNote   = "Stopped after %d more searches: checking again continues the search."
	refiningNote = "refining…"
	nearNote     = "similar rolls (80 % of yours or more) on any base"
	baseNote     = "same stats on other bases"
	looseNote    = "closest listings have weaker rolls"
	looseWarning = "priced from similar items" + floorTail
	// A search that keeps the base type (a tablet's): near and the 90 % follow-up say nothing of
	// bases.
	nearSameTypeNote = "similar rolls (80 % of yours or more)"
	baseSameTypeWhat = "all stats"
	baseSameTypeNote = "same stats"
	// maxLabels is how many stat labels a note names before "and <n> more".
	maxLabels = 3
	// ladderRequestMargin is the time a search needs after its wait: a wait
	// leaving less than this before the check's deadline is not made.
	ladderRequestMargin = 2 * time.Second
	slowSearchNote      = "The trade site was slow. Showing the listings already checked. Check again to continue."
)

// attempt is one item search the trade source ran.
type attempt struct {
	what     string                // its Tried label: exact, near, any base, …
	search   *trade.SearchRequest  // the search
	fs       *trade.FallbackSearch // the ladder search; nil for the exact one
	qr       *queryResult          // nil when the search failed
	err      error                 // why it failed
	excluded int                   // fetched listings dropped by Options.ExcludeItems
	found    int                   // listings the search matched, excluded ones not counted
	o        outcome               // its estimate (o.res.Listings: listings used)
	notes    []string              // how the estimate was made (priceListings)
}

// prices reports whether a's estimate uses at least MediumConfidenceListings listings (the
// asking-price estimate of a's own listings: one per seller, bait and incomparable ones left
// out). The exact, near and short searches end the climb on lr.prices, which also wants the
// pool's support; the core, the tightening and the loose search decide on this count alone.
func (a *attempt) prices() bool {
	return a != nil && a.err == nil && !a.o.res.Estimate.IsZero() && a.o.res.Listings >= MediumConfidenceListings
}

// MinPricedSupport is the pool support (estimator 8.5: Σ exp(−(D + P)²)) the exact, near and
// short searches need, besides their own listings, to end the climb: a pool of listings that are
// all far from the user's item does not price it, the climb goes on. Not at the core: its stats
// are few, so its listings lack the rest and its pool is far from the item by design; only the
// tightening search after it can bring closer listings.
const MinPricedSupport = 0.5

// prices reports whether a ends the climb: a prices (attempt.prices) and the pool of every
// listing found so far, a's included, has a support of at least MinPricedSupport. When that pool
// cannot price the item at all (the user's item has no value units, no listing has item details
// or a price in divine) only a's own count decides.
func (lr *ladderRun) prices(a *attempt) bool {
	if !a.prices() {
		return false
	}
	s, ok := lr.r.poolSupport(lr.pooled())
	return !ok || s >= MinPricedSupport
}

// url is the trade site link of a's search.
func (a *attempt) url(league string) string {
	if a.qr != nil && a.qr.QueryID != "" {
		return trade.SearchURL(league, a.qr.QueryID)
	}
	return trade.SearchURLForQuery(league, a.search)
}

// tried is a's Tried line; used marks the search whose listings are used.
// pooled: the pool of every search prices the item, so no search's own
// estimate is shown and none is "used" (spec section 4).
func (a *attempt) tried(used, pooled bool) string {
	if a.err != nil {
		return a.what + ": failed: " + errNote(a.err)
	}
	s := a.what + ": " + listingCount(a.found)
	if a.excluded > 0 {
		s += fmt.Sprintf(" (%d excluded)", a.excluded)
	}
	if !pooled && !a.o.res.Estimate.IsZero() {
		s += ", ~" + cautionAmount(a.o.res.Estimate) // as the cautions print a price
		if used {
			s += " (used)"
		}
	}
	return s
}

// ladderRun is one run of the trade source's searches.
type ladderRun struct {
	r           *runner
	ctx         context.Context // the check's
	pending     func(Update)    // interim updates; nil = none
	budget      int             // ladder searches that may still go out
	ran         map[string]bool // cache keys of the searches that ran
	attempts    []*attempt      // in the order they ran; the exact search first
	best        *attempt        // the last search that priced
	notes       []string        // closer search failed / skipped
	diagnostics []string        // source notes also surfaced in Details
	failed      bool            // the "closer search: …" note was added
	searchTime  time.Duration   // longest live search including its listing fetches
	near        *nearLookup
}

// On a large, slow exact search the next comparison is near regardless of
// whether the exact listings price. Look up its IDs during the first fetch.
// The listing fetches and all pricing still run in search order.
type nearLookup struct {
	key    string
	done   chan struct{}
	cancel context.CancelFunc
	result *trade.SearchResponse
	err    error
}

func (lr *ladderRun) startNear(ctx context.Context, exact *trade.SearchResponse, elapsed time.Duration) {
	r := lr.r
	if elapsed < ladderRequestMargin || exact.Total <= maxFetch || len(exact.Result) == 0 ||
		r.plan.Ladder == nil || lr.budget <= 0 || r.mine == nil || profileOf(r.mine, r.item.Class).units() <= 0 {
		return
	}
	// Allow time for both fetches before committing the next search slot.
	if d, ok := ctx.Deadline(); ok && d.Sub(r.now()) < 2*elapsed+ladderRequestMargin {
		return
	}
	fs := r.plan.Ladder.Near()
	if fs == nil {
		return
	}
	key := cacheKey("search", r.league, fs.Search)
	if lr.ran[key] || r.cache.get(key) != nil || !r.client.Limiter.CanAcquireNow(trade.PolicySearch) {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	n := &nearLookup{key: key, done: make(chan struct{}), cancel: cancel}
	lr.near = n
	lr.budget--
	go func() {
		defer close(n.done)
		n.result, n.err = r.client.Search(ctx, r.league, fs.Search)
	}()
}

// tradeSource runs the exact item search and, when it does not price the item,
// the plan's fallback ladder; it prices the item from the tightest search that
// priced (see ladderRun.result). pending receives interim updates while the
// ladder searches; nil = none.
func (r *runner) tradeSource(ctx context.Context, pending func(Update)) (o outcome) {
	start := time.Now()
	defer func() { o.res.Elapsed = time.Since(start) }()

	lr := &ladderRun{r: r, ctx: ctx, pending: pending, budget: MaxFallbackSearches, ran: map[string]bool{}}
	defer func() {
		if n := lr.near; n != nil {
			n.cancel()
			<-n.done
		}
		o.skipped = slices.Contains(lr.notes, ladderSkippedNote)
		o.timedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		o.sent = lr.sent()
		o.warnings = append(o.warnings, lr.diagnostics...)
		if l := r.ownAt(o.res.Estimate); l != nil && l.Stuck {
			o.res.Confidence, o.reason = capConfidence(o.res.Confidence, ConfidenceLow), ownStuckReason
		}
	}()
	lr.waitExact(ctx)
	exact := lr.search(ctx, "exact", r.plan.Search, nil)
	if exact.err != nil {
		note := errNote(exact.err)
		if unknownBaseType(exact.err) {
			note = fmt.Sprintf("the trade site does not know the base type %q", r.plan.Search.Query.Type)
		}
		o = outcome{res: SourceResult{Source: SourceTrade, URL: exact.url(r.league), Err: exact.err, Note: note}}
		o.res.Tried = lr.tried(nil, false)
		return o
	}
	switch {
	case lr.prices(exact):
		lr.best = exact
		if l := r.plan.Ladder; l != nil {
			lr.extra(ctx, l.Near())
		}
	case r.plan.Ladder != nil:
		lr.climb(ctx, r.plan.Ladder)
	case exact.found == 0 && (r.plan.HigherLevel != nil || r.plan.FewerSockets != nil):
		// A corrupted gem not listed at its level: from its level up, a ceiling. Then, when that
		// finds none either, or for a unique not listed with its sockets above the class
		// maximum: one socket fewer, a floor.
		var a *attempt
		more := true
		if fs := r.plan.HigherLevel; fs != nil {
			a, more = lr.step(ctx, fs, true)
		}
		if fs := r.plan.FewerSockets; fs != nil && more && (a == nil || a.found == 0) {
			lr.step(ctx, fs, true)
		}
	}
	return lr.result(ctx)
}

// unknownBaseType reports whether err is the trade site rejecting a search
// for its base type ("Unknown item base type"); the source keeps err for
// --debug.
func unknownBaseType(err error) bool {
	var ae *trade.APIError
	return errors.Is(err, trade.ErrBadQuery) && errors.As(err, &ae) && strings.Contains(strings.ToLower(ae.Message), "unknown item base type")
}

// extra runs fs after a search that priced and ended the ladder (exact:
// near; near: the same search at 90 %) when it needs no wait and the budget
// allows, so that the closest listings on other bases are in the pool
// (estimator spec 8.4). Only for an item with value units: the pool needs
// them. It returns fs's attempt; nil when it did not run.
func (lr *ladderRun) extra(ctx context.Context, fs *trade.FallbackSearch) *attempt {
	r := lr.r
	if r.mine == nil || profileOf(r.mine, r.item.Class).units() <= 0 {
		return nil
	}
	a, _ := lr.step(ctx, fs, false)
	return a
}

// sent are the Tried labels of the ladder searches that ran without an
// error (their listings are in the pool), in the order they ran; empty, not
// nil, when none did (Result.LadderSent).
func (lr *ladderRun) sent() []string {
	out := []string{}
	for _, a := range lr.attempts {
		if a.fs != nil && a.err == nil {
			out = append(out, a.what)
		}
	}
	return out
}

// pooled is every listing the searches found, once each by id, as first found
// (estimator spec 8.4), with the Tried label of that search; listings
// without an id are all kept.
func (lr *ladderRun) pooled() []Listing {
	seen := map[string]bool{}
	var out []Listing
	for _, a := range lr.attempts {
		if a.err != nil {
			continue
		}
		for _, e := range a.o.res.Entries {
			if e.ID != "" {
				if seen[e.ID] {
					continue
				}
				seen[e.ID] = true
			}
			e.search = a.what
			out = append(out, e)
		}
	}
	return out
}

// climb runs the ladder after an exact search that did not price: near, one
// and two stats short, the core, then tightening (spec section 3, revision
// 4). Every step may wait for the search limiter. It sets lr.best.
func (lr *ladderRun) climb(ctx context.Context, l *trade.Ladder) {
	c := planClimb(l)
	a, more := lr.step(ctx, c.near, true)
	if lr.prices(a) {
		lr.best = a
		if a.matchedMore() {
			// The follow-up at 90 % is tighter: when it prices, it is the answer (its link and
			// note). Exact → near keeps the exact search.
			if f := lr.extra(ctx, c.near90); lr.prices(f) {
				lr.best = f
			}
		}
		return
	}
	if !more {
		return
	}

	// The searches one stat short: the first that prices ends the ladder.
	for _, fs := range c.shorts {
		a, more := lr.step(ctx, fs, true)
		if lr.prices(a) {
			lr.best = a
			return
		}
		if !more {
			return
		}
	}

	// The core, else weaker rolls: on the count (attempt.prices), whatever the pool's support.
	a, more = lr.step(ctx, c.core, true)
	if !a.prices() {
		if more {
			if a, _ = lr.step(ctx, c.loose, true); a.prices() {
				lr.best = a
			}
		}
		return
	}
	lr.best = a

	// Tighten: add the other stats back one at a time while a search
	// prices. A search that cannot price is skipped unsent (step), and the
	// next stat is tried.
	kept := c.kept
	for _, i := range c.rest {
		if lr.best.found < MinTightenListings {
			return
		}
		next := append(slices.Clone(kept), i)
		a, more := lr.step(ctx, c.tighten(next), true)
		if a.prices() {
			kept, lr.best = next, a
		}
		if !more {
			return
		}
	}
}

// climbPlan is the ladder's searches as the climb sends them (spec section 3): one list for the
// climb and the dry run (PlannedLadder).
type climbPlan struct {
	l *trade.Ladder
	// near: every stat at NearStatMinFactor; near90: the same at
	// StatMinFactor, sent after near prices with more listings than it
	// read.
	near, near90 *trade.FallbackSearch
	// shorts: near without every minor stat, or without the stat with the
	// fewest value units, then without one more (shortDrops), each only
	// while it keeps more stats than the core.
	shorts []*trade.FallbackSearch
	// core: the first min(2, non-minor stats) stats (spec 7.3; minor stats come last), at least
	// one unless the search has a property total (then maybe none: the keys and the totals
	// alone); kept are its stats, rest the others in priority order (the tightening adds them
	// back one at a time). loose: weaker rolls, when the core does not price.
	core, loose *trade.FallbackSearch
	kept, rest  []int
}

// planClimb is l's climbPlan.
func planClimb(l *trade.Ladder) climbPlan {
	stats := l.Stats()
	n := len(stats)
	c := climbPlan{l: l, near: l.Near(), near90: l.Subset(topStats(n)), loose: l.Loose()}
	for _, drop := range shortDrops(stats) {
		c.shorts = append(c.shorts, l.NearWithout(drop))
	}
	c.kept = topStats(coreSize(stats, l.HasTotals()))
	c.core = l.Subset(c.kept)
	for i := range n {
		if !slices.Contains(c.kept, i) {
			c.rest = append(c.rest, i)
		}
	}
	return c
}

// tighten is the search keeping the stats kept (indices into Stats()).
func (c climbPlan) tighten(kept []int) *trade.FallbackSearch { return c.l.Subset(kept) }

// matchedMore reports whether a's search matched more listings than were
// fetched.
func (a *attempt) matchedMore() bool {
	return a != nil && a.qr != nil && a.qr.Total > a.qr.Fetched
}

// dropOrder is the order in which the short searches drop the ladder stats:
// the fewest value units first; of equal units, the later in priority order
// first.
func dropOrder(stats []trade.LadderStat) []int {
	out := make([]int, len(stats))
	for i := range out {
		out[i] = len(stats) - 1 - i
	}
	slices.SortStableFunc(out, func(a, b int) int {
		return cmp.Compare(stats[a].Units, stats[b].Units)
	})
	return out
}

// topStats are the indexes of the first k ladder stats.
func topStats(k int) []int {
	out := make([]int, k)
	for i := range out {
		out[i] = i
	}
	return out
}

// shortDrops are the stats the searches one stat short drop, in the order they run (spec section
// 3, step 3): first every minor stat at once, then also the remaining stat with the fewest units
// (dropOrder); without a minor stat, the stat with the fewest units, then the two. At most two
// searches, each only while it keeps more stats than the core (coreSize). Whether the searches
// carry a property total does not matter: it changes the core's size only when every stat is
// minor, and then the one candidate drops them all and keeps fewer stats than either core.
func shortDrops(stats []trade.LadderStat) [][]int {
	n, size := len(stats), coreSize(stats, true)
	var minors, rest []int
	for i, s := range stats {
		if s.Minor {
			minors = append(minors, i)
		}
	}
	for _, i := range dropOrder(stats) {
		if !stats[i].Minor {
			rest = append(rest, i)
		}
	}
	var cands [][]int
	switch {
	case len(minors) > 0:
		cands = append(cands, minors)
		if len(rest) > 0 {
			cands = append(cands, append(slices.Clone(minors), rest[0]))
		}
	case len(rest) > 0:
		cands = append(cands, rest[:1])
		if len(rest) > 1 {
			cands = append(cands, rest[:2])
		}
	}
	var out [][]int
	for _, c := range cands {
		if n-len(c) <= size {
			break
		}
		out = append(out, c)
	}
	return out
}

// coreSize is how many of the ladder's first stats the core search keeps (minor stats come last
// in priority order, spec 7.3): min(2, the non-minor ones). With a property total (totals: a
// defence or DPS total) that may be none: the core is then the keys and the totals alone;
// without one, at least one stat (none without stats).
func coreSize(stats []trade.LadderStat, totals bool) int {
	nonMinor := 0
	for _, s := range stats {
		if !s.Minor {
			nonMinor++
		}
	}
	if totals {
		return min(2, nonMinor)
	}
	return min(len(stats), max(1, min(2, nonMinor)))
}

// step runs the ladder search fs unless it is nil or already ran (both: not
// priced, go on). A search that is not cached costs one of the budget and,
// when the search limiter needs time, waits if mayWait: up to MaxLadderWait
// and not into the check's deadline (searchWait). more is false when the
// ladder must end: budget spent, a wait it may not make, a rate limit, or the
// check ended.
func (lr *ladderRun) step(ctx context.Context, fs *trade.FallbackSearch, mayWait bool) (a *attempt, more bool) {
	if fs == nil {
		return nil, true
	}
	r := lr.r
	key := cacheKey("search", r.league, fs.Search)
	if lr.ran[key] || lr.cannotPrice(fs.Search) {
		return nil, true
	}
	if ctx.Err() != nil {
		return nil, false
	}
	if lr.near != nil && lr.near.key == key || r.cache.get(key) != nil {
		lr.emit("searching…", false)
	} else {
		if lr.budget <= 0 {
			lr.diagnose(fmt.Sprintf(budgetNote, MaxFallbackSearches))
			return nil, false
		}
		w, ok := lr.searchWait(ctx)
		switch {
		case w > 0 && !mayWait:
			return nil, false
		case w > 0 && !ok:
			lr.note(ladderSkippedNote)
			return nil, false
		case !lr.timeForSearch(ctx, w, mayWait):
			lr.diagnose(slowSearchNote)
			return nil, false
		case w <= 0:
			lr.emit("searching…", false)
		case !lr.sleep(ctx, w):
			return nil, false
		}
		lr.budget--
	}

	a = lr.search(ctx, ladderWhat(fs), fs.Search, fs)
	if a.err == nil {
		return a, true
	}
	var rl *trade.RateLimitError
	var me *trade.MaintenanceError
	switch {
	case errors.As(a.err, &rl):
		lr.note(ladderSkippedNote)
		return a, false
	case ctx.Err() != nil:
		return a, false
	case errors.As(a.err, &me):
		// Down for maintenance: no other search will get through.
		lr.failed = true
		lr.note("closer search: " + errNote(a.err))
		return a, false
	}
	if !lr.failed {
		lr.failed = true
		lr.note("closer search: " + errNote(a.err))
	}
	return a, true
}

// A broader search can cost another search round trip and a listing fetch.
// Keep trying for a first estimate, but don't spend the deadline repeating
// a slow request once we have a price. Cached steps bypass this check.
func (lr *ladderRun) timeForSearch(ctx context.Context, wait time.Duration, mayWait bool) bool {
	if lr.searchTime <= 0 || !slices.ContainsFunc(lr.attempts, func(a *attempt) bool {
		return !a.o.res.Estimate.IsZero()
	}) {
		return true
	}
	// After a successful match, the extra comparison is opportunistic.
	if !mayWait && lr.searchTime > ladderRequestMargin {
		return false
	}
	deadline, ok := ctx.Deadline()
	slack := min(ladderRequestMargin, lr.searchTime/4)
	return !ok || deadline.Sub(lr.r.now()) >= wait+lr.searchTime+slack
}

// cannotPrice reports whether every listing q matches was matched by an
// earlier search that found fewer than MediumConfidenceListings listings:
// then q cannot price either, and is not sent (spec section 3, "Budget and
// the deep path").
func (lr *ladderRun) cannotPrice(q *trade.SearchRequest) bool {
	for _, a := range lr.attempts {
		if a.err == nil && a.found < MediumConfidenceListings && trade.Narrower(q, a.search) {
			return true
		}
	}
	return false
}

// waitExact waits for the search limiter before the exact search when it is
// not cached and the wait is one the ladder would make (searchWait);
// otherwise the search goes out and the limiter fails it as before (rate
// limited, retry in …).
func (lr *ladderRun) waitExact(ctx context.Context) {
	r := lr.r
	if r.cache.get(cacheKey("search", r.league, r.plan.Search)) != nil {
		return
	}
	if w, ok := lr.searchWait(ctx); ok && w > 0 {
		lr.sleep(ctx, w)
	}
}

// searchWait is how long the search limiter needs before the next search
// (0 = none) and whether the trade source may wait that long: at most
// MaxLadderWait, and leaving ladderRequestMargin for the search before the
// check's deadline.
func (lr *ladderRun) searchWait(ctx context.Context) (w time.Duration, ok bool) {
	l := lr.r.client.Limiter
	if l == nil {
		return 0, true
	}
	if w = l.Wait(trade.PolicySearch); w <= 0 {
		return 0, true
	}
	if d, has := ctx.Deadline(); has && w > d.Sub(l.Now())-ladderRequestMargin {
		return w, false
	}
	return w, w <= MaxLadderWait
}

// sleep says in an interim update that the next search waits w for the rate
// limit, then waits; it reports false when the check ended meanwhile.
func (lr *ladderRun) sleep(ctx context.Context, w time.Duration) bool {
	lr.emit(fmt.Sprintf("waiting %d s for the trade rate limit…", int(math.Ceil(w.Seconds()))), true)
	return lr.r.client.Limiter.Sleep(ctx, w) == nil
}

// search runs req (through the result cache), drops the excluded listings and
// estimates a price from the rest.
func (lr *ladderRun) search(ctx context.Context, what string, req *trade.SearchRequest, fs *trade.FallbackSearch) *attempt {
	r := lr.r
	key := cacheKey("search", r.league, req)
	lr.ran[key] = true
	a := &attempt{what: what, search: req, fs: fs, o: outcome{res: SourceResult{Source: SourceTrade}}}
	lr.attempts = append(lr.attempts, a)
	qr, _, err := r.cache.do(ctx, key, func(ctx context.Context) (*queryResult, bool, error) {
		start := r.now()
		var s *trade.SearchResponse
		var err error
		if n := lr.near; n != nil && n.key == key {
			<-n.done
			s, err = n.result, n.err
		} else {
			s, err = r.client.Search(ctx, r.league, req)
			if err == nil && fs == nil {
				elapsed := r.now().Sub(start)
				if elapsed >= ladderRequestMargin && lr.pending != nil && len(s.Result) > 0 {
					lr.pending(Update{Source: SourceResult{Source: SourceTrade, Pending: true,
						Total: s.Total, Note: "checking " + listingCount(min(len(s.Result), maxFetch)) + "…"}})
				}
				lr.startNear(ctx, s, elapsed)
			}
		}
		if err != nil {
			return nil, false, err
		}
		qr, complete, err := r.fetchListings(ctx, s)
		lr.searchTime = max(lr.searchTime, r.now().Sub(start))
		return qr, complete, err
	})
	if err != nil {
		a.err = err
		return a
	}
	a.qr = qr
	if r.opts.RecordHistory && r.opts.RecordSearches && fs == nil && req == r.plan.Search {
		r.snapshot = marketSnapshot{key, qr}
	}
	if qr.FetchNote != "" {
		lr.diagnose(what + ": " + qr.FetchNote)
	}
	listings := r.excludeListings(qr.Listings)
	a.excluded = len(qr.Listings) - len(listings)
	a.found = max(qr.Total, len(qr.Listings)) - a.excluded
	if len(listings) > 0 {
		a.notes = r.priceListings(ctx, &a.o, listings)
		// Reopening a cached check must not extend an offer's lifetime.
		for i := range a.o.res.Entries {
			a.o.res.Entries[i].Observed = qr.Saved.UTC()
		}
	}
	return a
}

// diagnose keeps fetch and search limits visible even when another query prices the item.
func (lr *ladderRun) diagnose(s string) {
	lr.note(s)
	if !slices.Contains(lr.diagnostics, s) {
		lr.diagnostics = append(lr.diagnostics, s)
	}
}

// note adds a ladder note once.
func (lr *ladderRun) note(s string) {
	if !slices.Contains(lr.notes, s) {
		lr.notes = append(lr.notes, s)
	}
}

// emit sends an interim update before the next search (spec section 3,
// Progress): once the pool of every listing found so far prices, the pool
// estimate the final result would give for them with its compared listings
// ("refining…"); without one, the last priced search's asking-price estimate
// when the pool cannot price (the user's item has no value units, or no
// listing has item details), as the final result would give it; else what
// was tried and doing (e.g. "searching…"). waiting: doing is the wait for
// the rate limit, which is the note even beside an estimate, so the overlay
// can say why nothing happens.
func (lr *ladderRun) emit(doing string, waiting bool) {
	if lr.pending == nil {
		return
	}
	r := lr.r
	var snap outcome
	pooled := len(lr.attempts) > 0 && r.fromPool(lr.ctx, &snap, lr.pooled())
	res := SourceResult{Source: SourceTrade, Pending: true, Tried: lr.tried(nil, pooled)}
	u := Update{}
	if pooled {
		res.Estimate, res.Low, res.High = snap.res.Estimate, snap.res.Low, snap.res.High
		res.Listings, res.Confidence, res.Entries = snap.res.Listings, snap.res.Confidence, snap.res.Entries
		res.URL, res.Note = lr.attempts[0].url(r.league), refiningNote
		if b := lr.best; b != nil {
			res.URL, res.Total = b.url(r.league), b.found
		}
		u.Basis, u.Like, u.ConfidenceReason = snap.basis, snap.like, snap.reason
		if b := lr.best; b != nil && b.fs != nil {
			if basis, bound := kindBound(b.fs); bound != "" {
				u.Basis, snap.bound = basis, bound
			}
		}
		u.BoundKind, u.BoundReason = snap.boundOf() // as the final answer will say
	} else if b := lr.best; b != nil {
		res.Estimate, res.Low, res.High = b.o.res.Estimate, b.o.res.Low, b.o.res.High
		res.Listings, res.Total, res.URL = b.o.res.Listings, b.found, b.url(r.league)
		res.Confidence = lr.capped(b, b.o.res.Confidence)
		res.Note = refiningNote
		u.Basis = BasisAsks
	} else if len(lr.attempts) == 0 {
		// Before the exact search.
		res.URL = trade.SearchURLForQuery(r.league, r.plan.Search)
		res.Note = doing
	} else {
		res.URL = lr.attempts[0].url(r.league)
		res.Note = strings.Join(res.Tried, "; ") + " — " + doing
	}
	if waiting && !res.Estimate.IsZero() {
		res.Note = doing
	}
	if l := r.ownAt(res.Estimate); l != nil && l.Stuck {
		res.Confidence, u.ConfidenceReason = capConfidence(res.Confidence, ConfidenceLow), ownStuckReason
	}
	u.Source = res
	lr.pending(u)
}

// tried is the Tried lines of the searches that ran, used marked; pooled:
// without per-search prices (attempt.tried).
func (lr *ladderRun) tried(used *attempt, pooled bool) []string {
	var out []string
	for _, a := range lr.attempts {
		out = append(out, a.tried(a == used, pooled))
	}
	return out
}

// result prices the item from the pool of every search's listings when it
// has a comparable listing and the user's item has value units (fromPool);
// otherwise from the last search that priced; when none did, from the search
// whose estimate uses the most listings (the earliest of equals), which is a
// thin result when the plan has a ladder; when no search found a listing:
// "no instant-buyout listings" with the exact search's link.
func (lr *ladderRun) result(ctx context.Context) outcome {
	r := lr.r
	exact := lr.attempts[0]
	used, thin := lr.best, false
	if used == nil {
		for _, a := range lr.attempts {
			if a.err == nil && a.o.res.Listings > 0 && (used == nil || a.o.res.Listings > used.o.res.Listings) {
				used = a
			}
		}
		thin = used != nil && r.plan.Ladder != nil
		if used == nil {
			// Listings, but none usable (all incomparable or unpriced).
			for _, a := range lr.attempts {
				if a.err == nil && len(a.o.res.Entries) > 0 {
					used = a
					break
				}
			}
		}
	}
	if used == nil {
		o := outcome{res: SourceResult{Source: SourceTrade, URL: exact.url(r.league), Total: exact.found}}
		note := noInstantNote
		if r.own != nil {
			note = "no other instant-buyout listings"
		}
		o.res.Note = joinNotes(append([]string{note}, lr.notes...))
		o.res.Tried = lr.tried(nil, false)
		return o
	}

	o := used.o
	o.res.URL, o.res.Total = used.url(r.league), used.found
	pooled := r.fromPool(ctx, &o, lr.pooled())
	var notes []string
	if used.fs != nil {
		matches := exactMatchesNote(exact.o.res)
		if pooled {
			matches = pooledMatchesNote(exact, o.res.Entries)
		}
		notes = append(notes, kindNote(used.fs), matches)
	}
	if !pooled {
		notes = append(notes, used.notes...) // how the asking-price estimate was made
	}
	notes = append(notes, lr.notes...)
	o.res.Note = joinNotes(notes)
	switch {
	case thin && pooled:
		// The pool's listings, not one search's (spec section 4): how many of those found
		// resemble the item, and what the search it is priced from gave up.
		if o.res.Listings < MediumConfidenceListings {
			o.warnings = append(o.warnings, pooledThinWarning(o.res.Listings, len(o.res.Entries)))
		}
		if used.fs != nil && !o.res.Estimate.IsZero() {
			if w := kindWarning(used.fs); w != "" { // none for a socket or gem-level search: its bound is BoundReason
				o.warnings, o.kind = append(o.warnings, w), w
			}
		}
	case thin:
		o.warnings = append(o.warnings, thinWarning(used.o.res.Listings))
		o.res.Confidence = capConfidence(o.res.Confidence, ConfidenceLow)
	case used.fs != nil:
		if w := kindWarning(used.fs); w != "" && !o.res.Estimate.IsZero() { // no "priced from …" without a price
			o.warnings, o.kind = append(o.warnings, w), w
		}
		if !pooled {
			o.res.Confidence = lr.capped(used, o.res.Confidence)
		}
	}
	if !pooled && !o.res.Estimate.IsZero() {
		o.basis = BasisAsks
	}
	if used.fs != nil && !o.res.Estimate.IsZero() {
		if basis, caution := kindBound(used.fs); caution != "" {
			o.basis, o.bound = basis, caution
			o.res.Confidence = capConfidence(o.res.Confidence, ConfidenceLow)
		}
	}
	if pooled {
		used = nil
	}
	o.res.Tried = lr.tried(used, pooled)
	return o
}

// capped is c capped for a priced ladder search a: drop at most medium (low
// when more than half the ladder stats or a valuable one are dropped), loose
// at most low; near, base and the exact search are not capped.
func (lr *ladderRun) capped(a *attempt, c Confidence) Confidence {
	if a.fs == nil {
		return c
	}
	switch a.fs.Kind {
	case trade.FallbackLoose:
		return capConfidence(c, ConfidenceLow)
	case trade.FallbackDrop:
		stats := lr.r.plan.Ladder.Stats()
		limit := ConfidenceMedium
		if 2*len(a.fs.Dropped) > len(stats) {
			limit = ConfidenceLow
		}
		for _, s := range stats {
			if s.Valuable && slices.Contains(a.fs.Dropped, s.Label) {
				limit = ConfidenceLow
			}
		}
		return capConfidence(c, limit)
	}
	return c
}

// confidenceRank orders confidences.
var confidenceRank = map[Confidence]int{ConfidenceNone: 0, ConfidenceLow: 1, ConfidenceMedium: 2, ConfidenceHigh: 3}

// capConfidence is c, lowered to limit when higher.
func capConfidence(c, limit Confidence) Confidence {
	if confidenceRank[c] > confidenceRank[limit] {
		return limit
	}
	return c
}

// ladderWhat is the Tried label of a ladder search.
func ladderWhat(fs *trade.FallbackSearch) string {
	switch fs.Kind {
	case trade.FallbackNear:
		return "near"
	case trade.FallbackBase:
		if fs.Search.Query.Type != "" {
			return baseSameTypeWhat
		}
		return "any base"
	case trade.FallbackLoose:
		return "weaker rolls"
	case trade.FallbackSockets:
		return fewerSocketsWhat
	case trade.FallbackGemLevel:
		return higherLevelWhat
	}
	if text, n := droppedText(fs); n <= len(fs.Kept) || len(fs.Kept) == 0 {
		return "without " + text
	}
	return "only " + labelList(fs.Kept)
}

// minorStatsWords names every minor stat of a search that drops them all.
const minorStatsWords = "minor stats"

// droppedText names the stats fs drops, in priority order, and n is how many names it has: when
// it drops every minor stat and they are two or more (FallbackSearch.DroppedMinor) the labels of
// the others and "minor stats" ("+14 total to Dexterity and minor stats"; minor stats come last,
// spec 7.3); else their labels, one dropped minor stat by its own.
func droppedText(fs *trade.FallbackSearch) (text string, n int) {
	if len(fs.DroppedMinor) < 2 {
		return labelList(fs.Dropped), len(fs.Dropped)
	}
	var others []string
	for _, d := range fs.Dropped {
		if !slices.Contains(fs.DroppedMinor, d) {
			others = append(others, d)
		}
	}
	if len(others) == 0 {
		return minorStatsWords, 1
	}
	return labelList(append(others, minorStatsWords)), len(others) + 1
}

// kindNote is the source note of a priced ladder search.
func kindNote(fs *trade.FallbackSearch) string {
	switch fs.Kind {
	case trade.FallbackNear:
		if fs.Search.Query.Type != "" {
			return nearSameTypeNote
		}
		return nearNote
	case trade.FallbackBase:
		if fs.Search.Query.Type != "" {
			return baseSameTypeNote
		}
		return baseNote
	case trade.FallbackLoose:
		return looseNote
	case trade.FallbackSockets:
		return fewerSocketsNote
	case trade.FallbackGemLevel:
		return higherLevelNote
	}
	text, _ := droppedText(fs)
	return "closest listings lack " + text
}

// kindWarning is the warning of a priced ladder search ("" for none). A search with one socket
// fewer or at a higher level says what its price is by its caution instead (kindBound).
func kindWarning(fs *trade.FallbackSearch) string {
	switch fs.Kind {
	case trade.FallbackDrop:
		text, _ := droppedText(fs)
		return "no listing has all your stats: priced from ones without " + text + floorTail
	case trade.FallbackLoose:
		return looseWarning
	}
	return ""
}

// floorTail ends a kind warning: a price from listings that lack something of the user's item is
// a floor. combine drops it when a clearly better listing bounds the trade headline, a ceiling
// then.
const floorTail = " — treat it as a floor"

// kindBound gives the direction and explanation for a search that can only find
// items with fewer sockets or gems at a higher level. Its reason goes in BoundReason.
func kindBound(fs *trade.FallbackSearch) (basis Basis, caution string) {
	switch fs.Kind {
	case trade.FallbackSockets:
		return BasisAbove, fmt.Sprintf("None is listed with %d sockets: priced from ones with fewer.", fs.Sockets)
	case trade.FallbackGemLevel:
		return BasisBelow, fmt.Sprintf("None is listed at level %d: priced from higher-level gems.", fs.Level)
	}
	return "", ""
}

// The texts of a unique's or a corrupted gem's search with one socket fewer and of a corrupted
// gem's search at a higher level.
const (
	fewerSocketsWhat = "with one socket fewer"
	fewerSocketsNote = "closest listings have fewer sockets" // at the class maximum the search asks for none
	higherLevelWhat  = "at a higher level"
	higherLevelNote  = "closest listings are a higher level"
)

// pooledThinWarning is the warning of a pool that priced the item after no search did, when only
// k < MediumConfidenceListings of the n listings it found resemble the item.
func pooledThinWarning(k, n int) string {
	if k == 1 {
		return fmt.Sprintf("only 1 listing resembles your item (%d found)", n)
	}
	return fmt.Sprintf("only %d listings resemble your item (%d found)", k, n)
}

// thinWarning is the warning of a result priced from n < 3 listings after
// the ladder found nothing better.
func thinWarning(n int) string {
	if n == 1 {
		return "only 1 comparable listing found"
	}
	return fmt.Sprintf("only %d comparable listings found", n)
}

// labelList joins labels with ", " and "and" before the last, naming at most maxLabels: "a, b
// and c", "a, b, c and 2 more". When the last label is "minor stats" (droppedText) it is always
// named: "a, b, c, 1 more and minor stats".
func labelList(labels []string) string {
	var tail string
	if n := len(labels); n > 1 && labels[n-1] == minorStatsWords {
		labels, tail = labels[:n-1], minorStatsWords
	}
	if len(labels) > maxLabels {
		more := fmt.Sprintf("%d more", len(labels)-maxLabels)
		labels = append(slices.Clone(labels[:maxLabels]), more)
	}
	if tail != "" {
		labels = append(labels, tail)
	}
	if len(labels) <= 1 {
		return strings.Join(labels, "")
	}
	return strings.Join(labels[:len(labels)-1], ", ") + " and " + labels[len(labels)-1]
}

// listingCount is "1 listing" or "<n> listings".
func listingCount(n int) string {
	if n == 1 {
		return "1 listing"
	}
	return fmt.Sprintf("%d listings", n)
}

// PlannedSearch is one search of the ladder a check may send: Step names
// its place in the climb, What is its Tried label.
type PlannedSearch struct {
	Step   string
	What   string
	Search *trade.FallbackSearch
	// Repeats is the Step of an earlier planned search this one is the same search as ("" for
	// none).
	Repeats string
}

// PlannedLadder is the ladder searches a check may send after an exact search that does not
// price, in the climb's order and by its rules (spec section 3; for `check --dry-run`): near;
// near at 90 % (sent only when near prices and matched more listings than were fetched); the
// searches one stat short (shortDrops); the core (coreSize); loose (only when the core does not
// price); and the first tightening search (only when the core prices; the later ones follow what
// prices). A search that would have no stat and no property total (nil) is left out.
func PlannedLadder(l *trade.Ladder) []PlannedSearch {
	if l == nil {
		return nil
	}
	c := planClimb(l)
	var out []PlannedSearch
	seen := map[string]string{} // the search → the step that planned it first
	add := func(step string, fs *trade.FallbackSearch) {
		if fs == nil {
			return
		}
		ps := PlannedSearch{Step: step, What: ladderWhat(fs), Search: fs}
		key := trade.QueryKey(fs.Search.Query)
		if first, ok := seen[key]; ok {
			ps.Repeats = first
		} else {
			seen[key] = step
		}
		out = append(out, ps)
	}
	add("near", c.near)
	add("near at 90 %", c.near90)
	for k, fs := range c.shorts {
		add(fmt.Sprintf("short %d", k+1), fs)
	}
	add("core", c.core)
	add("loose", c.loose)
	if len(c.rest) > 0 {
		add("tighten 1", c.tighten(append(slices.Clone(c.kept), c.rest[0])))
	}
	return out
}
