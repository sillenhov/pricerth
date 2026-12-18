package price

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// Valuation is a hypothetical item's worth (craft advisor spec, revision
// 5): the check's value of the item scaled by the value units the
// hypothetical has more or fewer, its range, confidence and support, and
// the listings behind the check's value. Unpriced says why an item was not
// valued (then everything else is zero): UnpricedDPS, UnpricedDefences,
// UnpricedNoStat, UnpricedNoSupport or UnpricedSlots; "" when valued.
type Valuation struct {
	Divine, Low, High float64
	Confidence        Confidence
	Support           float64
	Listings          int
	Unpriced          string
}

// Why a hypothetical item is not valued (craft advisor spec 6.1): a changed line is a weapon's
// local damage or attack speed (priced by DPS) or an armour's local defence (priced by its
// defences) and the checked item's lines do not explain its printed properties, or the changed
// armour piece would gain or lose a defence (spec 9.6); a changed line has no trade stat; the
// pool gives the checked item no estimate (no V0: every listing lacks a key of it, or is too far
// from it to weigh); or the changed item's open slots are not known (a line without its affix
// side) while the checked item's are, so its value units would leave out the open-slot term
// (UnpricedSlots).
const (
	UnpricedDPS       = "dps"
	UnpricedDefences  = "defences"
	UnpricedNoStat    = "no stat"
	UnpricedNoSupport = "no support"
	UnpricedSlots     = "slots"
)

// MaxAdviceSearches is how many trade searches one Revaluer may send (craft
// advisor spec 6.2); cached searches are free.
const MaxAdviceSearches = 5

// ErrAdviceBudget is Revaluer.Search's error once MaxAdviceSearches searches
// went out.
var ErrAdviceBudget = errors.New("price: advice search budget spent")

// ReplaceableUnits is the most value units a modifier a Forgemark may
// replace adds to its item (craft advisor spec 5).
const ReplaceableUnits = 0.2

// The ratio rule (craft advisor spec, revision 5): a hypothetical item h is worth V0 × 10^(b ×
// Δu), V0 the check's value of the item, Δu the value units h has more (+) or fewer (−) than the
// item, and b = (n × b_fit + SlopePriorWeight × SlopeThin) / (n + SlopePriorWeight) over the
// pool's n compared listings and fitted slope b_fit, clamped to [HypSlopeMin, HypSlopeMax] (no
// pool's market makes a changed item worth more than that per unit); SlopeThin when the pool
// cannot fit one. Low and High are the values at b / HypSlopeSpread and b × HypSlopeSpread.
const (
	SlopePriorWeight = 8
	HypSlopeSpread   = 2
	HypSlopeMin      = 0.15
	HypSlopeMax      = 0.75
)

// Revaluer values hypothetical versions of a checked item by the ratio rule
// (craft advisor spec, revision 5): the check's value of the item, from its
// listings with the check's estimator, scaled by the value units the
// version has more or fewer (the check's stat data and rules). It never
// changes the Result it was made from. It is safe for concurrent use.
type Revaluer struct {
	rates Rates        // same conversion snapshot as the checked headline
	r     *runner      // the check's setup: client, cache, rates, matcher, rules, league
	item  *parser.Item // the checked item
	class string
	mine  *ItemSummary // the checked item's summary
	pm    profile      // its value profile

	at   time.Time  // the time every model estimates at: the check's (Result.EstimatedAt), else when the Revaluer was made
	base *modelCell // the model of the check's pool (generation 0): V0, its confidence, support and listings

	mu       sync.Mutex
	pool     []Listing // the check's compared listings, then those Search and Widen added
	profiles []profile // each pool listing's value profile (nil without item details), made once
	ids      map[string]bool
	memo     map[string]Valuation
	costs    map[string]cost
	searches int        // uncached searches sent
	sent     []string   // Tried labels of the ladder searches the check sent (Result.LadderSent, else its Tried lines) and Widen tried
	widened  int        // searches Widen sent (failed ones included): at most MaxWidenSearches
	gen      int        // bumped whenever Search or Widen adds listings: a Value computed on an older pool is not memoised
	cell     *modelCell // the model of the pool at generation cell.gen (the current one once asked for)

	afterSnapshot func() // tests: called when a model is made, after its pool snapshot was taken
}

// modelCell is the ratio rule's model of the pool at one generation, made
// once (however many callers ask at once) from the snapshot of the pool
// taken with the generation.
type modelCell struct {
	gen      int
	once     sync.Once
	pool     []Listing
	profiles []profile
	m        valueModel
}

// valueModel is the ratio rule's model of the pool at one generation: the
// check's estimator on the pool compared with the checked item, at the
// check's time (its N and fitted slope; at generation 0 its value is V0)
// and the slope b.
type valueModel struct {
	gen int
	est poolEstimate
	b   float64
}

type cost struct {
	divine float64
	ok     bool
}

// NewRevaluer is a Revaluer for the checked item of res, on its compared listings
// (res.Compared), with opts and deps as the check had them. It fails when res has no comparable
// listing: there is nothing to value with. It makes the model of the check's pool at once, at
// res.EstimatedAt (else now): V0 is pinned then and never moves.
func NewRevaluer(ctx context.Context, res *Result, opts Options, deps Deps) (*Revaluer, error) {
	if res == nil || res.Item == nil {
		return nil, errors.New("price: no checked item")
	}
	if !slices.ContainsFunc(res.Compared, inPool) {
		return nil, errors.New("price: no comparable listing to value with")
	}
	if opts.League == "" {
		opts.League = res.League
	}
	if opts.League == "" {
		return nil, errors.New("price: no league")
	}
	deps = withDefaults(deps)
	item := res.Item
	r := &runner{item: item, opts: opts, prefer: opts.PreferUnit, league: opts.League, game: lookupOf(deps), rules: deps.Mods}
	r.matcher = deps.Stats
	if r.matcher == nil && needsStats(item) {
		if idx, _ := stats.LoadContext(ctx, deps.CacheDir); idx != nil {
			r.matcher = idx
		}
	}
	r.mine = mineSummaryWith(item, r.matcher, r.rules)
	r.opts.Filters = res.filterChoices
	tuning, problem := r.tune(res.Filters)
	if problem != "" {
		return nil, errors.New(problem)
	}
	r.plan = trade.BuildQueryAdjusted(item, r.matcher, r.game, r.rules, tuning)
	r.own = res.OwnListing
	r.connect(deps)
	v := &Revaluer{r: r, rates: res.Rates, item: item, class: item.Class, mine: r.mine, pm: profileOf(r.mine, item.Class), pool: slices.Clone(res.Compared),
		ids: map[string]bool{}, memo: map[string]Valuation{}, costs: map[string]cost{}, at: res.EstimatedAt, sent: ladderSent(res)}
	if v.at.IsZero() {
		v.at = r.now()
	}
	for _, l := range v.pool {
		if l.ID != "" {
			v.ids[l.ID] = true
		}
		v.profiles = append(v.profiles, v.profileOf(l))
	}
	v.base = v.newCell()
	v.cell = v.base
	v.base.once.Do(func() { v.base.m = v.makeModel(v.base) })
	return v, nil
}

// profileOf is l's value profile for the checked item's class; nil without
// item details.
func (v *Revaluer) profileOf(l Listing) profile {
	if l.Item == nil {
		return nil
	}
	return listingProfile(v.mine, l.Item, v.class)
}

// lookupOf is the game lookup of deps: GameLookup, else Game.
func lookupOf(deps Deps) GameLookup {
	if deps.GameLookup != nil {
		return deps.GameLookup
	}
	if deps.Game != nil {
		return deps.Game
	}
	return nil
}

// Value is what it is worth by the ratio rule (craft advisor spec, revision 5): V0 × 10^(b ×
// Δu), Δu = Surplus − Deficit of it compared with the checked item as a listing is (estimator
// spec 8.3); Low and High at half and twice the slope; the check's confidence at most medium,
// its support and listings. The checked item itself is V0 exactly. A changed local line (a
// weapon's damage or attack speed, an armour's defence) is valued through the properties it
// would print (recomputeProps, spec 9.6); when the checked item's lines do not explain its own
// properties it stays unvalued (UnpricedDPS, UnpricedDefences), and so does an armour piece that
// would gain or lose a defence. A changed line without a trade stat leaves it unvalued
// (UnpricedNoStat), and so does a pool that gives the checked item no estimate
// (UnpricedNoSupport) or a line without its affix side while the checked item's slots are known
// (UnpricedSlots). V0 is pinned when the Revaluer is made; Search and Widen change only b. It
// writes to no listing. Memoised per item (its sorted lines) until Search or Widen adds
// listings; a value computed on the pool before a concurrent one added to it is returned but not
// memoised.
func (v *Revaluer) Value(it *parser.Item) Valuation {
	key := hypKey(it)
	v.mu.Lock()
	if val, ok := v.memo[key]; ok {
		v.mu.Unlock()
		return val
	}
	v.mu.Unlock()
	val, gen := v.valueAt(it)
	v.mu.Lock()
	if gen == v.gen {
		v.memo[key] = val
	}
	v.mu.Unlock()
	return val
}

// value is Value without the memo.
func (v *Revaluer) value(it *parser.Item) Valuation {
	val, _ := v.valueAt(it)
	return val
}

// valueAt is value and the generation of the pool it was computed on.
func (v *Revaluer) valueAt(it *parser.Item) (Valuation, int) {
	v.mu.Lock()
	gen := v.gen
	v.mu.Unlock()
	if it == nil {
		return Valuation{Unpriced: UnpricedNoStat}, gen
	}
	h, why := v.projectedItem(it)
	if why != "" {
		return Valuation{Unpriced: why}, gen
	}
	e := v.base.m.est // V0: the check's, pinned
	if e.Value <= 0 {
		return Valuation{Unpriced: UnpricedNoSupport}, gen
	}
	hs := mineSummaryWith(h, v.r.matcher, v.r.rules)
	if v.mine.SlotsKnown && !hs.SlotsKnown {
		return Valuation{Unpriced: UnpricedSlots}, gen
	}
	m := v.modelOf()
	conf := e.Confidence
	if conf == ConfidenceHigh { // a ratio is a model, not a listing
		conf = ConfidenceMedium
	}
	val := Valuation{Divine: e.Value, Low: e.Value, High: e.Value, Confidence: conf, Support: e.Support, Listings: e.Used}
	if du, dps := v.unitsOf(hs); du != 0 || dps != 0 {
		// Two slopes on a non-unique weapon: the DPS key's term at DPSSlope, the other units at
		// b; the range spreads b only.
		at := func(b float64) float64 { return e.Value * math.Pow(10, DPSSlope*dps+b*(du-dps)) }
		x, y := at(m.b/HypSlopeSpread), at(m.b*HypSlopeSpread)
		val.Divine, val.Low, val.High = at(m.b), min(x, y), max(x, y)
	}
	return val, m.gen
}

// projectedItem updates displayed properties for both valuation and trade queries.
func (v *Revaluer) projectedItem(it *parser.Item) (*parser.Item, string) {
	h := it
	if why := v.unpriced(it); why == UnpricedDPS || why == UnpricedDefences {
		// A changed local line: valued by the properties the changed item
		// would print (spec 9.6), when the checked item's lines explain its
		// own and, on armour, it prints the same defences (a defence's value
		// key would come or go whole, whatever its amount). A weapon's one
		// key is Total DPS: a new damage type is valued through it.
		props, ok := recomputeProps(v.item, it)
		if !ok || why == UnpricedDefences && defencesDiffer(v.item.Properties, props) {
			return nil, why
		}
		c := *it
		c.Properties = props
		h = &c
	} else if why != "" {
		return nil, why
	}
	return h, ""
}

// unitsOver is Δu of the ratio rule: the value units it has more (+) or
// fewer (−) than the checked item, Surplus − Deficit of it compared with
// the item as a listing is. Its summary is made as a listing's is: the
// mod rules' roles, the tiers of its lines, its open slots; the open-slot
// value is the checked item's (a listing's has none of its own).
func (v *Revaluer) unitsOver(it *parser.Item) float64 {
	du, _ := v.unitsOf(mineSummaryWith(it, v.r.matcher, v.r.rules))
	return du
}

// unitsOf is unitsOver of the item whose summary (mineSummaryWith) is h, and
// the share of it of a non-unique weapon's DPS key (Comparison.DPSTerm; 0
// for other items).
func (v *Revaluer) unitsOf(h *ItemSummary) (du, dps float64) {
	h.OpenSlotValue = 0
	ph := listingProfile(v.mine, h, v.class)
	c := compareWith(v.class, v.mine, h, v.pm, ph)
	du = c.Surplus - c.Deficit
	if defenceWeight(v.mine, v.class) > DefenceUnits {
		// Matching nearby ratings is useful, extrapolating that sensitivity
		// to a huge change on a weak base is unsafe. Keep the old maximum
		// defence swing for a hypothetical craft. Other mods are independent.
		var defence float64
		for _, key := range []string{"def:Evasion Rating", "def:Energy Shield"} {
			defence += relativeUnits(v.pm[key], ph[key])
		}
		du += max(-DefenceUnits, min(DefenceUnits, defence)) - defence
	}
	if c.FixedDPS {
		dps = c.DPSTerm
	}
	return du, dps
}

// Model is the ratio rule's model of the checked item's pool (craft advisor
// spec, revision 5; spec 9.6): the slope b (log₁₀ divine per value unit,
// shrunk and clamped to [HypSlopeMin, HypSlopeMax]), the n listings the
// check's estimator compares in the pool (Search and Widen add to it), the
// slope the pool fitted (fitted, hasFit; 0 and false when the pool cannot
// fit one: b is then SlopeThin) and V0, the check's value of the item (0
// when the pool gives none), pinned when the Revaluer was made.
func (v *Revaluer) Model() (b float64, n int, fitted float64, hasFit bool, v0 float64) {
	m := v.modelOf()
	if m.est.Fitted {
		fitted, hasFit = m.est.Slope, true
	}
	return m.b, m.est.N, fitted, hasFit, v.base.m.est.Value
}

// modelOf is the model of the current pool, made once per generation (on
// the snapshot of the pool taken with it), at the check's time.
func (v *Revaluer) modelOf() valueModel {
	v.mu.Lock()
	c := v.cell
	if c.gen != v.gen {
		c = v.newCell()
		v.cell = c
	}
	v.mu.Unlock()
	c.once.Do(func() {
		if v.afterSnapshot != nil {
			v.afterSnapshot()
		}
		c.m = v.makeModel(c)
	})
	return c.m
}

// newCell is the model cell of the current generation, with its snapshot
// of the pool; v.mu is held (or v is not shared yet).
func (v *Revaluer) newCell() *modelCell {
	return &modelCell{gen: v.gen, pool: slices.Clone(v.pool), profiles: v.profiles[:len(v.pool):len(v.pool)]}
}

// makeModel is the model of c's pool: its listings compared with the
// checked item (as the check compared them), estimated at v.at.
func (v *Revaluer) makeModel(c *modelCell) valueModel {
	pool, profiles := c.pool, c.profiles
	for i := range pool {
		l := &pool[i] // the snapshot's copy: the shared listing is not written
		l.Cmp, l.Sets, l.Stuck = nil, false, false
		if l.Item != nil {
			c := compareWith(v.class, v.mine, l.Item, v.pm, profiles[i])
			l.Cmp = &c
		}
		// The statuses the check's pool gives (fromPool).
		switch {
		case l.Cmp == nil:
			l.Status = ListingNotCompared
		case l.Cmp.Incomparable:
			l.Status = ListingIncomparable
		case l.Divine <= 0:
			l.Status = ListingUnpriced
		default:
			l.Status = ListingUsed
		}
	}
	m := valueModel{gen: c.gen, est: estimatePoolWith(pool, v.class, v.at, defaultParams()), b: SlopeThin}
	if m.est.Fitted {
		n := float64(m.est.N)
		m.b = min(HypSlopeMax, max(HypSlopeMin, (n*m.est.Slope+SlopePriorWeight*SlopeThin)/(n+SlopePriorWeight)))
	}
	c.pool, c.profiles = nil, nil // made: the snapshot is not needed any more
	return m
}

// defencesDiffer reports whether an armour piece's recomputed properties
// props print another set of defences than the checked item's (mine): one
// gained (flat Evasion on an Energy Shield chest) or one lost (its only
// source removed). Each defence is a value key of its own, which would come
// or go whole (spec 9.6, rounds 7 and 8).
func defencesDiffer(mine, props map[string]float64) bool {
	for _, name := range defenceProps {
		if props[name] > 0 != (mine[name] > 0) {
			return true
		}
	}
	return false
}

// unpriced is why it cannot be valued as it is: UnpricedNoStat when a
// changed explicit line (in it and not in the checked item, or the reverse)
// has no trade stat; else UnpricedDPS or UnpricedDefences when one is a
// weapon's local damage or an armour's local defence (valueAt then values it
// by its recomputed properties); "" when none.
func (v *Revaluer) unpriced(it *parser.Item) string {
	armour, weapon := itemKind(v.mine, v.class)
	added, removed := changedLines(it.Mods, v.item.Mods)
	local := ""
	for _, m := range append(added, removed...) {
		switch {
		case weapon && localDamageLine(m.Text):
			local = UnpricedDPS
			continue
		case armour && localDefenceLine(m.Text):
			local = UnpricedDefences
			continue
		}
		if v.r.matcher == nil {
			return UnpricedNoStat
		}
		if _, ok := v.r.matcher.Match(m); !ok {
			return UnpricedNoStat
		}
	}
	return local
}

// explicitLine reports whether m is an explicit-group line (explicit,
// fractured, desecrated, crafted) and not a pending Forgemark.
func explicitLine(m parser.Mod) bool {
	return explicitGroup(string(m.Type)) && !trade.IsPlaceholder(m.Text)
}

// changedLines are the explicit lines of a not in b (added), then those of b
// not in a (removed), each in its item's order, counted as multisets of
// texts.
func changedLines(a, b []parser.Mod) (added, removed []parser.Mod) {
	diff := func(x, y []parser.Mod) []parser.Mod {
		left := map[string]int{}
		for _, m := range y {
			if explicitLine(m) {
				left[m.Text]++
			}
		}
		var out []parser.Mod
		for _, m := range x {
			if !explicitLine(m) {
				continue
			}
			if left[m.Text] > 0 {
				left[m.Text]--
				continue
			}
			out = append(out, m)
		}
		return out
	}
	return diff(a, b), diff(b, a)
}

// hypKey is the memo key of an item: its lines (type, tier, text), sorted.
// The tier is part of it: another tier has other value units.
func hypKey(it *parser.Item) string {
	if it == nil {
		return ""
	}
	lines := make([]string, 0, len(it.Mods))
	for _, m := range it.Mods {
		lines = append(lines, string(m.Type)+"\x1f"+string(m.Affix)+strconv.Itoa(m.Tier)+"\x1f"+m.Text)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\x1e")
}

// Search runs the exact trade search for it (the first search of its
// plan), through the result cache like the ladder (same kind, maxFetch,
// TTL), and adds the listings not in the pool yet (by id); it returns how
// many it added. Added listings change the model of the pool (n, the
// fitted slope; never V0): the next Value or Model makes it again. A
// search that is not cached counts against MaxAdviceSearches
// (ErrAdviceBudget, nothing sent). Before a rate-limit wait of d it calls
// wait(d); a wait over MaxLadderWait is not made: it returns the
// *trade.RateLimitError, nothing sent.
func (v *Revaluer) Search(ctx context.Context, it *parser.Item, wait func(time.Duration)) (added int, err error) {
	plan := trade.BuildQueryWith(it, v.r.matcher, v.r.game, v.r.rules)
	if plan == nil || plan.Search == nil {
		return 0, nil
	}
	added, _, _, err = v.searchAdd(ctx, plan.Search, wait)
	return added, err
}

// searchAdd runs req as Search does and adds its listings not in the pool
// yet (by id, Options.ExcludeItems left out); found is what the search
// matched (excluded listings not counted), as a ladder search's Tried line
// says. sent is false when no search went out and none was found in the
// cache: the budget was spent, the rate limit wait was too long or the
// check ended (then err says which), or the limiter held it back.
func (v *Revaluer) searchAdd(ctx context.Context, req *trade.SearchRequest, wait func(time.Duration)) (added, found int, sent bool, err error) {
	r := v.r
	qr, sent, err := v.adviceQuery(ctx, req, wait)
	if err != nil {
		return 0, 0, sent, err
	}
	conv, _, rerr := r.rates.get(ctx)
	v.mu.Lock()
	defer v.mu.Unlock()
	kept := r.excludeListings(qr.Listings)
	found = max(qr.Total, len(qr.Listings)) - (len(qr.Listings) - len(kept))
	listings := r.withCurrentRoles(kept)
	for _, l := range listings {
		if l.ID != "" && v.ids[l.ID] {
			continue
		}
		e := r.entry(l, ListingUsed)
		if rerr == nil {
			e.Divine, _ = conv.toDivine(l.Amount, l.Currency)
		}
		if l.ID != "" {
			v.ids[l.ID] = true
		}
		v.pool = append(v.pool, e)
		v.profiles = append(v.profiles, v.profileOf(e))
		added++
	}
	if added > 0 {
		clear(v.memo) // the pool changed
		v.gen++
	}
	return added, found, true, nil
}

// Only reserve a request when the cache asks for a real fetch. Widening
// and independent outcome checks share this counter and the same limiter.
func (v *Revaluer) adviceQuery(ctx context.Context, req *trade.SearchRequest, wait func(time.Duration)) (*queryResult, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	r := v.r
	sent := false
	qr, _, err := r.cache.do(ctx, cacheKey("search", r.league, req), func(ctx context.Context) (*queryResult, bool, error) {
		v.mu.Lock()
		if v.searches >= MaxAdviceSearches {
			v.mu.Unlock()
			return nil, false, ErrAdviceBudget
		}
		v.searches++
		v.mu.Unlock()
		if err := v.waitForSearch(ctx, wait); err != nil {
			v.refund()
			return nil, false, err
		}
		q, complete, err := r.search(ctx, req)
		sent = q != nil || !errors.Is(err, trade.ErrNotSent)
		if !sent {
			v.refund()
		}
		return q, complete, err
	})
	return qr, err == nil || sent, err
}

// Widening a thin pool (spec 9.8): a pool with fewer than WidenBelow
// compared listings, or one that fits no slope, cannot say what a stat is
// worth (the slope falls to its prior or floor); Widen sends at most
// MaxWidenSearches of the ladder's next searches, over the Revaluer's life,
// to add listings to it.
const (
	WidenBelow       = 12
	MaxWidenSearches = 2
)

// Widen adds listings from the ladder's next searches to the pool when the
// pool is too thin to say what a stat is worth (spec 9.8). It returns the
// listings added and what it tried, one Tried-style line per search: "without
// +158 total maximum Mana: 37 listings, 9 added", "…: failed: …", or "…:
// not sent: rate limit, 14 s" (also "search budget spent", "out of time").
//
// It tries nothing when CanWiden's conditions do not hold, apart from the budget and the rate
// limit, which it reports as not sent. Otherwise it sends, in the ladder's order, the near
// search and then the near search without the one and the two stats that add least (the same
// FallbackSearches the trade source would send next), skipping those the check sent
// (Result.LadderSent, else its Tried lines) and those an earlier Widen tried; it stops as soon
// as the pool is no longer thin, and after MaxWidenSearches searches sent by this Revaluer's
// Widen calls (failed ones included). Each search goes as Search's does (the result cache, the
// limiter, MaxAdviceSearches, Options.ExcludeItems, by id once). A search that would wait over
// MaxLadderWait or past ctx's deadline less the request margin, or with the budget spent, is not
// sent: it is listed as not sent and Widen returns what it has. A failed search is listed and
// Widen goes on to the next; its error is returned only when, at the end, nothing was added. The
// error is otherwise nil. V0 does not move (only n and the fitted slope come from the widened
// pool), and the Result is not changed.
func (v *Revaluer) Widen(ctx context.Context, wait func(time.Duration)) (added int, tried []string, err error) {
	var failed error
	for {
		fs := v.reserveWiden()
		if fs == nil {
			break
		}
		what := ladderWhat(fs)
		if ctx.Err() != nil {
			v.unreserveWiden(what)
			tried = append(tried, what+": not sent: out of time")
			break
		}
		n, found, sent, serr := v.searchAdd(ctx, fs.Search, wait)
		if !sent {
			v.unreserveWiden(what)
			tried = append(tried, what+": not sent: "+notSentReason(serr))
			break
		}
		if serr != nil {
			tried = append(tried, what+": failed: "+errNote(serr))
			failed = serr
			continue
		}
		added += n
		tried = append(tried, fmt.Sprintf("%s: %s, %d added", what, listingCount(found), n))
	}
	if added == 0 && failed != nil {
		return 0, tried, failed
	}
	return added, tried, nil
}

// CanWiden reports whether Widen would send at least one search now: the
// plan has a ladder, the pool gives the checked item a V0, the pool is thin
// (no fitted slope, or fewer than WidenBelow listings), a ladder search is
// left that the check did not send and Widen did not try, the widening
// bound (MaxWidenSearches) is not used up, and that search is in the result
// cache or the advice budget has one left. It sends nothing and waits for
// nothing; it does not look at the rate limit or a deadline (Widen lists
// such a search as not sent).
func (v *Revaluer) CanWiden() bool {
	if v.r.plan == nil || v.r.plan.Ladder == nil || v.base.m.est.Value <= 0 || !v.thin() {
		return false
	}
	next := v.widenSearches(v.r.plan.Ladder)
	v.mu.Lock()
	left := v.widened < MaxWidenSearches
	budget := v.searches < MaxAdviceSearches
	v.mu.Unlock()
	if !left || len(next) == 0 {
		return false
	}
	return budget || v.r.cache.get(cacheKey("search", v.r.league, next[0].Search)) != nil
}

// reserveWiden is the next search Widen sends, counted against the
// widening bound and marked as tried (so a concurrent Widen takes the one
// after it); nil when Widen sends nothing more: no ladder, no V0, the pool
// not thin, no search left or the bound used up.
func (v *Revaluer) reserveWiden() *trade.FallbackSearch {
	if v.r.plan == nil || v.r.plan.Ladder == nil || v.base.m.est.Value <= 0 || !v.thin() {
		return nil
	}
	next := v.widenSearches(v.r.plan.Ladder)
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, fs := range next {
		what := ladderWhat(fs)
		if v.widened >= MaxWidenSearches {
			return nil
		}
		if slices.Contains(v.sent, what) { // tried meanwhile
			continue
		}
		v.widened++
		v.sent = append(v.sent, what)
		return fs
	}
	return nil
}

// unreserveWiden gives back the reservation of the search labelled what,
// which was not sent.
func (v *Revaluer) unreserveWiden(what string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.widened--
	if i := slices.Index(v.sent, what); i >= 0 {
		v.sent = slices.Delete(v.sent, i, i+1)
	}
}

// notSentReason says in plain words why searchAdd did not send a search:
// "search budget spent", "rate limit, N s" (a wait over MaxLadderWait, or
// the limiter holding the request back), or "out of time" (the wait would
// run into the context's deadline, or the context ended).
func notSentReason(err error) string {
	var rl *trade.RateLimitError
	switch {
	case errors.Is(err, ErrAdviceBudget):
		return "search budget spent"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "out of time"
	case errors.As(err, &rl) && (rl.Wait > MaxLadderWait || errors.Is(err, trade.ErrNotSent)):
		return fmt.Sprintf("rate limit, %d s", int(math.Ceil(rl.Wait.Seconds())))
	case errors.As(err, &rl):
		return "out of time" // a wait of at most MaxLadderWait refused: the deadline
	}
	return "out of time"
}

// thin reports whether the pool's model has no fitted slope or fewer than
// WidenBelow listings.
func (v *Revaluer) thin() bool {
	m := v.modelOf()
	return !m.est.Fitted || m.est.N < WidenBelow
}

// widenSearches are the ladder searches Widen may send, in order: near,
// then the searches one stat short (shortDrops, as the trade source's
// ladder climbs), without those already sent.
func (v *Revaluer) widenSearches(l *trade.Ladder) []*trade.FallbackSearch {
	all := []*trade.FallbackSearch{l.Near()}
	for _, drop := range shortDrops(l.Stats()) {
		all = append(all, l.NearWithout(drop))
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []*trade.FallbackSearch
	for _, fs := range all {
		if fs != nil && fs.Search != nil && !slices.Contains(v.sent, ladderWhat(fs)) {
			out = append(out, fs)
		}
	}
	return out
}

// triedLabel finds the label of a Tried line of a search whose listings
// the check has ("near: 10 listings, …"); a failed one has none.
var triedLabel = regexp.MustCompile(`^(.*): \d+ listings?\b`)

// ladderSent are the Tried labels of the ladder searches res's check sent:
// res.LadderSent, else (a Result from before it existed) the labels of its
// trade source's Tried lines, the failed ones left out.
func ladderSent(res *Result) []string {
	if res.LadderSent != nil {
		return slices.Clone(res.LadderSent)
	}
	var out []string
	for _, s := range res.Sources {
		if s.Source != SourceTrade {
			continue
		}
		for _, line := range s.Tried {
			if m := triedLabel.FindStringSubmatch(line); m != nil {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// waitForSearch waits for the search rate limit like the ladder does: a wait
// over MaxLadderWait, or past ctx's deadline, is not made (a
// *trade.RateLimitError); a shorter one is announced through wait first.
func (v *Revaluer) waitForSearch(ctx context.Context, wait func(time.Duration)) error {
	l := v.r.client.Limiter
	if l == nil {
		return nil
	}
	w := l.Wait(trade.PolicySearch)
	if w <= 0 {
		return nil
	}
	if d, has := ctx.Deadline(); w > MaxLadderWait || has && w > d.Sub(l.Now())-ladderRequestMargin {
		return &trade.RateLimitError{Policy: trade.PolicySearch, Wait: w}
	}
	if wait != nil {
		wait(w)
	}
	return l.Sleep(ctx, w)
}

// refund gives back a reserved search that was not sent.
func (v *Revaluer) refund() {
	v.mu.Lock()
	v.searches--
	v.mu.Unlock()
}

// Cost is one unit of the currency name in divine (CurrencyCost), memoised.
func (v *Revaluer) Cost(ctx context.Context, name string) (divine float64, ok bool) {
	if val, ok := v.rates.orbCost(name); ok && !v.r.opts.DisableNinja {
		return val, true
	}
	v.mu.Lock()
	if c, hit := v.costs[name]; hit {
		v.mu.Unlock()
		return c.divine, c.ok
	}
	v.mu.Unlock()
	divine, ok = v.r.currencyCost(ctx, name)
	if ctx.Err() == nil { // a cancelled lookup is not an answer
		v.mu.Lock()
		v.costs[name] = cost{divine, ok}
		v.mu.Unlock()
	}
	return divine, ok
}

// Replaceable lists the headers of it whose modifier a Forgemark may replace
// (craft advisor spec 5): plain explicit modifiers adding at most
// ReplaceableUnits value units to it (its value profile with and without
// the header's lines), not an armour's local defence, not a weapon's local
// damage or attack speed, and not feeding a pseudo total its price searches
// filter on (the exact search and the ladder's near search).
func (v *Revaluer) Replaceable(it *parser.Item) []int {
	if it == nil {
		return nil
	}
	r := v.r
	class := it.Class
	s := mineSummaryWith(it, r.matcher, r.rules)
	armour, weapon := itemKind(s, class)
	full := profileOf(s, class).units()
	fed := pseudoFilters(trade.BuildQueryWith(it, r.matcher, r.game, r.rules))
	var headers []int
	for _, m := range it.Mods {
		if m.Header > 0 && !slices.Contains(headers, m.Header) {
			headers = append(headers, m.Header)
		}
	}
	var out []int
	for _, h := range headers {
		ok := true
		var rest []parser.Mod
		for _, m := range it.Mods {
			if m.Header != h {
				rest = append(rest, m)
				continue
			}
			switch {
			case m.Type != parser.ModExplicit || trade.IsPlaceholder(m.Text),
				isLocalLine(m.Text, armour, weapon),
				feedsPseudo(fed, m.Text, armour):
				ok = false
			}
		}
		if !ok {
			continue
		}
		without := *it
		without.Mods = rest
		if full-profileOf(mineSummaryWith(&without, r.matcher, r.rules), class).units() <= ReplaceableUnits+unitEpsilon {
			out = append(out, h)
		}
	}
	return out
}

// pseudoFilters is the set of pseudo stat ids p's exact search and its
// ladder's near search filter on.
func pseudoFilters(p *trade.Plan) map[string]bool {
	out := map[string]bool{}
	if p == nil {
		return out
	}
	add := func(q *trade.SearchRequest) {
		if q == nil {
			return
		}
		for _, g := range q.Query.Stats {
			for _, f := range g.Filters {
				if strings.HasPrefix(f.ID, "pseudo.") {
					out[f.ID] = true
				}
			}
		}
	}
	add(p.Search)
	if p.Ladder != nil {
		if near := p.Ladder.Near(); near != nil {
			add(near.Search)
		}
	}
	return out
}

// feedsPseudo reports whether the mod text adds to one of the pseudo totals
// in fed.
func feedsPseudo(fed map[string]bool, text string, armour bool) bool {
	for _, part := range stats.PseudoContributions(text, armour) {
		if fed[part.ID] {
			return true
		}
	}
	return false
}

// orbCost ties unit currencies to the rate used for the rest of the
// check. A newer quote for the same orb can otherwise disagree with it.
func (r Rates) orbCost(name string) (float64, bool) {
	var unit Unit
	switch name {
	case "Exalted Orb":
		unit = UnitExalted
	case "Chaos Orb":
		unit = UnitChaos
	default:
		return 0, false
	}
	d, ok := r.ToDivine(Amount{Value: 1, Unit: unit})
	return d, ok && d > 0
}

// CheckedCost uses the same units in the craft advisor and the planner.
func CheckedCost(ctx context.Context, deps Deps, opts Options, res *Result, name string) (float64, bool) {
	if res != nil && !opts.DisableNinja {
		if d, ok := res.Rates.orbCost(name); ok {
			return d, true
		}
	}
	return CurrencyCost(ctx, deps, opts, name)
}

// CurrencyCost is one unit of the currency named name (the game's name) in
// divine (craft advisor spec 8): "Divine Orb" is 1; otherwise poe.ninja's
// quote for its exchange id. Any failure, an unknown name or DisableNinja:
// 0, false.
func CurrencyCost(ctx context.Context, deps Deps, opts Options, name string) (divine float64, ok bool) {
	if name == "Divine Orb" {
		return 1, true
	}
	if opts.DisableNinja || opts.League == "" {
		return 0, false
	}
	deps = withDefaults(deps)
	r := &runner{opts: opts, league: opts.League, game: lookupOf(deps)}
	r.connect(deps)
	return r.currencyCost(ctx, name)
}

// currencyCost is CurrencyCost with r's poe.ninja client and game lookup.
func (r *runner) currencyCost(ctx context.Context, name string) (float64, bool) {
	if name == "Divine Orb" {
		return 1, true
	}
	if r.opts.DisableNinja || r.game == nil {
		return 0, false
	}
	id, ok := r.game.ExchangeID(name)
	if !ok || id == "" {
		return 0, false
	}
	q, err := r.ninja.Currency(ctx, r.league, id, name, "", r.game.ExchangeCategory(id))
	if err != nil || q == nil || q.Divine <= 0 {
		return 0, false
	}
	return q.Divine, true
}
