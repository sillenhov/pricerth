package price

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"pricerth/internal/modvalue"
	"pricerth/internal/trade"
)

// Compare compares the listed item theirs with the user's item mine; both
// must be non-nil, else the Comparison is empty. Each side's lines of one stat
// (same modKey) are merged into one before pairing (see mergeMods); pending
// Forgemark placeholders are left out. Deficit, Surplus, Score and Match
// compare the items in value units (profileOf, valueOf; estimator spec 8.3),
// armour and weapons judged by their properties.
func Compare(mine, theirs *ItemSummary) Comparison {
	return compareIn("", mine, theirs)
}

// compareIn is Compare for items of class (the item being priced; "" = judge
// armour and weapons by the properties).
func compareIn(class string, mine, theirs *ItemSummary) Comparison {
	if mine == nil || theirs == nil {
		return Comparison{}
	}
	return compareWith(class, mine, theirs, profileOf(mine, class), listingProfile(mine, theirs, class))
}

// Apply the same grouping to each side without changing a cached listing.
func listingProfile(mine, theirs *ItemSummary, class string) profile {
	if len(mine.weights) == 0 {
		return profileOf(theirs, class)
	}
	other := *theirs
	other.weights = mine.weights
	return profileOf(&other, class)
}

// compareWith is compareIn with the value profiles of both items (profileOf
// for class) already made: a caller comparing many items keeps them.
func compareWith(class string, mine, theirs *ItemSummary, pm, pt profile) Comparison {
	var c Comparison
	c.Props = compareProps(mine, theirs)
	if extraSockets(mine, class) > 0 || extraSockets(theirs, class) > 0 {
		c.Props = append(c.Props, socketsDiff(mine.Sockets, theirs.Sockets))
	}
	if mine.Uses > 0 || theirs.Uses > 0 {
		d := socketsDiff(mine.Uses, theirs.Uses) // the same row semantics
		d.Name = "Uses remaining"
		c.Props = append(c.Props, d)
		if mine.Uses > 0 && theirs.Uses > 0 {
			c.UsesTerm = math.Log10(float64(mine.Uses) / float64(theirs.Uses))
		}
	}
	ms, ts := mergeMods(mine.Mods), mergeMods(theirs.Mods)
	byMagnitude := mine.Rarity != rarityUnique
	used := make([]bool, len(ts))
	pair := func(i int, j int) {
		mm, tm := ms[i], ts[j]
		used[j] = true
		kind := diffKind(mm.Value, tm.Value)
		if byMagnitude && reductions(mm, tm) {
			kind = diffKind(-mm.Value, -tm.Value) // the larger reduction is the stronger roll
		}
		c.Mods[i] = ModDiff{Mine: mm, Theirs: tm, Kind: kind, Delta: tm.Value - mm.Value}
	}
	for i := range ms {
		c.Mods = append(c.Mods, ModDiff{Mine: ms[i], Kind: DiffMissing})
		key := modKey(*ms[i])
		for j := range ts {
			if !used[j] && modKey(*ts[j]) == key {
				pair(i, j)
				break
			}
		}
	}
	// Second pass: a mod with no stat id on one side (the matcher failed, or
	// stats are not loaded) pairs with an identical line, from any source.
	for i := range ms {
		if c.Mods[i].Kind != DiffMissing {
			continue
		}
		text := modTextKey(*ms[i])
		for j := range ts {
			if !used[j] && modTextKey(*ts[j]) == text {
				pair(i, j)
				break
			}
		}
	}
	for j := range ts {
		if !used[j] {
			c.Mods = append(c.Mods, ModDiff{Theirs: ts[j], Kind: DiffExtra})
		}
	}
	c.tally(class, mine)
	c.judgeKeys(mine.Mods, theirs.Mods)
	c.Deficit, c.Surplus, c.ListingOnly, c.Match = valueOf(pm, pt)
	if mine.Uses > 0 && theirs.Uses > 0 {
		// A tablet's match follows its uses: 3 of 10 reads 30 % of the stat match, as its gap
		// reads "7 fewer uses".
		c.Match *= float64(min(mine.Uses, theirs.Uses)) / float64(max(mine.Uses, theirs.Uses))
	}
	c.Units = pt.units()
	c.DPSTerm, c.NoDPS, c.FixedDPS = fixedDPS(pm, pt)
	c.Score = c.Surplus - c.Deficit
	// The note says an item below 20 % quality was compared as at 20 %; a corrupted item is
	// compared as it is, and when the user's item is corrupted there is no note.
	scaled := func(s *ItemSummary) bool { return !s.Corrupted && s.Quality < modvalue.FullQuality }
	if !mine.Corrupted && (scaled(mine) || scaled(theirs)) && (hasQualityProp(mine) || hasQualityProp(theirs)) {
		c.Note = QualityNote
	}
	return c
}

// socketsDiff is the Sockets row of a comparison: the plain counts, shown when either side has a
// socket above the class maximum.
func socketsDiff(m, t int) PropDiff {
	d := PropDiff{Name: "Sockets", Mine: float64(m), Theirs: float64(t)}
	switch {
	case m > 0 && t > 0:
		d.Kind = diffKind(d.Mine, d.Theirs)
	case m > 0:
		d.Kind = DiffMissing
	default:
		d.Kind = DiffExtra
	}
	return d
}

// reductions reports whether two paired lines are both reductions ("reduced"
// or "less", negative values): on a rare or magic item the larger one is
// better.
func reductions(a, b *ItemMod) bool {
	return a.Value < 0 && b.Value < 0 && (reducedRe.MatchString(a.Text) || reducedRe.MatchString(b.Text))
}

// mergeMods returns the mods with each set of lines sharing a modKey merged
// into one, at the first line's place (the explicit and desecrated rarity
// lines of one ring read as one 27% line, as a listing shows them), pending
// Forgemark placeholders left out. A line alone is the summary's own; merged
// lines are new and the summary is not changed.
func mergeMods(mods []ItemMod) []*ItemMod {
	return mergeModsBy(mods, func(m ItemMod) (string, bool) { return modKey(m), true })
}

// mergeModsBy is mergeMods over the lines key accepts, merged by the key it
// gives.
func mergeModsBy(mods []ItemMod, key func(ItemMod) (string, bool)) []*ItemMod {
	var groups [][]int
	at := map[string]int{}
	for i := range mods {
		if trade.IsPlaceholder(mods[i].Text) {
			continue
		}
		k, ok := key(mods[i])
		if !ok {
			continue
		}
		if g, ok := at[k]; ok {
			groups[g] = append(groups[g], i)
			continue
		}
		at[k] = len(groups)
		groups = append(groups, []int{i})
	}
	out := make([]*ItemMod, 0, len(groups))
	for _, g := range groups {
		if len(g) == 1 {
			out = append(out, &mods[g[0]])
			continue
		}
		lines := make([]ItemMod, len(g))
		for i, j := range g {
			lines[i] = mods[j]
		}
		m := mergeLines(lines)
		out = append(out, &m)
	}
	return out
}

// mergeLines merges lines of one stat: values summed; the text with its
// numbers summed position by position when the lines differ only in their
// numbers; for "increased" and "reduced" lines the wording of the larger line
// with the net amount ("30% increased X" + "40% reduced X" → "10% reduced
// X"); else the first line's text; role key if any is key, else the highest
// weight; tier and affix kept only when all agree.
func mergeLines(lines []ItemMod) ItemMod {
	m := lines[0]
	template := textNumberRe.ReplaceAllString(m.Text, "#")
	sameText := true
	m.Value = 0
	for _, l := range lines {
		m.Value += l.Value
		m.Role = mergeRole(m.Role, l.Role)
		m.InProps = m.InProps && l.InProps
		if !searchedDomain(m.Domain) && searchedDomain(l.Domain) {
			// A row with a searched line (explicit, enchant) shows as
			// that line's; whether a key on it is required of a listing
			// is judged on the searched lines alone (judgeKeys).
			m.Domain, m.StatID = l.Domain, l.StatID
		}
		if l.Tier != m.Tier {
			m.Tier = ""
		}
		if l.Affix != m.Affix {
			m.Affix = ""
		}
		if textNumberRe.ReplaceAllString(l.Text, "#") != template {
			sameText = false
		}
	}
	switch {
	case sameText:
		m.Text = sumTextNumbers(lines)
	case opposite(lines):
		m.Text = netText(lines, m.Value)
	}
	return m
}

// opposite reports whether lines mix reductions and increases.
func opposite(lines []ItemMod) bool {
	var reduced, increased bool
	for _, l := range lines {
		if reducedRe.MatchString(l.Text) {
			reduced = true
		} else {
			increased = true
		}
	}
	return reduced && increased
}

// netText is the text of the largest of lines (by |Value|) with its number
// replaced by |net| (when it has exactly one number).
func netText(lines []ItemMod, net float64) string {
	big := lines[0]
	for _, l := range lines[1:] {
		if math.Abs(l.Value) > math.Abs(big.Value) {
			big = l
		}
	}
	if len(textNumberRe.FindAllString(big.Text, -1)) != 1 {
		return big.Text
	}
	return textNumberRe.ReplaceAllStringFunc(big.Text, func(n string) string {
		s := strconv.FormatFloat(math.Round(math.Abs(net)*100)/100, 'f', -1, 64)
		if strings.HasPrefix(n, "+") {
			s = "+" + s
		}
		return s
	})
}

// mergeRole is key when either is key, else the one with the higher weight.
func mergeRole(a, b modvalue.Role) modvalue.Role {
	switch {
	case a == modvalue.Key || b == modvalue.Key:
		return modvalue.Key
	case b.Weight() > a.Weight():
		return b
	}
	return a
}

// sumTextNumbers is the first line's text with each number replaced by the
// sum of the numbers at that position in every line ("Adds 1 to 4 …" and
// "Adds 3 to 66 …" → "Adds 4 to 70 …"); a leading "+" is kept.
func sumTextNumbers(lines []ItemMod) string {
	var sums []float64
	for _, l := range lines {
		for i, n := range textNumberRe.FindAllString(l.Text, -1) {
			v, _ := strconv.ParseFloat(n, 64)
			if i < len(sums) {
				sums[i] += v
			} else {
				sums = append(sums, v)
			}
		}
	}
	i := 0
	return textNumberRe.ReplaceAllStringFunc(lines[0].Text, func(n string) string {
		v := sums[i]
		i++
		s := strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
		if strings.HasPrefix(n, "+") && v >= 0 {
			s = "+" + s
		}
		return s
	})
}

// roleOf is the role of a diff: key when either side's mod is key, else trash
// when either is trash, else valuable when either is valuable, else minor
// when either is minor, else normal.
func roleOf(d ModDiff) modvalue.Role {
	role := modvalue.Normal
	for _, r := range []modvalue.Role{modvalue.Key, modvalue.Trash, modvalue.Valuable, modvalue.Minor} {
		for _, m := range []*ItemMod{d.Mine, d.Theirs} {
			if m != nil && m.Role == r {
				return r
			}
		}
	}
	return role
}

// tally fills the counts from c.Mods and c.Props (spec 9.7). Trash mods are only counted
// (theirs' ones) in Trash. A row whose effect is in a compared property (ModDiff.InProps) is not
// counted; each property the value model prices for mine, an item of class, counts once instead:
// an armour's defences that either item has, a DPS-priced weapon's Total DPS, by their Kind
// (better, worse, missing on the listed item, or only on it: extra).
func (c *Comparison) tally(class string, mine *ItemSummary) {
	for _, d := range c.Mods {
		if d.InProps() {
			continue // counted by its property below
		}
		role := roleOf(d)
		if role == modvalue.Trash {
			if d.Theirs != nil {
				c.Trash++
			}
			continue
		}
		switch d.Kind {
		case DiffBetter:
			c.Better++
		case DiffWorse:
			c.Worse++
		case DiffMissing:
			c.Missing++
		case DiffExtra:
			c.Extra++
		}
	}
	armour, weapon := itemKind(mine, class)
	for _, p := range c.Props {
		priced := armour && slices.Contains(defenceProps, p.Name) && (p.Mine > 0 || p.Theirs > 0) || weapon && p.Name == PropTotalDPS
		if !priced {
			continue
		}
		switch p.Kind {
		case DiffBetter:
			c.Better++
		case DiffWorse:
			c.Worse++
		case DiffMissing:
			c.Missing++
		case DiffExtra:
			c.Extra++
		}
	}
}

// judgeKeys sets Incomparable and Reason the way the search filters
// (B3-I1): on each side's searched lines of a stat (searchGroup: the
// explicit group, or enchant), summed per group, not on the merged rows of
// c.Mods, which also sum implicit, rune and skill lines no search filters.
// A key the listing has only on such a line is missing; one rolled below the
// search's bound for the user's searched lines is under (underKey). Reason
// is the user's searched line(s), the first key in their order that fails.
func (c *Comparison) judgeKeys(mine, theirs []ItemMod) {
	searched := func(m ItemMod) (string, bool) {
		g := searchGroup(m.Domain)
		return g + "|" + modKey(m), g != ""
	}
	ms, ts := mergeModsBy(mine, searched), mergeModsBy(theirs, searched)
	used := make([]bool, len(ts))
	paired := make([]*ItemMod, len(ms))
	pair := func(i int, same func(a, b ItemMod) bool) {
		for j := range ts {
			if !used[j] && same(*ms[i], *ts[j]) {
				used[j], paired[i] = true, ts[j]
				return
			}
		}
	}
	for i := range ms {
		pair(i, func(a, b ItemMod) bool { k, _ := searched(a); l, _ := searched(b); return k == l })
	}
	// A line with no stat id on one side pairs with an identical line of
	// its group, as the rows do.
	for i := range ms {
		if paired[i] == nil {
			pair(i, func(a, b ItemMod) bool {
				return searchGroup(a.Domain) == searchGroup(b.Domain) && modTextKey(a) == modTextKey(b)
			})
		}
	}
	for i, m := range ms {
		if d := (ModDiff{Mine: m, Theirs: paired[i]}); roleOf(d) == modvalue.Key && underKey(d) {
			c.Incomparable, c.Reason = true, m.Text
			return
		}
	}
}

// searchGroup is the group a searched line is filtered in: "explicit" for
// the explicit group (explicit, fractured, desecrated, crafted), "enchant";
// "" for a line no search filters (implicit, rune, skill).
func searchGroup(domain string) string {
	switch {
	case explicitGroup(domain):
		return "explicit"
	case domain == "enchant":
		return "enchant"
	}
	return ""
}

// searchedDomain reports whether mods of domain become search filters
// (trade's searched mod types): only those are required by the search, so only
// those can make a listing incomparable.
func searchedDomain(domain string) bool {
	return explicitGroup(domain) || domain == "enchant"
}

// underKey reports whether the key mod of d is absent on their side or rolled
// below the search's bound (trade.StatBound: 0.9 × yours, rounded).
func underKey(d ModDiff) bool {
	if d.Theirs == nil {
		return true
	}
	mv, tv := d.Mine.Value, d.Theirs.Value
	switch {
	case mv > 0:
		return tv < trade.StatBound(mv)
	case mv < 0:
		return tv > trade.StatBound(mv) // reduced stats: more negative is better
	}
	return false
}

func diffKind(mine, theirs float64) DiffKind {
	switch {
	case math.Abs(mine-theirs) <= 1e-9:
		return DiffSame
	case theirs > mine:
		return DiffBetter
	}
	return DiffWorse
}

func compareProps(mine, theirs *ItemSummary) []PropDiff {
	var out []PropDiff
	add := func(name string, m, t float64, hasM, hasT bool) {
		d := PropDiff{Name: name, Mine: m, Theirs: t}
		switch {
		case hasM && hasT:
			d.Kind = diffKind(m, t)
		case hasM:
			d.Kind = DiffMissing
		default:
			d.Kind = DiffExtra
		}
		out = append(out, d)
	}
	for _, p := range []struct {
		name string
		m, t int
	}{{"Item Level", mine.ItemLevel, theirs.ItemLevel}, {"Quality", mine.Quality, theirs.Quality}} {
		if p.m > 0 || p.t > 0 {
			add(p.name, float64(p.m), float64(p.t), p.m > 0, p.t > 0)
		}
	}
	find := func(s *ItemSummary, name string) (float64, bool) {
		for _, p := range s.Props {
			if p.Name == name {
				return p.Value, true
			}
		}
		return 0, false
	}
	seen := map[string]bool{}
	for _, s := range []*ItemSummary{mine, theirs} {
		for _, p := range s.Props {
			if seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			m, hasM := find(mine, p.Name)
			t, hasT := find(theirs, p.Name)
			add(p.Name, m, t, hasM, hasT)
		}
	}
	return out
}

var textNumberRe = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)

// modTextKey is the text with every number replaced by "#", lower-cased.
func modTextKey(m ItemMod) string {
	return strings.ToLower(textNumberRe.ReplaceAllString(m.Text, "#"))
}

// modKey pairs mods, the key of the value profile (profileOf): the stat id without its domain,
// so an explicit, implicit, fractured, desecrated, crafted, rune or enchant line of one stat is
// one row; for a mod without an id its text key.
func modKey(m ItemMod) string {
	if m.StatID != "" {
		return statKey(m.StatID)
	}
	return "text:" + modTextKey(m)
}

// Direction says whether the listed item is better (+1), worse (-1) or about
// even (0) overall: -1 when Incomparable, else by Score against the dead band.
// Score is in value units (Surplus − Deficit; a tier-1 normal modifier is 1
// unit), so modvalue.DirectionDeadband (0.25) is a quarter of a full-weight
// modifier: a listing within that of the user's item is "about even".
func (c Comparison) Direction() int {
	switch {
	case c.Incomparable:
		return -1
	case c.Score > modvalue.DirectionDeadband:
		return 1
	case c.Score < -modvalue.DirectionDeadband:
		return -1
	}
	return 0
}
