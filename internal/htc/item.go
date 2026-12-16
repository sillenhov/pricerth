package htc

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/parser"
)

// Item is an item as the engine reads it. Read returns one for every equipment-like item pricerth's
// parser reads (normal, magic, rare, unique); Craftable says whether Steps and Outcomes will answer
// for it.
type Item struct {
	BaseID   string   // the engine's base id ("Rings"); "" when no base is known
	BaseIDs  []string // every base id the printed base name could be; more than one is a problem
	BaseName string   // parser.Item.BaseType: "Topaz Ring" on a Rare, the whole name on a Magic item
	Category string   // the base's category ("Rings"); "" when no base is known
	Class    string   // "Item Class:" as printed
	// ClassKnown: the data has a base of the item's class (or knows the item's base). With BaseID ""
	// it tells a base the data lacks (a Clasped Sceptre, where the data has other Sceptres) from a kind
	// of item it has no base of at all.
	ClassKnown bool
	Level      int    // item level; 0 when the copy prints none
	Rarity     string // "normal", "magic", "rare", "unique"
	Advanced   bool   // an advanced copy (Ctrl+Alt+C), whose headers state side, tier and flags

	// CatalystType and CatalystQuality are the item's catalyst quality, "Quality (Lightning
	// Modifiers): +20%": "Lightning" (as printed) and 20; "" and 0 when it has none. It increases the
	// values of every modifier with the type's tag. The game's advanced copy marks each such header
	// "— 20% Increased" and prints the roll before the increase: those modifiers are read from the
	// printed values against the data's ranges (Placed.Increased), and once any header carries the
	// marker it alone says which modifiers are increased. A copy with a catalyst line and no marker
	// anywhere (a plain copy, or a trade listing converted to the advanced format) prints values after
	// quality: tags decide which modifiers are scaled, and their roll check is scaled (Placed.Scaled).
	CatalystType    string
	CatalystQuality int

	// The item's flags, as the parser read them. Only Corrupted stops the engine (upstream refuses a
	// corrupted item); Mirrored and Unmodifiable are reported for the caller's rules.
	Corrupted, Mirrored, Unmodifiable bool

	// Mods are the explicit modifiers read with certainty, one per header group, in printed order.
	// Outcome.Removed indexes this slice. They are the caller's to read and change: the checks and the
	// engine work on their own copy of the reading.
	Mods []Placed

	// The item's limits as the engine holds them, runes applied: modifiers a side and crafted
	// modifiers (Essence, Perfect Essence, Alloy). They are a Rare's limits; a Magic item holds one
	// modifier a side, which the engine applies per currency. Serle's Triumph ("+1 Suffix Modifier
	// allowed") is applied: MaxSuffixes is then 4.
	MaxPrefixes, MaxSuffixes, MaxCrafted int

	Unresolved []Unread    // header groups (or plain lines) no single modifier reads, with the reason
	Ambiguous  []Ambiguity // header groups (or plain lines) the text allows several readings of
	Problems   []string    // why the item as a whole cannot be crafted

	// Runes are the runes the engine applies, by its id: "astrids-creativity" (MaxCrafted 2) and
	// "serles-triumph" (MaxSuffixes 4). The engine's odds count them; whether to advise on an item
	// whose limits a rune changed is the caller's decision.
	Runes []string
	// UnreadEffects are rune, enchant or implicit lines that may change the limits or pools and that
	// the engine cannot apply ("Forged by the Passion of Aldur", a pool rune's "Can roll … modifiers",
	// "+1 Prefix Modifier allowed" as an enchantment); each makes the item refused. Other such lines
	// take no part in crafting and are left out of the reading.
	UnreadEffects []string
	// LimitsCertain: no such line. MaxPrefixes, MaxSuffixes, MaxCrafted and the pools are the item's
	// as the engine holds them, with the Runes applied: true also on an item with Serle's Triumph
	// (4 suffixes) or Astrid's Creativity, which the caller may still decline to advise on.
	LimitsCertain bool

	// WeightsAssumed is upstream's base-wide answer (assumedWeightsFor): some weight anywhere in this
	// base's pools is inferred. Distribution.Assumed is the narrow, per-step answer.
	WeightsAssumed bool
	WeightSources  []string

	state json.RawMessage // the engine-side item, as glue.js takes it back; nil when there is none
	r     reading         // the reading as it was made, for Craftable and the checks
	cache *outcomeCache
}

// reading is the unexported copy of what Read found, which the checks rely on.
type reading struct {
	mods                     []Placed
	rarity                   string
	level                    int
	maxPrefixes, maxSuffixes int
}

// Placed is one modifier on the item: one header group of the copy.
//
// A crafted modifier (an Essence, Perfect Essence or Alloy modifier) is identified by its roll among
// the essence modifiers of its side; its TierName and Tier are what its header printed (the game names
// it after the ordinary tier with the same values), and Essence names the essence. Tiers, ItemLevel and
// Ranges are then the essence tier's, as the engine holds it.
type Placed struct {
	Header int // the group's parser.Mod.Header (1-based); 0 for a line of a plain copy

	ModID  string   // the engine's id ("Rings/ItemFoundRarityIncrease")
	Family string   // the primary family, as upstream labels it
	Groups []string // every exclusion group, as the engine decides exclusion (crafted ones carry "crafted:")
	Side   string   // "prefix" or "suffix"
	Source string   // "normal", "desecrated", "essence", "perfect_essence"
	Text   string   // upstream's template ("\n" between the lines of a hybrid)

	// TierName and Tier are the game's: on an advanced copy the header's name and "(Tier: N)", 1 =
	// best. On a plain copy a crafted modifier's are those of the ordinary tier with the same values
	// (see Roll.Tier), or "" and 0 when there is none.
	TierName  string
	Tier      int
	Essence   string       // a crafted modifier's essence or alloy, as the game names it; "" otherwise
	Tiers     int          // how many tiers the engine's modifier has
	ItemLevel int          // the engine's tier's level requirement
	Ranges    [][2]float64 // the engine's tier's ranges, as upstream has them (see Roll.Ranges)
	// Lines are the group's lines as the parser normalised them (ranges removed), in the copy's order,
	// which for some hybrids is not Text's: the game prints "+31 to Armour" first where the data starts
	// with "#% increased Armour and Energy Shield". Ranges follow Text. Under "— N% Increased" they hold
	// the numbers as printed, before the increase (see Increased).
	Lines []string

	Fractured  bool
	Desecrated bool // the header says Desecrated, or the modifier is from the desecrated pool
	Crafted    bool // an Essence, Perfect Essence or Alloy modifier
	Sanctified bool // the roll is above every tier the data knows
	// Scaled: on a copy with a catalyst line and no "— N% Increased" on any header (see
	// Item.CatalystType), the item's catalyst quality applies to this modifier (one of its tags is the
	// catalyst's type), so the printed values are after quality, and the roll was checked against
	// Ranges scaled by f = 1 + quality/100: a value fits [lo, hi] when floor(lo × f) ≤ v ≤ ceil(hi × f),
	// each rounded at the modifier's precision (the most decimals among its tiers' bounds: [29.1, 33]
	// is [34.9, 39.6] at 20 %). Ranges themselves stay the data's.
	Scaled bool
	// Increased is N of the header's "— N% Increased" (parser.Mod.Increased); 0 without it. The copy
	// printed the roll before the increase, as the data's ranges are: the roll was checked against
	// Ranges as they are, and Lines hold the printed numbers. What the modifier is worth is the parsed
	// item's (parser.Mod.Values, increased).
	Increased int
}

// Unread is a header group (or a plain-copy line) that no single modifier reads.
type Unread struct {
	Header int
	Lines  []string
	Reason string
}

// Ambiguity is a header group (or a plain-copy line) the text allows several readings of.
type Ambiguity struct {
	Header int
	Lines  []string
	// Kind is what is open: "modifier" (which modifier it is), "tier" (which tier), or "grouping"
	// (whether the lines are one hybrid modifier or one modifier each; plain copies only).
	Kind       string
	Candidates []Placed // every reading the text allows, one per modifier and tier
	Split      []Placed // "grouping" only: the one-modifier-per-line reading
}

// RefusalError is returned by Steps, Withheld and Outcomes for an item the engine could be wrong about.
type RefusalError struct {
	Reasons []string
}

func (e *RefusalError) Error() string {
	return "htc: no odds for this item: " + strings.Join(e.Reasons, "; ")
}

// ReadText parses an item copied from the game with pricerth's parser and reads it (see Read).
func (e *Engine) ReadText(itemText string) (*Item, error) {
	p, err := parser.Parse(itemText)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotItem, err)
	}
	return e.Read(p)
}

// Read reads an item parsed by pricerth's parser. Each explicit header group (the parser's Mods
// sharing one Header) is resolved by upstream's resolveMods and settled by what its header printed:
// side, tier name and number, and the Fractured, Desecrated and Crafted qualifiers. The base comes from
// upstream's findBase (findBaseInName for a Magic item's name).
//
// A reading no item can have is a Problem: two modifiers that are one modifier, or share an exclusion
// group. So are lines of an advanced copy that the parser set aside (parser.Item.Dropped).
//
// It returns ErrNotItem for anything that is not normal, magic, rare or unique (currency, gems,
// cards). Everything else returns an Item, even one that cannot be crafted — a unique, a corrupted
// item, a waystone, a plain copy, a group no modifier reads — whose Craftable says why.
func (e *Engine) Read(p *parser.Item) (*Item, error) {
	if p == nil {
		return nil, ErrNotItem
	}
	in, ok := inputOf(p)
	if !ok {
		return nil, fmt.Errorf("%w: rarity %q", ErrNotItem, p.Rarity)
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	out, err := e.call("htcRead", string(raw))
	if err != nil {
		return nil, err
	}
	it, err := decodeReading([]byte(out))
	if err != nil {
		return nil, err
	}
	it.BaseName, it.Class, it.Level, it.Rarity, it.Advanced = p.BaseType, p.Class, p.ItemLevel, in.Rarity, p.Advanced
	if p.CatalystQuality > 0 && p.CatalystType != "" {
		it.CatalystType, it.CatalystQuality = p.CatalystType, p.CatalystQuality
	}
	increased := map[int]int{} // header -> its "— N% Increased"
	for _, m := range p.Mods {
		if m.Header > 0 && m.Increased > 0 {
			increased[m.Header] = m.Increased
		}
	}
	for _, list := range [][]Placed{it.Mods, it.r.mods} {
		for i := range list {
			list[i].Increased = increased[list[i].Header]
		}
	}
	for _, a := range it.Ambiguous {
		for _, list := range [][]Placed{a.Candidates, a.Split} {
			for i := range list {
				list[i].Increased = increased[list[i].Header]
			}
		}
	}
	for _, raw := range in.unprinted {
		it.Problems = append(it.Problems, fmt.Sprintf("%q is under a header marked \"Increased\", and its printed numbers cannot be put back into its text, so it was not read as printed.", raw))
	}
	it.Corrupted, it.Mirrored, it.Unmodifiable = p.Corrupted, p.Mirrored, p.Unmodifiable
	it.r.rarity, it.r.level = in.Rarity, p.ItemLevel
	return it, nil
}

// readInput is what glue.js htcRead takes: the parser's item, reduced to what the engine reads.
type readInput struct {
	Rarity       string       `json:"rarity"`
	Class        string       `json:"class"`
	BaseType     string       `json:"baseType"`
	Level        int          `json:"level"`
	Corrupted    bool         `json:"corrupted"`
	Unidentified bool         `json:"unidentified"`
	Advanced     bool         `json:"advanced"`
	Groups       []groupInput `json:"groups"`
	Plain        []lineInput  `json:"plain"`
	Effects      []lineInput  `json:"effects"`
	Dropped      []string     `json:"dropped"`
	// Catalyst is the item's catalyst quality, sent only when no header carries "— N% Increased" (see
	// Item.CatalystType); nil otherwise, and then the input is what it was before catalysts were read
	// (testdata/golden/*.input.json pins it).
	Catalyst *catalystInput `json:"catalyst,omitempty"`

	unprinted []string // raw lines of marked modifiers whose printed text is not known (Read makes each a Problem)
}

type catalystInput struct {
	Type    string `json:"type"`
	Quality int    `json:"quality"`
}

type groupInput struct {
	Header     int      `json:"header"`
	Side       string   `json:"side"`
	TierName   string   `json:"tierName"`
	Tier       int      `json:"tier"`
	Lines      []string `json:"lines"`
	Fractured  bool     `json:"fractured"`
	Desecrated bool     `json:"desecrated"`
	Crafted    bool     `json:"crafted"`
	// Tags are the header's ("Damage, Elemental, Lightning, Attack"), sent only with a catalyst: they
	// say which modifiers its quality applies to, and nothing else reads them.
	Tags []string `json:"tags,omitempty"`
}

type lineInput struct {
	Line string `json:"line"`
	Kind string `json:"kind"`
}

// inputOf reduces a parsed item to the engine's input. A mod under a Prefix or Suffix header belongs
// to that header's group whatever its own type; implicit, rune, enchant and skill lines outside such a
// header are effects; any other line outside a header is a plain explicit line.
func inputOf(p *parser.Item) (readInput, bool) {
	rarity := map[parser.Rarity]string{
		parser.RarityNormal: "normal", parser.RarityMagic: "magic", parser.RarityRare: "rare", parser.RarityUnique: "unique",
	}[p.Rarity]
	if rarity == "" {
		return readInput{}, false
	}
	in := readInput{
		Rarity: rarity, Class: p.Class, BaseType: p.BaseType, Level: p.ItemLevel,
		Corrupted: p.Corrupted, Unidentified: p.Unidentified, Advanced: p.Advanced,
		Groups: []groupInput{}, Plain: []lineInput{}, Effects: []lineInput{}, Dropped: append([]string{}, p.Dropped...),
	}
	marked := slices.ContainsFunc(p.Mods, func(m parser.Mod) bool { return m.Increased > 0 })
	if p.CatalystQuality > 0 && p.CatalystType != "" && !marked {
		in.Catalyst = &catalystInput{Type: p.CatalystType, Quality: p.CatalystQuality}
	}
	at := map[int]int{} // header -> index in Groups
	for _, m := range p.Mods {
		text, ok := printedText(m)
		if !ok {
			in.unprinted = append(in.unprinted, m.Raw)
		}
		lines := strings.Split(text, "\n")
		if m.Header > 0 && (m.Affix == parser.AffixPrefix || m.Affix == parser.AffixSuffix) {
			i, seen := at[m.Header]
			if !seen {
				i = len(in.Groups)
				at[m.Header] = i
				in.Groups = append(in.Groups, groupInput{Header: m.Header, Side: string(m.Affix), TierName: m.Name, Tier: m.Tier})
			}
			g := &in.Groups[i]
			g.Lines = append(g.Lines, lines...)
			g.Fractured = g.Fractured || m.Type == parser.ModFractured
			g.Desecrated = g.Desecrated || m.Type == parser.ModDesecrated
			g.Crafted = g.Crafted || m.Type == parser.ModCrafted
			if in.Catalyst != nil && len(g.Tags) == 0 && len(m.Tags) > 0 {
				g.Tags = slices.Clone(m.Tags)
			}
			continue
		}
		switch m.Type {
		case parser.ModImplicit, parser.ModRune, parser.ModEnchant, parser.ModSkill:
			for _, l := range lines {
				in.Effects = append(in.Effects, lineInput{Line: l, Kind: string(m.Type)})
			}
			continue
		}
		if m.Affix == parser.AffixUnique || m.Affix == parser.AffixImplicit || m.Header > 0 {
			// A unique's modifiers, and lines under any other header: not craftable, read as effects.
			for _, l := range lines {
				in.Effects = append(in.Effects, lineInput{Line: l, Kind: string(m.Type)})
			}
			continue
		}
		for _, l := range lines {
			in.Plain = append(in.Plain, lineInput{Line: l, Kind: string(m.Type)})
		}
	}
	return in, true
}

// numberRe is a number as the parser writes one into a mod's Text (its sign included).
var numberRe = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)

// printedText is m's text with the numbers the copy printed. That is Text itself, except under a
// header with "— N% Increased", where Text holds the increased numbers and PrintedValues the printed
// ones, in the same order (parser.Mod.Increased). ok is false when Text's numbers are not Values one
// for one, so the printed ones cannot be put back; the text is then Text.
func printedText(m parser.Mod) (string, bool) {
	if m.Increased <= 0 {
		return m.Text, true
	}
	spots := numberRe.FindAllStringIndex(m.Text, -1)
	if len(spots) != len(m.Values) || len(m.PrintedValues) != len(m.Values) {
		return m.Text, false
	}
	var b strings.Builder
	last := 0
	for i, at := range spots {
		if v, err := strconv.ParseFloat(m.Text[at[0]:at[1]], 64); err != nil || v != m.Values[i] {
			return m.Text, false
		}
		num := strconv.FormatFloat(m.PrintedValues[i], 'f', -1, 64)
		if m.Text[at[0]] == '+' && m.PrintedValues[i] >= 0 {
			num = "+" + num
		}
		b.WriteString(m.Text[last:at[0]])
		b.WriteString(num)
		last = at[1]
	}
	b.WriteString(m.Text[last:])
	return b.String(), true
}

type readingJSON struct {
	Item *struct {
		BaseID         string          `json:"baseId"`
		BaseIDs        []string        `json:"baseIds"`
		ClassKnown     bool            `json:"classKnown"`
		Category       string          `json:"category"`
		Placed         []placedJSON    `json:"placed"`
		Ambiguous      []ambiguityJSON `json:"ambiguous"`
		Unresolved     []Unread        `json:"unresolved"`
		Problems       []string        `json:"problems"`
		Runes          []string        `json:"runes"`
		UnreadEffects  []string        `json:"unreadEffects"`
		MaxPrefixes    int             `json:"maxPrefixes"`
		MaxSuffixes    int             `json:"maxSuffixes"`
		MaxCrafted     int             `json:"maxCrafted"`
		WeightsAssumed bool            `json:"weightsAssumed"`
		WeightSources  []string        `json:"weightSources"`
		State          json.RawMessage `json:"state"`
	} `json:"item"`
}

type placedJSON struct {
	Header     int          `json:"header"`
	ModID      string       `json:"modId"`
	Family     string       `json:"family"`
	Groups     []string     `json:"groups"`
	Side       string       `json:"side"`
	Source     string       `json:"source"`
	Text       string       `json:"text"`
	TierName   string       `json:"tierName"`
	Tier       int          `json:"tier"`
	Essence    string       `json:"essence"`
	Tiers      int          `json:"tiers"`
	ItemLevel  int          `json:"itemLevel"`
	Ranges     [][2]float64 `json:"ranges"`
	Lines      []string     `json:"lines"`
	Fractured  bool         `json:"fractured"`
	Desecrated bool         `json:"desecrated"`
	Crafted    bool         `json:"crafted"`
	Sanctified bool         `json:"sanctified"`
	Scaled     bool         `json:"scaled"` // glue.js writes it only when true
}

type ambiguityJSON struct {
	Header     int          `json:"header"`
	Lines      []string     `json:"lines"`
	Kind       string       `json:"kind"`
	Candidates []placedJSON `json:"candidates"`
	Split      []placedJSON `json:"split"`
}

// placed makes a Placed with slices of its own.
func (p placedJSON) placed() Placed {
	return Placed{
		Header: p.Header, ModID: p.ModID, Family: p.Family, Groups: slices.Clone(p.Groups), Side: p.Side, Source: p.Source,
		Text: p.Text, TierName: p.TierName, Tier: p.Tier, Essence: p.Essence, Tiers: p.Tiers, ItemLevel: p.ItemLevel,
		Ranges: slices.Clone(p.Ranges), Lines: slices.Clone(p.Lines), Fractured: p.Fractured, Desecrated: p.Desecrated,
		Crafted: p.Crafted, Sanctified: p.Sanctified, Scaled: p.Scaled,
	}
}

func placedList(in []placedJSON) []Placed {
	if len(in) == 0 {
		return nil
	}
	out := make([]Placed, len(in))
	for i, p := range in {
		out[i] = p.placed()
	}
	return out
}

func decodeReading(raw []byte) (*Item, error) {
	var r readingJSON
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("htc: htcRead: %w", err)
	}
	if r.Item == nil {
		return nil, fmt.Errorf("htc: htcRead returned no item")
	}
	j := r.Item
	it := &Item{
		BaseID: j.BaseID, BaseIDs: j.BaseIDs, Category: j.Category, ClassKnown: j.ClassKnown,
		MaxPrefixes: j.MaxPrefixes, MaxSuffixes: j.MaxSuffixes, MaxCrafted: j.MaxCrafted,
		Unresolved: j.Unresolved, Problems: j.Problems,
		Runes: j.Runes, UnreadEffects: j.UnreadEffects, LimitsCertain: len(j.UnreadEffects) == 0,
		WeightsAssumed: j.WeightsAssumed, WeightSources: j.WeightSources,
		r:     reading{maxPrefixes: j.MaxPrefixes, maxSuffixes: j.MaxSuffixes},
		cache: &outcomeCache{},
	}
	for _, p := range j.Placed {
		if p.Side != "prefix" && p.Side != "suffix" {
			return nil, fmt.Errorf("htc: htcRead: %s has side %q", p.ModID, p.Side)
		}
		it.Mods = append(it.Mods, p.placed())
		it.r.mods = append(it.r.mods, p.placed())
	}
	for _, a := range j.Ambiguous {
		it.Ambiguous = append(it.Ambiguous, Ambiguity{
			Header: a.Header, Lines: a.Lines, Kind: a.Kind, Candidates: placedList(a.Candidates), Split: placedList(a.Split),
		})
	}
	if len(j.State) > 0 && string(j.State) != "null" {
		it.state = j.State
	}
	return it, nil
}

// Prefixes returns the item's prefixes as read, in printed order.
func (it *Item) Prefixes() []Placed { return onSide(it.r.mods, "prefix") }

// Suffixes returns the item's suffixes as read, in printed order.
func (it *Item) Suffixes() []Placed { return onSide(it.r.mods, "suffix") }

// onSide copies the modifiers on one side, slices included.
func onSide(mods []Placed, s string) []Placed {
	var out []Placed
	for _, p := range mods {
		if p.Side == s {
			p.Groups, p.Ranges, p.Lines = slices.Clone(p.Groups), slices.Clone(p.Ranges), slices.Clone(p.Lines)
			out = append(out, p)
		}
	}
	return out
}

// Craftable returns nil when Steps and Outcomes will answer for the item, and a *RefusalError naming
// every reason otherwise: the item's Problems; every group that is unresolved or ambiguous; every
// effect line the engine cannot apply; a modifier rolled above its tiers; more modifiers on a side than
// the rarity holds. These are reasons the reading may not be the item. Game rules about what a step may
// do (one desecrated or crafted modifier, bone levels, Omen of Light, Whittling ties) are the
// caller's; the engine's own gates are in its numbers.
func (it *Item) Craftable() error {
	var why []string
	why = append(why, it.Problems...)
	for _, u := range it.Unresolved {
		why = append(why, fmt.Sprintf("%q is not read: %s", strings.Join(u.Lines, " / "), u.Reason))
	}
	for _, a := range it.Ambiguous {
		why = append(why, fmt.Sprintf("%q can be read %d ways (which %s)", strings.Join(a.Lines, " / "), len(a.Candidates)+len(a.Split), a.Kind))
	}
	for _, r := range it.UnreadEffects {
		why = append(why, "this item has an effect the advisor cannot read: "+r)
	}
	if len(it.Problems) == 0 {
		switch it.r.rarity {
		case "normal", "magic", "rare":
		default:
			why = append(why, fmt.Sprintf("a %s item cannot be crafted", it.r.rarity))
		}
	}
	limP, limS := it.r.maxPrefixes, it.r.maxSuffixes
	switch it.r.rarity {
	case "normal":
		limP, limS = 0, 0
	case "magic":
		limP, limS = min(1, limP), min(1, limS)
	}
	if np, ns := len(it.Prefixes()), len(it.Suffixes()); np > limP || ns > limS {
		why = append(why, fmt.Sprintf("read %d prefixes and %d suffixes, more than a %s item holds (%d and %d)", np, ns, it.r.rarity, limP, limS))
	}
	for _, p := range it.r.mods {
		if p.Sanctified {
			why = append(why, fmt.Sprintf("%q rolled above every tier of its modifier (Sanctified); the data does not describe it", strings.Join(p.Lines, " / ")))
		}
	}
	if len(why) == 0 && it.state == nil {
		why = append(why, "the engine has no item to work on")
	}
	if len(why) > 0 {
		return &RefusalError{Reasons: why}
	}
	return nil
}
