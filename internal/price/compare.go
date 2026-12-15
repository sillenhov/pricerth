package price

import (
	"math"
	"regexp"
	"strings"

	"pricerth/internal/modvalue"
	"pricerth/internal/trade"
)

// Compare compares the listed item theirs with the user's item mine; both
// must be non-nil, else the Comparison is empty.
func Compare(mine, theirs *ItemSummary) Comparison {
	var c Comparison
	if mine == nil || theirs == nil {
		return c
	}
	c.Props = compareProps(mine, theirs)
	used := make([]bool, len(theirs.Mods))
	pair := func(i int, j int) {
		mm, tm := &mine.Mods[i], &theirs.Mods[j]
		used[j] = true
		c.Mods[i] = ModDiff{Mine: mm, Theirs: tm, Kind: diffKind(mm.Value, tm.Value), Delta: tm.Value - mm.Value}
	}
	for i := range mine.Mods {
		c.Mods = append(c.Mods, ModDiff{Mine: &mine.Mods[i], Kind: DiffMissing})
		key := modKey(mine.Mods[i])
		for j := range theirs.Mods {
			if !used[j] && modKey(theirs.Mods[j]) == key {
				pair(i, j)
				break
			}
		}
	}
	// Second pass: a mod with no stat id on one side (the matcher failed, or
	// stats are not loaded) pairs with an identical line of the same group.
	for i := range mine.Mods {
		if c.Mods[i].Kind != DiffMissing {
			continue
		}
		group, text := modGroup(mine.Mods[i]), modTextKey(mine.Mods[i])
		for j := range theirs.Mods {
			if !used[j] && modGroup(theirs.Mods[j]) == group && modTextKey(theirs.Mods[j]) == text {
				pair(i, j)
				break
			}
		}
	}
	for j := range theirs.Mods {
		if !used[j] {
			c.Mods = append(c.Mods, ModDiff{Theirs: &theirs.Mods[j], Kind: DiffExtra})
		}
	}
	c.tally(mine, theirs)
	return c
}

// roleOf is the role of a diff: key when either side's mod is key, trash when
// either is trash, else normal.
func roleOf(d ModDiff) modvalue.Role {
	role := modvalue.Normal
	for _, m := range []*ItemMod{d.Mine, d.Theirs} {
		switch {
		case m == nil:
		case m.Role == modvalue.Key:
			return modvalue.Key
		case m.Role == modvalue.Trash:
			role = modvalue.Trash
		}
	}
	return role
}

// tally fills the counts, Match, Score and Incomparable from c.Mods. Trash
// mods are only counted (theirs' ones) in Trash; the rest weigh by role.
func (c *Comparison) tally(mine, theirs *ItemSummary) {
	var match, weights, score float64
	for _, d := range c.Mods {
		role := roleOf(d)
		if role == modvalue.Trash {
			if d.Theirs != nil {
				c.Trash++
			}
			continue
		}
		w := role.Weight()
		weights += w
		if d.Mine != nil && d.Theirs != nil {
			match += w * closeness(d.Mine.Value, d.Theirs.Value)
		}
		switch d.Kind {
		case DiffBetter:
			c.Better++
			score += w
		case DiffWorse:
			c.Worse++
			score -= w
		case DiffMissing:
			c.Missing++
			score -= w
		case DiffExtra:
			c.Extra++
			score += w
		}
		if role == modvalue.Key && d.Mine != nil && searchedDomain(d.Mine.Domain) && underKey(d) && !c.Incomparable {
			c.Incomparable, c.Reason = true, d.Mine.Text
		}
	}
	c.Match = 1
	if weights > 0 {
		c.Match = match / weights
	}
	if mine.SlotsKnown && theirs.SlotsKnown {
		value := mine.OpenSlotValue
		if value <= 0 {
			value = modvalue.DefaultOpenSlotValue
		}
		score += value * float64((theirs.OpenPrefixes+theirs.OpenSuffixes)-(mine.OpenPrefixes+mine.OpenSuffixes))
	}
	c.Score = score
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

// closeness of two paired mod values: min/max of their magnitudes, 1 when
// both are 0, 0 when the signs differ or a value is not finite.
func closeness(a, b float64) float64 {
	switch {
	case math.IsNaN(a) || math.IsNaN(b) || math.IsInf(a, 0) || math.IsInf(b, 0):
		return 0
	case a == 0 && b == 0:
		return 1
	case a == 0 || b == 0 || (a < 0) != (b < 0):
		return 0
	}
	a, b = math.Abs(a), math.Abs(b)
	return math.Min(a, b) / math.Max(a, b)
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

// modGroup is the domain group mods pair within: fractured, desecrated and
// crafted mods are explicit ones.
func modGroup(m ItemMod) string {
	switch m.Domain {
	case "fractured", "desecrated", "crafted":
		return "explicit"
	}
	return m.Domain
}

// modTextKey is the text with every number replaced by "#", lower-cased.
func modTextKey(m ItemMod) string {
	return strings.ToLower(textNumberRe.ReplaceAllString(m.Text, "#"))
}

// modKey pairs mods: domain group plus stat id without its domain prefix, or
// for a mod without an id its text key.
func modKey(m ItemMod) string {
	group := modGroup(m)
	if m.StatID != "" {
		_, id, ok := strings.Cut(m.StatID, ".")
		if !ok {
			id = m.StatID
		}
		return group + "|" + id
	}
	return group + "|text:" + modTextKey(m)
}

// Direction says whether the listed item is better (+1), worse (-1) or about
// even (0) overall: -1 when Incomparable, else by Score against the dead band.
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
