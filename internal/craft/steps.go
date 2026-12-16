package craft

import (
	"cmp"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/htc"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
)

// groupOrder is the order of the panel's currency groups (§6.5); Light is a variant of Annulment.
var groupOrder = []Kind{KindExalt, KindChaos, KindAnnul, KindEssence, KindDesecrate, KindDivine, KindReforge}

// Boss omens have a separate offer comparison with different draw assumptions.
var bossOmens = []string{"OmenoftheBlackblooded", "OmenoftheLiege", "OmenoftheSovereign"}

// leftOutEssences add modifiers that are not valued (§4.3).
var leftOutEssences = []string{"Essence of the Abyss", "Essence of the Breach"}

// exaltOmens choose the side an Exalted Orb adds to; version 1 uses them only with both sides open.
var exaltOmens = []string{"OmenofSinistralExaltation", "OmenofDextralExaltation"}

const (
	omenWhittling = "OmenofWhittling"
	omenLight     = "OmenofLight"
	gnawedCap     = 64 // R9: Gnawed bones work up to item level 64
)

// lightStep is our Omen of Light step (R10): the engine's would remove only a modifier from the
// desecrated pool (D2).
var lightStep = htc.Step{Currency: "annul", Omen: omenLight, Name: "Orb of Annulment", OmenName: "Omen of Light"}

// variant is one step the advisor evaluates: an engine step (listed, or withheld for time), our Light
// step, the Divine Orb, or Reforge.
type variant struct {
	kind    Kind
	step    htc.Step
	timeout bool // withheld by the engine with ErrTimeout: a row that took too long

	uses      []Use
	cost      float64
	costKnown bool

	// Set by prepare.
	outs        []prepared
	odds        Odds
	assumed     float64 // the draw's share on estimated weights (htc.Distribution.AssumedShare)
	offers      int     // desecration: draws a bone offers
	mods        int
	tierUnknown bool
	fullSide    string
	unconfirmed bool
	why         Why  // not Valued: the step as a whole cannot be valued (a reroll whose text is not known)
	prepared    bool // outs are built (once per advice; a second valuing pass reuses them)

	// Reforge.
	material  string
	marks     []string
	materials []Material
}

// prepared is one outcome of a variant, turned into the item it leaves.
type prepared struct {
	p          float64
	hyp        *parser.Item // nil: the added text is not known
	key        string       // the memo key of hyp
	removed    string
	added      string
	roll       *htc.Roll
	removedIdx int
	trash      bool // the added modifier is one buyers ignore (modvalue.Trash)
}

type group struct {
	kind Kind
	vars []*variant
}

// kindOf is the group of an engine step; false for a currency version 1 does not use on rares.
func kindOf(s htc.Step) (Kind, bool) {
	switch s.Currency {
	case "exalt":
		return KindExalt, true
	case "chaos":
		return KindChaos, true
	case "annul":
		return KindAnnul, true
	case "perfect-essence":
		return KindEssence, true
	case "desecrate":
		return KindDesecrate, true
	}
	return "", false
}

// itemFacts are what the rules on steps read from the engine's reading.
type itemFacts struct {
	desecrated, crafted int
	desecratedIdx       int // the one desecrated modifier's index in htc.Item.Mods, or -1
	fractured           bool
	prefixFull          bool
	suffixFull          bool
}

func factsOf(it *htc.Item) itemFacts {
	f := itemFacts{desecratedIdx: -1}
	for i, m := range it.Mods {
		if m.Desecrated {
			f.desecrated++
			f.desecratedIdx = i
		}
		if m.Crafted {
			f.crafted++
		}
		f.fractured = f.fractured || m.Fractured
	}
	if f.desecrated != 1 {
		f.desecratedIdx = -1
	}
	f.prefixFull = len(it.Prefixes()) >= it.MaxPrefixes
	f.suffixFull = len(it.Suffixes()) >= it.MaxSuffixes
	return f
}

// catalogue turns the engine's steps into the advisor's groups, applying the rules of §4.3 and §5 that
// remove steps (boss omens, the Abyss and Breach essences, htc's Light, R7, R8, R9, R14), adding our
// Light step (R10), and naming what cannot be used. withheld are the engine's withheld steps: a timed-out
// one is a variant that took too long; the inconsistent ones and timeouts go to --debug.
func catalogue(it *htc.Item, listed []htc.Step, withheld []*htc.StepError) (groups []*group, blocked []Blocked, debug []string) {
	f := factsOf(it)
	whittleBlock, whittleOK := whittling(it.Mods)
	byKind := map[Kind]*group{}
	for _, k := range groupOrder {
		byKind[k] = &group{kind: k}
	}
	sawWhittling := false
	keep := func(s htc.Step) (Kind, bool) {
		k, ok := kindOf(s)
		switch {
		case !ok, slices.Contains(bossOmens, s.Omen), s.Currency == "annul" && s.Omen == omenLight:
			return "", false
		case k == KindEssence && (slices.Contains(leftOutEssences, s.Name) || f.crafted >= it.MaxCrafted):
			return "", false
		case k == KindExalt && slices.Contains(exaltOmens, s.Omen) && (f.prefixFull || f.suffixFull):
			// §4.3: with one side full the plain orb can only add to the other side.
			return "", false
		case k == KindChaos && s.Omen == omenWhittling:
			sawWhittling = true
			return k, whittleOK
		case k == KindDesecrate && (f.desecrated > 0 || s.Strength == "gnawed" && it.Level > gnawedCap):
			return "", false
		}
		return k, true
	}
	for _, s := range listed {
		if k, ok := keep(s); ok {
			byKind[k].vars = append(byKind[k].vars, &variant{kind: k, step: s})
		}
	}
	var timedOut []htc.Step
	for _, se := range withheld {
		if errors.Is(se, htc.ErrNoEffect) {
			continue
		}
		debug = append(debug, se.Error())
		if !errors.Is(se, htc.ErrTimeout) {
			continue
		}
		timedOut = append(timedOut, se.Step)
		if k, ok := keep(se.Step); ok {
			byKind[k].vars = append(byKind[k].vars, &variant{kind: k, step: se.Step, timeout: true})
		}
	}
	if f.desecratedIdx >= 0 {
		byKind[KindAnnul].vars = append(byKind[KindAnnul].vars, &variant{kind: KindLight, step: lightStep})
	}
	for _, k := range groupOrder {
		if len(byKind[k].vars) > 0 {
			groups = append(groups, byKind[k])
		}
	}

	open := !f.prefixFull || !f.suffixFull
	if len(byKind[KindExalt].vars) == 0 && !open {
		blocked = append(blocked, Blocked{ID: NoOpenSlot, Name: "Exalted Orb"})
	}
	blocked = append(blocked, levelTooLow(it, listed, timedOut, withheld)...)
	switch {
	case f.desecrated > 0:
		blocked = append(blocked, Blocked{ID: AlreadyDesecrated})
	case len(byKind[KindDesecrate].vars) == 0 && !open:
		blocked = append(blocked, Blocked{ID: DesecrationNoSlot})
	}
	if f.crafted > 0 && f.crafted >= it.MaxCrafted {
		blocked = append(blocked, Blocked{ID: AlreadyCrafted})
	}
	if sawWhittling && !whittleOK {
		blocked = append(blocked, whittleBlock)
	}
	return groups, blocked, debug
}

// levelTooLow is §9.4's "item level too low" row: a Greater or Perfect Exalted or Chaos Orb of which no
// variant is listed (or timed out), withheld because it does nothing while the base orb with the same
// omen is listed. One row per orb.
func levelTooLow(it *htc.Item, listed, timedOut []htc.Step, withheld []*htc.StepError) []Blocked {
	type orb struct{ currency, strength string }
	has := map[orb]bool{}
	base := map[[2]string]bool{} // (currency, omen) listed at the base strength
	for _, s := range listed {
		has[orb{s.Currency, s.Strength}] = true
		if s.Strength == "" {
			base[[2]string{s.Currency, s.Omen}] = true
		}
	}
	for _, s := range timedOut {
		has[orb{s.Currency, s.Strength}] = true
	}
	var out []Blocked
	for _, currency := range []string{"exalt", "chaos"} {
		for _, st := range []struct {
			strength string
			floor    int
		}{{"greater", greaterFloor}, {"perfect", perfectFloor}} {
			if has[orb{currency, st.strength}] {
				continue
			}
			for _, se := range withheld {
				s := se.Step
				if s.Currency == currency && s.Strength == st.strength && errors.Is(se, htc.ErrNoEffect) && base[[2]string{currency, s.Omen}] {
					out = append(out, Blocked{ID: LevelTooLow, Name: s.Name, Floor: st.floor, Level: it.Level})
					break
				}
			}
		}
	}
	return out
}

// sortBlocked puts the rows in §9.4's order.
func sortBlocked(b []Blocked) {
	slices.SortStableFunc(b, func(x, y Blocked) int { return cmp.Compare(x.ID, y.ID) })
}

// reforge is the Reforge step, or why it cannot be used (R15–R19): an item with a fractured modifier
// is not suggested (R18, checked first); then the plain modifiers the Valuer finds replaceable (R19);
// then the slot's materials, the base material naming the step. ok is false when it cannot be used; b
// is then the row that says why (zero for a slot with no material).
func reforge(p *parser.Item, it *htc.Item, replaceable []int) (v *variant, b Blocked, ok bool) {
	if p.FracturedItem || factsOf(it).fractured {
		return nil, Blocked{ID: ReforgeFractured}, false
	}
	marks := plainMarks(p, it, replaceable)
	if len(marks) == 0 {
		return nil, Blocked{ID: NothingToMark}, false
	}
	mats, b, ok := materials(it.Category, it.Level)
	if !ok {
		return nil, b, false
	}
	return &variant{kind: KindReforge, odds: OddsNone, material: mats[0].Name, marks: marks, materials: mats}, Blocked{}, true
}

// plainMarks are the lines of the replaceable header groups that are plain explicit modifiers: no
// fractured, desecrated or crafted one (R19), each header once.
func plainMarks(p *parser.Item, it *htc.Item, headers []int) []string {
	flagged := map[int]bool{}
	for _, m := range it.Mods {
		if m.Fractured || m.Desecrated || m.Crafted {
			flagged[m.Header] = true
		}
	}
	var out []string
	seen := map[int]bool{}
	for _, h := range headers {
		if h <= 0 || seen[h] || flagged[h] {
			continue
		}
		seen[h] = true
		var lines []string
		plain := true
		for _, m := range p.Mods {
			if m.Header != h {
				continue
			}
			plain = plain && m.Type == parser.ModExplicit && (m.Affix == parser.AffixPrefix || m.Affix == parser.AffixSuffix)
			lines = append(lines, m.Text)
		}
		if plain && len(lines) > 0 {
			out = append(out, strings.Join(lines, "\n"))
		}
	}
	return out
}

// prepare turns every outcome of an engine step (or our Light step) into the item it leaves.
func prepare(v *variant, d *htc.Distribution, p *parser.Item, it *htc.Item, rules *modvalue.Rules, cache rollCache) {
	f := factsOf(it)
	switch {
	case v.kind == KindLight:
		v.odds = OddsExact
		d = &htc.Distribution{Outcomes: []htc.Outcome{{P: 1, Removed: f.desecratedIdx}}, Exclusive: true}
	case v.kind == KindDesecrate:
		v.odds, v.offers = OddsOffers, d.Offers
	case !(d.AssumedShare <= RoughShare+1e-9) || !d.Exclusive: // Revision 8: within 1e-9 is exact, NaN rough
		v.odds = OddsRough
	default:
		v.odds = OddsExact
	}
	v.assumed = d.AssumedShare
	if v.kind == KindDesecrate && v.step.Omen == "" {
		switch {
		case f.prefixFull && !f.suffixFull:
			v.fullSide = "prefix"
		case f.suffixFull && !f.prefixFull:
			v.fullSide = "suffix"
		}
	}
	hkind := v.kind
	if hkind == KindLight {
		hkind = KindAnnul
	}
	added, removed := map[string]bool{}, map[int]bool{}
	v.outs = make([]prepared, 0, len(d.Outcomes))
	for _, o := range d.Outcomes {
		hyp, rem, add, ok := hypotheticalWith(cache, p, it, hkind, o)
		pr := prepared{p: o.P, removed: rem, added: add, roll: o.Added, removedIdx: o.Removed}
		if ok {
			pr.hyp, pr.key = hyp, memoKey(hyp)
		}
		if o.Added != nil {
			added[o.Added.ModID] = true
			pr.trash = add != "" && trash(rules, p.Class, add)
			v.tierUnknown = v.tierUnknown || v.kind == KindEssence && o.Added.Tier == 0
		}
		if o.Removed >= 0 {
			removed[o.Removed] = true
		}
		v.outs = append(v.outs, pr)
	}
	v.mods = len(added)
	if v.kind == KindAnnul || v.kind == KindLight {
		v.mods = len(removed)
	}
}

// seed is the Divine Orb's constant PCG seed: the same item always gets the same samples (§6.4).
const seed1, seed2 = 0x5eed, 0xc0ffee

// divine is the Divine Orb step (§6.4), or nil when the copy has no range to reroll. R13: on an item
// with a fractured or desecrated modifier what it does is not confirmed.
func divine(p *parser.Item, it *htc.Item) *variant {
	n := 0
	for _, m := range p.Mods {
		if rerolled(m) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	f := factsOf(it)
	return &variant{kind: KindDivine, step: htc.Step{Name: "Divine Orb"}, unconfirmed: f.fractured || f.desecrated > 0, mods: n}
}

// prepareDivine draws the Divine Orb's samples, each an item with every rerolled value drawn anew;
// a sample's added text is its changed lines.
func prepareDivine(v *variant, p *parser.Item) {
	v.odds = OddsExact
	rng := rand.New(rand.NewPCG(seed1, seed2))
	v.outs = make([]prepared, 0, DivineSamples)
	for range DivineSamples {
		h, ok := reroll(p, rng)
		if !ok {
			v.why, v.outs = TextNotKnown, nil
			return
		}
		var changed []string
		for i := range h.Mods {
			if h.Mods[i].Text != p.Mods[i].Text {
				changed = append(changed, h.Mods[i].Text)
			}
		}
		v.outs = append(v.outs, prepared{p: 1.0 / DivineSamples, hyp: h, key: memoKey(h), added: strings.Join(changed, "\n"), removedIdx: -1})
	}
}

// qualityClasses are the categories whose quality buyers read as 20% (armour and martial weapons,
// spec §9.4 and §14.3).
var qualityClasses = []string{"Body_Armours", "Boots", "Gloves", "Helmets", "Bucklers", "Crest_Shields", "Targes", "Tower_Shields",
	"Bows", "Crossbows", "Daggers", "OneHand_Maces", "OneHand_Swords", "Quarterstaves", "Spears", "TwoHand_Maces", "TwoHand_Swords"}

// trash: every line of the added modifier is one buyers ignore.
func trash(rules *modvalue.Rules, class, text string) bool {
	for _, l := range strings.Split(text, "\n") {
		if rules.Role(class, l) != modvalue.Trash {
			return false
		}
	}
	return true
}

// memoKey identifies an item for the value memo: its modifier lines, sorted (spec §6.2), each with its
// kind and tier, which the estimator reads.
func memoKey(h *parser.Item) string {
	lines := make([]string, 0, len(h.Mods))
	for _, m := range h.Mods {
		lines = append(lines, string(m.Type)+"|"+string(m.Affix)+"|"+strconv.Itoa(m.Tier)+"|"+m.Text)
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}
