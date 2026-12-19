package price

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/gamedata"
	"pricerth/internal/modvalue"
	"pricerth/internal/numfmt"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// Value units (estimator spec docs/superpowers/specs/2026-12-15-hard-stat-fallback-design.md,
// section 8.2): an item's profile maps a stat key to an amount and a number of
// units, 1 unit being one tier-1 normal mod.
const (
	// DefenceUnits is shared equally by the defences on most armour.
	DefenceUnits = 2.0
	// A high-end evasion and energy shield rare chest needs both ratings close.
	// A loss of 10% on both puts a listing outside CloseDeficit even
	// with identical suffixes. See docs/pricing.md for the sample.
	evasionShieldUnits = 14.0
	// DPSUnits are the units of a weapon's total DPS, compared by log ratio
	// (spec 9.9: a weapon's price follows about the tenth power of its DPS;
	// 16 units at the default slope SlopeThin is 10^(0.25 × 16 × ln x) =
	// x^9.2).
	DPSUnits = 16.0
	// UniqueDPSUnits are the units of a unique weapon's total DPS (by the same log ratio),
	// priced at the fitted slope like any key: spec 9.9's measurement excluded uniques.
	UniqueDPSUnits = 3.0
)

// dpsKey is the profile key of a weapon's total DPS.
const dpsKey = "dps"

// keyValue is one key of a profile: the amount the item has, the units it is
// worth, the strongest role of the mods giving it units, the text of the
// first mod that fed it (for the gap's wording) and the key's text with "#"
// for its amount (the pseudo total's trade text, or the mod's text; for the
// drivers).
type keyValue struct {
	Amount, Units float64
	Role          modvalue.Role
	Label         string
	Text          string
	// Flag: the key's lines have no number (or only one fixed in the stat's text): Amount 1 says
	// it is there (spec 8.3).
	Flag bool
	// Nums are the numbers of the key's lines summed place by place when
	// they have two or more ("Adds 3 to 66": 3, 66); nil otherwise.
	Nums []float64
	// Fixed: the DPS key of a non-unique weapon, whose units are priced at DPSSlope, not at the
	// fitted slope (spec 8.5).
	Fixed bool
}

// profile is an item's value: stat key → amount and units. The open slots
// (when known) are under openSlotsKey: Amount = how many, Units = the worth
// of one (the user's item; see slotValue).
type profile map[string]keyValue

// openSlotsKey holds the open slots in a profile; no stat key has a space.
const openSlotsKey = "open slots"

// socketsKey holds the sockets above the class maximum in a profile: Amount = how many, Units =
// SocketUnits × Amount.
const socketsKey = "extra sockets"

// SocketUnits is the worth of one socket above the class maximum (trade.ExtraSockets) in value
// units: one more socket than the class takes cannot be added to any item, and listings with one
// ask a different price.
const SocketUnits = 1.5

// pseudoKeys are the profile keys of the pseudo totals (spec 8.2's table);
// other totals use their id without the "pseudo." prefix.
var pseudoKeys = map[string]string{
	"pseudo.pseudo_total_elemental_resistance": "eleres",
	"pseudo.pseudo_total_chaos_resistance":     "chaosres",
	"pseudo.pseudo_total_strength":             "str",
	"pseudo.pseudo_total_dexterity":            "dex",
	"pseudo.pseudo_total_intelligence":         "int",
	"pseudo.pseudo_total_life":                 "life",
	"pseudo.pseudo_total_mana":                 "mana",
}

// defenceProps are the defences of an armour piece, in key order.
var defenceProps = []string{"Armour", "Evasion Rating", "Energy Shield"}

// reducedRe matches the words that make a line a reduction.
var reducedRe = regexp.MustCompile(`(?i)\b(?:reduced|less)\b`)

// tierFactor is the factor of a tier like "P5" / "S2" (modvalue.TierFactor);
// that of an unknown tier without one.
func tierFactor(tier string) float64 {
	n := 0
	if len(tier) >= 2 {
		n, _ = strconv.Atoi(tier[1:])
	}
	return modvalue.TierFactor(n)
}

// itemKind says whether s (of item class class) is an armour piece valued by
// its defences and a weapon valued by its DPS. An unknown class is judged by
// the properties: defences or a total DPS.
func itemKind(s *ItemSummary, class string) (armour, weapon bool) {
	hasDPS := propOf(s, PropTotalDPS) > 0
	if cat := gamedata.ClassCategory(class); cat != "" {
		return strings.HasPrefix(cat, "armour."), strings.HasPrefix(cat, "weapon.") && hasDPS
	}
	for _, name := range defenceProps {
		if propOf(s, name) > 0 {
			armour = true
		}
	}
	return armour, hasDPS
}

// propValue is s's property name, 0 when absent.
func propOf(s *ItemSummary, name string) float64 {
	for _, p := range s.Props {
		if p.Name == name {
			return p.Value
		}
	}
	return 0
}

// statKey is a stat id without its domain prefix: explicit, implicit,
// desecrated … lines of one stat share it.
func statKey(id string) string {
	if _, rest, ok := strings.Cut(id, "."); ok {
		return rest
	}
	return id
}

// strongerRole orders roles for a key: key > valuable > normal > minor.
func strongerRole(a, b modvalue.Role) modvalue.Role {
	rank := func(r modvalue.Role) int {
		switch r {
		case modvalue.Key:
			return 3
		case modvalue.Valuable:
			return 2
		case modvalue.Minor:
			return 0
		}
		return 1
	}
	if rank(b) > rank(a) {
		return b
	}
	return a
}

// defenceWeight increases sensitivity only where both ratings matter.
// Use the ordinary weight below half the high-end band, then interpolate
// to it continuously. One small flat mod on a pure ES robe is not a hybrid.
func defenceWeight(s *ItemSummary, class string) float64 {
	if s.Rarity != string(parser.RarityRare) || gamedata.ClassCategory(class) != "armour.chest" || propOf(s, "Armour") > 0 {
		return DefenceUnits
	}
	band := min(propOf(s, "Evasion Rating")/1000, propOf(s, "Energy Shield")/300)
	share := max(0, min(1, 2*band-1))
	return DefenceUnits + (evasionShieldUnits-DefenceUnits)*share
}

// profileOf is the value profile of s, an item of class class ("" = judge
// armour and weapons by the properties). See spec 8.2:
//   - mods feed keys by the search's pseudo-total table (stats.PseudoContributions),
//     sharing units across direct totals only; other mods feed
//     their stat id without the domain;
//   - a mod's units are its role's weight × its tier factor; trash, pending
//     Forgemark placeholders and mods without a stat id give nothing;
//   - on a rare or magic item a stat whose lines are reductions ("reduced",
//     "less") is valued by the size of the reduction;
//   - armour: each defence is a key (shared weight), its local defence
//     mods left out; weapons: total DPS (DPSUnits), local damage mods left out.
func profileOf(s *ItemSummary, class string) profile {
	p := profile{}
	if s == nil {
		return p
	}
	armour, weapon := itemKind(s, class)
	if armour {
		var defs []string
		for _, name := range defenceProps {
			if propOf(s, name) > 0 {
				defs = append(defs, name)
			}
		}
		units := defenceWeight(s, class)
		for _, name := range defs {
			p["def:"+name] = keyValue{Amount: propOf(s, name), Units: units * s.weight(name) / float64(len(defs)), Label: name}
		}
	}
	if weapon {
		kv := keyValue{Amount: propOf(s, PropTotalDPS), Units: DPSUnits * s.weight(PropTotalDPS), Label: PropTotalDPS, Fixed: true}
		if s.Rarity == string(parser.RarityUnique) {
			kv.Units, kv.Fixed = UniqueDPSUnits, false
		}
		p[dpsKey] = kv
	}

	reduced := map[string]string{} // stat keys with a reduction line → its text with "#"
	numbers := map[string]int{}    // how many numbers the key's lines have; -1: they differ
	numbered := map[string]bool{}  // keys with a line whose value is not 0
	for _, m := range s.Mods {
		switch {
		case m.Role == modvalue.Trash, m.StatID == "", trade.IsPlaceholder(m.Text),
			isLocalLine(m.Text, armour, weapon):
			continue
		}
		units := m.Role.Weight() * tierFactor(m.Tier)
		parts := stats.PseudoContributions(m.Text, armour)
		if len(s.weights) > 0 {
			if w := s.weight(filterModID(m)); w != 1 {
				// Compare an individually weighted fire resistance with fire
				// resistance, even when the ordinary model pools all elements.
				parts = nil
				units *= w
			}
		}
		flag := false
		if len(parts) == 0 {
			key := statKey(m.StatID)
			parts = []stats.PseudoPart{{ID: key, Value: m.Value, Direct: true}}
			flag = m.Value == 0
			if reducedRe.MatchString(m.Text) && reduced[key] == "" {
				reduced[key] = amountTemplate(m.Text)
			}
			kv := p[key]
			kv.Nums, numbers[key] = addNumbers(kv.Nums, numbers[key], m.Text)
			p[key] = kv
		}
		// Share one modifier's weight between its direct benefits. Otherwise
		// a Fire + Chaos roll gives no weight at all to the Chaos total.
		// Secondary effects (such as mana from intelligence) add no weight.
		direct := 0
		for _, part := range parts {
			if part.Direct {
				direct++
			}
		}
		for _, part := range parts {
			key := part.ID
			if k, ok := pseudoKeys[part.ID]; ok {
				key = k
			} else {
				key = strings.TrimPrefix(key, "pseudo.")
			}
			kv := p[key]
			if kv.Label == "" || !flag && kv.Flag {
				kv.Label, kv.Text = m.Text, amountTemplate(m.Text)
				if part.Text != "" {
					kv.Text = part.Text
				}
			}
			// A key is a flag (amount 1) only while none of its lines has a number; beside a
			// numbered line a value-0 line is ignored.
			switch {
			case flag:
				if !numbered[key] {
					kv.Flag, kv.Amount = true, 1
				}
			default:
				if kv.Flag {
					kv.Flag, kv.Amount = false, 0
				}
				numbered[key] = true
				kv.Amount += part.Value
			}
			if part.Direct {
				// The role comes only from the mods giving the key units.
				if kv.Units == 0 {
					kv.Role = m.Role
				} else {
					kv.Role = strongerRole(kv.Role, m.Role)
				}
				kv.Units += units * s.weight(part.ID) / float64(direct)
			}
			p[key] = kv
		}
	}
	for key, text := range reduced {
		kv := p[key]
		if kv.Amount >= 0 {
			continue
		}
		kv.Text = text // a net reduction reads as one (the drivers)
		if s.Rarity != string(rarityUnique) {
			kv.Amount = -kv.Amount
		}
		p[key] = kv
	}
	for key, n := range numbers {
		if n < 2 {
			kv := p[key]
			kv.Nums = nil
			p[key] = kv
		}
	}
	if s.SlotsKnown && !s.Fixed && !s.Corrupted && !s.Uncertain {
		p[openSlotsKey] = keyValue{Amount: float64(s.OpenPrefixes + s.OpenSuffixes), Units: slotValue(s), Label: "open slot"}
	}
	if n := float64(extraSockets(s, class)); n > 0 {
		p[socketsKey] = keyValue{Amount: n, Units: SocketUnits * n, Label: "Sockets"}
	}
	return p
}

// extraSockets is how many of s's sockets are above the maximum of class
// (0 when the class is not known: Compare without one).
func extraSockets(s *ItemSummary, class string) int {
	if class == "" {
		return 0
	}
	return trade.ExtraSockets(class, s.Sockets)
}

// addNumbers adds the numbers of text place by place to sums; count is how
// many numbers the key's lines had so far (0: none yet, -1: they differ).
func addNumbers(sums []float64, count int, text string) ([]float64, int) {
	var nums []float64
	for _, n := range modNumberRe.FindAllString(text, -1) {
		v, _ := strconv.ParseFloat(strings.TrimPrefix(n, "+"), 64)
		nums = append(nums, math.Abs(v))
	}
	switch {
	case count < 0:
		return nil, -1
	case count == 0:
		return nums, len(nums)
	case count != len(nums):
		return nil, -1
	}
	for i := range sums {
		sums[i] += nums[i]
	}
	return sums, count
}

// rarityUnique is the Rarity of a unique item summary.
const rarityUnique = "Unique"

// slotValue is the worth of one open slot of s: its OpenSlotValue, else the
// default.
func slotValue(s *ItemSummary) float64 {
	if s.OpenSlotValue > 0 {
		return s.OpenSlotValue
	}
	return modvalue.DefaultOpenSlotValue
}

// units is the total units of p (the open slots not counted).
func (p profile) units() float64 {
	t := 0.0
	for _, k := range slices.Sorted(maps.Keys(p)) { // one order: the same sum every time
		if k != openSlotsKey {
			t += p[k].Units
		}
	}
	return t
}

// Comparing a listing with the user's item in value units (spec 8.3).
const (
	// SameDeficit: a listing lacking at most this many units is as good as
	// the user's item; CloseDeficit: at most this many, slightly worse.
	SameDeficit  = 0.5
	CloseDeficit = 1.25
	// BetterSurplus: a listing with at most SameDeficit and a net surplus of
	// at least this many units is better.
	BetterSurplus = 0.5
	// LikeDistance: a listing with D + P at most this is "like yours".
	LikeDistance = 1.0
	// gapWidth is the most characters a gap has.
	gapWidth = 28
	// gapMinUnits: a difference below this many units is not worth naming.
	gapMinUnits = 0.1
	// unitEpsilon absorbs float noise in the unit thresholds.
	unitEpsilon = 1e-9
)

// valuePart is one key's term of a comparison: c units (negative: the
// listing has less).
type valuePart struct {
	key              string
	c                float64
	only             float64 // the listing-only units in c, before SurplusWeight
	mine, theirs     keyValue
	inMine, inTheirs bool
}

// valueParts are the terms of comparing the listing's profile theirs with
// the user's mine, by key in sorted order (spec 8.3):
//   - a key of the user's with units u and amount x > 0: u × clamp(l/x − 1, −1, 1),
//     l = the listing's amount (0 when absent); the DPS key by log ratio,
//     u × ln(l/x), and −u when the listing has no DPS (spec 9.9);
//   - a key the user's item has with amount x > 0 but no units (only derived
//     there) and the listing has with units u′ and amount l:
//     u′ × max(0, 1 − x/l);
//   - a key only the listing has (absent from the user's profile, or a key
//     of the user's whose lines net to 0 or less): SurplusWeight × its units;
//   - open slots, both known: slot × (theirs − mine);
//   - sockets above the class maximum: SocketUnits × (theirs − mine).
func valueParts(mine, theirs profile) []valuePart {
	var local [32]string
	keys := local[:0]
	for k := range mine {
		keys = append(keys, k)
	}
	for k := range theirs {
		if _, ok := mine[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	out := make([]valuePart, 0, len(keys))
	for _, k := range keys {
		x, inMine := mine[k]
		l, inTheirs := theirs[k]
		vp := valuePart{key: k, mine: x, theirs: l, inMine: inMine, inTheirs: inTheirs}
		switch {
		case k == openSlotsKey:
			if inMine && inTheirs {
				vp.c = x.Units * (l.Amount - x.Amount)
			}
		case k == socketsKey:
			vp.c = SocketUnits * (l.Amount - x.Amount) // either side may have none
		case x.Units > 0 && x.Amount <= 0:
			// Lines netting to 0 or less: the user's item does not have the stat, so a listing
			// that has it has it beyond.
			if inTheirs && l.Units > 0 && l.Amount > 0 {
				vp.c, vp.only = SurplusWeight*l.Units, l.Units
			}
		case k == dpsKey && x.Units > 0 && x.Amount > 0:
			vp.c = dpsPart(x, l)
		case x.Units > 0 && x.Amount > 0:
			vp.c = relativeUnits(x, l)
		case inMine && x.Units == 0 && x.Amount > 0 && l.Units > 0 && l.Amount > 0:
			vp.c = l.Units * max(0, 1-x.Amount/l.Amount)
		case !inMine && inTheirs && l.Units > 0:
			vp.c, vp.only = SurplusWeight*l.Units, l.Units
		}
		out = append(out, vp)
	}
	return out
}

// relativeUnits compares a stat with a positive amount on the checked item.
func relativeUnits(mine, other keyValue) float64 {
	return mine.Units * max(-1, min(1, other.Amount/mine.Amount-1))
}

// dpsPart is the term of the DPS key x of the user's (amount and units
// above 0) against the listing's l: a power law, x.Units × ln(l / x), exact
// in both directions and a large gain not overstated (spec 9.9); −x.Units
// when the listing has no DPS.
func dpsPart(x, l keyValue) float64 {
	if l.Amount <= 0 {
		return -x.Units
	}
	return x.Units * math.Log(l.Amount/x.Amount)
}

// fixedDPS is the term of mine's fixed-slope DPS key (a non-unique weapon's)
// against theirs, and whether theirs lacks DPS; ok is false when mine has
// no such key (Comparison.DPSTerm).
func fixedDPS(mine, theirs profile) (term float64, none, ok bool) {
	x, in := mine[dpsKey]
	if !in || !x.Fixed || x.Units <= 0 || x.Amount <= 0 {
		return 0, false, false
	}
	l := theirs[dpsKey]
	return dpsPart(x, l), l.Amount <= 0, true
}

// valueOf compares the listing's profile theirs with the user's mine:
// deficit D (units it lacks), surplus P (units it has beyond), the units of
// the keys only the listing has before SurplusWeight (P holds them times
// SurplusWeight) and the share of the user's units it covers (1 when the
// user's item has none).
func valueOf(mine, theirs profile) (d, p, only, match float64) {
	var covered, total float64
	for _, vp := range valueParts(mine, theirs) {
		if vp.c < 0 {
			d -= vp.c
		} else {
			p += vp.c
		}
		only += vp.only
		if x := vp.mine; vp.key != openSlotsKey && x.Units > 0 && x.Amount > 0 {
			total += x.Units
			covered += x.Units * max(0, min(1, vp.theirs.Amount/x.Amount))
		}
	}
	match = 1
	if total > 0 {
		match = covered / total
	}
	return d, p, only, match
}

// standingOf is how a compared listing stands against the user's item (spec
// 8.3): better (D ≤ SameDeficit and P − D ≥ BetterSurplus), same (D ≤
// SameDeficit), close (D ≤ CloseDeficit), else worse.
func standingOf(c Comparison) Standing {
	d := c.Deficit
	switch {
	case d <= SameDeficit+unitEpsilon && c.Surplus-d >= BetterSurplus-unitEpsilon:
		return StandingBetter
	case d <= SameDeficit+unitEpsilon:
		return StandingSame
	case d <= CloseDeficit+unitEpsilon:
		return StandingClose
	}
	return StandingWorse
}

// gapNames are the gap's names of the pseudo-total keys.
var gapNames = map[string]string{
	"eleres": "resistances", "chaosres": "chaos res", "life": "life", "mana": "mana",
	"str": "strength", "dex": "dexterity", "int": "intelligence", dpsKey: "DPS",
}

var (
	gapNumberRe  = regexp.MustCompile(`[+-]?(?:\d+(?:\.\d+)?|#)%?`)
	gapPercentRe = regexp.MustCompile(`\d%`)
	gapSpaceRe   = regexp.MustCompile(`\s+`)
)

// gapOf is the listing's largest difference from the user's item in a few words (Listing.Gap,
// spec 8.3): the key with the largest |c| as "no life", "−38 life", "+23 life", "+31 spirit"
// (only on the listing), "1 fewer open slot"; "same stats" when no term reaches 0.1 units. At
// most gapWidth characters. A tablet with other uses than the user's names that first, "7 fewer
// uses", "1 more use": its ask is compared at the user's uses, a term outside the units.
func gapOf(mine, theirs profile, c Comparison) string {
	if g := usesGap(c); g != "" {
		return g
	}
	if c.Deficit == 0 && c.Surplus == 0 {
		return "same stats"
	}
	var best *valuePart
	for _, vp := range valueParts(mine, theirs) {
		if math.Abs(vp.c) >= gapMinUnits && (best == nil || math.Abs(vp.c) > math.Abs(best.c)) {
			vp := vp
			best = &vp
		}
	}
	if best == nil {
		return "same stats"
	}
	return fitGap(describeGap(*best))
}

// usesGap is the uses difference of a comparison with a uses term, from
// its "Uses remaining" row; "" without one.
func usesGap(c Comparison) string {
	if c.UsesTerm == 0 {
		return ""
	}
	i := slices.IndexFunc(c.Props, func(d PropDiff) bool { return d.Name == "Uses remaining" })
	if i < 0 {
		return ""
	}
	n, word := int(math.Round(c.Props[i].Theirs-c.Props[i].Mine)), "more"
	if n < 0 {
		n, word = -n, "fewer"
	}
	if n == 1 {
		return "1 " + word + " use"
	}
	return fmt.Sprintf("%d %s uses", n, word)
}

// describeGap words one term of a comparison.
func describeGap(vp valuePart) string {
	if vp.key == openSlotsKey || vp.key == socketsKey {
		n := int(math.Round(vp.theirs.Amount - vp.mine.Amount))
		word, what := "more", "open slot"
		if vp.key == socketsKey {
			what = "socket"
		}
		if n < 0 {
			n, word = -n, "fewer"
		}
		if n == 1 {
			return "1 " + word + " " + what
		}
		return fmt.Sprintf("%d %s %ss", n, word, what)
	}
	label := vp.mine.Label
	if !vp.inMine {
		label = vp.theirs.Label
	}
	name, unit := gapName(vp.key, label), ""
	if gapPercentRe.MatchString(label) {
		unit = "%"
	}
	if vp.inMine && vp.mine.Amount > 0 {
		delta := vp.theirs.Amount - vp.mine.Amount
		switch {
		case !vp.inTheirs || vp.theirs.Amount == 0:
			return "no " + name
		case delta < 0:
			return "−" + gapAmount(-delta) + unit + " " + name
		}
		return "+" + gapAmount(delta) + unit + " " + name
	}
	if vp.theirs.Flag || gapNumber(vp.theirs.Amount) == "0" {
		return "has " + name // a line without a number, or one that sums to nothing
	}
	return "+" + gapNumber(vp.theirs.Amount) + unit + " " + name
}

// gapAmount is a difference for a gap: gapNumber, with two decimals when
// that would read 0.
func gapAmount(v float64) string {
	if s := gapNumber(v); s != "0" {
		return s
	}
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

// gapName names a key in a gap: the pseudo totals and properties by name,
// any other key by its mod's text without numbers and a leading "to",
// "adds … to" or "increased", lower-cased.
func gapName(key, label string) string {
	if n, ok := gapNames[key]; ok {
		return n
	}
	if def, ok := strings.CutPrefix(key, "def:"); ok {
		return strings.ToLower(def)
	}
	s := strings.ToLower(strings.TrimSpace(gapSpaceRe.ReplaceAllString(gapNumberRe.ReplaceAllString(label, " "), " ")))
	for _, prefix := range []string{"adds to ", "to ", "increased "} {
		s = strings.TrimPrefix(s, prefix)
	}
	return s
}

// gapNumber formats an amount: at most one decimal, no trailing zeros.
func gapNumber(v float64) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}

// fitGap cuts s to gapWidth characters, ending a cut one with "…".
func fitGap(s string) string {
	r := []rune(s)
	if len(r) <= gapWidth {
		return s
	}
	return strings.TrimRight(string(r[:gapWidth-1]), " ") + "…"
}

// ---- what buyers pay for (Result.Drivers) ----

// modNumberRe is a number in a mod text, with its sign.
var modNumberRe = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)

// amountTemplate is text with its one number as "#" (keeping a "+"); text
// itself when it has no number or several.
func amountTemplate(text string) string {
	if len(modNumberRe.FindAllString(text, -1)) != 1 {
		return text
	}
	return modNumberRe.ReplaceAllStringFunc(text, func(n string) string {
		if strings.HasPrefix(n, "+") {
			return "+#"
		}
		return "#"
	})
}

// driversOf is what the price of s (an item of class) is made of: one driver
// per key of its value profile with units, heaviest first, then its open
// slots when it has any.
func driversOf(s *ItemSummary, class string) []Driver {
	if s == nil {
		return nil
	}
	var out []Driver
	for key, kv := range profileOf(s, class) {
		if key == openSlotsKey || kv.Units <= 0 {
			continue
		}
		var label, amount string
		switch {
		case key == socketsKey: // the plain count; the units are those above the class maximum
			label, amount = kv.Label, strconv.Itoa(s.Sockets)
		case strings.HasPrefix(key, "def:") || key == dpsKey:
			label, amount = kv.Label, driverNumber(kv.Amount)
		case len(kv.Nums) >= 2:
			nums := make([]string, len(kv.Nums))
			for i, n := range kv.Nums {
				nums[i] = driverNumber(n)
			}
			label, _ = labelValue(kv.Label)
			amount = numfmt.ModValues(kv.Label, nums...)
		case strings.Contains(kv.Text, "#"):
			label, amount = labelValue(strings.Replace(kv.Text, "#", driverNumber(kv.Amount), 1))
		default:
			label, amount = labelValue(kv.Text)
		}
		out = append(out, Driver{Label: label, Amount: amount, Units: kv.Units, Role: kv.Role.String()})
	}
	slices.SortFunc(out, func(a, b Driver) int {
		switch {
		case a.Units > b.Units:
			return -1
		case a.Units < b.Units:
			return 1
		}
		return strings.Compare(a.Label, b.Label)
	})
	if n := s.OpenPrefixes + s.OpenSuffixes; s.SlotsKnown && !s.Fixed && !s.Corrupted && !s.Uncertain && n > 0 {
		out = append(out, Driver{Label: "Open slots", Amount: slotsText(s.OpenPrefixes, s.OpenSuffixes),
			Units: slotValue(s) * float64(n)})
	}
	// A crafting base's quality above 20 %: its searches ask for it; no value units.
	if (s.Rarity == string(parser.RarityNormal) || s.Rarity == string(parser.RarityMagic)) && s.Quality > modvalue.FullQuality {
		out = append(out, Driver{Label: "Quality above 20%", Amount: fmt.Sprintf("%d%%", s.Quality)})
	}
	return out
}

// driverNumber is v with at most 2 decimals and no trailing zeros.
func driverNumber(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

// slotsText is "1 prefix, 2 suffixes".
func slotsText(prefixes, suffixes int) string {
	count := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	return count(prefixes, "prefix", "prefixes") + ", " + count(suffixes, "suffix", "suffixes")
}

// The comparison tooltip's mod text rules (overlay spec 7.2): a stat line's
// label and value. A "#" (a stat's trade text) counts as a number.
const labelNum = `[+-]?(?:\d+(?:\.\d+)?|#)%?`

var (
	labelToRe        = regexp.MustCompile(`^(` + labelNum + `) to (\D.*)$`)
	labelTotalRe     = regexp.MustCompile(`^(` + labelNum + `) total (.+)$`)
	labelIncreasedRe = regexp.MustCompile(`^(` + labelNum + `) increased (.+)$`)
	labelReducedRe   = regexp.MustCompile(`^(` + labelNum + `) reduced (.+)$`)
	labelAddsRe      = regexp.MustCompile(`^Adds (\d+(?:\.\d+)?) to (\d+(?:\.\d+)?) (.+)$`)

	labelDropRe = regexp.MustCompile(labelNum)
)

// labelValue is text's label and value as the comparison tooltip writes
// them, by the first rule that matches: "N to X", "N total X" (as "Total X",
// without a "to" after "Total"), "N increased X", "N reduced X", "Adds A to
// B X", else the text without its numbers (and "#"s), each with the "+",
// "-" or "%" attached, and the signed values in order. A label never contains
// "#".
func labelValue(text string) (label, value string) {
	text = strings.TrimSpace(text)
	signed := func(s string) string {
		if strings.HasPrefix(s, "-") {
			return "−" + s[1:]
		}
		return s
	}
	capitalise := func(s string) string {
		if s == "" {
			return s
		}
		r := []rune(s)
		return strings.ToUpper(string(r[0])) + string(r[1:])
	}
	if m := labelToRe.FindStringSubmatch(text); m != nil {
		return capitalise(m[2]), signed(strings.TrimPrefix(m[1], "+"))
	}
	if m := labelTotalRe.FindStringSubmatch(text); m != nil {
		return "Total " + strings.TrimPrefix(m[2], "to "), signed(strings.TrimPrefix(m[1], "+"))
	}
	if m := labelIncreasedRe.FindStringSubmatch(text); m != nil {
		return capitalise(m[2]), signed(m[1])
	}
	if m := labelReducedRe.FindStringSubmatch(text); m != nil {
		return capitalise(m[2]), "−" + strings.TrimLeft(m[1], "+-")
	}
	if m := labelAddsRe.FindStringSubmatch(text); m != nil {
		return capitalise(m[3]), m[1] + "–" + m[2]
	}
	label = strings.Join(strings.Fields(labelDropRe.ReplaceAllString(text, " ")), " ")
	return label, numfmt.ModValues(text)
}
