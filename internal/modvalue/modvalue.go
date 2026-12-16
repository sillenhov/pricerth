// Package modvalue classifies mods by how much they matter for pricing: key
// mods (mandatory when comparing, e.g. gem levels), valuable mods (the market
// pays for them well beyond their tier, e.g. Rarity), minor mods (real stats
// with little demand, e.g. Accuracy), trash mods (worth less than an open
// slot, e.g. Light Radius) and normal mods, and knows how many prefixes and
// suffixes an item can have. See
// docs/superpowers/specs/2026-12-13-mod-value-design.md and
// docs/superpowers/specs/2026-12-15-hard-stat-fallback-design.md.
package modvalue

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Role is how much a mod matters for pricing.
type Role int

const (
	Normal   Role = iota // weight NormalWeight
	Key                  // mandatory when comparing; weight KeyWeight
	Trash                // worth less than an open slot; weight 0
	Valuable             // the market pays for it well beyond its tier; weight ValuableWeight
	Minor                // a real stat with little demand; weight MinorWeight
)

func (r Role) String() string {
	switch r {
	case Key:
		return "key"
	case Trash:
		return "trash"
	case Valuable:
		return "valuable"
	case Minor:
		return "minor"
	}
	return "normal"
}

// Weights and defaults (spec "Rules").
const (
	NormalWeight   = 1.0
	KeyWeight      = 2.0
	ValuableWeight = 1.5
	MinorWeight    = 0.5
	// DefaultOpenSlotValue is the worth of an open affix slot in value units
	// (estimator spec 8.3), calibrated on re-fetched listings.
	DefaultOpenSlotValue = 0.3
	// ValuableTierBonus: a valuable mod counts this many tiers better (never
	// better than 1) when the trade search decides whether it is too weak to
	// search; the order of the stats uses the game's tier.
	ValuableTierBonus = 2
	// KeyFactor: theirs rolling a key mod below KeyFactor × yours is not comparable
	// (the search's StatMinFactor).
	KeyFactor = 0.9
	// DirectionDeadband: |Score| at or below it is "about even".
	DirectionDeadband = 0.25
)

// Weight is the comparison weight of role r.
func (r Role) Weight() float64 {
	switch r {
	case Key:
		return KeyWeight
	case Trash:
		return 0
	case Valuable:
		return ValuableWeight
	case Minor:
		return MinorWeight
	}
	return NormalWeight
}

// tierFactors[t] is the value-unit factor of tier t, 1–7 (estimator spec
// 8.2); tier 8 and worse: worstTierFactor; unknown: unknownTierFactor.
var tierFactors = [...]float64{1: 1.0, 2: 0.85, 3: 0.7, 4: 0.55, 5: 0.45, 6: 0.35, 7: 0.25}

const (
	worstTierFactor   = 0.15
	unknownTierFactor = 0.4 // a mod without a tier (implicit, rune, enchant)
)

// TierFactor is the value-unit factor of a mod of tier tier (estimator spec
// 8.2): its value units are its role's Weight × TierFactor. 0 (or less) is
// an unknown tier.
func TierFactor(tier int) float64 {
	switch {
	case tier < 1:
		return unknownTierFactor
	case tier < len(tierFactors):
		return tierFactors[tier]
	}
	return worstTierFactor
}

// FullQuality is the quality the trade site compares defences and physical
// damage at.
const FullQuality = 20

// QualityNorm is v (Armour, Evasion Rating, Energy Shield or physical damage
// shown at quality %) as it would be at FullQuality, as the trade site
// filters and lists it (spec 2026-12-15-hard-stat-fallback-design.md, 7.1):
// v × 120 / (100 + quality) below 20 %, else v.
func QualityNorm(v float64, quality int) float64 {
	if quality >= FullQuality {
		return v
	}
	return v * (100 + FullQuality) / float64(100+max(quality, 0))
}

// Rules classifies mods. The zero value is not useful; use Default, New or
// NewFromLists.
type Rules struct {
	// OpenSlotValue is the worth of one empty prefix/suffix in Score units.
	OpenSlotValue float64

	// user are the patterns of the user's lists, builtin the built-in ones;
	// a user pattern beats a built-in one.
	user, builtin roleLists
}

// roleLists are patterns by role.
type roleLists struct {
	key, trash, valuable, minor, normal []pattern
}

// Precedence within the user's lists (mods.normal carves exceptions out of
// the others) and within the built-in ones (which have no normal list).
var (
	userOrder    = []Role{Normal, Key, Trash, Valuable, Minor}
	builtinOrder = []Role{Key, Trash, Valuable, Minor, Normal}
)

// patterns is l's list of role.
func (l *roleLists) patterns(role Role) []pattern {
	switch role {
	case Key:
		return l.key
	case Trash:
		return l.trash
	case Valuable:
		return l.valuable
	case Minor:
		return l.minor
	}
	return l.normal
}

// role is the first role of order whose list in l has a pattern matching
// text on an item of class; ok is false when none does.
func (l *roleLists) role(class, text string, order []Role) (r Role, ok bool) {
	for _, role := range order {
		if matches(l.patterns(role), class, text) {
			return role, true
		}
	}
	return Normal, false
}

type pattern struct {
	classes []string       // lower-case item classes; none = any item class
	not     bool           // the pattern applies to every class but classes
	text    string         // normalised pattern text
	re      *regexp.Regexp // text compiled ("*" = any run of characters)
}

// appliesTo reports whether p applies to an item of class (lower case).
func (p pattern) appliesTo(class string) bool {
	return len(p.classes) == 0 || slices.Contains(p.classes, class) != p.not
}

var (
	builtinKey = []string{
		"# to Level of all * Skills",
		"Boots: #% increased Movement Speed",
	}
	builtinValuable = []string{
		"#% increased Rarity of Items found",
		"# to Spirit",
		"#% increased Spirit",
		"Gain #% of Damage as Extra * Damage",
	}
	// builtinMinor: real stats with little demand (spec 7.3, from the 73 stat
	// families of 250 real listings).
	builtinMinor = []string{
		"# to Accuracy Rating",
		"# Life Regeneration per second",
		"Leeches #% of Physical Damage as *",
		"Leech #% of Physical Attack Damage as *",
		"Grants # * per Enemy Hit",
		"Gain # * per Enemy Hit with Attacks",
		"#% * Duration of Bleeding on You",
		"#% * Poison Duration on you",
		"#% * Ignite Duration on you",
		"#% * Freeze Duration on you",
		"#% * Chill Duration on you",
		"#% * Shock duration on you",
		"# to Strength",
		"# to Dexterity",
		"# to Intelligence",
		"Companions have *",
		// Flask and charm mods on other items (belts); on a flask or charm
		// they are its own mods.
		"!Life Flasks, Mana Flasks: #% increased Flask *",
		"!Life Flasks, Mana Flasks: Flasks gain # charges per Second",
		"!Life Flasks, Mana Flasks: #% * Flask Charges used",
		"!Charms: #% increased Charm *",
		"!Charms: #% * Charm Charges used",
		"#% of * taken Recouped as *",
		"Recover #% of maximum * on Kill",
		"Causes #% increased Stun Buildup",
		"#% increased Mana Regeneration Rate",
		"Rings: # to Evasion Rating",
		"Amulets: # to Evasion Rating",
		"Belts: # to Armour",
		"Belts: # to Evasion Rating",
	}
	builtinTrash = []string{
		"#% increased Light Radius",
		"Gain # Life per enemy killed",
		"Gain # Mana per enemy killed",
		"# to Stun Threshold",
		"#% increased Stun Threshold",
		"#% * Attribute Requirements",
		"# to # Physical Thorns damage",
	}
)

// compile builds the regexp of a normalised pattern text.
func compile(text string) *regexp.Regexp {
	parts := strings.Split(text, "*")
	for i, s := range parts {
		parts[i] = regexp.QuoteMeta(s)
	}
	re := strings.Join(parts, ".*")
	// A "*" with a space on each side may also match nothing:
	// "# to Level of all * Skills" matches "+1 to Level of all Skills".
	re = strings.ReplaceAll(re, " .* ", "(?: .* | )")
	return regexp.MustCompile("^" + re + "$")
}

var (
	numberRe = regexp.MustCompile(`\d+(?:\.\d+)?`)
	signRe   = regexp.MustCompile(`(^|[\s(])[+-]#`)
	spaceRe  = regexp.MustCompile(`\s+`)
)

// normalize lower-cases text, replaces numbers with "#", drops a sign before a
// number and collapses whitespace.
func normalize(text string) string {
	s := numberRe.ReplaceAllString(strings.ToLower(text), "#")
	s = signRe.ReplaceAllString(s, "$1#")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

// parsePattern reads "Class: text", "Class, Class: text", "!Class, Class:
// text" (every class but these) or "text"; ok is false for an empty or
// meaningless pattern.
func parsePattern(s string) (pattern, bool) {
	s = strings.TrimSpace(s)
	var p pattern
	if c, rest, found := strings.Cut(s, ": "); found && c != "" && !strings.ContainsAny(c, "#*") {
		c, p.not = strings.CutPrefix(strings.TrimSpace(c), "!")
		for _, class := range strings.Split(c, ",") {
			if class = strings.ToLower(strings.TrimSpace(class)); class != "" {
				p.classes = append(p.classes, class)
			}
		}
		if len(p.classes) == 0 {
			return pattern{}, false
		}
		s = rest
	} else if strings.HasSuffix(s, ":") {
		return pattern{}, false
	}
	p.text = normalize(s)
	if strings.Trim(p.text, "*# ") == "" {
		return pattern{}, false
	}
	p.re = compile(p.text)
	return p, true
}

func parseAll(list []string) (out []pattern, bad []string) {
	for _, s := range list {
		if p, ok := parsePattern(s); ok {
			out = append(out, p)
		} else {
			bad = append(bad, s)
		}
	}
	return out, bad
}

var defaultRules = mustNew()

func mustNew() *Rules {
	r, _ := newRules(Lists{}, DefaultOpenSlotValue)
	return r
}

// newRules is the built-in rules extended by the user's lists l.
func newRules(l Lists, openSlotValue float64) (*Rules, []string) {
	r := &Rules{OpenSlotValue: openSlotValue}
	var warnings []string
	add := func(dst *[]pattern, list []string, name string) {
		ps, bad := parseAll(list)
		*dst = append(*dst, ps...)
		for _, b := range bad {
			warnings = append(warnings, fmt.Sprintf("config: mods.%s: ignoring invalid pattern %q", name, b))
		}
	}
	add(&r.builtin.key, builtinKey, "key")
	add(&r.builtin.valuable, builtinValuable, "valuable")
	add(&r.builtin.minor, builtinMinor, "minor")
	add(&r.builtin.trash, builtinTrash, "trash")
	add(&r.user.key, l.Key, "key")
	add(&r.user.valuable, l.Valuable, "valuable")
	add(&r.user.minor, l.Minor, "minor")
	add(&r.user.trash, l.Trash, "trash")
	add(&r.user.normal, l.Normal, "normal")
	return r, warnings
}

// Default returns the built-in rules (spec "Rules").
func Default() *Rules { return defaultRules }

// Lists are the user's pattern lists (config "mods").
type Lists struct {
	Key, Valuable, Minor, Trash, Normal []string
	OpenSlotValue                       float64
}

// NewFromLists returns the built-in rules extended by the key, valuable, minor,
// trash and normal patterns of l, which beat the built-in ones (see Role), and
// l.OpenSlotValue (0 = default). Invalid patterns are skipped and reported in
// warnings.
func NewFromLists(l Lists) (r *Rules, warnings []string) {
	openSlotValue := l.OpenSlotValue
	if openSlotValue < 0 {
		warnings = append(warnings, fmt.Sprintf("config: mods.open_slot_value %v is negative; using the default", openSlotValue))
	}
	if openSlotValue <= 0 {
		openSlotValue = DefaultOpenSlotValue
	}
	r, w := newRules(l, openSlotValue)
	return r, append(warnings, w...)
}

// New is NewFromLists without valuable or minor patterns.
func New(key, trash, normal []string, openSlotValue float64) (r *Rules, warnings []string) {
	return NewFromLists(Lists{Key: key, Trash: trash, Normal: normal, OpenSlotValue: openSlotValue})
}

// matches reports whether a pattern of ps matches text on an item of class.
func matches(ps []pattern, class, text string) bool {
	for _, p := range ps {
		if p.appliesTo(class) && p.re.MatchString(text) {
			return true
		}
	}
	return false
}

// Role classifies a mod's text on an item of itemClass ("Item Class:" value).
// A nil *Rules behaves as Default(). A pattern of the user's lists beats a
// built-in one (so mods.trash can demote a built-in minor mod and mods.normal
// any built-in mod). Within the user's lists normal beats key (so mods.normal
// can carve an exception out of a wider mods.key pattern), key beats trash,
// trash beats valuable and valuable beats minor; within the built-in ones key
// beats trash, trash beats valuable and valuable beats minor.
func (r *Rules) Role(itemClass, text string) Role {
	if r == nil {
		r = Default()
	}
	class, t := strings.ToLower(strings.TrimSpace(itemClass)), normalize(text)
	if t == "" {
		return Normal
	}
	if role, ok := r.user.role(class, t, userOrder); ok {
		return role
	}
	role, _ := r.builtin.role(class, t, builtinOrder)
	return role
}

// gearClasses are the "Item Class:" values of items with prefixes and suffixes.
var gearClasses = map[string]bool{
	"helmets": true, "body armours": true, "gloves": true, "boots": true, "shields": true, "bucklers": true, "foci": true,
	"amulets": true, "rings": true, "belts": true, "quivers": true, "jewels": true,
	"wands": true, "staves": true, "quarterstaves": true, "bows": true, "crossbows": true, "sceptres": true,
	"one hand maces": true, "two hand maces": true, "spears": true, "flails": true, "claws": true, "daggers": true,
	"one hand swords": true, "two hand swords": true, "one hand axes": true, "two hand axes": true, "talismans": true,
	"traps": true, "warstaves": true,
}

// MaxAffixes is how many prefixes and suffixes an item of this class and
// rarity can have; ok is false when unknown (spec "Open slots").
func MaxAffixes(itemClass, rarity string) (prefixes, suffixes int, ok bool) {
	class := strings.ToLower(strings.TrimSpace(itemClass))
	if !gearClasses[class] {
		return 0, 0, false
	}
	switch strings.ToLower(rarity) {
	case "rare":
		if class == "jewels" {
			return 2, 2, true
		}
		return 3, 3, true
	case "magic":
		return 1, 1, true
	}
	return 0, 0, false
}
