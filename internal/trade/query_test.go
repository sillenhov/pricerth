package trade

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	"rune|+14% to Lightning Resistance":         mt("rune", "stat_1671376347", 14),
	"implicit|+28% to Cold Resistance":          mt("implicit", "stat_4220027924", 28),
	"explicit|+9 to Evasion Rating":             mtt("explicit", "stat_2144192055", "# to Evasion Rating", 9),
	"explicit|+59 to Accuracy Rating":           mt("explicit", "stat_803737631", 59),
	"explicit|+9% to Fire Resistance":           mt("explicit", "stat_3372524247", 9),
	"explicit|+5 to Strength":                   mt("explicit", "stat_4080418644", 5),
	"fractured|+120 to maximum Life":            mt("fractured", "stat_3299347043", 120),
	"explicit|30% increased Movement Speed":     mt("explicit", "stat_2250533757", 30),
	"explicit|+40% to Cold Resistance":          mt("explicit", "stat_4220027924", 40),
	"explicit|+38% to Lightning Resistance":     mt("explicit", "stat_1671376347", 38),
	"desecrated|+42% to Fire Resistance":        mt("desecrated", "stat_3372524247", 42),
	"enchant|10% increased Movement Speed":      mt("enchant", "stat_2250533757", 10),
	"explicit|50% increased Life Recovery rate": mt("explicit", "stat_3240073117", 50),
	"explicit|25% reduced Flask Charges used":   mt("explicit", "stat_644456512", 25),
	"explicit|Upgrades Radius to Medium":        {ID: "explicit.stat_3891355829|1", Category: "explicit", Text: "Upgrades Radius to Medium", Option: 1},
	"explicit|1.5% increased Cast Speed":        mt("explicit", "stat_2891184298", 1.5),
	"explicit|+90 to maximum Energy Shield":     mtt("explicit", "stat_4052037485", "# to maximum Energy Shield (Local)", 90),
	"explicit|123% increased Energy Shield":     mtt("explicit", "stat_4015621042", "#% increased Energy Shield", 123),
	"explicit|+30 to Intelligence":              mt("explicit", "stat_328541901", 30),
	"explicit|+46 to Spirit":                    mt("explicit", "stat_3981240776", 46),
	"explicit|+30 to maximum Life":              mt("explicit", "stat_3299347043", 30),
	"explicit|+21% to Chaos Resistance":         mt("explicit", "stat_2923486259", 21),
	"explicit|+110 to maximum Life":             mt("explicit", "stat_3299347043", 110),
}

type fakeGame struct{}

func (fakeGame) Category(class string) string {
	return map[string]string{
		"Helmets":      "armour.helmet",
		"Rings":        "accessory.ring",
		"Boots":        "armour.boots",
		"Life Flasks":  "flask.life",
		"Jewels":       "jewel",
		"Gloves":       "armour.gloves",
		"Body Armours": "armour.chest",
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
// gear with stat filters, <name>.relaxed.json (the one relaxed retry).
func TestBuildQueryGolden(t *testing.T) {
	for _, tc := range queryCases() {
		t.Run(tc.name, func(t *testing.T) {
			p := BuildQuery(tc.item, testMatcher, fakeGame{})
			checkGolden(t, tc.name+".json", planJSON(t, p))
			var relaxed []byte
			if p.Relaxed != nil {
				b, err := json.MarshalIndent(p.Relaxed, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				relaxed = append(b, '\n')
			}
			checkGolden(t, tc.name+".relaxed.json", relaxed)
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
// filters. Relaxed retries are checked too.
func TestQueriesUseValidFilters(t *testing.T) {
	valid := validFilters(t)
	// Item searches use securable, their fallback available; the bulk
	// exchange uses online.
	for _, st := range []string{StatusSecurable, StatusAvailable, StatusOnline} {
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
		if p.Relaxed != nil {
			if p.Relaxed.Query.Type != "" || p.Relaxed.Query.Status.Option != StatusSecurable {
				t.Errorf("%s: relaxed query type %q status %+v", tc.name, p.Relaxed.Query.Type, p.Relaxed.Query.Status)
			}
			validateSearch(t, tc.name+" (relaxed)", p.Relaxed, valid)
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
	// totals; the lone resistance total left for the count group joins "and".
	// The gem level (a key mod) leads the "and" group; the trash mod is skipped.
	if len(s.Required) != 3 || s.Required[0] != "explicit.stat_2162097452" || s.Required[2] != PseudoEleRes || len(s.Count) != 0 ||
		len(s.Trash) != 1 || len(s.Skipped) != 1 ||
		strings.Join(s.Defence, ",") != "+82 to Armour,+23 to maximum Energy Shield" {
		t.Errorf("helmet summary = %+v", s)
	}
	p = BuildQuery(cases["rare_boots_fractured_corrupted"], testMatcher, fakeGame{})
	// The key movement speed pseudo (enchant + explicit) leads; the fractured
	// life is the life pseudo total.
	if p.Mods.Required[0] != "pseudo.pseudo_increased_movement_speed" || p.Mods.Required[1] != "pseudo.pseudo_total_life" || len(p.Mods.Skipped) != 1 {
		t.Errorf("boots summary = %+v", p.Mods)
	}

	if BuildQuery(nil, testMatcher, fakeGame{}) != nil {
		t.Error("nil item should give nil plan")
	}
	// No game data and no matcher still yields a usable query (the resistance
	// total needs neither), but no relaxed retry: without a category it would
	// match any item class.
	p = BuildQuery(cases["rare_ring_plain"], nil, nil)
	if p.Kind != KindSearch || p.Search.Query.Type != "Sapphire Ring" || len(p.Unmatched) != 2 || p.Relaxed != nil ||
		len(p.Search.Query.Stats) != 1 || p.Search.Query.Stats[0].Filters[0].ID != PseudoEleRes {
		t.Errorf("no-deps plan = %+v", p)
	}

	// A normal item with a searched mod (here an enchant) keeps its stat
	// filter but is never relaxed: dropping the base type would match magic
	// and rare items of the class at "normal" rarity only, a pointless search.
	normal := &parser.Item{Class: "Rings", Rarity: parser.RarityNormal, BaseType: "Sapphire Ring", ItemLevel: 82,
		Mods: []parser.Mod{tiered(parser.ModEnchant, "", "", 1, "+5 to Strength")}}
	enchant := fakeMatcher{"enchant|+5 to Strength": mt("enchant", "stat_4080418644", 5)}
	p = BuildQuery(normal, enchant, fakeGame{})
	if len(p.Search.Query.Stats) != 1 || p.Relaxed != nil {
		t.Errorf("normal ring: stats %+v, relaxed %v", p.Search.Query.Stats, p.Relaxed)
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

func TestCountMin(t *testing.T) {
	for n, want := range map[int]int{1: 1, 2: 2, 3: 2, 4: 3, 5: 4, 6: 4, 9: 6} {
		if got := countMin(n); got != want {
			t.Errorf("countMin(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestMagicBaseType(t *testing.T) {
	plain := &parser.Item{Rarity: parser.RarityMagic, BaseType: "Abundant Gargantuan Life Flask of the Endless",
		Mods: []parser.Mod{mod(parser.ModExplicit, "25% reduced Flask Charges used")}}
	if got := magicBaseType(plain); got != "" {
		t.Errorf("plain magic base = %q, want empty", got)
	}
	noMods := &parser.Item{Rarity: parser.RarityMagic, BaseType: "Sapphire Ring"}
	if got := magicBaseType(noMods); got != "Sapphire Ring" {
		t.Errorf("no-mod magic base = %q", got)
	}
}

func TestWithStatus(t *testing.T) {
	p := BuildQuery(queryCases()[0].item, testMatcher, fakeGame{})
	fb := p.Search.WithStatus(StatusAvailable)
	if fb.Query.Status.Option != StatusAvailable || p.Search.Query.Status.Option != StatusSecurable {
		t.Fatalf("fallback status %q, original %q", fb.Query.Status.Option, p.Search.Query.Status.Option)
	}
	a, b := *p.Search, *fb
	a.Query.Status, b.Query.Status = nil, nil
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Errorf("WithStatus changed more than the status:\n%s\n%s", ja, jb)
	}
}

// Fractured magic / rare gear asks for fractured items in the strict and the
// relaxed search: a fractured local defence mod is only part of the defence
// total, so the stat filters alone would lose it.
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
	E := parser.ModExplicit
	matcher := fakeMatcher{
		"fractured|+90 to maximum Energy Shield": mtt("fractured", "stat_4052037485", "# to maximum Energy Shield (Local)", 90),
		"explicit|+110 to maximum Life":          mt("explicit", "stat_3299347043", 110),
	}
	for _, rarity := range []parser.Rarity{parser.RarityRare, parser.RarityMagic} {
		item := &parser.Item{
			Advanced: true, Class: "Body Armours", Rarity: rarity, BaseType: "Sacrificial Regalia", ItemLevel: 81, FracturedItem: true,
			Properties: map[string]float64{"Energy Shield": 349},
			Mods: []parser.Mod{
				tiered(parser.ModFractured, parser.AffixPrefix, "Seraphim's", 3, "+90 to maximum Energy Shield"),
				tiered(E, parser.AffixPrefix, "Virile", 2, "+110 to maximum Life"),
			},
		}
		p := BuildQuery(item, matcher, fakeGame{})
		if f, ok := misc(p.Search); !fractured(f, ok) {
			t.Errorf("%s: strict fractured_item = %+v (%v), want true", rarity, f, ok)
		}
		if p.Relaxed == nil {
			t.Fatalf("%s: no relaxed search", rarity)
		}
		if f, ok := misc(p.Relaxed); !fractured(f, ok) {
			t.Errorf("%s: relaxed fractured_item = %+v (%v), want true", rarity, f, ok)
		}
		// The fractured ES mod is folded into the ES total, not a stat filter.
		if strings.Join(p.Mods.Defence, ",") != "+90 to maximum Energy Shield" {
			t.Errorf("%s: defence mods = %v", rarity, p.Mods.Defence)
		}
		item.FracturedItem = false
		if f, ok := misc(BuildQuery(item, matcher, fakeGame{}).Search); ok {
			t.Errorf("%s: unfractured item has fractured_item = %+v", rarity, f)
		}
	}
	// Uniques are searched by name; a fractured flag adds nothing there.
	unique := &parser.Item{Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kaom's Heart", BaseType: "Conqueror Plate", FracturedItem: true}
	if f, ok := misc(BuildQuery(unique, matcher, fakeGame{}).Search); ok {
		t.Errorf("unique has fractured_item = %+v", f)
	}
}
