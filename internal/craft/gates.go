package craft

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// itemGate is the verdict the parser item decides alone, before the engine reads it: the item's flags
// (V1–V5), its rarity (V11, R5) and a pending Forgemark (V13).
func itemGate(p *parser.Item) (Verdict, bool) {
	switch {
	case p.Mirrored:
		return Verdict{ID: VMirrored}, true
	case p.Sanctified:
		return Verdict{ID: VSanctified}, true
	case p.Unmodifiable:
		return Verdict{ID: VUnmodifiable}, true
	case p.Unidentified:
		return Verdict{ID: VUnidentified}, true
	case p.TwiceCorrupted:
		return Verdict{ID: VTwiceCorrupted}, true
	case p.Corrupted:
		return Verdict{ID: VCorrupted}, true
	case pendingForgemark(p):
		return Verdict{ID: VNoAdvice, Reason: PendingForgemark}, true
	case finishOnly(p):
		return Verdict{ID: VFinishing}, true
	case p.Rarity != parser.RarityRare && p.Rarity != parser.RarityNormal && p.Rarity != parser.RarityMagic:
		return Verdict{ID: VRarity, Text: strings.ToLower(string(p.Rarity))}, true
	}
	return Verdict{}, false
}

func pendingForgemark(p *parser.Item) bool {
	for _, m := range p.Mods {
		for _, l := range strings.Split(m.Text, "\n") {
			if trade.IsPlaceholder(l) {
				return true
			}
		}
	}
	return false
}

// engineFailure is the verdict when the engine could not be built, or could not read the item or
// list its steps: a timeout asks to try again; anything else could not be loaded.
func engineFailure(err error) Verdict {
	if errors.Is(err, htc.ErrTimeout) {
		return Verdict{ID: VNoAdvice, Reason: EngineTimeout}
	}
	return Verdict{ID: VNoAdvice, Reason: EngineMissing}
}

// serlesLine is the rune line of Serle's Triumph.
var serlesLine = regexp.MustCompile(`(?i)\b(prefix|suffix) modifiers? allowed\b`)

// readGate is the verdict the engine's reading decides, in the order of spec §4.2's table: a
// base the data does not know (V12), a plain copy, modifiers the reading could not settle, a
// line that may change the limits, Serle's Triumph (R6, ours), then any other refusal. reasons
// are the refusal's, for --debug.
func readGate(p *parser.Item, it *htc.Item, known bool) (v Verdict, reasons []string, stop bool) {
	var refusal *htc.RefusalError
	err := it.Craftable()
	if errors.As(err, &refusal) {
		reasons = slices.Clone(refusal.Reasons)
	} else if err != nil {
		reasons = []string{err.Error()}
	}
	if it.BaseID == "" {
		// The class is known but not this base: say so by name; else no advice for the class.
		if base := cmpOr(it.BaseName, p.BaseType); known && base != "" {
			return Verdict{ID: VNoAdvice, Reason: BaseNotKnown, Text: base}, reasons, true
		}
		return Verdict{ID: VClass, Text: p.Class}, reasons, true
	}
	if !it.Advanced && p.Rarity != parser.RarityNormal {
		if len(reasons) == 0 {
			reasons = []string{"the copy has no modifier headers"}
		}
		return Verdict{ID: VNoAdvice, Reason: PlainCopy}, reasons, true
	}
	n := len(it.Unresolved) + len(it.Ambiguous) + len(p.Dropped)
	for _, m := range it.Mods {
		if m.Sanctified {
			n++
		}
	}
	if n > 0 {
		return Verdict{ID: VNoAdvice, Reason: Unidentified, N: n}, reasons, true
	}
	if len(it.UnreadEffects) > 0 {
		return Verdict{ID: VNoAdvice, Reason: SlotsUncertain, Text: it.UnreadEffects[0]}, reasons, true
	}
	if slices.Contains(it.Runes, "serles-triumph") {
		line := "Serle's Triumph"
		for _, m := range p.Mods {
			if m.Type == parser.ModRune && serlesLine.MatchString(m.Text) {
				line = m.Text
				break
			}
		}
		return Verdict{ID: VNoAdvice, Reason: SlotsUncertain, Text: line}, reasons, true
	}
	if err != nil {
		text := err.Error()
		if len(reasons) > 0 {
			text = reasons[0]
		}
		return Verdict{ID: VNoAdvice, Reason: Refused, Text: reasonText(text)}, reasons, true
	}
	return Verdict{}, nil, false
}

// reasonText fits an engine reason into "No craft advice: {reason}.": first letter lower-cased, no
// trailing period.
func reasonText(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), ".")
	if s == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

// whittling is R14: Omen of Whittling is offered only when, among all the item's modifiers (fractured
// ones included), exactly one has the lowest level and it is a plain modifier. Otherwise what Whittling
// does is not confirmed, and b says why.
func whittling(mods []htc.Placed) (b Blocked, ok bool) {
	if len(mods) == 0 {
		return Blocked{}, false
	}
	low := mods[0].ItemLevel
	for _, m := range mods[1:] {
		low = min(low, m.ItemLevel)
	}
	var lowest []htc.Placed
	for _, m := range mods {
		if m.ItemLevel == low {
			lowest = append(lowest, m)
		}
	}
	if len(lowest) > 1 {
		return Blocked{ID: WhittlingTied}, false
	}
	switch m := lowest[0]; {
	case m.Desecrated:
		return Blocked{ID: WhittlingLowest, What: "desecrated"}, false
	case m.Crafted:
		return Blocked{ID: WhittlingLowest, What: "crafted"}, false
	case m.Fractured:
		return Blocked{ID: WhittlingLowest, What: "fractured"}, false
	}
	return Blocked{}, true
}

// These floors apply to the modifier revealed at the bench.
const (
	greaterFloor = 35
	perfectFloor = 50
	// The level cap is on the basic material, not the higher grades.
	lowLevelCap = 64
)

// slotMaterials are the Forgemark materials of each slot class (R15, spec §5 "Slot classes").
var slotMaterials = map[string][3]string{
	"iron": {"Crimson Iron", "Sanguine Iron", "Sovereign Iron"},
	"hide": {"Scarlet Hide", "Incurable Hide", "Undying Hide"},
	"gold": {"Vermilion Gold", "Auric Gold", "Eternal Gold"},
}

// slotClass is the material class of an engine category; "" for none (Tablets, no base).
func slotClass(category string) string {
	switch category {
	case "":
		return ""
	case "Bows", "Crossbows", "Daggers", "OneHand_Maces", "OneHand_Swords", "Quarterstaves", "Quivers", "Sceptres",
		"Spears", "Staves", "TwoHand_Maces", "TwoHand_Swords", "Wands":
		return "iron"
	case "Amulets", "Rings":
		return "gold"
	case "Tablets":
		return ""
	}
	return "hide" // armour, shields, foci, belts
}

// materials returns the grades whose modifier floors fit this item.
func materials(category string, level int) (mats []Material, b Blocked, ok bool) {
	return slotGrades(slotClass(category), level)
}

func slotGrades(class string, level int) (mats []Material, b Blocked, ok bool) {
	names, supported := slotMaterials[class]
	if !supported {
		return nil, Blocked{}, false
	}
	if level <= lowLevelCap {
		mats = append(mats, Material{Name: names[0]})
	}
	if level >= greaterFloor {
		mats = append(mats, Material{Name: names[1], Floor: greaterFloor})
	}
	if level >= perfectFloor {
		mats = append(mats, Material{Name: names[2], Floor: perfectFloor})
	}
	return mats, Blocked{}, true
}

// classKnown reports whether the crafting data has a base of the item's class (htc.Item.ClassKnown,
// Revision 6).
func classKnown(it *htc.Item) bool { return it.ClassKnown }
