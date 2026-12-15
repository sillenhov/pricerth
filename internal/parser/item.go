package parser

// CONTRACT FILE — shared by the datamining, backend and UX workers.
// Owner: datamining. Fields and methods may be ADDED. Do not rename or remove
// anything here without telling the controller: other packages depend on it.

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
	Values     []float64 // rolled numbers in order of appearance
	Ranges     []Range   // per value; may be shorter than Values or empty
	Header     int       // 1-based number of the advanced "{ ... }" header the mod sits under (a hybrid affix is several mods with one Header); 0 when it has none
	Unscalable bool      // line carried "— Unscalable Value"
	ItemClass  string    // "Item Class:" of the item the mod is on (set by Parse); lets the matcher pick item-specific stat variants ("(Local)", "(Charm)", ...)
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

	ItemLevel    int
	Quality      int
	StackSize    int
	MaxStackSize int
	GemLevel     int
	AreaLevel    int
	WaystoneTier int // from "Waystone (Tier 6)" names
	RuneSockets  int // count of "S" in "Sockets: S S"
	GemSockets   int // count of "G" in "Sockets: G G" (gems)

	Requirements Requirements

	Corrupted      bool
	TwiceCorrupted bool
	Sanctified     bool
	Mirrored       bool
	Unidentified   bool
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
	Note *PriceNote
}

// ModsOfType returns the mods with the given type.
func (i *Item) ModsOfType(t ModType) []Mod {
	var out []Mod
	for _, m := range i.Mods {
		if m.Type == t {
			out = append(out, m)
		}
	}
	return out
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
