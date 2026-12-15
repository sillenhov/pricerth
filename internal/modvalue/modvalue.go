// Package modvalue classifies mods by how much they matter for pricing: key
// mods (mandatory when comparing, e.g. gem levels), trash mods (worth less
// than an open slot, e.g. Light Radius) and normal mods, and knows how many
// prefixes and suffixes an item can have. See
// docs/superpowers/specs/2026-12-13-mod-value-design.md.
//
// CONTRACT FILE — written by the controller. Workers may add, never rename or
// remove. Function bodies marked STUB are implemented by the backend worker.
package modvalue

import (
	"fmt"
	"regexp"
	"strings"
)

// Role is how much a mod matters for pricing.
type Role int

const (
	Normal Role = iota // weight NormalWeight
	Key                // mandatory when comparing; weight KeyWeight
	Trash              // worth less than an open slot; weight 0
)

func (r Role) String() string {
	switch r {
	case Key:
		return "key"
	case Trash:
		return "trash"
	}
	return "normal"
}

// Weights and defaults (spec "Rules").
const (
	NormalWeight         = 1.0
	KeyWeight            = 2.0
	DefaultOpenSlotValue = 0.5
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
	}
	return NormalWeight
}

// Rules classifies mods. The zero value is not useful; use Default or New.
type Rules struct {
	// OpenSlotValue is the worth of one empty prefix/suffix in Score units.
	OpenSlotValue float64

	key, trash, normal []pattern
}

type pattern struct {
	class string         // "" = any item class
	text  string         // normalised pattern text
	re    *regexp.Regexp // text compiled ("*" = any run of characters)
}

var (
	builtinKey = []string{
		"# to Level of all * Skills",
		"Boots: #% increased Movement Speed",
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

// parsePattern reads "Class: text" or "text"; ok is false for an empty or
// meaningless pattern.
func parsePattern(s string) (pattern, bool) {
	s = strings.TrimSpace(s)
	var class string
	if c, rest, found := strings.Cut(s, ": "); found && c != "" && !strings.ContainsAny(c, "#*") {
		class, s = strings.ToLower(strings.TrimSpace(c)), rest
	} else if strings.HasSuffix(s, ":") {
		return pattern{}, false
	}
	text := normalize(s)
	if strings.Trim(text, "*# ") == "" {
		return pattern{}, false
	}
	return pattern{class: class, text: text, re: compile(text)}, true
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
	r, _ := newRules(builtinKey, builtinTrash, nil, nil, nil, DefaultOpenSlotValue)
	return r
}

func newRules(key, trash, extraKey, extraTrash, normal []string, openSlotValue float64) (*Rules, []string) {
	r := &Rules{OpenSlotValue: openSlotValue}
	var warnings []string
	add := func(dst *[]pattern, list []string, name string) {
		ps, bad := parseAll(list)
		*dst = append(*dst, ps...)
		for _, b := range bad {
			warnings = append(warnings, fmt.Sprintf("config: mods.%s: ignoring invalid pattern %q", name, b))
		}
	}
	add(&r.key, key, "key")
	add(&r.trash, trash, "trash")
	add(&r.key, extraKey, "key")
	add(&r.trash, extraTrash, "trash")
	add(&r.normal, normal, "normal")
	return r, warnings
}

// Default returns the built-in rules (spec "Rules").
func Default() *Rules { return defaultRules }

// New returns the built-in rules extended by key and trash patterns, with
// normal patterns removing mods from both, and openSlotValue (0 = default).
// Invalid patterns are skipped and reported in warnings.
func New(key, trash, normal []string, openSlotValue float64) (r *Rules, warnings []string) {
	if openSlotValue < 0 {
		warnings = append(warnings, fmt.Sprintf("config: mods.open_slot_value %v is negative; using the default", openSlotValue))
	}
	if openSlotValue <= 0 {
		openSlotValue = DefaultOpenSlotValue
	}
	r, w := newRules(builtinKey, builtinTrash, key, trash, normal, openSlotValue)
	return r, append(warnings, w...)
}

func (r *Rules) matches(ps []pattern, class, text string) bool {
	for _, p := range ps {
		if p.class != "" && p.class != class {
			continue
		}
		if p.re.MatchString(text) {
			return true
		}
	}
	return false
}

// Role classifies a mod's text on an item of itemClass ("Item Class:" value).
// A nil *Rules behaves as Default(). A "normal" pattern beats key, key beats
// trash.
func (r *Rules) Role(itemClass, text string) Role {
	if r == nil {
		r = Default()
	}
	class, t := strings.ToLower(strings.TrimSpace(itemClass)), normalize(text)
	switch {
	case t == "":
		return Normal
	case r.matches(r.normal, class, t):
		return Normal
	case r.matches(r.key, class, t):
		return Key
	case r.matches(r.trash, class, t):
		return Trash
	}
	return Normal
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
