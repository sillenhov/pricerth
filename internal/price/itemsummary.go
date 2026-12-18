package price

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

var (
	// markupRe matches the trade site's "[A|B]" (shown as B) and "[A]" markup.
	markupRe = regexp.MustCompile(`\[([^\[\]|]*\|)?([^\[\]]*)\]`)
	numberRe = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)
	// thousandsRe strips thousands separators: "1,234" → "1234".
	thousandsRe = regexp.MustCompile(`(\d),(\d{3})\b`)
)

// stripMarkup removes the trade markup: "[A|B]" → "B", "[A]" → "A".
func stripMarkup(s string) string {
	return strings.TrimSpace(markupRe.ReplaceAllString(s, "$2"))
}

// numbersIn returns the numbers in text, in order.
func numbersIn(text string) []float64 {
	for thousandsRe.MatchString(text) {
		text = thousandsRe.ReplaceAllString(text, "$1$2")
	}
	var out []float64
	for _, n := range numberRe.FindAllString(text, -1) {
		if v, err := strconv.ParseFloat(n, 64); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func average(vs []float64) float64 {
	if len(vs) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range vs {
		sum += v
	}
	return sum / float64(len(vs))
}

// propOrder is the order of well-known properties; others follow by name.
var propOrder = []string{"Physical Damage", "Elemental Damage", "Fire Damage", "Cold Damage", "Lightning Damage", "Chaos Damage",
	"Critical Hit Chance", "Attacks per Second",
	"Armour", "Evasion Rating", "Energy Shield", "Ward", "Block chance", "Spirit"}

func sortProps(ps []ItemProp) {
	rank := func(n string) int {
		for i, o := range propOrder {
			if o == n {
				return i
			}
		}
		return len(propOrder)
	}
	sort.SliceStable(ps, func(i, j int) bool {
		if ri, rj := rank(ps[i].Name), rank(ps[j].Name); ri != rj {
			return ri < rj
		}
		return ps[i].Name < ps[j].Name
	})
}

// elementalDamage are the properties of elemental damage: several elements
// print as "Elemental Damage", one as its own property ("Fire Damage").
var elementalDamage = []string{"Elemental Damage", "Fire Damage", "Cold Damage", "Lightning Damage"}

// withDPS appends the derived weapon properties (same for both items, the
// trade site's formulas, spec 7.2): physical DPS from the physical damage
// (already at 20 % quality), elemental DPS from every element, total DPS
// adding chaos damage.
func withDPS(ps []ItemProp) []ItemProp {
	get := func(name string) (float64, bool) {
		for _, p := range ps {
			if p.Name == name {
				return p.Value, true
			}
		}
		return 0, false
	}
	aps, ok := get("Attacks per Second")
	if !ok || aps <= 0 {
		return ps
	}
	phys, hasPhys := get("Physical Damage")
	ele, hasEle := 0.0, false
	for _, name := range elementalDamage {
		if v, ok := get(name); ok {
			ele, hasEle = ele+v, true
		}
	}
	chaos, hasChaos := get("Chaos Damage")
	if hasPhys {
		ps = append(ps, ItemProp{PropPhysicalDPS, phys * aps})
	}
	if hasEle {
		ps = append(ps, ItemProp{PropElementalDPS, ele * aps})
	}
	if hasPhys || hasEle || hasChaos {
		ps = append(ps, ItemProp{PropTotalDPS, phys*aps + ele*aps + chaos*aps})
	}
	return ps
}

// qualityProps are the properties the trade site compares at 20 % quality;
// round says the value is shown as a whole number.
var qualityProps = map[string]bool{"Armour": true, "Evasion Rating": true, "Energy Shield": true, "Physical Damage": false}

// atFullQuality scales ps's quality properties (see qualityProps) of an item
// of quality % to 20 % quality (modvalue.QualityNorm).
func atFullQuality(ps []ItemProp, quality int) {
	for i, p := range ps {
		round, ok := qualityProps[p.Name]
		if !ok {
			continue
		}
		v := modvalue.QualityNorm(p.Value, quality)
		if round {
			v = math.Round(v)
		}
		ps[i].Value = v
	}
}

// hasQualityProp reports whether s has a property compared at 20 % quality.
func hasQualityProp(s *ItemSummary) bool {
	for _, p := range s.Props {
		if _, ok := qualityProps[p.Name]; ok {
			return true
		}
	}
	return false
}

// matchedMod builds an ItemMod of an item of class. id is the stat id the item itself reports
// ("" if none); the matcher's id fills in when it is empty. The matcher is given the class, so
// that it picks the variant the trade site files on such an item ("(Local)" on a weapon or an
// armour piece: a weapon's flat accuracy matched without it was the global stat, which no
// listing has).
func matchedMod(m stats.Matcher, class, text, domain, id, tier string, values []float64) ItemMod {
	mod := ItemMod{Text: text, Domain: domain, StatID: id, Tier: tier, Value: average(values)}
	if m == nil {
		return mod
	}
	match, ok := m.Match(parser.Mod{Text: text, Type: parser.ModType(domain), Values: values, ItemClass: class})
	if !ok || match.ID == "" {
		return mod
	}
	if id == "" {
		mod.StatID = match.ID
	}
	if id == "" || id == match.ID {
		mod.Value = match.Value
	}
	return mod
}

// modOrder is the display order of the "*Mods" arrays.
var modOrder = []string{"enchant", "rune", "implicit", "fractured", "explicit", "desecrated", "crafted"}

// listedItemSummary summarises the item of a trade fetch result; nil when the
// fetch carried no item details.
func listedItemSummary(d trade.ItemDetails, m stats.Matcher) *ItemSummary {
	return listedItemSummaryWith(d, m, nil, "")
}

// explicitGroup reports whether domain counts toward the prefix/suffix slots.
func explicitGroup(domain string) bool {
	switch domain {
	case "explicit", "fractured", "desecrated", "crafted":
		return true
	}
	return false
}

// listedItemSummaryWith is listedItemSummary with the mod rules (nil =
// modvalue.Default()) and the "Item Class:" of the item being priced (the
// fetch does not carry it; listings of a search share the user's class).
func listedItemSummaryWith(d trade.ItemDetails, m stats.Matcher, rules *modvalue.Rules, class string) *ItemSummary {
	if d.BaseType == "" && d.TypeLine == "" && d.Name == "" && len(d.Mods) == 0 && len(d.Properties) == 0 {
		return nil
	}
	s := &ItemSummary{Class: class, BaseType: stripMarkup(d.BaseType), Rarity: d.Rarity, ItemLevel: d.ItemLevel, Corrupted: d.Corrupted || d.TwiceCorrupted, Mirrored: d.Mirrored || d.Duplicated, Sanctified: d.Sanctified, TwiceCorrupted: d.TwiceCorrupted,
		Sockets: len(d.Sockets)}
	s.Fixed = d.Mirrored || d.Duplicated || d.Sanctified || d.Unmodifiable
	s.Uncertain = d.Unidentified
	s.OccupiedSockets = len(d.SocketedItems)
	s.SocketContentsKnown = s.Sockets == 0 || d.SocketedItems != nil && s.OccupiedSockets <= s.Sockets && (s.OccupiedSockets > 0 || len(d.Mods["runeMods"]) == 0)
	if s.BaseType == "" {
		s.BaseType = stripMarkup(d.TypeLine)
	}
	if d.Rarity == "Rare" || d.Rarity == "Unique" {
		s.Name = stripMarkup(d.Name)
	}
	for _, p := range d.Properties {
		name := stripMarkup(p.Name)
		var vals []float64
		for _, v := range p.Values {
			vals = append(vals, rangeAverage(v.Text)...)
		}
		switch {
		case len(vals) == 0:
		case name == "Level" && (d.Rarity == "Gem" || strings.Contains(class, "Gem")):
			s.GemLevel = int(vals[0])
		case name == "Waystone Tier" || name == "Map Tier":
			s.WaystoneTier = int(vals[0])
		case name == "Quality":
			s.Quality = int(vals[0])
		case name == "Elemental Damage":
			s.Props = append(s.Props, ItemProp{name, sum(vals)})
		default:
			s.Props = append(s.Props, ItemProp{name, vals[0]})
		}
	}
	sortProps(s.Props)
	if s.WaystoneTier == 0 && strings.HasPrefix(s.BaseType, "Waystone (Tier ") {
		if ns := numbersIn(s.BaseType); len(ns) > 0 {
			s.WaystoneTier = int(ns[0])
		}
	}
	s.Printed = withDPS(append([]ItemProp(nil), s.Props...))
	if !s.Fixed && !trade.QualityAsIs(s.Corrupted, false) {
		atFullQuality(s.Props, s.Quality) // a corrupted listing as it is
	}
	s.Props = withDPS(s.Props)

	if trade.IsTablet(class) {
		for _, em := range d.Mods["implicitMods"] {
			if n, ok := trade.UsesRemaining(em.Description); ok {
				s.Uses = n
				break
			}
		}
	}
	keys := make([]string, 0, len(d.Mods))
	for k := range d.Mods {
		keys = append(keys, k)
	}
	rank := func(k string) int {
		for i, o := range modOrder {
			if o+"Mods" == k {
				return i
			}
		}
		return len(modOrder)
	}
	sort.Slice(keys, func(i, j int) bool {
		if ri, rj := rank(keys[i]), rank(keys[j]); ri != rj {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	affixes := map[string]string{} // distinct explicit-group affixes: "Name|Tier" → "P"/"S"
	slotsKnown := true
	for _, k := range keys {
		group := strings.TrimSuffix(k, "Mods")
		for i, em := range d.Mods[k] {
			domain := group
			if rank(k) == len(modOrder) && em.Domain != "" {
				domain = em.Domain
			}
			id := strings.TrimPrefix(em.Hash, "stat.")
			if id == "" && i < len(d.Extended.Hashes[group]) {
				id = d.Extended.Hashes[group][i]
			}
			text := stripMarkup(em.Description)
			mod := matchedMod(m, class, text, domain, id, em.Tier, numbersIn(text))
			mod.Role = rules.Role(class, text)
			mod.Affix = affixOf(em.Tier)
			s.Mods = append(s.Mods, mod)
			if explicitGroup(domain) {
				// A line can merge stats of several affixes: count the distinct ones.
				known := false
				for _, a := range em.Affixes {
					if side := affixOf(a.Tier); side != "" {
						affixes[a.Name+"|"+a.Tier] = side
						known = true
					}
				}
				slotsKnown = slotsKnown && known
			}
		}
	}
	usedP, usedS := 0, 0
	if maxP, maxS, ok := modvalue.MaxAffixes(class, d.Rarity); ok && slotsKnown {
		for _, side := range affixes {
			if side == "P" {
				usedP++
			} else {
				usedS++
			}
		}
		s.OpenPrefixes, s.OpenSuffixes, s.SlotsKnown = max(maxP-usedP, 0), max(maxS-usedS, 0), true
	}
	s.checkLimits(usedS)
	s.craftCopy = listingCraftCopy(d, s, class)
	markLines(s, class)
	return s
}

// markLines sets InProps on the lines of s (an item of class; "" = judge by the properties)
// whose effect is in a compared property: an armour piece's local defence lines, a DPS-priced
// weapon's local damage and attack-speed lines, "reduced" forms included (itemKind and
// isLocalLine, the value model's tests). It gives an ignored rune effect (ignoredRuneEffect) the
// trash role, whatever the rules gave it, and so a local increased crit line of a weapon whose
// Critical Hit Chance is 0 (trade.DeadCrit) and a tablet's uses-remaining implicit (its uses are
// a term of their own). Every summary passes here last: the user's item, a listing, and a cached
// listing given today's roles.
func markLines(s *ItemSummary, class string) {
	armour, weapon := itemKind(s, class)
	props := map[string]float64{}
	for _, p := range s.Props {
		props[p.Name] = p.Value
	}
	deadCrit := trade.DeadCrit(props)
	tablet := trade.IsTablet(class)
	for i := range s.Mods {
		m := &s.Mods[i]
		m.InProps = isLocalLine(m.Text, armour, weapon)
		_, uses := trade.UsesRemaining(m.Text)
		switch {
		case ignoredRuneEffect(*m, armour), deadCrit && trade.IsLocalCritText(m.Text):
			m.Role = modvalue.Trash
		case tablet && uses:
			// A tablet's uses are their own term (Comparison.UsesTerm): the implicit carries no
			// units, and its number is the Uses remaining row.
			m.Role, m.InProps = modvalue.Trash, true
		}
	}
}

// ignoredRuneEffect reports whether m is a socketed rune's effect the value model ignores
// (estimator spec 8.2): a rune line ("Bonded:" lines included) whose effect is neither in a
// compared property (InProps; set first) nor part of a pseudo total the model compares. Such a
// line counts 0 value units on both sides of a comparison, is never searched, counted in Better
// / Worse / Missing / Extra or a key, and every view shows it as ignored (the trash role). A
// leave-one-out over both calibration sets measured it at 0.4, 0.1 and 0 units: see the spec.
func ignoredRuneEffect(m ItemMod, armour bool) bool {
	return m.Domain == string(parser.ModRune) && !m.InProps && len(stats.PseudoContributions(m.Text, armour)) == 0
}

// affixOf is "P" or "S" for a tier like "P5" / "S3", else "".
func affixOf(tier string) string {
	if strings.HasPrefix(tier, "P") || strings.HasPrefix(tier, "S") {
		return tier[:1]
	}
	return ""
}

// rangeAverage reads a property value: "37", "+20%", "39-72" (average).
func rangeAverage(text string) []float64 {
	text = strings.TrimSpace(strings.ReplaceAll(text, ",", ""))
	if lo, hi, ok := strings.Cut(strings.TrimLeft(text, "+"), "-"); ok && lo != "" {
		l, e1 := strconv.ParseFloat(strings.TrimRight(lo, "%"), 64)
		h, e2 := strconv.ParseFloat(strings.TrimRight(hi, "%"), 64)
		if e1 == nil && e2 == nil {
			return []float64{(l + h) / 2}
		}
		return nil
	}
	v, err := strconv.ParseFloat(strings.TrimRight(strings.TrimLeft(text, "+"), "%"), 64)
	if err != nil {
		return nil
	}
	return []float64{v}
}

func sum(vs []float64) float64 {
	t := 0.0
	for _, v := range vs {
		t += v
	}
	return t
}

// mineSummary summarises the user's item the same way; nil for a nil item.
func mineSummary(it *parser.Item, m stats.Matcher) *ItemSummary {
	return mineSummaryWith(it, m, nil)
}

// mineSummaryWith is mineSummary with the mod rules (nil = modvalue.Default()).
func mineSummaryWith(it *parser.Item, m stats.Matcher, rules *modvalue.Rules) *ItemSummary {
	if it == nil {
		return nil
	}
	s := &ItemSummary{Class: it.Class, BaseType: it.BaseType, Rarity: string(it.Rarity), ItemLevel: it.ItemLevel,
		Quality: it.Quality, Corrupted: it.Corrupted || it.TwiceCorrupted, Mirrored: it.Mirrored, Sanctified: it.Sanctified, TwiceCorrupted: it.TwiceCorrupted, Sockets: it.RuneSockets, Uses: trade.TabletUses(it), GemLevel: it.GemLevel, WaystoneTier: it.WaystoneTier}
	s.Fixed = it.Mirrored || it.Sanctified || it.Unmodifiable
	s.Uncertain = it.Unidentified || len(it.Dropped) > 0
	s.SocketContentsKnown = it.RuneSockets == 0 || it.EmptyRuneSockets > 0 && it.EmptyRuneSockets <= it.RuneSockets
	if s.SocketContentsKnown {
		s.OccupiedSockets = max(0, it.RuneSockets-it.EmptyRuneSockets)
	}
	if it.IsGem() {
		s.Sockets = it.GemSockets // its support sockets, as a gem listing counts them
	}
	if rules != nil {
		s.OpenSlotValue = rules.OpenSlotValue
	}
	if it.Rarity == parser.RarityRare || it.Rarity == parser.RarityUnique {
		s.Name = it.Name
	}
	for name, v := range it.Properties {
		// Derived DPS must be recomputed after normalizing a simulated weapon.
		if name != "Quality" && name != "Item Level" && name != PropTotalDPS && name != PropPhysicalDPS && name != PropElementalDPS {
			s.Props = append(s.Props, ItemProp{name, v})
		}
	}
	sortProps(s.Props)
	s.Printed = withDPS(append([]ItemProp(nil), s.Props...))
	if !s.Fixed && !trade.QualityAsIs(it.Corrupted, it.TwiceCorrupted) {
		atFullQuality(s.Props, s.Quality) // a corrupted item as it is
	}
	s.Props = withDPS(s.Props)
	// A hybrid affix is several mods under one header: count affixes, not lines.
	type affixKey struct {
		side   string
		header int
	}
	used := map[affixKey]bool{}
	loose := 0 // mods without a header ordinal: one affix each
	slotsKnown := it.Advanced
	for _, pm := range it.Mods {
		tier, side := "", ""
		switch pm.Affix {
		case parser.AffixPrefix:
			side = "P"
		case parser.AffixSuffix:
			side = "S"
		}
		if pm.Tier > 0 && side != "" {
			tier = side + strconv.Itoa(pm.Tier)
		}
		mod := matchedMod(m, it.Class, pm.Text, string(pm.Type), "", tier, pm.Values)
		mod.Role = rules.Role(it.Class, pm.Text)
		mod.Affix = side
		s.Mods = append(s.Mods, mod)
		if explicitGroup(string(pm.Type)) {
			switch {
			case side == "":
				slotsKnown = false
			case pm.Header > 0:
				used[affixKey{side, pm.Header}] = true
			default:
				loose++
				used[affixKey{side, -loose}] = true
			}
		}
	}
	usedP, usedS := 0, 0
	for k := range used {
		if k.side == "P" {
			usedP++
		} else {
			usedS++
		}
	}
	if maxP, maxS, ok := modvalue.MaxAffixes(it.Class, string(it.Rarity)); ok && slotsKnown {
		s.OpenPrefixes, s.OpenSuffixes, s.SlotsKnown = max(maxP-usedP, 0), max(maxS-usedS, 0), true
	}
	s.checkLimits(usedS)
	markLines(s, it.Class)
	return s
}
