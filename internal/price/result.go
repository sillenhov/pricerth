package price

// CONTRACT FILE — shared by the backend and UX workers.
// Owner: backend. Fields and functions may be ADDED. Do not rename or remove
// anything here without telling the controller: the overlay depends on it.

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
}

// ListingStatus says how a source's estimate used a listing.
type ListingStatus string

const (
	ListingUsed      ListingStatus = "used"      // in the estimate window: the median is taken over these
	ListingAbove     ListingStatus = "above"     // kept, but more expensive than the estimate window
	ListingBait      ListingStatus = "bait"      // dropped: below 1/3 of the median of the cheapest 20
	ListingDuplicate ListingStatus = "duplicate" // dropped: the same seller has a cheaper listing
	ListingUnpriced  ListingStatus = "unpriced"  // dropped: listed in a currency with no known rate
	// ListingIncomparable: dropped — lacks (or under-rolls) a key mod your item has
	// (Compare(...).Incomparable); see the mod-value spec.
	ListingIncomparable ListingStatus = "incomparable"
)

// Listing is one trade listing or bulk-exchange offer behind a source's
// estimate, for the overlay's listings view. Prices are per unit.
type Listing struct {
	Amount       float64   // price per unit, as listed
	Currency     string    // trade currency id as listed: "exalted", "divine", "chaos", "alch", ...
	CurrencyName string    // display name of Currency, e.g. "Orb of Alchemy"; "" if unknown
	Divine       float64   // Amount in divines; 0 when Currency has no known rate
	Seller       string    // account name; "" if unknown
	Indexed      time.Time // when the listing was last indexed; zero if unknown
	Stack        int       // trade: stack size of the listed item; 0 or 1 = a single item
	Stock        int       // bulk exchange: units the seller has; 0 if unknown
	Status       ListingStatus
	// Item is the listed item, for the overlay's hover details and the
	// comparison with the user's item; nil for bulk-exchange offers and for
	// results cached before item details were kept.
	Item *ItemSummary
}

// ItemSummary is an item as the overlay shows and compares it: the user's own
// item (Result.Mine) or the item behind a trade listing (Listing.Item).
type ItemSummary struct {
	Name      string // rare/unique name; "" for normal and magic items
	BaseType  string // e.g. "Archon Crown" (magic items: the base, not the magic name)
	Rarity    string // "Normal", "Magic", "Rare", "Unique", ...
	ItemLevel int
	Quality   int
	Corrupted bool
	// Props are numeric item properties under the in-game label without
	// markup: "Armour", "Evasion Rating", "Energy Shield", "Spirit", "Block
	// chance", "Attacks per Second", "Critical Hit Chance", "Physical Damage"
	// (average of the range), "Elemental Damage" (sum of range averages), and
	// the derived PropPhysicalDPS / PropElementalDPS / PropTotalDPS when the
	// item has "Attacks per Second". Both sides use the same labels.
	Props []ItemProp
	Mods  []ItemMod
	// Open prefixes/suffixes when SlotsKnown (modvalue.MaxAffixes minus the
	// explicit-group mods on each side).
	OpenPrefixes, OpenSuffixes int
	SlotsKnown                 bool
	// OpenSlotValue is the configured worth of an open slot (the user's item
	// only; 0 = modvalue.DefaultOpenSlotValue); Compare uses it.
	OpenSlotValue float64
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
	// Role is the mod's pricing role (modvalue: normal, key, trash), set by the
	// summaries from the rules.
	Role modvalue.Role
	// Affix is "P" (prefix), "S" (suffix) or "" when unknown.
	Affix string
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
// stat. Mine is nil for DiffExtra, Theirs is nil for DiffMissing.
type ModDiff struct {
	Mine, Theirs *ItemMod
	Kind         DiffKind
	Delta        float64 // Theirs.Value - Mine.Value when both are present
}

// Comparison is the listed item against the user's item.
type Comparison struct {
	Props                         []PropDiff // Item Level, Quality, then properties either item has
	Mods                          []ModDiff  // the user's mods in order (each with its partner), then the listed item's extras
	Better, Worse, Missing, Extra int        // counts over Mods
	// Match is how closely the listed item's mods match the user's, 0..1:
	// the mean over every ModDiff of its closeness (a pair: min/max of the
	// two absolute Values, 1 when both are 0, 0 when their signs differ;
	// missing and extra: 0). 1 when neither item has mods.
	Match float64
	// Score is theirs vs yours in weighted mod units (positive = theirs better),
	// including the open-slot term; see the mod-value spec.
	Score float64
	// Incomparable: you have a key mod that theirs lacks or rolls below
	// modvalue.KeyFactor × yours. Reason is your key mod's text.
	Incomparable bool
	Reason       string
	// Trash counts theirs' trash mods (excluded from the other counts).
	Trash int
}

// Update is pushed on the channel given to Run, once per source as it finishes.
type Update struct {
	Source SourceResult
}

// Result is the final, combined answer.
type Result struct {
	Item       *parser.Item
	Headline   Amount     // the single number to show big
	Low, High  Amount     // range for the headline
	Confidence Confidence //
	Listings   int        // listings backing the headline after outlier removal (0 if the source has no count)
	// HeadlineSource is the Source* constant the headline came from ("" when
	// nothing priced the item). The overlay shows "via <source>" instead of a
	// listing count when Listings is 0.
	HeadlineSource string
	Sources        []SourceResult
	Rates          Rates
	TradeURL       string // trade2 website URL for this item's search (for "Open on trade site")
	// Mine is the user's item as compared with listings (Listing.Item); nil
	// when the item could not be summarised.
	Mine     *ItemSummary
	Warnings []string // e.g. "3 mods could not be matched", "league auto-detected: X"
}

// Options configures Run.
type Options struct {
	League       string        // trade league id
	PreferUnit   Unit          // "" = auto (exalted below 1 divine, divine above)
	Timeout      time.Duration // overall budget; 0 = 15s
	DisableNinja bool
	DisableScout bool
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
