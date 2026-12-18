package price

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/gamedata"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// Unit is a currency unit used for display: "divine", "exalted" or "chaos".
type Unit string

const (
	UnitDivine  Unit = "divine"
	UnitExalted Unit = "exalted"
	UnitChaos   Unit = "chaos"
)

// Amount is a price in one unit.
type Amount struct {
	Value float64
	Unit  Unit
}

// IsZero reports whether the amount is unset.
func (a Amount) IsZero() bool { return a.Value == 0 || a.Unit == "" }

// String formats an amount for display, e.g. "1.5 divine", "42 exalted".
func (a Amount) String() string {
	if a.IsZero() {
		return "—"
	}
	v := a.Value
	switch {
	case v >= 100:
		return fmt.Sprintf("%.0f %s", v, a.Unit)
	case v >= 10:
		return fmt.Sprintf("%.1f %s", v, a.Unit)
	case v >= 0.1:
		return fmt.Sprintf("%.2f %s", v, a.Unit)
	default:
		return smallNumber(v) + " " + string(a.Unit)
	}
}

// smallNumber formats v (< 0.1) with 3 significant digits in plain decimal
// notation, never with an exponent: "0.0147", "0.00005". Values below
// 0.000001 print as "< 0.000001".
func smallNumber(v float64) string {
	switch {
	case v < 0:
		return "-" + smallNumber(-v)
	case v < 1e-6:
		return "< 0.000001"
	}
	decimals := 2 - int(math.Floor(math.Log10(v)))
	s := strings.TrimRight(strconv.FormatFloat(v, 'f', decimals, 64), "0")
	return strings.TrimSuffix(s, ".")
}

// Rates are the exchange rates used for conversion (both relative to one divine).
type Rates struct {
	ExaltedPerDivine float64
	ChaosPerDivine   float64
	Source           string // "poe.ninja", "poe2scout", "exchange", or "" if unknown
}

// ToDivine converts a to divines; ok is false when its unit has no rate.
func (r Rates) ToDivine(a Amount) (float64, bool) {
	switch a.Unit {
	case UnitDivine:
		return a.Value, true
	case UnitExalted:
		if r.ExaltedPerDivine > 0 {
			return a.Value / r.ExaltedPerDivine, true
		}
	case UnitChaos:
		if r.ChaosPerDivine > 0 {
			return a.Value / r.ChaosPerDivine, true
		}
	}
	return 0, false
}

// FromDivine converts d divines to unit u; ok is false when u has no rate.
func (r Rates) FromDivine(d float64, u Unit) (Amount, bool) {
	switch u {
	case UnitDivine:
		return Amount{Value: d, Unit: u}, true
	case UnitExalted:
		if r.ExaltedPerDivine > 0 {
			return Amount{Value: d * r.ExaltedPerDivine, Unit: u}, true
		}
	case UnitChaos:
		if r.ChaosPerDivine > 0 {
			return Amount{Value: d * r.ChaosPerDivine, Unit: u}, true
		}
	}
	return Amount{}, false
}

// Convert converts a to unit u. It returns a unchanged and false when a is
// zero or either unit has no rate.
func (r Rates) Convert(a Amount, u Unit) (Amount, bool) {
	if a.IsZero() {
		return a, false
	}
	if a.Unit == u {
		return a, true
	}
	d, ok := r.ToDivine(a)
	if !ok {
		return a, false
	}
	out, ok := r.FromDivine(d, u)
	if !ok {
		return a, false
	}
	return out, true
}

// Confidence of an estimate.
type Confidence string

const (
	ConfidenceHigh   Confidence = "high"   // >= 8 listings after outlier removal
	ConfidenceMedium Confidence = "medium" // 3-7
	ConfidenceLow    Confidence = "low"    // < 3
	ConfidenceNone   Confidence = ""       // no data
)

// Source names.
const (
	SourceTrade    = "trade"     // trade2 search + fetch
	SourceExchange = "exchange"  // trade2 bulk exchange
	SourceNinja    = "poe.ninja" // poe.ninja economy API
	SourceScout    = "poe2scout" // poe2scout API
)

// SourceResult is the answer of one price source.
type SourceResult struct {
	Source     string     // one of the Source* constants
	Estimate   Amount     // best estimate in the source's display unit
	Low        Amount     // cheapest non-outlier listing (or source's low)
	High       Amount     // highest considered listing (or source's high)
	Listings   int        // listings backing the estimate (after outlier removal)
	Total      int        // total matches reported by the source, if known
	Confidence Confidence //
	URL        string     // where the user can see this data (trade2 search URL, poe.ninja page, ...)
	Note       string     // short human note, e.g. "3 bait listings ignored", "rate limited, retry in 40s"
	Err        error      // non-nil if the source failed; other fields may be empty. Err nil with a zero Estimate = the source has no price for this item (Note says why)
	Elapsed    time.Duration
	// Entries are the listings (trade) or offers (bulk exchange) the source
	// fetched, cheapest first by Divine (entries with Divine == 0 last), each
	// with how the estimate used it. nil for poe.ninja and poe2scout.
	Entries []Listing
	// Tried lists the trade searches that ran, in order, one line each:
	// "<what>: <n> listings[ (<k> excluded)][, ~<estimate>][ (used)]"
	// (spec 2026-12-15-hard-stat-fallback-design.md §4). nil for other sources.
	Tried []string
	// Pending marks an interim update of the trade source while its fallback
	// ladder still searches: Note says what was tried (or "refining…" with
	// the estimate found so far). The final update has Pending false.
	Pending bool
}

// ListingStatus says how a source's estimate used a listing.
type ListingStatus string

const (
	ListingOwn       ListingStatus = "own"       // the checked item itself, shown separately
	ListingUsed      ListingStatus = "used"      // in the estimate window: the median is taken over these
	ListingAbove     ListingStatus = "above"     // kept, but not in the estimate window: more expensive, or found by another search than the one the asking-price estimate uses
	ListingBait      ListingStatus = "bait"      // dropped: below 1/3 of the median of the cheapest 20
	ListingDuplicate ListingStatus = "duplicate" // dropped: the same seller has a cheaper listing
	ListingUnpriced  ListingStatus = "unpriced"  // dropped: listed in a currency with no known rate
	// ListingIncomparable: dropped — lacks (or under-rolls) a key mod your item has
	// (Compare(...).Incomparable); see the mod-value spec.
	ListingIncomparable ListingStatus = "incomparable"
	// ListingNotCompared: pooled without item details (a result cached
	// before they were kept), so in no estimate of the pool (estimator spec
	// 8.4).
	ListingNotCompared ListingStatus = "not compared"
)

// Listing is one trade listing or bulk-exchange offer behind a source's
// estimate, for the overlay's listings view. Prices are per unit.
type Listing struct {
	ID           string    // trade item id (from the fetch); "" for bulk-exchange offers and old cache entries
	Amount       float64   // price per unit, as listed
	Currency     string    // trade currency id as listed: "exalted", "divine", "chaos", "alch", ...
	CurrencyName string    // display name of Currency, e.g. "Orb of Alchemy"; "" if unknown
	Divine       float64   // Amount in divines; 0 when Currency has no known rate
	Seller       string    // the seller's key (trade.SellerKey), never the account name; "" if unknown
	Observed     time.Time // time a cached search saw this offer
	Indexed      time.Time // when the listing was last indexed; zero if unknown
	Stack        int       // trade: stack size of the listed item; 0 or 1 = a single item
	Stock        int       // bulk exchange: units the seller has; 0 if unknown
	Status       ListingStatus
	Inferred     bool // ListingOwn with no copied price note, matched by rare rolls and properties
	// Item is the listed item, for the overlay's hover details and the
	// comparison with the user's item; nil for bulk-exchange offers and for
	// results cached before item details were kept.
	Item *ItemSummary

	// Set by the estimator on the listings of Result.Compared (estimator
	// spec section 8, overlay spec section 9); zero values elsewhere.
	Standing Standing    // how the listed item compares with the user's; "" = not compared
	Gap      string      // its largest difference from the user's item in a few words: "no resistances", "+23 life", "same stats"
	Sets     bool        // the listing the headline leans on most (the price to beat)
	Stuck    bool        // comparable, listed for long and well below the headline
	Cmp      *Comparison // the comparison with the user's item; nil = not compared

	fresh  bool   // a recent undercut excluded from the estimate
	search string // the Tried label of the trade search that found it first ("exact", "near", …); "" if unknown
}

// UnreliableAsk flags exclusions from the original price check. A
// different target may change an item's match, but cannot undo these flags.
func (l Listing) UnreliableAsk() bool {
	return l.fresh || l.Stuck || l.Status == ListingOwn || l.Status == ListingBait || l.Status == ListingUnpriced || l.Status == ListingDuplicate
}

// Standing is how a listed item compares with the user's item.
type Standing string

const (
	StandingNone   Standing = ""       // not compared
	StandingBetter Standing = "better" // at least as good as the user's item, and clearly more
	StandingSame   Standing = "same"   // as good as the user's item
	StandingClose  Standing = "close"  // slightly worse
	StandingWorse  Standing = "worse"  // clearly worse
)

// Basis says what a result's headline number means.
type Basis string

const (
	BasisNone    Basis = ""        // no price, or a result that predates the field
	BasisSimilar Basis = "similar" // listings like the user's item, adjusted for what each has more or less
	BasisBelow   Basis = "below"   // every listing found is better than the user's item: worth less than they ask
	BasisAbove   Basis = "above"   // no listing found is as good as the user's item: worth more than they ask
	BasisAsks    Basis = "asks"    // cheapest asking prices of matching listings, not compared item by item
	BasisMarket  Basis = "market"  // a market price from an aggregator or the bulk exchange
)

// ItemSummary is an item as the overlay shows and compares it: the user's own
// item (Result.Mine) or the item behind a trade listing (Listing.Item).
type ItemSummary struct {
	Class   string
	Printed []ItemProp // unscaled property values including DPS

	craftCopy                            *parser.Item
	Fixed, Uncertain                     bool
	Mirrored, Sanctified, TwiceCorrupted bool
	SocketContentsKnown                  bool
	OccupiedSockets                      int
	Name                                 string // rare/unique name; "" for normal and magic items
	BaseType                             string // e.g. "Archon Crown" (magic items: the base, not the magic name)
	Rarity                               string // "Normal", "Magic", "Rare", "Unique", ...
	ItemLevel                            int
	Quality                              int
	Corrupted                            bool
	// Sockets is the item's socket count (a listing's "sockets" entries, the user's "Sockets:"
	// line). A socket above the class maximum (trade.ExtraSockets) is worth SocketUnits. A gem
	// listing's are its gem sockets, and so are the user's gem's (parser.Item.GemSockets).
	Sockets int
	// Uses is a tablet's uses remaining (its implicit's "N uses remaining"; 0 for any other
	// item).
	Uses                   int
	GemLevel, WaystoneTier int
	// Props are numeric item properties under the in-game label without markup: "Armour",
	// "Evasion Rating", "Energy Shield", "Spirit", "Block chance", "Attacks per Second",
	// "Critical Hit Chance", "Physical Damage" (average of the range), "Elemental Damage" (sum
	// of range averages), "Fire / Cold / Lightning / Chaos Damage" (one element: its average),
	// and the derived PropPhysicalDPS / PropElementalDPS / PropTotalDPS when the item has
	// "Attacks per Second". Armour, Evasion Rating and Energy Shield (rounded) and Physical
	// Damage are as at 20 % quality (spec 7.1), as the trade site compares them; a corrupted
	// item's at its own quality. Both sides use the same labels.
	Props []ItemProp
	Mods  []ItemMod
	// Open prefixes/suffixes when SlotsKnown (modvalue.MaxAffixes minus the
	// explicit-group mods on each side).
	OpenPrefixes, OpenSuffixes int
	SlotsKnown                 bool
	// OpenSlotValue is the configured worth of an open slot (the user's item
	// only; 0 = modvalue.DefaultOpenSlotValue); Compare uses it.
	OpenSlotValue float64
	weights       map[string]float64 // value multipliers for the checked item only
}

// Derived weapon properties (computed the same way for both items).
const (
	PropPhysicalDPS  = "Physical DPS"
	PropElementalDPS = "Elemental DPS"
	PropTotalDPS     = "Total DPS"
)

// ItemProp is one numeric property of an item.
type ItemProp struct {
	Name  string
	Value float64
}

// ItemMod is one modifier line of an item.
type ItemMod struct {
	Text   string // as shown in game, markup removed, e.g. "+69 to Accuracy Rating"
	Domain string // "implicit", "explicit", "fractured", "desecrated", "crafted", "rune", "enchant", "skill"
	// StatID is the trade stat id exactly as the trade site lists it, e.g.
	// "explicit.stat_3299347043" (option stats keep their "|N"); "" if unknown.
	StatID string
	// Value is the comparable number, with the stats matcher's semantics: the
	// average of a "# to #" pair, negated when the line says "reduced" where
	// the stat says "increased". 0 when the line has no number.
	Value float64
	Tier  string // "P5", "S3", ... when known; "" otherwise
	// Role is the mod's pricing role (modvalue: normal, key, valuable, minor, trash),
	// set by the summaries from the rules.
	Role modvalue.Role
	// Affix is "P" (prefix), "S" (suffix) or "" when unknown.
	Affix string
	// InProps: the line's effect is already in a compared property (spec
	// 9.7): a local defence line of an armour piece, or a local damage or
	// attack-speed line of a weapon priced by its DPS (itemKind). Set by the
	// summaries; a merged line has it when every part does.
	InProps bool `json:"in_props,omitempty"`
}

// DiffKind says how the listed item compares with the user's on one line.
type DiffKind string

const (
	DiffSame    DiffKind = "same"    // both have it with the same value
	DiffBetter  DiffKind = "better"  // the listed item's value is higher
	DiffWorse   DiffKind = "worse"   // the listed item's value is lower
	DiffMissing DiffKind = "missing" // only the user's item has it
	DiffExtra   DiffKind = "extra"   // only the listed item has it
)

// PropDiff compares one property; Mine or Theirs is 0 when that side lacks it
// (Kind is then DiffExtra or DiffMissing).
type PropDiff struct {
	Name         string // "Item Level", "Quality", or an ItemProp name
	Mine, Theirs float64
	Kind         DiffKind
}

// ModDiff pairs one of the user's mods with the listed item's mod on the same
// stat. Mine is nil for DiffExtra, Theirs is nil for DiffMissing. A side's
// lines of one stat are merged into one before pairing (values summed, e.g.
// explicit + desecrated rarity), so Mine / Theirs may be a merged line that is
// not in the summary.
type ModDiff struct {
	Mine, Theirs *ItemMod
	Kind         DiffKind
	Delta        float64 // Theirs.Value - Mine.Value when both are present
}

// InProps reports whether the row's effect is already in a compared
// property (ItemMod.InProps): the user's line's flag, or for an extra row
// the listed line's. Such rows are not counted (Comparison.Better …).
func (d ModDiff) InProps() bool {
	if d.Mine != nil {
		return d.Mine.InProps
	}
	return d.Theirs != nil && d.Theirs.InProps
}

// Comparison is the listed item against the user's item.
type Comparison struct {
	Props                         []PropDiff // Item Level, Quality, then properties either item has
	Mods                          []ModDiff  // the user's mods in order (each with its partner), then the listed item's extras
	Better, Worse, Missing, Extra int        // counts over Mods
	// Match is the share of the user's value units the listed item covers,
	// 0..1: Σ u × min(1, theirs / yours) / Σ u over the user's stat keys
	// (estimator spec section 8.3); 1 when the user's item has no units.
	Match float64
	// Score is theirs vs yours in value units (positive = theirs better):
	// Surplus − Deficit.
	Score float64
	// Deficit is the value units the listed item lacks against the user's
	// (stats it lacks or rolls lower, fewer open slots); Surplus the units it
	// has beyond them (higher rolls, stats only it has, more open slots).
	// Estimator spec section 8.3.
	Deficit, Surplus float64
	// ListingOnly is the units of the keys only the listed item has (the
	// +u′ rule of spec 8.3) before SurplusWeight: Surplus holds them times
	// SurplusWeight. Units is the listed item's value units in all.
	ListingOnly, Units float64
	// DPSTerm is the share of Surplus − Deficit of a non-unique weapon's DPS key, DPSUnits ×
	// ln(theirs / yours) (−DPSUnits when the listed item has no DPS: NoDPS); FixedDPS says the
	// comparison has that key, whose units the estimator and Revaluer.Value price at DPSSlope
	// (spec 8.5, 9.6).
	DPSTerm         float64
	FixedDPS, NoDPS bool
	// UsesTerm is log10(u / u′) for a tablet with u′ uses against the user's u (0 unless both
	// are known): the listing is compared at ask × u/u′, a fixed term applied before anything
	// else, outside the units, D and P.
	UsesTerm float64
	// Incomparable: you have a key mod that theirs lacks or rolls below
	// modvalue.KeyFactor × yours. Reason is your key mod's text.
	Incomparable bool
	Reason       string
	// Trash counts theirs' trash mods (excluded from the other counts).
	Trash int
	// Note is QualityNote when an uncorrupted item of the two is below 20 % quality and either
	// has a property compared at 20 % quality, else ""; always "" when the user's item is
	// corrupted (a corrupted item is compared as it is).
	Note string
}

// QualityNote says that defences and physical damage are compared as at
// 20 % quality (spec 7.1).
const QualityNote = "defences and physical DPS compared at 20% quality"

// Update is pushed on the channel given to Run, once per source as it
// finishes; the trade source may first push interim updates
// (SourceResult.Pending) while its fallback ladder searches.
type Update struct {
	Source SourceResult
	// The trade source's pool estimate (estimator spec 8.6) on its updates:
	// what the number means, the listings like the user's item and why the
	// confidence is what it is; zero values without one.
	Basis            Basis
	Like             int
	ConfidenceReason string
	// Why this update's price is a bound, as on Result; zero values when it
	// is the item's own price.
	BoundKind   BoundKind
	BoundReason string
}

// BoundKind says why a headline is a bound and not the item's own price.
type BoundKind string

const (
	BoundNone BoundKind = "" // the headline is the item's own price
	// BoundBetter: a clearly better listing is on sale at the headline, so
	// the item is worth less: a ceiling (Basis below).
	BoundBetter BoundKind = "better"
	// BoundSearch: the listings priced from are not the item itself: ones
	// with fewer sockets (a floor, Basis above) or higher-level gems (a
	// ceiling, Basis below).
	BoundSearch BoundKind = "search"
	// BoundAggregator: an aggregator's price for the item without its extra
	// socket: a floor (Basis above).
	BoundAggregator BoundKind = "aggregator"
)

// Result is the final, combined answer.
type Result struct {
	StaleRates    bool            `json:",omitempty"` // Price conversion used an expired exchange quote
	Revision      *MarketRevision `json:",omitempty"`
	observedAsk   TrendPoint
	searchHistory string
	filterChoices []FilterChoice // retained so the craft advisor compares the same market
	Filters       []FilterRow    `json:"-"` // controls for a new check of this item
	FilterError   string         `json:"-"` // requested options could not be applied
	History       *PriceHistory  // previous estimates for this item and league
	Suggestions   *ListingPrices // suggested asking prices when supported
	Item          *parser.Item
	Headline      Amount     // the single number to show big
	Low, High     Amount     // range for the headline
	Confidence    Confidence //
	Listings      int        // listings backing the headline after outlier removal (0 if the source has no count)
	// HeadlineSource is the Source* constant the headline came from ("" when
	// nothing priced the item). The overlay shows "via <source>" instead of a
	// listing count when Listings is 0.
	HeadlineSource string
	Sources        []SourceResult
	Rates          Rates
	TradeURL       string // trade2 website URL for this item's search (for "Open on trade site")
	// OwnListing is excluded before comparison. Inferred marks a rare
	// matched by its rolls and properties without a price note.
	OwnListing *Listing
	// Mine is the user's item as compared with listings (Listing.Item).
	// It is nil for items that are not searched by stats, such as gems.
	Mine     *ItemSummary
	Warnings []string // e.g. "3 mods could not be matched", "league auto-detected: X"

	// The fields below are the overlay's content model (overlay spec section
	// 9). A result that leaves them empty is shown from the fields above.
	Basis            Basis     // what Headline means
	ConfidenceReason string    // why Confidence is what it is: short, lower case, no full stop ("few listings as good as yours")
	Compared         []Listing // every listing compared with the user's item, pooled over all searches, cheapest first
	Like             int       // listings in Compared that are close to the user's item on both sides (estimator spec 8.6)
	Cautions         []string  // facts that can make the price wrong, as full sentences, most important first
	// BetterBound reports whether a clearly better listing caps the headline.
	BetterBound bool
	// BoundKind and BoundReason: why Headline is a bound and not the item's
	// own price. BoundReason is that one sentence, complete and ending with
	// a full stop (`A clearly better item is listed at 3 divine.`, `None is
	// listed with 3 sockets: priced from ones with fewer.`); it is never
	// repeated in Cautions. Both are zero when the headline is the item's
	// own price. --json writes them as "boundKind" and "boundReason".
	BoundKind   BoundKind
	BoundReason string
	Diagnostics []string // for the Details panel only: league detection, unmatched mods, what was skipped
	League      string   // the league the prices are for
	// Drivers are what the price is made of: the keys of the user's value
	// profile, heaviest first, then the open slots (when the item has any).
	// Filled whenever the trade source compared listings.
	Drivers []Driver
	// Untradeable: the item cannot be traded (a quest item), so no source
	// ran and nothing was sent; Diagnostics says why.
	Untradeable bool
	// LadderSent are the Tried labels of the fallback ladder's searches
	// (spec 3) whose listings the check has, in the order they ran ("near",
	// "without +158 total maximum Mana"): empty, not nil, when the trade
	// source ran and sent none. nil when unknown (a Result made before it
	// existed): the trade source's Tried lines say the same.
	// Revaluer.Widen sends only searches not in it (spec 9.8).
	LadderSent []string
	// EstimatedAt is the time the check estimated the price from its pool at (the trade source's
	// clock); zero when it did not. The Revaluer's V0 is the pool's estimate at this time (spec
	// 9.6).
	EstimatedAt time.Time
}

// Driver is one thing buyers pay for on the user's item (estimator spec 8.2).
type Driver struct {
	Label  string  // as the comparison tooltip writes it: "Total Elemental Resistance", "Open slots"
	Amount string  // "83%", "146", "1 prefix, 1 suffix"
	Units  float64 // its worth in value units
	Role   string  // "key", "valuable", "normal", "minor"; "" for the open slots
}

// Options configures Run.
type Options struct {
	FreshOffers    bool           // User requested a new check before purchase
	Filters        []FilterChoice // stat preferences for this check only
	RecordHistory  bool
	RecordSearches bool
	HistoryDays    int
	League         string        // trade league id
	PreferUnit     Unit          // "" = auto (exalted below 1 divine, divine above)
	Timeout        time.Duration // overall budget; 0 = 25s
	DisableNinja   bool
	DisableScout   bool
	// ExcludeItems are trade item ids whose listings are ignored, as if
	// they were not listed: dropped right after the fetch, before
	// de-duplication, estimates, comparison and counts (an evaluation aid:
	// price an item that is itself listed).
	ExcludeItems []string
}

// Deps are the collaborators Run needs. Any nil field means "construct a default".
type Deps struct {
	Stats     stats.Matcher  // mod -> stat id matcher (datamining)
	Game      *gamedata.Data // leagues, exchange ids, categories (datamining)
	HTTP      *http.Client   // shared client; nil = default with sane timeouts
	CacheDir  string         // e.g. ~/.cache/pricerth
	UserAgent string         // full User-Agent header value
	POESESSID string         // optional; empty = anonymous
	// Mods classifies mods (key / trash / normal) for searching and comparing;
	// nil = modvalue.Default().
	Mods *modvalue.Rules

	// GameLookup, if set, is used instead of Game for exchange ids and item
	// categories (tests use it to run without game data). Game is still used
	// for league auto-detection.
	GameLookup GameLookup

	// Clock is the trade rate limiter's time source, also used for the
	// fallback ladder's waits; nil = real time (tests use a fake one).
	Clock trade.Clock
}

// GameLookup is the game data pricing needs; *gamedata.Data implements it.
type GameLookup interface {
	ExchangeID(name string) (string, bool)
	Category(itemClass string) string
	// ExchangeCategory is the /data/static category of an exchange id
	// (e.g. "Ritual"); "" if unknown. It picks the poe.ninja overview.
	ExchangeCategory(id string) string
	// CurrencyName is the display name of an exchange id (e.g. "alch" →
	// "Orb of Alchemy"); "" if unknown. Used in "mostly listed at" notes.
	CurrencyName(id string) string
}

// Run prices the item using every applicable source. It sends one Update per
// source on updates as each finishes (it never closes the channel; the caller
// owns it; updates may be nil) and returns the combined Result. It must respect
// ctx cancellation.
//
// Sources: currency → bulk exchange + poe.ninja (poe2scout if poe.ninja has
// no price); uniques → trade search + poe.ninja (poe2scout fallback);
// everything else → trade search. See run.go.
func Run(ctx context.Context, item *parser.Item, opts Options, deps Deps, updates chan<- Update) *Result {
	return run(ctx, item, opts, deps, updates)
}
