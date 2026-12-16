package trade

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

var update = flag.Bool("update", false, "rewrite golden files")

// fakeMatcher matches mods by their normalized text.
type fakeMatcher map[string]stats.Match

func (f fakeMatcher) Match(m parser.Mod) (stats.Match, bool) {
	r, ok := f[string(m.Type)+"|"+m.Text]
	return r, ok
}

func mt(cat, id string, v float64) stats.Match {
	return stats.Match{ID: cat + "." + id, Category: cat, Value: v, Values: []float64{v}}
}

// mtt is mt with the stat's trade text (needed where the text matters, e.g.
// local defence stats).
func mtt(cat, id, text string, v float64) stats.Match {
	m := mt(cat, id, v)
	m.Text = text
	return m
}

// testMatcher answers what the real index answers for each mod of
// queryCases (TestFakeMatcherAgreesWithSnapshot checks it), e.g. the listed
// "id|option" id of an option stat.
var testMatcher = fakeMatcher{
	"explicit|19% increased Rarity of Items found": mt("explicit", "stat_3917489142", 19),
	"explicit|+82 to Armour":                       mtt("explicit", "stat_3484657501", "# to Armour (Local)", 82),
	"explicit|+23 to maximum Energy Shield":        mtt("explicit", "stat_4052037485", "# to maximum Energy Shield (Local)", 23),
	"explicit|+35% to Fire Resistance":             mt("explicit", "stat_3372524247", 35),
	"explicit|+2 to Level of all Minion Skills":    mt("explicit", "stat_2162097452", 2),
	"explicit|35% reduced Attribute Requirements": {
		ID: "explicit.stat_3639275092", Category: "explicit", Value: -35, Values: []float64{35}, Negated: true,
	},
	"rune|+14% to Lightning Resistance":           mt("rune", "stat_1671376347", 14),
	"implicit|+28% to Cold Resistance":            mt("implicit", "stat_4220027924", 28),
	"explicit|+9 to Evasion Rating":               mtt("explicit", "stat_2144192055", "# to Evasion Rating", 9),
	"explicit|+59 to Accuracy Rating":             mt("explicit", "stat_803737631", 59),
	"explicit|+9% to Fire Resistance":             mt("explicit", "stat_3372524247", 9),
	"explicit|+5 to Strength":                     mt("explicit", "stat_4080418644", 5),
	"fractured|+120 to maximum Life":              mt("fractured", "stat_3299347043", 120),
	"explicit|30% increased Movement Speed":       mt("explicit", "stat_2250533757", 30),
	"explicit|+40% to Cold Resistance":            mt("explicit", "stat_4220027924", 40),
	"explicit|+38% to Lightning Resistance":       mt("explicit", "stat_1671376347", 38),
	"desecrated|+42% to Fire Resistance":          mt("desecrated", "stat_3372524247", 42),
	"enchant|10% increased Movement Speed":        mt("enchant", "stat_2250533757", 10),
	"explicit|50% increased Life Recovery rate":   mt("explicit", "stat_3240073117", 50),
	"explicit|25% reduced Flask Charges used":     mt("explicit", "stat_644456512", 25),
	"explicit|Upgrades Radius to Medium":          {ID: "explicit.stat_3891355829|1", Category: "explicit", Text: "Upgrades Radius to Medium", Option: 1},
	"explicit|1.5% increased Cast Speed":          mt("explicit", "stat_2891184298", 1.5),
	"explicit|+90 to maximum Energy Shield":       mtt("explicit", "stat_4052037485", "# to maximum Energy Shield (Local)", 90),
	"explicit|123% increased Energy Shield":       mtt("explicit", "stat_4015621042", "#% increased Energy Shield", 123),
	"explicit|+30 to Intelligence":                mt("explicit", "stat_328541901", 30),
	"explicit|+46 to Spirit":                      mt("explicit", "stat_3981240776", 46),
	"explicit|+30 to maximum Life":                mt("explicit", "stat_3299347043", 30),
	"explicit|+21% to Chaos Resistance":           mt("explicit", "stat_2923486259", 21),
	"explicit|+110 to maximum Life":               mt("explicit", "stat_3299347043", 110),
	"explicit|+36% to Fire Resistance":            mt("explicit", "stat_3372524247", 36),
	"explicit|+13% to Fire and Chaos Resistances": mt("explicit", "stat_378817135", 13),
}

type fakeGame struct{}

func (fakeGame) Category(class string) string {
	return map[string]string{
		"Helmets":       "armour.helmet",
		"Rings":         "accessory.ring",
		"Boots":         "armour.boots",
		"Life Flasks":   "flask.life",
		"Jewels":        "jewel",
		"Gloves":        "armour.gloves",
		"Body Armours":  "armour.chest",
		"Bows":          "weapon.bow",
		"Quarterstaves": "weapon.warstaff",
		"Wands":         "weapon.wand",
	}[class]
}

func (fakeGame) ExchangeID(name string) (string, bool) {
	id, ok := map[string]string{
		"Divine Orb":           "divine",
		"Exalted Orb":          "exalted",
		"Chaos Orb":            "chaos",
		"Omen of the Ancients": "omen-of-the-ancients",
	}[name]
	return id, ok
}

func mod(t parser.ModType, text string) parser.Mod { return parser.Mod{Type: t, Text: text} }

func tiered(t parser.ModType, aff parser.Affix, name string, tier int, text string) parser.Mod {
	return parser.Mod{Type: t, Affix: aff, Name: name, Tier: tier, Text: text}
}

type queryCase struct {
	name string
	item *parser.Item
}

func queryCases() []queryCase {
	E, P, S := parser.ModExplicit, parser.AffixPrefix, parser.AffixSuffix
	return []queryCase{
		{"rare_helmet_advanced", &parser.Item{
			Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, Name: "Gale Halo", BaseType: "Archon Crown",
			ItemLevel: 74, Quality: 20, RuneSockets: 1,
			Properties: map[string]float64{"Armour": 98, "Energy Shield": 133},
			Mods: []parser.Mod{
				mod(parser.ModRune, "+14% to Lightning Resistance"),
				tiered(E, P, "Hoarder's", 1, "19% increased Rarity of Items found"),
				tiered(E, P, "Hallowed", 2, "+82 to Armour"),
				tiered(E, P, "Hallowed", 2, "+23 to maximum Energy Shield"),
				tiered(E, S, "of the Volcano", 3, "+35% to Fire Resistance"),
				tiered(E, S, "of the Despot", 1, "+2 to Level of all Minion Skills"),
				tiered(E, S, "of the Proficient", 1, "35% reduced Attribute Requirements"),
			},
		}},
		{"rare_ring_plain", &parser.Item{
			Class: "Rings", Rarity: parser.RarityRare, Name: "Golem Grip", BaseType: "Sapphire Ring", ItemLevel: 12,
			Mods: []parser.Mod{
				mod(parser.ModImplicit, "+28% to Cold Resistance"),
				mod(E, "+9 to Evasion Rating"),
				mod(E, "+59 to Accuracy Rating"),
				mod(E, "+9% to Fire Resistance"),
				mod(E, "+5 to Strength"),
			},
		}},
		{"rare_boots_fractured_corrupted", &parser.Item{
			Advanced: true, Class: "Boots", Rarity: parser.RarityRare, Name: "Havoc Dash", BaseType: "Sandsworn Sandals",
			ItemLevel: 83, Corrupted: true, TwiceCorrupted: true, FracturedItem: true,
			Properties: map[string]float64{"Evasion Rating": 187, "Energy Shield": 64, "Runic Ward": 30},
			Mods: []parser.Mod{
				tiered(parser.ModEnchant, parser.AffixNone, "", 0, "10% increased Movement Speed"),
				tiered(parser.ModFractured, P, "Prime", 4, "+120 to maximum Life"),
				tiered(E, P, "Hellion's", 1, "30% increased Movement Speed"),
				tiered(E, S, "of the Ice", 2, "+40% to Cold Resistance"),
				tiered(E, S, "of the Storm", 3, "+38% to Lightning Resistance"),
				tiered(parser.ModDesecrated, S, "of Ulaman", 2, "+42% to Fire Resistance"),
				tiered(E, S, "of Shining", 8, "+5 to Strength"),
			},
		}},
		// Elemental resistances (and the fire part of the fire+chaos dual)
		// become one total; chaos resistance stays its own filter.
		{"rare_body_three_resistances", &parser.Item{
			Advanced: true, Class: "Body Armours", Rarity: parser.RarityRare, Name: "Havoc Shell", BaseType: "Sacrificial Regalia",
			ItemLevel: 81, Properties: map[string]float64{"Energy Shield": 312},
			Mods: []parser.Mod{
				tiered(E, P, "Virile", 2, "+110 to maximum Life"),
				tiered(E, P, "Seraphim's", 3, "+90 to maximum Energy Shield"),
				tiered(E, S, "of the Furnace", 3, "+36% to Fire Resistance"),
				tiered(E, S, "of the Tundra", 2, "+40% to Cold Resistance"),
				tiered(E, S, "of the Storm", 4, "+38% to Lightning Resistance"),
				tiered(E, S, "of Bameth", 3, "+21% to Chaos Resistance"),
				tiered(E, S, "of the Pyre", 4, "+13% to Fire and Chaos Resistances"),
			},
		}},
		// The live case: local ES% (and flat ES) are part of the displayed
		// Energy Shield, which is searched as a total instead.
		{"rare_body_energy_shield", &parser.Item{
			Advanced: true, Class: "Body Armours", Rarity: parser.RarityRare, Name: "Doom Coat", BaseType: "Havoc Raiment",
			ItemLevel: 82, Quality: 20, Properties: map[string]float64{"Energy Shield": 349, "Spirit": 46},
			Mods: []parser.Mod{
				tiered(E, P, "Unfaltering", 1, "123% increased Energy Shield"),
				tiered(E, P, "Seraphim's", 3, "+90 to maximum Energy Shield"),
				tiered(E, P, "Sovereign", 3, "+46 to Spirit"),
				tiered(E, P, "Sanguine", 5, "+30 to maximum Life"),
				tiered(E, S, "of the Genius", 2, "+30 to Intelligence"),
				tiered(E, S, "of the Ice", 3, "+40% to Cold Resistance"),
				tiered(E, S, "of the Storm", 4, "+38% to Lightning Resistance"),
			},
		}},
		{"magic_flask_advanced", &parser.Item{
			Advanced: true, Class: "Life Flasks", Rarity: parser.RarityMagic,
			BaseType: "Abundant Gargantuan Life Flask of the Endless", ItemLevel: 81,
			Mods: []parser.Mod{
				tiered(E, P, "Abundant", 2, "25% reduced Flask Charges used"),
				tiered(E, S, "of the Endless", 1, "50% increased Life Recovery rate"),
			},
		}},
		{"normal_base_superior", &parser.Item{
			Class: "Rings", Rarity: parser.RarityNormal, BaseType: "Superior Sapphire Ring", ItemLevel: 82,
			Mods: []parser.Mod{mod(parser.ModImplicit, "+28% to Cold Resistance")},
		}},
		{"rare_unidentified", &parser.Item{
			Class: "Gloves", Rarity: parser.RarityRare, BaseType: "Vaal Gloves", ItemLevel: 79, Unidentified: true,
			Properties: map[string]float64{"Armour": 150}, // unidentified: no defence filter
		}},
		{"rare_jewel_option_and_decimal", &parser.Item{
			Class: "Jewels", Rarity: parser.RarityRare, Name: "Behemoth Spark", BaseType: "Time-Lost Sapphire", ItemLevel: 43,
			Mods: []parser.Mod{
				mod(E, "Upgrades Radius to Medium"),
				mod(E, "1.5% increased Cast Speed"),
				mod(E, "Notable Passive Skills in Radius also grant 12% increased Chill Duration on Enemies"),
			},
		}},
		{"unique_corrupted_twice", &parser.Item{
			Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kaom's Heart", BaseType: "Conqueror Plate",
			ItemLevel: 82, Corrupted: true, TwiceCorrupted: true,
		}},
		{"unique_plain", &parser.Item{
			Class: "Amulets", Rarity: parser.RarityUnique, Name: "Astramentis", BaseType: "Stellar Amulet", ItemLevel: 80,
			Mods: []parser.Mod{mod(E, "+100 to all Attributes")},
		}},
		{"unique_unidentified", &parser.Item{
			Class: "Body Armours", Rarity: parser.RarityUnique, BaseType: "Conqueror Plate", ItemLevel: 82, Unidentified: true,
		}},
		{"waystone_magic_t6", &parser.Item{
			Advanced: true, Class: "Waystones", Rarity: parser.RarityMagic,
			BaseType: "Shattering Waystone (Tier 6) of Shocking", ItemLevel: 80, WaystoneTier: 6,
		}},
		{"waystone_corrupted_t15", &parser.Item{
			Class: "Waystones", Rarity: parser.RarityRare, Name: "Dread Pass", BaseType: "Waystone (Tier 15)",
			ItemLevel: 82, WaystoneTier: 15, Corrupted: true,
		}},
		{"gem_level_quality", &parser.Item{
			Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: "Herald of Ice", GemLevel: 18, Quality: 20,
		}},
		{"currency_divine", &parser.Item{
			Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb", StackSize: 3, MaxStackSize: 20,
		}},
		{"currency_exalted", &parser.Item{
			Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Exalted Orb", StackSize: 1, MaxStackSize: 20,
		}},
		{"omen_exchange", &parser.Item{
			Class: "Omen", Rarity: parser.RarityCurrency, BaseType: "Omen of the Ancients", StackSize: 1,
		}},
		{"currency_unknown_search", &parser.Item{
			Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Mysterious New Shard", StackSize: 7,
		}},
	}
}

func planJSON(t *testing.T, p *Plan) []byte {
	t.Helper()
	var v any
	switch p.Kind {
	case KindExchange:
		v = p.Exchange
	default:
		v = p.Search
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// checkGolden compares got with testdata/golden/<name>; got == nil means the
// file must not exist. -update rewrites (or removes) it.
func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	if *update {
		if got == nil {
			os.Remove(path)
			return
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	switch {
	case got == nil && err == nil:
		t.Errorf("%s exists but the plan has no such query", name)
	case got == nil:
	case err != nil:
		t.Fatalf("%v (run go test -update to create)", err)
	case !bytes.Equal(got, want):
		t.Errorf("query mismatch for %s\n--- got\n%s\n--- want\n%s", name, got, want)
	}
}

// Each case has <name>.json (the query sent first) and, for rare / magic
// gear with stat filters, <name>.ladder.json (the fallback ladder: see
// ladderJSON).
func TestBuildQueryGolden(t *testing.T) {
	for _, tc := range queryCases() {
		t.Run(tc.name, func(t *testing.T) {
			p := BuildQuery(tc.item, testMatcher, fakeGame{})
			checkGolden(t, tc.name+".json", planJSON(t, p))
			checkGolden(t, tc.name+".ladder.json", ladderJSON(t, p.Ladder))
		})
	}
}

// filtersSnapshot is testdata/filters.json (/api/trade2/data/filters, 1.0).
type filtersSnapshot struct {
	Result []struct {
		ID      string `json:"id"`
		Filters []struct {
			ID     string `json:"id"`
			MinMax bool   `json:"minMax"`
			Option *struct {
				Options []struct {
					ID *string `json:"id"`
				} `json:"options"`
			} `json:"option"`
		} `json:"filters"`
	} `json:"result"`
}

// TestQueriesUseValidFilters checks every emitted filter against the 1.0
// filter list: group and id exist, options are valid, ranges are min/max
// filters. Every search of the ladder is checked too.
func TestQueriesUseValidFilters(t *testing.T) {
	valid := validFilters(t)
	// Item searches use securable; the bulk exchange uses online.
	for _, st := range []string{StatusSecurable, StatusOnline} {
		if !valid["status_filters"]["status"].options[st] {
			t.Fatalf("status %q not a valid option", st)
		}
	}
	for _, tc := range queryCases() {
		p := BuildQuery(tc.item, testMatcher, fakeGame{})
		if p.Kind != KindSearch {
			if p.Exchange.Query.Status.Option != StatusOnline {
				t.Errorf("%s: exchange status = %q, want %q", tc.name, p.Exchange.Query.Status.Option, StatusOnline)
			}
			continue
		}
		if st := p.Search.Query.Status; st == nil || st.Option != StatusSecurable {
			t.Errorf("%s: search status = %+v, want %q", tc.name, st, StatusSecurable)
		}
		validateSearch(t, tc.name, p.Search, valid)
		for i, s := range ladderSearches(p.Ladder) {
			if s.Search.Query.Status == nil || s.Search.Query.Status.Option != StatusSecurable {
				t.Errorf("%s: ladder search %d status %+v", tc.name, i, s.Search.Query.Status)
			}
			validateSearch(t, fmt.Sprintf("%s (ladder %d %s)", tc.name, i, s.Kind), s.Search, valid)
		}
	}
}

type filterSpec struct {
	minMax  bool
	options map[string]bool
}

// validFilters reads testdata/filters.json into group → filter → spec.
func validFilters(t *testing.T) map[string]map[string]filterSpec {
	t.Helper()
	var snap filtersSnapshot
	if err := json.Unmarshal(readTestdata(t, "filters.json"), &snap); err != nil {
		t.Fatal(err)
	}
	valid := map[string]map[string]filterSpec{}
	for _, g := range snap.Result {
		valid[g.ID] = map[string]filterSpec{}
		for _, f := range g.Filters {
			s := filterSpec{minMax: f.MinMax}
			if f.Option != nil {
				s.options = map[string]bool{}
				for _, o := range f.Option.Options {
					if o.ID != nil {
						s.options[*o.ID] = true
					}
				}
			}
			valid[g.ID][f.ID] = s
		}
	}
	return valid
}

func validateSearch(t *testing.T, name string, req *SearchRequest, valid map[string]map[string]filterSpec) {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	if raw := string(b); strings.Contains(raw, "socket_filters") || strings.Contains(raw, "sale_type") {
		t.Errorf("%s: emits socket_filters or sale_type:\n%s", name, raw)
	}
	for gid, g := range req.Query.Filters {
		vg, ok := valid[gid]
		if !ok {
			t.Errorf("%s: unknown filter group %q", name, gid)
			continue
		}
		for fid, f := range g.Filters {
			s, ok := vg[fid]
			if !ok {
				t.Errorf("%s: unknown filter %s.%s", name, gid, fid)
				continue
			}
			if f.Option != "" && !s.options[f.Option] {
				t.Errorf("%s: invalid option %s.%s=%q", name, gid, fid, f.Option)
			}
			if (f.Min != nil || f.Max != nil) && !s.minMax {
				t.Errorf("%s: %s.%s is not a min/max filter", name, gid, fid)
			}
		}
	}
}

func TestBuildQueryPlanDetails(t *testing.T) {
	cases := map[string]*parser.Item{}
	for _, tc := range queryCases() {
		cases[tc.name] = tc.item
	}

	p := BuildQuery(cases["currency_exalted"], testMatcher, fakeGame{})
	if p.Kind != KindExchange || !p.Invert || p.ExchangeID != "exalted" ||
		p.Exchange.Query.Have[0] != "exalted" || p.Exchange.Query.Want[0] != "divine" {
		t.Errorf("exalted plan = %+v", p)
	}
	p = BuildQuery(cases["currency_divine"], testMatcher, fakeGame{})
	if p.Kind != KindExchange || p.Invert || p.ExchangeID != "divine" {
		t.Errorf("divine plan = %+v", p)
	}
	p = BuildQuery(cases["currency_unknown_search"], testMatcher, fakeGame{})
	if p.Kind != KindSearch || p.Search.Query.Type != "Mysterious New Shard" {
		t.Errorf("unknown currency plan = %+v", p)
	}

	// The jewel's chill-duration mod has no stat: it is reported, not searched.
	p = BuildQuery(cases["rare_jewel_option_and_decimal"], testMatcher, fakeGame{})
	if len(p.Unmatched) != 1 || !strings.Contains(p.Unmatched[0].Text, "Chill Duration") {
		t.Errorf("unmatched = %+v", p.Unmatched)
	}
	// Implicit and rune mods are never reported as unmatched, and elemental
	// resistances need no stat match (they become the pseudo total).
	p = BuildQuery(cases["rare_helmet_advanced"], fakeMatcher{}, fakeGame{})
	// (The reduced Attribute Requirements mod is trash: never searched, so not unmatched either.)
	if len(p.Unmatched) != 4 {
		t.Errorf("unmatched with empty matcher = %d, want the 4 valuable non-resistance explicit mods", len(p.Unmatched))
	}

	p = BuildQuery(cases["rare_helmet_advanced"], testMatcher, fakeGame{})
	s := p.Mods
	// Armour and maximum Energy Shield are local defences, covered by the
	// totals; the fire resistance is required by its own stat (the rune's
	// resistance is not searched). The gem level (a key mod) leads; the trash
	// mod is skipped.
	if len(s.Required) != 3 || s.Required[0] != "explicit.stat_2162097452" || s.Required[2] != "explicit.stat_3372524247" ||
		len(s.Trash) != 1 || len(s.Skipped) != 1 ||
		strings.Join(s.Defence, ",") != "+82 to Armour,+23 to maximum Energy Shield" {
		t.Errorf("helmet summary = %+v", s)
	}
	p = BuildQuery(cases["rare_boots_fractured_corrupted"], testMatcher, fakeGame{})
	// The key movement speed mods (enchant and explicit, each by its own
	// stat) lead; the others follow by tier (spec 7.3: the fractured T4 life
	// gets no boost); the T8 strength is skipped.
	if strings.Join(p.Mods.Required, ",") != "enchant.stat_2250533757,explicit.stat_2250533757,explicit.stat_4220027924,desecrated.stat_3372524247,explicit.stat_1671376347,fractured.stat_3299347043" ||
		strings.Join(p.Mods.Skipped, "|") != "+5 to Strength" {
		t.Errorf("boots summary = %+v", p.Mods)
	}

	if BuildQuery(nil, testMatcher, fakeGame{}) != nil {
		t.Error("nil item should give nil plan")
	}
	// No game data and no matcher still yields a usable query (the resistance
	// total needs neither), but no fallback ladder: without a category it
	// would match any item class.
	p = BuildQuery(cases["rare_ring_plain"], nil, nil)
	if p.Kind != KindSearch || p.Search.Query.Type != "Sapphire Ring" || len(p.Unmatched) != 2 || p.Ladder != nil ||
		len(p.Search.Query.Stats) != 1 || p.Search.Query.Stats[0].Filters[0].ID != PseudoEleRes {
		t.Errorf("no-deps plan = %+v", p)
	}

	// A normal item with a searched mod (here an enchant) keeps its stat
	// filter but gets no fallback ladder: dropping the base type would match
	// magic and rare items of the class at "normal" rarity only, a pointless
	// search.
	normal := &parser.Item{Class: "Rings", Rarity: parser.RarityNormal, BaseType: "Sapphire Ring", ItemLevel: 82,
		Mods: []parser.Mod{tiered(parser.ModEnchant, "", "", 1, "+5 to Strength")}}
	enchant := fakeMatcher{"enchant|+5 to Strength": mt("enchant", "stat_4080418644", 5)}
	p = BuildQuery(normal, enchant, fakeGame{})
	if len(p.Search.Query.Stats) != 1 || p.Ladder != nil {
		t.Errorf("normal ring: stats %+v, ladder %+v", p.Search.Query.Stats, p.Ladder)
	}
}

func TestStatBound(t *testing.T) {
	for _, c := range []struct{ in, want float64 }{
		{19, 17}, {2, 2}, {1, 1}, {35, 32}, {-35, -32}, {82, 74}, {1.5, 1.4}, {0.5, 0.5},
	} {
		if got := StatBound(c.in); got != c.want {
			t.Errorf("StatBound(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestMagicBaseType(t *testing.T) {
	plain := &parser.Item{Rarity: parser.RarityMagic, BaseType: "Abundant Gargantuan Life Flask of the Endless",
		Mods: []parser.Mod{mod(parser.ModExplicit, "25% reduced Flask Charges used")}}
	if got := plain.MagicBaseType(); got != "" {
		t.Errorf("plain magic base = %q, want empty", got)
	}
	noMods := &parser.Item{Rarity: parser.RarityMagic, BaseType: "Sapphire Ring"}
	if got := noMods.MagicBaseType(); got != "Sapphire Ring" {
		t.Errorf("no-mod magic base = %q", got)
	}
}

// Fractured magic / rare gear asks for fractured items only in the searches that keep a stat a
// fractured modifier feeds. A fractured local defence mod is only part of the defence total: no
// search asks for fractured items. With the life line fractured instead, every search that keeps
// the life asks.
func TestFracturedItemFilter(t *testing.T) {
	fractured := func(f Filter, ok bool) bool { return ok && f.Option == "true" }
	misc := func(req *SearchRequest) (Filter, bool) {
		g := req.Query.Filters[GroupMisc]
		if g == nil {
			return Filter{}, false
		}
		f, ok := g.Filters["fractured_item"]
		return f, ok
	}
	E, F := parser.ModExplicit, parser.ModFractured
	matcher := fakeMatcher{
		"fractured|+90 to maximum Energy Shield": mtt("fractured", "stat_4052037485", "# to maximum Energy Shield (Local)", 90),
		"explicit|+110 to maximum Life":          mt("explicit", "stat_3299347043", 110),
		"fractured|+110 to maximum Life":         mt("fractured", "stat_3299347043", 110),
	}
	for _, rarity := range []parser.Rarity{parser.RarityRare, parser.RarityMagic} {
		for _, lifeFractured := range []bool{false, true} {
			life, es := E, F
			if lifeFractured {
				life, es = F, E
				matcher["explicit|+90 to maximum Energy Shield"] = mtt("explicit", "stat_4052037485", "# to maximum Energy Shield (Local)", 90)
			}
			item := &parser.Item{
				Advanced: true, Class: "Body Armours", Rarity: rarity, BaseType: "Sacrificial Regalia", ItemLevel: 81, FracturedItem: true,
				Properties: map[string]float64{"Energy Shield": 349},
				Mods: []parser.Mod{
					tiered(es, parser.AffixPrefix, "Seraphim's", 3, "+90 to maximum Energy Shield"),
					tiered(life, parser.AffixPrefix, "Virile", 2, "+110 to maximum Life"),
				},
			}
			at := fmt.Sprintf("%s, life fractured %v", rarity, lifeFractured)
			p := BuildQuery(item, matcher, fakeGame{})
			if f, ok := misc(p.Search); fractured(f, ok) != lifeFractured {
				t.Errorf("%s: strict fractured_item = %+v (%v)", at, f, ok)
			}
			if p.Ladder == nil {
				t.Fatalf("%s: no fallback ladder", at)
			}
			for i, s := range ladderSearches(p.Ladder) {
				keepsLife := len(s.Kept) > 0
				if f, ok := misc(s.Search); fractured(f, ok) != (lifeFractured && keepsLife) {
					t.Errorf("%s: ladder search %d (%s, kept %q) fractured_item = %+v (%v)", at, i, s.Kind, s.Kept, f, ok)
				}
			}
			// The ES mod is folded into the ES total, not a stat filter.
			if strings.Join(p.Mods.Defence, ",") != "+90 to maximum Energy Shield" {
				t.Errorf("%s: defence mods = %v", at, p.Mods.Defence)
			}
			item.FracturedItem = false
			if f, ok := misc(BuildQuery(item, matcher, fakeGame{}).Search); ok {
				t.Errorf("%s: unfractured item has fractured_item = %+v", at, f)
			}
		}
	}
	// Uniques are searched by name; a fractured flag adds nothing there.
	unique := &parser.Item{Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kaom's Heart", BaseType: "Conqueror Plate", FracturedItem: true}
	if f, ok := misc(BuildQuery(unique, matcher, fakeGame{}).Search); ok {
		t.Errorf("unique has fractured_item = %+v", f)
	}
}

// shapeMatcher is prioMatcher plus a key mod and a local defence mod.
func shapeMatcher() fakeMatcher {
	m := fakeMatcher{
		"explicit|+3 to Level of all Projectile Skills": mtt("explicit", "stat_1202301673", "# to Level of all Projectile Skills", 3),
		"explicit|123% increased Energy Shield":         mtt("explicit", "stat_4015621042", "#% increased Energy Shield", 123),
		"fractured|+120 to maximum Life":                mtt("fractured", "stat_3299347043", "# to maximum Life", 120),
		"explicit|30% increased Movement Speed":         mtt("explicit", "stat_2250533757", "#% increased Movement Speed", 30),
		"explicit|40% increased Projectile Speed":       mtt("explicit", "stat_3759663284", "#% increased Projectile Speed", 40),
		"explicit|+40% to Cold Resistance":              mtt("explicit", "stat_4220027924", "#% to Cold Resistance", 40),
		"explicit|+30% to Fire Resistance":              mtt("explicit", "stat_3372524247", "#% to Fire Resistance", 30),
	}
	for k, v := range prioMatcher {
		m[k] = v
	}
	return m
}

// Labels of dropped stats: a pseudo by its trade text with the total, one mod
// by its text, several mods of one stat by the stat text with their sum.
func TestStatLabels(t *testing.T) {
	sel, _, _ := selectStats(parseItem(t, skullWhorl), snapshotIndex(t), strictStats, localTotals{})
	got := map[string]string{}
	for _, c := range append(sel.keys, sel.and...) {
		got[c.id] = c.label()
	}
	want := map[string]string{
		idRarity:                   "27% increased Rarity of Items found",
		"explicit.stat_1754445556": "Adds 3 to 66 Lightning damage to Attacks",
		"pseudo.pseudo_total_mana": "+158 total maximum Mana",
		PseudoEleRes:               "+83% total Elemental Resistance",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("labels = %q, want %q", got, want)
	}

	// Two flat mods keep the sign; a stat with two numbers, or a negated
	// one, is named by its first mod.
	m := fakeMatcher{
		"explicit|+100 to Accuracy Rating":                    mtt("explicit", "stat_803737631", "# to Accuracy Rating", 100),
		"desecrated|+50 to Accuracy Rating":                   mtt("explicit", "stat_803737631", "# to Accuracy Rating", 50),
		"explicit|Adds 3 to 66 Lightning damage to Attacks":   mtt("explicit", "stat_1754445556", "Adds # to # Lightning damage to Attacks", 34.5),
		"desecrated|Adds 2 to 10 Lightning damage to Attacks": mtt("explicit", "stat_1754445556", "Adds # to # Lightning damage to Attacks", 6),
		"explicit|10% reduced Cast Speed":                     {ID: "explicit.stat_2891184298", Category: "explicit", Text: "#% increased Cast Speed", Value: -10, Values: []float64{10}, Negated: true},
		"desecrated|5% reduced Cast Speed":                    {ID: "explicit.stat_2891184298", Category: "explicit", Text: "#% increased Cast Speed", Value: -5, Values: []float64{5}, Negated: true},
		"explicit|1.5% increased Cast Speed":                  mtt("explicit", "stat_2891184298", "#% increased Cast Speed", 1.5),
	}
	two := func(a, b string) map[string]string {
		item := prioRing(tiered(parser.ModExplicit, parser.AffixPrefix, "", 1, a), tiered(parser.ModDesecrated, parser.AffixSuffix, "", 1, b))
		sel, _, _ := selectStats(item, m, strictStats, localTotals{})
		out := map[string]string{}
		for _, c := range sel.and {
			out[c.id] = c.label()
		}
		return out
	}
	for _, c := range []struct{ a, b, want string }{
		{"+100 to Accuracy Rating", "+50 to Accuracy Rating", "+150 to Accuracy Rating"},
		{"Adds 3 to 66 Lightning damage to Attacks", "Adds 2 to 10 Lightning damage to Attacks", "Adds 3 to 66 Lightning damage to Attacks"},
		{"10% reduced Cast Speed", "5% reduced Cast Speed", "10% reduced Cast Speed"},
	} {
		got := two(c.a, c.b)
		if len(got) != 1 {
			t.Errorf("%q + %q: %d candidates", c.a, c.b, len(got))
		}
		for _, l := range got {
			if l != c.want {
				t.Errorf("%q + %q: label %q, want %q", c.a, c.b, l, c.want)
			}
		}
	}
	if f := formatValue(31.5); f != "31.5" {
		t.Errorf("formatValue(31.5) = %q", f)
	}
	if f := formatValue(83); f != "83" {
		t.Errorf("formatValue(83) = %q", f)
	}
}

// The exact search of gear never uses a pseudo total; no ladder search keeps the base type.
// Uniques are left out: their search requires key mods by their total, as before (see
// TestUniqueSearchRequiresKeyMods). Tablets too: every search of theirs keeps the base type and
// asks for the uses remaining, a pseudo stat.
func TestExactNoPseudoAnywhere(t *testing.T) {
	check := func(name string, item *parser.Item, p *Plan) {
		t.Helper()
		if p.Kind != KindSearch || IsTablet(item.Class) {
			return
		}
		if !item.IsUnique() {
			for _, g := range p.Search.Query.Stats {
				for _, f := range g.Filters {
					if strings.HasPrefix(f.ID, "pseudo.") {
						t.Errorf("%s: exact search has %s", name, f.ID)
					}
				}
			}
		}
		for i, s := range ladderSearches(p.Ladder) {
			if s.Search.Query.Type != "" {
				t.Errorf("%s: ladder search %d (%s) type %q", name, i, s.Kind, s.Search.Query.Type)
			}
		}
	}
	ix := snapshotIndex(t)
	game := snapshotGame(t)
	totals := 0
	for _, path := range clipboardFixtures(t) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		item, err := parser.Parse(string(b))
		if err != nil || item == nil {
			continue
		}
		p := BuildQuery(item, ix, game)
		check(filepath.Base(path), item, p)
		if near := p.Ladder.Near(); near != nil && strings.Contains(queryJSON(t, near.Search.Query), `"pseudo.`) {
			totals++
		}
	}
	for _, tc := range queryCases() {
		check(tc.name, tc.item, BuildQuery(tc.item, testMatcher, fakeGame{}))
	}
	t.Logf("%d fixtures whose near search has a pseudo total", totals)
	if totals == 0 {
		t.Error("no fixture's near search has a pseudo total")
	}
}

// A plain copy (no tiers): every mod a hard filter, valuable first, then
// item order.
func TestTierlessCopyAllHard(t *testing.T) {
	item := prioRing(prioMod(idAccuracy, 0), prioMod(idSpell, 0), prioMod(idRarity, 0), prioMod(idAttack, 0))
	item.Advanced = false
	p := BuildQuery(item, shapeMatcher(), fakeGame{})
	// Valuable first, minor (accuracy) last, item order between.
	if got := describeQuery(p.Search.Query); got != "and[rar:13 spell:27 attack:9 acc:90]" {
		t.Errorf("exact = %q", got)
	}
}

// equipmentMins is the min of every equipment filter of q, by id.
func equipmentMins(q Query) map[string]float64 {
	out := map[string]float64{}
	if g := q.Filters[GroupEquipment]; g != nil {
		for id, f := range g.Filters {
			if f.Min != nil {
				out[id] = *f.Min
			}
		}
	}
	return out
}

// Spec 7.1: the trade site filters Armour, Evasion and Energy Shield at 20 %
// quality, so the defence totals are asked for at 20 % quality; Runic Ward is
// not scaled.
func TestDefenceQualityNorm(t *testing.T) {
	E, S := parser.ModExplicit, parser.AffixSuffix
	chest := func(quality int, props map[string]float64) *parser.Item {
		return &parser.Item{Advanced: true, Class: "Body Armours", Rarity: parser.RarityRare, BaseType: "Vile Robe", ItemLevel: 82,
			Quality: quality, Properties: props,
			Mods: []parser.Mod{tiered(E, S, "", 2, "+36% to Fire Resistance"), tiered(E, S, "", 1, "+110 to maximum Life")}}
	}
	for _, c := range []struct {
		name    string
		quality int
		props   map[string]float64
		want    map[string]float64 // exact search
		loose   map[string]float64
	}{
		{"ES 612 at 0%", 0, map[string]float64{"Energy Shield": 612},
			map[string]float64{"es": 661}, map[string]float64{"es": statBound(734.4, RelaxedStatMinFactor)}},
		{"ES 612 at 20%", 20, map[string]float64{"Energy Shield": 612},
			map[string]float64{"es": statBound(612, StatMinFactor)}, map[string]float64{"es": statBound(612, RelaxedStatMinFactor)}},
		{"ES 695 at 17%", 17, map[string]float64{"Energy Shield": 695},
			map[string]float64{"es": statBound(modvalue.QualityNorm(695, 17), StatMinFactor)},
			map[string]float64{"es": statBound(modvalue.QualityNorm(695, 17), RelaxedStatMinFactor)}},
		{"evasion and armour at 5%, ward not scaled", 5, map[string]float64{"Evasion Rating": 1090, "Armour": 249, "Runic Ward": 100},
			map[string]float64{"ev": statBound(modvalue.QualityNorm(1090, 5), StatMinFactor), "ar": statBound(modvalue.QualityNorm(249, 5), StatMinFactor), "ward": 90},
			map[string]float64{"ev": statBound(modvalue.QualityNorm(1090, 5), RelaxedStatMinFactor), "ar": statBound(modvalue.QualityNorm(249, 5), RelaxedStatMinFactor), "ward": 80}},
	} {
		p := BuildQuery(chest(c.quality, c.props), testMatcher, fakeGame{})
		if got := equipmentMins(p.Search.Query); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: exact %v, want %v", c.name, got, c.want)
		}
		if got := equipmentMins(p.Ladder.Loose().Search.Query); !reflect.DeepEqual(got, c.loose) {
			t.Errorf("%s: loose %v, want %v", c.name, got, c.loose)
		}
	}
}

// weaponMatcher matches the weapon mods of TestWeaponDPSFilters (real stat
// ids and texts).
var weaponMatcher = fakeMatcher{
	"explicit|Adds 68 to 124 Fire Damage":              mtt("explicit", "stat_709508406", "Adds # to # Fire Damage", 96),
	"explicit|Adds 17 to 28 Physical Damage":           mtt("explicit", "stat_1940865751", "Adds # to # Physical Damage", 22.5),
	"explicit|118% increased Physical Damage":          mtt("explicit", "stat_1509134228", "#% increased Physical Damage", 118),
	"desecrated|16% increased Attack Speed":            mtt("desecrated", "stat_210067635", "#% increased Attack Speed (Local)", 16),
	"explicit|+19% to Critical Damage Bonus":           mtt("explicit", "stat_2694482655", "#% to Critical Damage Bonus", 19),
	"explicit|Grants 5 Life per Enemy Hit":             mtt("explicit", "stat_821021828", "Grants # Life per Enemy Hit", 5),
	"explicit|Adds 3 to 81 Lightning Damage":           mtt("explicit", "stat_3336890334", "Adds # to # Lightning Damage", 42),
	"explicit|Gain 28% of Damage as Extra Fire Damage": mtt("explicit", "stat_3015669065", "Gain #% of Damage as Extra Fire Damage", 28),
}

// Spec 7.2: rare and magic weapons are searched by their DPS: dps, plus pdps
// or edps when it is at least half of it. The local mods that only feed those
// numbers are left to the totals (Summary.Damage).
func TestWeaponDPSFilters(t *testing.T) {
	E, D, P, S := parser.ModExplicit, parser.ModDesecrated, parser.AffixPrefix, parser.AffixSuffix
	bowMods := []parser.Mod{
		tiered(E, P, "", 2, "Adds 68 to 124 Fire Damage"),
		tiered(E, P, "", 5, "Adds 17 to 28 Physical Damage"),
		tiered(E, P, "", 4, "118% increased Physical Damage"),
		tiered(D, S, "", 1, "16% increased Attack Speed"),
		tiered(E, S, "", 3, "+19% to Critical Damage Bonus"),
		tiered(E, S, "", 1, "Grants 5 Life per Enemy Hit"),
	}
	bow := &parser.Item{Advanced: true, Class: "Bows", Rarity: parser.RarityRare, BaseType: "Obliterator Bow", ItemLevel: 82,
		Properties: map[string]float64{"Physical Damage": 235, "Fire Damage": 96, "Critical Hit Chance": 5, "Attacks per Second": 1.20},
		Mods:       bowMods}
	p := BuildQuery(bow, weaponMatcher, fakeGame{})
	// pdps = 235 × 1.2 at 20 % quality = 338.4; edps = 96 × 1.2 = 115.2. The exact search asks
	// for 95 % of the DPS totals. Attacks per second 1.20: at least 1.14 (95 %; spec 7.2b),
	// loose 1.08.
	want := map[string]float64{"dps": statBound(453.6, 0.95), "pdps": statBound(338.4, 0.95), "aps": 1.14}
	if got := equipmentMins(p.Search.Query); !reflect.DeepEqual(got, want) {
		t.Errorf("bow: equipment %v, want %v", got, want)
	}
	if ids := groupIDs(p.Search.Query.Stats); strings.Join(ids["and"], ",") != "explicit.stat_2694482655,explicit.stat_821021828" {
		t.Errorf("bow: stats %v", ids)
	}
	if wantDamage := []string{"Adds 68 to 124 Fire Damage", "Adds 17 to 28 Physical Damage", "118% increased Physical Damage", "16% increased Attack Speed"}; !reflect.DeepEqual(p.Mods.Damage, wantDamage) {
		t.Errorf("bow: damage mods %q, want %q", p.Mods.Damage, wantDamage)
	}
	if p.Ladder == nil {
		t.Fatal("bow: no ladder")
	}
	for _, s := range p.Ladder.Stats() {
		if strings.Contains(s.Label, "Damage") && !strings.Contains(s.Label, "Critical") {
			t.Errorf("bow: ladder stat %q", s.Label)
		}
	}
	// Every search but the loose one asks for 95 % of the DPS totals (near and the searches one
	// stat short with their attacks per second at 80 %'s bound, the 90 % searches as the exact
	// one); the loose search for 90 %.
	loose := map[string]float64{"dps": statBound(453.6, 0.90), "pdps": statBound(338.4, 0.90), "aps": 1.08}
	if got := equipmentMins(p.Ladder.Loose().Search.Query); !reflect.DeepEqual(got, loose) {
		t.Errorf("bow: loose equipment %v, want %v", got, loose)
	}
	short := map[string]float64{"dps": statBound(453.6, 0.95), "pdps": statBound(338.4, 0.95), "aps": 1.08}
	if got := equipmentMins(p.Ladder.Near().Search.Query); !reflect.DeepEqual(got, short) {
		t.Errorf("bow: near equipment %v, want %v", got, short)
	}
	if got := equipmentMins(p.Ladder.NearWithout([]int{1}).Search.Query); !reflect.DeepEqual(got, short) {
		t.Errorf("bow: one stat short equipment %v, want %v", got, short)
	}
	if got := equipmentMins(p.Ladder.Subset([]int{0}).Search.Query); !reflect.DeepEqual(got, want) {
		t.Errorf("bow: core equipment %v, want the exact search's %v", got, want)
	}
	shorts := 0
	for _, c := range ladderCases(p.Ladder) {
		w := want
		switch {
		case c.fs.Kind == FallbackLoose:
			w = loose
		case c.factor != StatMinFactor:
			w, shorts = short, shorts+1
		}
		if got := equipmentMins(c.fs.Search.Query); !reflect.DeepEqual(got, w) {
			t.Errorf("bow: %s search equipment %v, want %v", c.fs.Kind, got, w)
		}
	}
	if shorts == 0 {
		t.Error("bow: no search one stat short")
	}

	// At 20 % quality, with chaos damage: chaos adds to dps only.
	golem := &parser.Item{Advanced: true, Class: "Bows", Rarity: parser.RarityRare, BaseType: "Fanatic Bow", ItemLevel: 82, Quality: 20,
		Properties: map[string]float64{"Physical Damage": 269.5, "Lightning Damage": 52, "Chaos Damage": 46, "Attacks per Second": 1.38},
		Mods:       bowMods[4:]}
	// 371.91 + 71.76 + 63.48 = 507.15, as the site has it.
	want = map[string]float64{"dps": statBound(269.5*1.38+52*1.38+46*1.38, 0.95), "pdps": statBound(269.5*1.38, 0.95)}
	if got := equipmentMins(BuildQuery(golem, weaponMatcher, fakeGame{}).Search.Query); !near(got["dps"], want["dps"]) || !near(got["pdps"], want["pdps"]) || got["aps"] != 1.31 || len(got) != 3 {
		t.Errorf("chaos bow: equipment %v, want %v", got, want)
	}

	// An elemental quarterstaff: dps and edps, no pdps.
	staff := &parser.Item{Advanced: true, Class: "Quarterstaves", Rarity: parser.RarityRare, BaseType: "Dreaming Quarterstaff", ItemLevel: 82, Quality: 13,
		Properties: map[string]float64{"Physical Damage": 129, "Elemental Damage": 14.5 + 113 + 140.5, "Attacks per Second": 1.58},
		Mods:       bowMods[4:]}
	pdps, edps := modvalue.QualityNorm(129*1.58, 13), 268*1.58
	got := equipmentMins(BuildQuery(staff, weaponMatcher, fakeGame{}).Search.Query)
	if !near(got["dps"], statBound(pdps+edps, 0.95)) || !near(got["edps"], statBound(edps, 0.95)) || got["aps"] != 1.5 || len(got) != 3 {
		t.Errorf("quarterstaff: equipment %v (pdps %.2f, edps %.2f)", got, pdps, edps)
	}

	// A magic bow too (single element: "Lightning Damage").
	magic := &parser.Item{Advanced: true, Class: "Bows", Rarity: parser.RarityMagic, BaseType: "Gemini Bow", Name: "Arcing Gemini Bow", ItemLevel: 80,
		Properties: map[string]float64{"Physical Damage": 55.5, "Lightning Damage": 42, "Attacks per Second": 1.15},
		Mods:       []parser.Mod{tiered(E, P, "", 1, "Adds 3 to 81 Lightning Damage")}}
	p = BuildQuery(magic, weaponMatcher, fakeGame{})
	if got := equipmentMins(p.Search.Query); !near(got["dps"], statBound(modvalue.QualityNorm(55.5*1.15, 0)+42*1.15, 0.95)) || len(p.Search.Query.Stats) != 0 || len(p.Mods.Damage) != 1 {
		t.Errorf("magic bow: equipment %v, stats %v, damage %q", got, groupIDs(p.Search.Query.Stats), p.Mods.Damage)
	}

	// A wand has no "Attacks per Second": no DPS filter, its mods stay stats.
	wand := &parser.Item{Advanced: true, Class: "Wands", Rarity: parser.RarityRare, BaseType: "Withered Wand", ItemLevel: 82,
		Mods: []parser.Mod{tiered(E, P, "", 2, "Adds 17 to 28 Physical Damage"), tiered(E, P, "", 1, "Gain 28% of Damage as Extra Fire Damage")}}
	p = BuildQuery(wand, weaponMatcher, fakeGame{})
	if p.Search.Query.Filters[GroupEquipment] != nil || len(p.Mods.Damage) != 0 || len(groupIDs(p.Search.Query.Stats)["and"]) != 2 {
		t.Errorf("wand: equipment %+v, stats %v, damage %q", p.Search.Query.Filters[GroupEquipment], groupIDs(p.Search.Query.Stats), p.Mods.Damage)
	}

	// A normal base and a unique: no DPS filter.
	normal := &parser.Item{Class: "Bows", Rarity: parser.RarityNormal, BaseType: "Obliterator Bow", ItemLevel: 82, Properties: bow.Properties}
	unique := &parser.Item{Class: "Bows", Rarity: parser.RarityUnique, Name: "Widowhail", BaseType: "Obliterator Bow", ItemLevel: 82, Properties: bow.Properties, Mods: bowMods}
	for _, it := range []*parser.Item{normal, unique} {
		if p := BuildQuery(it, weaponMatcher, fakeGame{}); p.Search.Query.Filters[GroupEquipment] != nil {
			t.Errorf("%s bow: equipment %+v", it.Rarity, p.Search.Query.Filters[GroupEquipment])
		}
	}
}

// A weapon's price follows about the tenth power of its DPS, so its searches ask for DPS closer
// to the item's than for its other values: named factors beside NearStatMinFactor (only the
// loose search at 90 %).
func TestWeaponDPSFactorConstants(t *testing.T) {
	if WeaponDPSFactor != 0.95 || WeaponLooseDPSFactor != 0.90 {
		t.Errorf("WeaponDPSFactor %v, WeaponLooseDPSFactor %v; want 0.95 and 0.90", WeaponDPSFactor, WeaponLooseDPSFactor)
	}
}

// Search applies the DPS factor it is given, at StatMinFactor too (Subset's argument is read): a
// 50 % DPS factor asks for half the DPS.
func TestLadderSearchAppliesDPSFactor(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "items", "warstaff_onslaught_song.txt"))
	if err != nil {
		t.Fatal(err)
	}
	item, err := parser.Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	l := BuildQuery(item, snapshotIndex(t), snapshotGame(t)).Ladder
	if l == nil {
		t.Fatal("no ladder")
	}
	got := equipmentMins(l.search(FallbackDrop, l.stats, StatMinFactor, 0.5).Search.Query)
	if want := statBound(607.608, 0.5); math.Abs(got["dps"]-want) > 0.11 || got["aps"] != 1.65 {
		t.Errorf("at StatMinFactor with a DPS factor 0.5: equipment %v, want dps ≥ %v, aps 1.65", got, want)
	}
}

// near reports whether a and b differ by less than 1e-9.
func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

// Spec 7.2b: a weapon's searches also ask for its attacks per second, at
// floor2(aps × (1 − (1 − factor)/2)): 0.95 of it with the 90 % searches,
// 0.90 with near and loose; it travels with the DPS filters through every
// ladder search. The live quarterstaff (540 physical DPS at 1.74 attacks per
// second).
func TestWeaponAttacksPerSecond(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "items", "warstaff_onslaught_song.txt"))
	if err != nil {
		t.Fatal(err)
	}
	item, err := parser.Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	p := BuildQuery(item, snapshotIndex(t), snapshotGame(t))
	// Dps 607.608 and pdps 539.748 at 95 %; near and loose at 90 %.
	if got, want := equipmentMins(p.Search.Query), map[string]float64{"dps": 577.2, "pdps": 512.8, "aps": 1.65}; !reflect.DeepEqual(got, want) {
		t.Errorf("exact: equipment %v, want %v", got, want)
	}
	if p.Ladder == nil {
		t.Fatal("no ladder")
	}
	// Near at 95 % too.
	if got, want := equipmentMins(p.Ladder.Near().Search.Query), map[string]float64{"dps": 577.2, "pdps": 512.8, "aps": 1.56}; !reflect.DeepEqual(got, want) {
		t.Errorf("near: equipment %v, want %v", got, want)
	}
	if got, want := equipmentMins(p.Ladder.Loose().Search.Query), map[string]float64{"dps": 546.8, "pdps": 485.8, "aps": 1.56}; !reflect.DeepEqual(got, want) {
		t.Errorf("loose: equipment %v, want %v", got, want)
	}
	for _, c := range ladderCases(p.Ladder) {
		want := 1.65
		if c.factor != StatMinFactor {
			want = 1.56 // 1.74 × 0.90 = 1.566
		}
		if got := equipmentMins(c.fs.Search.Query)["aps"]; got != want {
			t.Errorf("%s: aps ≥ %v, want %v", c.fs.Kind, got, want)
		}
	}
	if got := equipmentMins(p.Ladder.Near().Search.Query)["aps"]; got != 1.56 {
		t.Errorf("near: aps ≥ %v", got)
	}
	if got := equipmentMins(p.Ladder.Loose().Search.Query)["aps"]; got != 1.56 {
		t.Errorf("loose: aps ≥ %v", got)
	}
	// No attacks per second, no filter: a ring.
	ring := &parser.Item{Advanced: true, Class: "Rings", Rarity: parser.RarityRare, BaseType: "Ruby Ring", ItemLevel: 82,
		Mods: []parser.Mod{tiered(parser.ModExplicit, parser.AffixSuffix, "", 1, "+40% to Fire Resistance")}}
	if _, ok := equipmentMins(BuildQuery(ring, testMatcher, fakeGame{}).Search.Query)["aps"]; ok {
		t.Error("ring: aps filter")
	}
	// floor2 without float noise: 1.2 × 0.95 is 1.14, not 1.13.
	for _, c := range []struct{ aps, factor, want float64 }{{1.2, 0.9, 1.14}, {1.5, 0.8, 1.35}, {1.74, 0.9, 1.65}, {1.74, 0.8, 1.56}} {
		if got := apsBound(c.aps, c.factor); got != c.want {
			t.Errorf("apsBound(%v, %v) = %v, want %v", c.aps, c.factor, got, c.want)
		}
	}
}
