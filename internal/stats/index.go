package stats

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// apiResponse is the shape of /api/trade2/data/stats.
type apiResponse struct {
	Result []struct {
		ID      string `json:"id"` // category: "explicit", "implicit", "rune", ...
		Entries []struct {
			ID     string `json:"id"` // e.g. "explicit.stat_3299347043" or "explicit.stat_2954116742|56776"
			Text   string `json:"text"`
			Option *struct {
				Options []struct {
					ID   json.RawMessage `json:"id"`
					Text string          `json:"text"`
				} `json:"options"`
			} `json:"option"`
		} `json:"entries"`
	} `json:"result"`
}

// itemContext names the items a stat variant belongs to: "" (any item), a kind
// ("armour", "weapon", "charm", "flask", "jewel"; see contextOf) or a trade
// category ("weapon.wand", see gamedata.ClassCategory).
type itemContext string

const (
	anyItem itemContext = ""
	// localStat marks a "(Local)" variant until add resolves it to armour or weapon.
	localStat itemContext = "local"
)

// qualifiers are the trailing "(...)" markers the trade site adds to tell
// otherwise identical templates apart; item text never shows them. The value is
// the item context the variant applies to; "Local" is resolved per stat (the
// item's own defences on armour, its attack properties on weapons).
var qualifiers = map[string]itemContext{
	"Local":      localStat,
	"Charm":      "charm",
	"Flask":      "flask",
	"Jewel":      "jewel",
	"Global":     anyItem,
	"Gold Piles": anyItem,
	"Tablets":    anyItem,
	"Armour":     anyItem,
	"Weapons":    anyItem,
	"Jewellery":  anyItem,
}

var qualifierRe = regexp.MustCompile(`^([\s\S]*) \(([A-Za-z ]+)\)$`)

// unqualifiedVariants lists stats that share their template with other stats,
// carry no marker in the stats list, and are the variant the trade site uses on
// one kind or category of item. Keyed by the id after the category. Each is
// backed by live 1.0 listings in the answer keys (testdata/answer_key*.json).
var unqualifiedVariants = map[string]itemContext{
	// "#% increased Critical Hit Chance": weapons carry 2375316951 (28 of 28),
	// armour and jewellery the global 587431675.
	"stat_2375316951": "weapon",
	// "#% more Spell Damage" is listed three times, identically, in every
	// category. Each item class carries its own id:
	"stat_2886964002": "weapon.staff", // staves, 10 of 10
	"stat_586295982":  "weapon.wand",  // wands, 13 of 13
	"stat_3217704906": "armour.focus", // foci, 7 of 7
}

// entry is one matchable stat in one category; an option stat yields one entry per option.
type entry struct {
	id       string // trade stat id as listed (with its "|option" suffix for 1.0 option stats)
	option   int    // option of an option stat: the N of "id|N" or an option block's option id
	category string
	text     string          // template text as listed (option text substituted)
	context  itemContext     // items this variant is for; anyItem if generic
	literals map[int]float64 // number position -> fixed value, for numbers written into the template
	slots    int             // count of numbers ("#" and literals) in the template
}

// categoryIndex maps text skeletons to their entries in snapshot order.
type categoryIndex struct {
	exact  map[string][]*entry
	plural map[string][]*entry // keyed by singularKey(skeleton)
}

func parseIndex(b []byte) (*Index, error) {
	var resp apiResponse
	if err := json.Unmarshal(b, &resp); err != nil {
		return nil, fmt.Errorf("parse trade stats: %w", err)
	}
	ix := &Index{cats: map[string]*categoryIndex{}}
	for _, c := range resp.Result {
		for _, e := range c.Entries {
			if e.Option != nil && len(e.Option.Options) > 0 {
				for _, o := range e.Option.Options {
					ix.add(c.ID, e.ID, optionID(o.ID), strings.Replace(e.Text, "#", o.Text, 1))
				}
				continue
			}
			// 1.0 lists each option of an option stat as its own id,
			// "<base>|<option>"; the base id alone is not a stat. The listed
			// id is the one searches must send.
			_, opt, _ := strings.Cut(e.ID, "|")
			n, _ := strconv.Atoi(opt)
			ix.add(c.ID, e.ID, n, e.Text)
		}
	}
	if ix.n == 0 {
		return nil, errors.New("parse trade stats: no stats in response")
	}
	return ix, nil
}

// optionID decodes an option id given as a JSON number or string.
func optionID(raw json.RawMessage) int {
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		n, _ = strconv.Atoi(s)
	}
	return n
}

var defenceWords = regexp.MustCompile(`Armour|Evasion|Energy Shield|Block|Ward`)

func (ix *Index) add(category, id string, option int, text string) {
	e := &entry{id: id, option: option, category: category, text: text}
	tpl := text
	if m := qualifierRe.FindStringSubmatch(text); m != nil {
		if ctx, ok := qualifiers[m[2]]; ok {
			tpl, e.context = m[1], ctx
			if ctx == localStat {
				e.context = "weapon"
				if defenceWords.MatchString(tpl) {
					e.context = "armour"
				}
			}
		}
	}
	if _, after, ok := strings.Cut(id, "."); ok && e.context == anyItem {
		e.context = unqualifiedVariants[after]
	}
	key, nums := skeleton(tpl, true)
	e.slots = len(nums)
	for i, n := range nums {
		if n != "#" {
			if e.literals == nil {
				e.literals = map[int]float64{}
			}
			e.literals[i], _ = strconv.ParseFloat(n, 64)
		}
	}
	ci := ix.cats[category]
	if ci == nil {
		ci = &categoryIndex{exact: map[string][]*entry{}, plural: map[string][]*entry{}}
		ix.cats[category] = ci
	}
	if ix.ids == nil {
		ix.ids = map[string]bool{}
	}
	ix.ids[id] = true
	ci.exact[key] = append(ci.exact[key], e)
	sk := singularKey(key)
	ci.plural[sk] = append(ci.plural[sk], e)
	ix.n++
}

var (
	markupWithTagRe = regexp.MustCompile(`\[[^\]|]*\|([^\]]*)\]`)
	markupRe        = regexp.MustCompile(`\[([^\]|]*)\]`)
	anAdditionalRe  = regexp.MustCompile(`(?i)\ban additional\b`)
	numberRe        = regexp.MustCompile(`[+-]?(?:\d+(?:\.\d+)?|#)`)
)

// skeleton normalizes mod text (template false) or a stat template (template
// true) for lookup: [Tag|Text] markup is resolved to Text, every number or "#"
// (with its sign) becomes "#", text is lower-cased and spaces are collapsed on
// each line. "an additional" counts as a number: the value 1 in mod text; in a
// template without other placeholders it is the placeholder ("Loads an
// additional bolt" also lists "Loads 2 additional bolts"), beside one it is the
// fixed value 1. It also returns the numbers it replaced, in order ("#" for
// template placeholders).
func skeleton(text string, template bool) (string, []string) {
	one := "1 additional"
	if template && !strings.Contains(text, "#") {
		one = "# additional"
	}
	var nums []string
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		line = markupWithTagRe.ReplaceAllString(line, "$1")
		line = markupRe.ReplaceAllString(line, "$1")
		line = anAdditionalRe.ReplaceAllString(line, one)
		line = numberRe.ReplaceAllStringFunc(line, func(n string) string {
			nums = append(nums, strings.TrimPrefix(n, "+"))
			return "#"
		})
		lines[i] = strings.ToLower(strings.Join(strings.Fields(line), " "))
	}
	return strings.Join(lines, "\n"), nums
}

var pluralRe = regexp.MustCompile(`\b([a-z]{3,})s\b`)

// singularKey drops a trailing "s" from every word of four or more letters, so
// "has # charm slots" and "has # charm slot" share a key.
func singularKey(key string) string {
	return pluralRe.ReplaceAllString(key, "$1")
}
