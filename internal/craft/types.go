// Package craft compares single steps and conditional two-step plans for rare equipment.
// It also shows costs and roll chances for normal and magic bases.
//
// The odds are the crafting engine's (internal/htc, POE2 How To Craft); the rules the advisor applies on
// top of them are its own (spec §5, docs/superpowers/specs/2026-12-16-craft-advisor-design.md). Every
// outcome becomes a hypothetical parser.Item that a Valuer prices on the listings the check found. Advise
// decides (codes and numbers); Render writes the strings.
package craft

import (
	"context"
	"time"

	"pricerth/internal/htc"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
)

// Engine is what craft uses of *htc.Engine, which satisfies it (tests wrap it).
type Engine interface {
	Read(p *parser.Item) (*htc.Item, error)
	Steps(it *htc.Item) ([]htc.Step, error)
	Withheld(it *htc.Item) ([]*htc.StepError, error)
	Outcomes(it *htc.Item, s htc.Step) (*htc.Distribution, error)
	Patch() string
}

var _ Engine = (*htc.Engine)(nil)

// Valuer values hypothetical items and prices currency; main adapts *price.Revaluer to it. The items it
// is handed are read-only: a hypothetical shares its mods' Values and Ranges with the checked item.
type Valuer interface {
	// Value is the checked item's price scaled by what its modifiers are worth against the checked
	// item's (the ratio rule, spec Revision 5); the checked item itself gets the price.
	Value(it *parser.Item) Valuation
	// Widen sends the price check's next searches when the pool is too thin to say what a modifier is
	// worth (spec Revision 7): nothing when it is not thin. It returns the listings added and one line
	// per search tried (sent, failed or not sent); the item's own price does not change. wait is called
	// before a rate-limit wait of d, during the call only. A failed search does not stop it; the error
	// is returned only when nothing was added.
	Widen(ctx context.Context, wait func(d time.Duration)) (added int, tried []string, err error)
	// Search runs the exact trade search for it and adds the new listings to the pool (the targeted
	// searches of §6.2, unused by pricerth). wait is called before a rate-limit wait of d, and only
	// during the call: never after Search returns. An error ends the searching.
	Search(ctx context.Context, it *parser.Item, wait func(d time.Duration)) (added int, err error)
	Cost(ctx context.Context, name string) (divine float64, ok bool) // one unit, by the game's name
	Replaceable(it *parser.Item) []int                               // headers a Forgemark may replace (§5)
}

// Confidence is how far a value can be trusted.
type Confidence int

const (
	NoConfidence Confidence = iota // not valued
	Low
	Medium
	High
)

// Why says why something is not valued; Valued when it is.
type Why int

const (
	Valued           Why = iota
	TextNotKnown         // the modifier's text cannot be rendered with certainty (§4.5)
	PricedByDPS          // a weapon's local damage or attack speed line
	PricedByDefences     // an armour's local defence line
	NoTradeStat          // a line the matcher cannot match
	NoPrice              // the item has no price (V14)
	TookTooLong          // the engine's table ran out of time
)

// ValueModel is the model behind a Valuer's values (spec Revision 5: V0 × 10^(b × Δu)), for --debug.
type ValueModel struct {
	Slope    float64 // b: log₁₀ divine per value unit
	Listings int     // n: the listings the check's pool estimate compared
	Fitted   float64 // the pool's fitted slope (only with HasFit)
	HasFit   bool    // false when the pool could not fit a slope
	Now      float64 // V0 in divine
}

// Modeler is optional on a Valuer: it says the value model behind its values.
type Modeler interface {
	Model() ValueModel
}

// WidenChecker is optional on a Valuer: CanWiden reports whether Widen would send at least one
// search now. The widening line shows only for a thin pool whose Valuer can widen; a Valuer
// without the method counts as one that can.
type WidenChecker interface {
	CanWiden() bool
}

// Valuation is a Valuer's estimate of one item.
type Valuation struct {
	Divine, Low, High float64
	Confidence        Confidence
	Support           float64
	Listings          int
	Unpriced          Why // Valued, or PricedByDPS, PricedByDefences, NoTradeStat (§6.1)
}

// Inputs is what Advise works from.
type Inputs struct {
	HeadlineDivine float64                                       // current ask estimate for items outside the rare valuation model
	CurrencyCost   func(context.Context, string) (float64, bool) // for a base with no price model
	Plan           bool                                          // Compare legal two-step routes with stopping and single steps.
	BudgetDivine   float64                                       // Maximum cost of any branch. Zero means unlimited.
	CheckMarket    bool                                          // Check at most one likely, valuable outcome against new asks.
	Item           *parser.Item                                  // the checked item (price.Result.Item); only read
	Engine         Engine                                        // nil: the engine could not be built; EngineErr says why
	EngineErr      error
	Value          Valuer          // nil: the check has no comparable listings (V14)
	Rules          *modvalue.Rules // nil = modvalue.Default()
	// Report is called with a status line while the advisor works, and with the
	// first-pass advice (Final false) before any search. A call whose sofar is nil is a
	// status line only: the panel keeps the advice it shows until Advise returns. Nothing is
	// reported once ctx is cancelled. nil = none.
	Report func(status string, sofar *Advice)
	// Widen allows the Valuer to add listings to a thin pool before valuation.
	// The Valuer enforces its own search limit.
	Widen bool
	// TargetedSearches is how many targeted trade searches the advisor may run after the first pass
	// (§6.2): 0 = none (pricerth passes 0, spec Revision 5), more than MaxTargetedSearches counts as
	// MaxTargetedSearches. With 0 there is no search phase: no first-pass report, no searching status,
	// and the advice is final.
	TargetedSearches int
	// PriceBound is what the check's headline is: the item's price, a ceiling or a floor (C1).
	// Under a ceiling a step that would be profitable sits under "Could not be valued" and, when
	// one was moved, the verdict is V16 (no step is recommended; otherwise the ordinary verdict
	// stands); under a floor the numbers stay and one note says profits may be larger.
	PriceBound PriceBound
	// CostSourceOff: the currency price source (poe.ninja) is switched off in the config, so no step's
	// price can be known; with no price known the panel says why (C2). A source that merely failed is
	// not off.
	CostSourceOff bool
}

const (
	MaxTargetedSearches = 5   // targeted trade searches per advice (§6.2)
	DivineSamples       = 200 // Divine Orb rerolls (§6.4), drawn from math/rand/v2 PCG with a constant seed
	// WidenBelow is price's WidenBelow: a pool with fewer compared listings, or with no fitted
	// slope, is widened. The advisor shows the widening line only for such a model.
	WidenBelow = 12
)

// Money formats an amount in divine for the panel; sig is numfmt.SigEstimate or numfmt.SigQuoted.
type Money func(divine float64, sig int) string

// Advice is what the advisor decided for one item.
type Advice struct {
	OpenPrefixes, OpenSuffixes int

	Preparation   []PrepQuote
	prepPrice     float64 // sell-as-is estimate in divines for break-even comparisons
	Strategies    []Strategy
	Finishes      []Finish // irreversible choices kept separate from expected-profit rankings
	Prep          []string // preparation still available before an item is locked
	SpecialOffers []*Step  // boss omens or an Omen of Light followed by a bone
	LightRemoval  string
	BaseOptions   []BaseOption
	Plan          *Plan
	Market        *OutcomeCheck
	BudgetDivine  float64
	OverBudget    int
	Final         bool    // false for the first-pass advice handed to Report
	Verdict       Verdict // §9.1
	Steps         []*Step // the shown rows: the verdict's step, then Gains, Unvalued, Loses (§9.4)
	Blocked       []Blocked
	// Quality is the item's quality (0 when it prints none). QualityNote says whether the
	// "Before you list it" line shows: armour and martial weapons whose quality is below 20, 0
	// included.
	Quality     int
	QualityNote bool
	Class       string      // the item class, lower case: the Reforge title note (§5)
	Now         Valuation   // V0
	Searches    []string    // --debug: one line per widening search sent, then a Widen error; or targeted searches
	Model       *ValueModel // --debug: the value model behind the values, when the Valuer says it (Modeler)
	Withheld    []string    // --debug, htc.StepError texts (inconsistent and timed-out steps)
	Reasons     []string    // --debug, htc.RefusalError reasons and engine errors
	Patch       string      // the engine's game patch, "1.0.0"
	PriceBound  PriceBound  // Inputs.PriceBound: what the worth now (V0) is (C1)
	// CostSourceOff: Inputs.CostSourceOff, and no price the advisor looked up is known (the Divine
	// Orb's fixed 1 divine aside): the note that says why shows (C2).
	CostSourceOff bool
}

// VerdictID is the verdict, in §9.1 order: V1 is VCorrupted, V14 VNoPrice. VBest is V6, or V15 while
// the advice is not Final.
type VerdictID int

const (
	VCorrupted      VerdictID = iota + 1 // V1
	VMirrored                            // V2
	VSanctified                          // V3
	VUnmodifiable                        // V4
	VUnidentified                        // V5
	VBest                                // V6 (V15 while !Final)
	VNoGain                              // V7
	VNoValuedGain                        // V8
	VNoneValued                          // V9
	VNothingApplies                      // V10
	VRarity                              // V11
	VClass                               // V12
	VNoAdvice                            // V13
	VNoPrice                             // V14
	VCeiling                             // V16: the price above is a ceiling and a step was moved for it (final wave, C1)
	VMarketConflict
	VOverBudget
	VPlan
	VBase
	VFinishing
	VTwiceCorrupted
)

// PriceBound says whether the price the advisor works from is the item's own or a bound: the check's
// headline "under X" (a ceiling: the item is worth less) or "over X" (a floor: worth more). Set from
// price.Result.Basis (final wave, C1).
type PriceBound int

const (
	BoundNone    PriceBound = iota // the headline is the item's price
	BoundCeiling                   // "under X": price.BasisBelow
	BoundFloor                     // "over X": price.BasisAbove
)

// NoAdvice is the reason of a V13 verdict.
type NoAdvice int

const (
	PlainCopy        NoAdvice = iota + 1 // "the copy has no modifier headers"
	Unidentified                         // "{n} modifier(s) could not be identified"
	PendingForgemark                     // "it has a pending Forgemark"
	SlotsUncertain                       // "open slots are not certain for this item ({line})"
	EngineMissing                        // "the crafting engine could not be loaded"
	// Refused: the engine refused the item for a reason that is not about one modifier (no item
	// level, more modifiers on a side than a rare holds, two modifiers no item can hold
	// together, …). Verdict.Text is htc's reason with its first letter lower-cased and no
	// trailing period.
	Refused
	// EngineTimeout: reading the item, or listing its steps, ran out of time ("working out the
	// odds took too long. Close this panel and press S to try again.").
	EngineTimeout
	// NowNotValued: a Valuer exists but the checked item itself has no value ("no listing is
	// close enough to this item to value a craft").
	NowNotValued
	// BaseNotKnown: the crafting data knows the item's class but has no base of its name ("the crafting
	// data has no base named {base}", Revision 6); Verdict.Text is the base.
	BaseNotKnown
)

// Verdict is the one verdict line.
type Verdict struct {
	ID     VerdictID
	Reason NoAdvice // VNoAdvice only
	N      int      // Unidentified: the count
	Text   string   // VRarity: the rarity; VClass: the class; SlotsUncertain: the line; Refused: the reason
}

// Kind is the currency group a step belongs to.
type Kind string

const (
	KindExalt     Kind = "exalt"
	KindChaos     Kind = "chaos"
	KindAnnul     Kind = "annul"
	KindLight     Kind = "light"
	KindEssence   Kind = "essence"
	KindDesecrate Kind = "desecrate"
	KindDivine    Kind = "divine"
	KindReforge   Kind = "reforge"
)

// Odds is what a step's chances are.
type Odds string

const (
	OddsExact  Odds = "exact"
	OddsRough  Odds = "rough"  // more than RoughShare of the draw on estimated weights, or not exclusive
	OddsOffers Odds = "offers" // desecration: lower bounds on the offers
	OddsNone   Odds = "none"   // Reforge
)

// Standing is the §9.4 section of a row.
type Standing int

const (
	Best Standing = iota + 1
	Gains
	Unvalued
	Loses
)

// Step is one step (a row, or one of its group's variants) with its numbers.
type Step struct {
	Kind     Kind
	Engine   htc.Step // the engine's step; Light: Currency "annul", Omen "OmenofLight"; Divine: Name only
	Material string   // Reforge: the material named in the title
	Uses     []Use    // what is bought, in title order
	// Cost is the sum of the known prices in divine; CostKnown is false when any Use's price is
	// unknown. Then Net, Ahead, Top, Likely and AtLeast are worked out with a cost of 0: they
	// are upper bounds and must not be shown as "after cost".
	Cost      float64
	CostKnown bool
	Odds      Odds
	// AssumedShare is how much of the step's draw rests on weights that are not published, 0 to
	// 1 (htc.Distribution.AssumedShare; 1 for a desecration, 0 for a step with no weighted
	// draw). Above RoughShare the odds are rough; at or below it they are exact and the panel
	// states the share when it rounds to 1% or more.
	AssumedShare float64
	Standing     Standing
	// Ceiling: a step that would be profitable, worked out from a ceiling (Advice.PriceBound): it sits
	// under "Could not be valued" with "price is a ceiling" and keeps its numbers (C1).
	Ceiling bool

	EV, Gain, Net, Ahead, Behind, Filler, Unvalued, Top float64
	// Guarded is PriceGuard × (EV_low − V0) − C (§6.3, Revision 6 rule 1): EV_low with every valued
	// outcome at its Low and every unvalued one at min(lowest Low, V0). A step whose Net is above 0 and
	// whose Guarded is not is a rough gain, never the verdict. For a gain Guarded ≤ Net; for a loss it
	// can read above the Net (the loss is halved too), and nothing uses it there.
	Guarded float64
	// SE is the standard error of a sampled EV (the Divine Orb's 200 rerolls; 0 for exact steps
	// and for rounding noise below 1e-9 × |EV|). A sampled step is a gain only when its net is
	// above 2·SE; a net above 0 within 2·SE is too close to call.
	SE float64
	v0 float64 // the item's worth now that EV is against (set by evaluate; a loss before cost needs it)

	Confidence  Confidence // by influence (§6.3); --debug and the search ranking only (Revision 6 rule 6)
	Likely      *Likely    // the most likely gain; nil when none
	Count, Mods int        // outcomes and distinct added modifiers (removal-only steps: removable ones)
	AtLeast     float64    // desecration: an offer makes a profit (ends worth more, the cost not known), at least this share of bones
	Offers      []Offer    // desecration: up to three modifiers
	Why         Why        // Valued, or why the step as a whole is not
	TierUnknown bool       // an added essence roll has no known game tier (§6.1)
	FullSide    string     // desecration without a Necromancy omen while one side is full: "prefix" or "suffix"
	Unconfirmed bool       // R13: Divine Orb on an item with fractured or desecrated modifiers
	Marks       []string   // Reforge: the replaceable modifiers' lines
	Materials   []Material // Reforge: the allowed materials
	Variants    []*Step    // the group's other strengths and omens (--debug)
	Outcomes    []Outcome
}

// Use is one thing a step buys.
type Use struct {
	Name  string
	Each  float64
	Known bool
}

// Material is a Forgemark material Reforge may use.
type Material struct {
	Name  string
	Each  float64
	Known bool
	Floor int // 0, 35 or 50
}

// Offer is one modifier a bone may offer, with a lower bound on the share of bones that offer it.
type Offer struct {
	Text    string
	AtLeast float64
}

// Likely is the most likely gain: the (removed, added) group with the most chance among the outcomes
// that make a profit. Added is the template with the merged range of its tiers.
type Likely struct {
	Added, Removed string
	P, Value       float64
}

// Outcome is one way a step can turn out, valued.
type Outcome struct {
	P              float64
	Removed, Added string    // printed lines, "\n" between them; "" for none
	Roll           *htc.Roll // the added roll; nil for none
	Value          Valuation
	Why            Why
}

// BlockID is why a step cannot be used on the item (§9.4), in the order the rows are shown.
type BlockID int

const (
	NoOpenSlot BlockID = iota + 1
	LevelTooLow
	AlreadyDesecrated
	DesecrationNoSlot
	AlreadyCrafted
	WhittlingTied
	WhittlingLowest
	NothingToMark
	ReforgeFractured
)

// Blocked is a step that cannot be used on the item.
type Blocked struct {
	ID           BlockID
	Name         string // the orb or material named in the row
	Floor, Level int    // LevelTooLow
	What         string // WhittlingLowest: "desecrated", "crafted" or "fractured"
}

// LineKind is the kind of a panel line: "verdict", "fact", "detail", "heading", "step" or "note".
type LineKind string

// Line mirrors ui.CraftLine (internal/ui/crafts.go); main converts it.
type Line struct {
	Page string // empty for the main advice, otherwise a named comparison
	Hint string // concise explanation beneath an interactive row

	Kind    LineKind
	Text    string // fact: the label; step: the title
	Indent  int
	Right   string   // fact: the value; step: the §9.2 right text
	Gain    int      // −1, 0, +1: colours Right (Rust, Ash, Verdigris)
	Details []string // step rows: shown on hover (§10); a "label\tvalue" entry is laid out as a fact
}
