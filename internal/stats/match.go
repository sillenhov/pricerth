package stats

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
)

// match does the work of Index.Match on a non-empty index.
func (ix *Index) match(m parser.Mod) (Match, bool) {
	key, nums := skeleton(m.Text, false)
	if key == "" {
		return Match{}, false
	}
	values := make([]float64, len(nums))
	for i, n := range nums {
		values[i], _ = strconv.ParseFloat(n, 64)
	}
	category, kind := itemContext(gamedata.ClassCategory(m.ItemClass)), contextOf(m.ItemClass)
	negated, hasNegation := negateKey(key)
	for _, cat := range categoriesFor(m) {
		ci := ix.cats[cat]
		if ci == nil {
			continue
		}
		for _, try := range []struct {
			table   map[string][]*entry
			key     string
			negated bool
		}{
			{ci.exact, key, false},
			{ci.plural, singularKey(key), false},
			{ci.exact, negated, true},
			{ci.plural, singularKey(negated), true},
		} {
			if try.negated && !hasNegation {
				continue
			}
			if e := pick(try.table[try.key], values, category, kind); e != nil {
				return e.result(values, try.negated), true
			}
		}
	}
	return Match{}, false
}

// categoriesFor lists the stat categories to search, most specific first.
func categoriesFor(m parser.Mod) []string {
	t := string(m.Type)
	if t == "" || m.Type == parser.ModExplicit {
		if gamedata.ClassCategory(m.ItemClass) == "sanctum.relic" {
			return []string{"sanctum", "explicit"}
		}
		return []string{"explicit"}
	}
	return []string{t, "explicit"}
}

// contextOf returns the kind of item a class is, for stat variants tied to a kind.
func contextOf(class string) itemContext {
	cat := gamedata.ClassCategory(class)
	switch {
	case strings.HasPrefix(cat, "armour."):
		return "armour"
	case strings.HasPrefix(cat, "weapon."):
		return "weapon"
	case cat == "flask.charm":
		return "charm"
	case strings.HasPrefix(cat, "flask."):
		return "flask"
	case cat == "jewel":
		return "jewel"
	}
	return anyItem
}

var negationRe = regexp.MustCompile(`\b(increased|reduced|more|less)\b`)

var negationSwap = map[string]string{"increased": "reduced", "reduced": "increased", "more": "less", "less": "more"}

// negateKey swaps increased<->reduced and more<->less in a skeleton.
func negateKey(key string) (string, bool) {
	if !negationRe.MatchString(key) {
		return "", false
	}
	return negationRe.ReplaceAllStringFunc(key, func(w string) string { return negationSwap[w] }), true
}

// pick chooses among entries sharing a skeleton whose fixed numbers equal the
// mod's: the variant for the item's trade category, else the one for its kind,
// else the first generic one, else the first. Ties go to snapshot order.
func pick(cands []*entry, values []float64, category, kind itemContext) *entry {
	var best *entry
	bestRank := 4
	for _, e := range cands {
		if !e.literalsMatch(values) {
			continue
		}
		rank := 3 // a variant for other items
		switch {
		case e.context == anyItem:
			rank = 2
		case e.context == category:
			rank = 0
		case e.context == kind:
			rank = 1
		}
		if rank < bestRank {
			best, bestRank = e, rank
		}
	}
	return best
}

func (e *entry) literalsMatch(values []float64) bool {
	if len(values) != e.slots {
		return false
	}
	for i, v := range e.literals {
		if math.Abs(values[i]-v) > 1e-9 {
			return false
		}
	}
	return true
}

// result builds the Match for a mod's values (all numbers in the mod text).
func (e *entry) result(values []float64, negated bool) Match {
	r := Match{ID: e.id, Category: e.category, Text: e.text, Option: e.option, Negated: negated}
	sum := 0.0
	for i, v := range values {
		if _, fixed := e.literals[i]; fixed {
			continue
		}
		if negated {
			v = -v
		}
		r.Values = append(r.Values, v)
		sum += v
	}
	if len(r.Values) > 0 {
		r.Value = sum / float64(len(r.Values))
	}
	return r
}
