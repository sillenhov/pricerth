package parser

import "strings"

// Rarity represents item rarity.
type Rarity string

const (
	RarityNormal   Rarity = "Normal"
	RarityMagic    Rarity = "Magic"
	RarityRare     Rarity = "Rare"
	RarityUnique   Rarity = "Unique"
	RarityCurrency Rarity = "Currency"
	RarityGem      Rarity = "Gem"
	RarityCard     Rarity = "Divination Card"
)

// ModType is the trade stat category a mod belongs to. The string value equals the
// stat id prefix used by /api/trade2/data/stats (e.g. "explicit.stat_123").
type ModType string

const (
	ModExplicit   ModType = "explicit"
	ModImplicit   ModType = "implicit"
	ModFractured  ModType = "fractured"
	ModDesecrated ModType = "desecrated"
	ModCrafted    ModType = "crafted"
	ModRune       ModType = "rune"    // augment / socketed rune or soul core
	ModEnchant    ModType = "enchant" // incl. corruption enhancements
	ModSkill      ModType = "skill"   // "Grants Skill: ..."
)

// Affix says where a mod came from, when the advanced clipboard format tells us.
type Affix string

const (
	AffixNone     Affix = ""
	AffixPrefix   Affix = "prefix"
	AffixSuffix   Affix = "suffix"
	AffixUnique   Affix = "unique"
	AffixImplicit Affix = "implicit"
)

// Range is the roll range of one value, e.g. "19(16-19)%" -> {Min:16, Max:19}.
// Zero value means unknown (plain clipboard format).
type Range struct {
	Min float64
	Max float64
}

// Mod is one modifier line (or one multi-line modifier) on an item.
type Mod struct {
	Text       string    // normalized text: roll ranges, "(implicit)"-style suffixes and "— Unscalable Value" removed, e.g. "+82 to Armour"
	Raw        string    // original line(s) as copied, joined with "\n"
	Type       ModType   // stat category
	Affix      Affix     // prefix/suffix/unique/implicit when known
	Name       string    // affix name from the advanced header, e.g. "Hoarder's"
	Tier       int       // tier from the advanced header; 0 if unknown
	Tags       []string  // tags from the advanced header, e.g. ["Elemental","Fire","Resistance"]
	Values     []float64 // rolled numbers in order of appearance; increased under "— N% Increased" (see Increased)
	Ranges     []Range   // per value; may be shorter than Values or empty; increased like Values
	Header     int       // 1-based number of the advanced "{ ... }" header the mod sits under (a hybrid affix is several mods with one Header); 0 when it has none
	Unscalable bool      // line carried "— Unscalable Value"
	ItemClass  string    // "Item Class:" of the item the mod is on (set by Parse); lets the matcher pick item-specific stat variants ("(Local)", "(Charm)", ...)

	// Increased is N of the advanced header's "— N% Increased" (a catalyst's quality, or a crafted
	// modifier that raises others' magnitudes); 0 when the header has none. The game prints such a
	// modifier's roll and range before the increase, "+33(31-35)%" under "— 22% Increased": Values,
	// Ranges and Text above are the effective numbers, as the reference overlay computes them.
	//   - Only a roll is increased: a number the copy prints with a range, v(lo-hi), and the range's
	//     bounds, each v + v × N / 100 truncated toward zero (40, 37–42). A number printed without a
	//     range stays as printed, Values[j] == PrintedValues[j] with a zero Ranges[j]: the line cannot
	//     tell a constant of its wording ("retain 40% of Glory", "per 100 maximum Life", "6m") from a
	//     roll, and an increased constant would no longer match its trade stat. The cost: a stat whose
	//     tier has a single value is printed without a range and reads low once the increase reaches a
	//     whole step ("Adds 2(1-2) to 3" at 40 % is worth "to 4", and reads "to 3").
	//   - Decimals are decided per roll as printed: two when the value or a bound of its range is
	//     written with a decimal point, else none. A decimal stat whose roll prints none
	//     ("Regenerate 2(1-2) Life per second") is truncated to an integer, where the overlay, which
	//     knows the stat, keeps two decimals.
	//   - A line "— Unscalable Value" is not increased.
	//
	// PrintedValues and PrintedRanges are the numbers as printed (33, 31–35), in Values' and Ranges'
	// order; nil when Increased is 0.
	Increased     int
	PrintedValues []float64
	PrintedRanges []Range
}

// PriceNote is a "Note: ~b/o 5 chaos" line (present on items copied from the Market or a priced stash).
type PriceNote struct {
	Kind     string // "~b/o" or "~price"
	Amount   float64
	Currency string // trade currency id as written, e.g. "chaos", "divine", "exalted"
}

// Requirements are the item's "Requires:" values; zero when absent.
type Requirements struct {
	Level int
	Str   int
	Dex   int
	Int   int
}

// Item represents a parsed PoE2 item.
type Item struct {
	Raw      string // full clipboard text
	Advanced bool   // text contained "{ ... Modifier ... }" headers

	Class    string // "Item Class:" value, e.g. "Helmets", "Stackable Currency", "Waystones"
	Rarity   Rarity
	Name     string // rare/unique name; empty for normal/magic/currency
	BaseType string // base type, e.g. "Archon Crown"; for magic items the full magic name as shown

	ItemLevel        int
	Quality          int
	StackSize        int
	MaxStackSize     int
	GemLevel         int
	AreaLevel        int
	WaystoneTier     int // from "Waystone (Tier 6)" names
	EmptyRuneSockets int // confirmed empty from market data or simulated additions
	RuneSockets      int // count of "S" in "Sockets: S S"
	GemSockets       int // count of "G" in "Sockets: G G" (gems)

	// CatalystQuality and CatalystType are a catalyst's quality line, "Quality (Lightning Modifiers):
	// +20%": 20 and "Lightning", the type as printed (zero values when the item has none). Quality is
	// the ordinary "Quality: +20%" line's only.
	CatalystQuality int
	CatalystType    string

	Requirements Requirements

	Corrupted      bool
	TwiceCorrupted bool
	Sanctified     bool
	Mirrored       bool
	Unidentified   bool
	// Exceptional: the base line began with "Exceptional " (a drop with a socket more than its class
	// allows, or quality above 20 %), which the game prints until the item is identified as Magic or
	// Rare. The word is removed from BaseType on a Normal or unidentified item, as the reference
	// overlay does (the trade site's baseType has no such word); an identified item is left alone.
	Exceptional bool
	// UnidentifiedTier is N from "Unidentified (Tier N)"; 0 if not shown.
	UnidentifiedTier int
	FracturedItem    bool
	Unmodifiable     bool

	// Properties holds numeric item properties keyed by their label without the
	// colon, e.g. "Armour", "Evasion Rating", "Energy Shield", "Spirit",
	// "Block chance", "Attacks per Second", "Critical Hit Chance". Damage ranges
	// ("Physical Damage: 39-72") are stored as their average; "Elemental Damage"
	// with several ranges stores the sum of their averages. Non-numeric values
	// ("Radius: Medium") are left out.
	Properties map[string]float64

	Mods []Mod
	// Dropped holds the explicit-section lines of an advanced copy that the parser
	// discarded: lines outside any modifier header that carry no "(rune)"-style mark.
	// It is empty for a plain copy, which keeps every line.
	Dropped []string
	Note    *PriceNote
}

// IsCurrency returns true for stackable currency-like items (currency, omens, runes, essences, ...).
func (i *Item) IsCurrency() bool {
	return i.Rarity == RarityCurrency || i.Class == "Currency" || i.Class == "Stackable Currency"
}

// IsGem returns true if the item is a gem.
func (i *Item) IsGem() bool {
	return i.Rarity == RarityGem || containsFold(i.Class, "Gem")
}

// IsWaystone returns true for waystones (PoE2's maps).
func (i *Item) IsWaystone() bool {
	return i.Class == "Waystones" || containsFold(i.Class, "Map")
}

// IsUnique returns true if the item is unique.
func (i *Item) IsUnique() bool { return i.Rarity == RarityUnique }

// DisplayName returns the name to show for the item.
func (i *Item) DisplayName() string {
	if i.Name != "" {
		return i.Name
	}
	return i.BaseType
}

// MagicBaseType strips the affix names (known from the advanced clipboard
// format) from a magic item's name: "Abundant Gargantuan Life Flask of the
// Endless" → "Gargantuan Life Flask". When the names are unknown (plain format)
// the base cannot be told apart from the affixes and "" is returned.
func (item *Item) MagicBaseType() string {
	name := item.BaseType
	stripped, affixes := false, false
	for _, m := range item.Mods {
		switch {
		case m.Affix == AffixPrefix && m.Name != "" && strings.HasPrefix(name, m.Name+" "):
			name = strings.TrimPrefix(name, m.Name+" ")
			stripped = true
		case m.Affix == AffixSuffix && m.Name != "" && strings.HasSuffix(name, " "+m.Name):
			name = strings.TrimSuffix(name, " "+m.Name)
			stripped = true
		}
		if m.Affix == AffixPrefix || m.Affix == AffixSuffix || m.Type == ModExplicit {
			affixes = true
		}
	}
	if stripped || !affixes {
		return name
	}
	return ""
}
