package stats

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"pricerth/internal/parser"
)

const snapshotPath = "../gamedata/testdata/stats.json"

var (
	snapshotOnce sync.Once
	snapshotIdx  *Index
	snapshotErr  error
)

// snapshotIndex loads the recorded trade2 stats snapshot once per test binary.
func snapshotIndex(t *testing.T) *Index {
	t.Helper()
	snapshotOnce.Do(func() { snapshotIdx, snapshotErr = LoadFile(snapshotPath) })
	if snapshotErr != nil {
		t.Fatalf("LoadFile(%s): %v", snapshotPath, snapshotErr)
	}
	return snapshotIdx
}

func TestLoadFileSnapshot(t *testing.T) {
	ix := snapshotIndex(t)
	if got := ix.Len(); got != 9117 {
		t.Errorf("Len() = %d, want 9117 entries from the snapshot", got)
	}
}

func TestLoadFileErrors(t *testing.T) {
	if _, err := LoadFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("LoadFile(missing) returned no error")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(bad, []byte(`{"result":[]}`), 0o644)
	if _, err := LoadFile(bad); err == nil {
		t.Error("LoadFile(empty result) returned no error")
	}
}

func TestMatch(t *testing.T) {
	ix := snapshotIndex(t)
	tests := []struct {
		name  string
		mod   parser.Mod
		want  Match
		found bool
	}{
		{
			name:  "flat local armour on a helmet",
			mod:   parser.Mod{Text: "+82 to Armour", Type: parser.ModExplicit, ItemClass: "Helmets"},
			want:  Match{ID: "explicit.stat_3484657501", Category: "explicit", Text: "# to Armour (Local)", Value: 82, Values: []float64{82}},
			found: true,
		},
		{
			name:  "flat global armour on a belt",
			mod:   parser.Mod{Text: "+33 to Armour", Type: parser.ModExplicit, ItemClass: "Belts"},
			want:  Match{ID: "explicit.stat_809229260", Category: "explicit", Text: "# to Armour", Value: 33, Values: []float64{33}},
			found: true,
		},
		{
			name:  "global armour without item context",
			mod:   parser.Mod{Text: "+33 to Armour", Type: parser.ModExplicit},
			want:  Match{ID: "explicit.stat_809229260", Category: "explicit", Text: "# to Armour", Value: 33, Values: []float64{33}},
			found: true,
		},
		{
			name:  "accuracy on armour is global",
			mod:   parser.Mod{Text: "+59 to Accuracy Rating", Type: parser.ModExplicit, ItemClass: "Helmets"},
			want:  Match{ID: "explicit.stat_803737631", Category: "explicit", Text: "# to Accuracy Rating", Value: 59, Values: []float64{59}},
			found: true,
		},
		{
			name:  "accuracy on a weapon is local",
			mod:   parser.Mod{Text: "+175 to Accuracy Rating", Type: parser.ModExplicit, ItemClass: "Crossbows"},
			want:  Match{ID: "explicit.stat_691932474", Category: "explicit", Text: "# to Accuracy Rating (Local)", Value: 175, Values: []float64{175}},
			found: true,
		},
		{
			name:  "attack speed on a weapon is local",
			mod:   parser.Mod{Text: "15% increased Attack Speed", Type: parser.ModExplicit, ItemClass: "Bows"},
			want:  Match{ID: "explicit.stat_210067635", Category: "explicit", Text: "#% increased Attack Speed (Local)", Value: 15, Values: []float64{15}},
			found: true,
		},
		{
			name:  "attack speed on a jewel is global",
			mod:   parser.Mod{Text: "3% increased Attack Speed", Type: parser.ModExplicit, ItemClass: "Jewels"},
			want:  Match{ID: "explicit.stat_681332047", Category: "explicit", Text: "#% increased Attack Speed", Value: 3, Values: []float64{3}},
			found: true,
		},
		{
			name:  "critical hit chance on a weapon is the local duplicate",
			mod:   parser.Mod{Text: "30% increased Critical Hit Chance", Type: parser.ModExplicit, ItemClass: "Wands"},
			want:  Match{ID: "explicit.stat_2375316951", Category: "explicit", Text: "#% increased Critical Hit Chance", Value: 30, Values: []float64{30}},
			found: true,
		},
		{
			name:  "critical hit chance on a helmet is global",
			mod:   parser.Mod{Text: "30% increased Critical Hit Chance", Type: parser.ModExplicit, ItemClass: "Helmets"},
			want:  Match{ID: "explicit.stat_587431675", Category: "explicit", Text: "#% increased Critical Hit Chance", Value: 30, Values: []float64{30}},
			found: true,
		},
		{
			name:  "more spell damage on a focus is the focus variant",
			mod:   parser.Mod{Text: "13% more Spell Damage", Type: parser.ModExplicit, ItemClass: "Foci"},
			want:  Match{ID: "explicit.stat_3217704906", Category: "explicit", Text: "#% more Spell Damage", Value: 13, Values: []float64{13}},
			found: true,
		},
		{
			name:  "more spell damage on a wand is the wand variant",
			mod:   parser.Mod{Text: "22% more Spell Damage", Type: parser.ModExplicit, ItemClass: "Wands"},
			want:  Match{ID: "explicit.stat_586295982", Category: "explicit", Text: "#% more Spell Damage", Value: 22, Values: []float64{22}},
			found: true,
		},
		{
			name:  "more spell damage on a staff is the staff variant",
			mod:   parser.Mod{Text: "20% more Spell Damage", Type: parser.ModFractured, ItemClass: "Staves"},
			want:  Match{ID: "fractured.stat_2886964002", Category: "fractured", Text: "#% more Spell Damage", Value: 20, Values: []float64{20}},
			found: true,
		},
		{
			name:  "reduced against an increased template is negated",
			mod:   parser.Mod{Text: "20% reduced Attribute Requirements", Type: parser.ModExplicit, ItemClass: "Helmets"},
			want:  Match{ID: "explicit.stat_3639275092", Category: "explicit", Text: "#% increased Attribute Requirements", Value: -20, Values: []float64{-20}, Negated: true},
			found: true,
		},
		{
			name:  "less against a more template is negated",
			mod:   parser.Mod{Text: "Players have 29% less Cooldown Recovery Rate", Type: parser.ModExplicit, ItemClass: "Waystones"},
			want:  Match{ID: "explicit.stat_941368244", Category: "explicit", Text: "Players have #% more Cooldown Recovery Rate", Value: -29, Values: []float64{-29}, Negated: true},
			found: true,
		},
		{
			name:  "a reduced template matches directly",
			mod:   parser.Mod{Text: "14% reduced Charm Charges used", Type: parser.ModImplicit, ItemClass: "Belts"},
			want:  Match{ID: "implicit.stat_1570770415", Category: "implicit", Text: "#% reduced Charm Charges used", Value: 14, Values: []float64{14}},
			found: true,
		},
		{
			name:  "plural form of a singular template",
			mod:   parser.Mod{Text: "Has 2 Charm Slots", Type: parser.ModImplicit, ItemClass: "Belts"},
			want:  Match{ID: "implicit.stat_1416292992", Category: "implicit", Text: "Has # Charm Slot", Value: 2, Values: []float64{2}},
			found: true,
		},
		{
			name:  "pair of values averages",
			mod:   parser.Mod{Text: "Adds 3 to 81 Lightning Damage", Type: parser.ModExplicit, ItemClass: "Bows"},
			want:  Match{ID: "explicit.stat_3336890334", Category: "explicit", Text: "Adds # to # Lightning Damage", Value: 42, Values: []float64{3, 81}},
			found: true,
		},
		{
			name:  "negative value keeps its sign",
			mod:   parser.Mod{Text: "-9% to Fire Resistance", Type: parser.ModExplicit},
			want:  Match{ID: "explicit.stat_3372524247", Category: "explicit", Text: "#% to Fire Resistance", Value: -9, Values: []float64{-9}},
			found: true,
		},
		{
			name:  "implicit falls back to explicit",
			mod:   parser.Mod{Text: "25% increased Spell Damage", Type: parser.ModImplicit, ItemClass: "Wands"},
			want:  Match{ID: "explicit.stat_2974417149", Category: "explicit", Text: "#% increased Spell Damage", Value: 25, Values: []float64{25}},
			found: true,
		},
		{
			name:  "rune mod uses the augment category",
			mod:   parser.Mod{Text: "+10% to Fire Resistance", Type: parser.ModRune, ItemClass: "Gloves"},
			want:  Match{ID: "rune.stat_3372524247", Category: "rune", Text: "#% to Fire Resistance", Value: 10, Values: []float64{10}},
			found: true,
		},
		{
			name:  "fractured mod uses the fractured category",
			mod:   parser.Mod{Text: "+3 to Level of all Minion Skills", Type: parser.ModFractured, ItemClass: "Sceptres"},
			want:  Match{ID: "fractured.stat_2162097452", Category: "fractured", Text: "# to Level of all Minion Skills", Value: 3, Values: []float64{3}},
			found: true,
		},
		{
			name:  "desecrated mod uses the desecrated category",
			mod:   parser.Mod{Text: "32% increased maximum Energy Shield", Type: parser.ModDesecrated, ItemClass: "Amulets"},
			want:  Match{ID: "desecrated.stat_2482852589", Category: "desecrated", Text: "#% increased maximum Energy Shield", Value: 32, Values: []float64{32}},
			found: true,
		},
		{
			name:  "skill",
			mod:   parser.Mod{Text: "Grants Skill: Level 18 Warmth", Type: parser.ModSkill, ItemClass: "Amulets"},
			want:  Match{ID: "skill.warmth", Category: "skill", Text: "Grants Skill: Level # Warmth", Value: 18, Values: []float64{18}},
			found: true,
		},
		{
			name:  "option stat",
			mod:   parser.Mod{Text: "Allocates Cooked", Type: parser.ModEnchant, ItemClass: "Amulets"},
			want:  Match{ID: "enchant.stat_2954116742|56776", Category: "enchant", Text: "Allocates Cooked", Option: 56776},
			found: true,
		},
		{
			name:  "first of duplicate templates wins",
			mod:   parser.Mod{Text: "Pain Attunement", Type: parser.ModExplicit, ItemClass: "Helmets"},
			want:  Match{ID: "explicit.stat_98977150", Category: "explicit", Text: "Pain Attunement"},
			found: true,
		},
		{
			name:  "multi-line template",
			mod:   parser.Mod{Text: "20% increased Rarity of Items found\nYour other Modifiers to Rarity of Items found do not apply", Type: parser.ModExplicit, ItemClass: "Rings"},
			want:  Match{ID: "explicit.stat_1602191394", Category: "explicit", Text: "#% increased Rarity of Items found\nYour other Modifiers to Rarity of Items found do not apply", Value: 20, Values: []float64{20}},
			found: true,
		},
		{
			name:  "literal numbers in the template are not values",
			mod:   parser.Mod{Text: "Every 4 seconds, Recover 4 Life for every 0.2 Life Recovery per second from Regeneration", Type: parser.ModExplicit, ItemClass: "Amulets"},
			want:  Match{ID: "explicit.stat_175767143", Category: "explicit", Text: "Every 4 seconds, Recover 4 Life for every # Life Recovery per second from Regeneration", Value: 0.2, Values: []float64{0.2}},
			found: true,
		},
		{
			name:  "literal numbers pick the right template",
			mod:   parser.Mod{Text: "8% increased Attack Speed per 20 Dexterity", Type: parser.ModExplicit},
			want:  Match{ID: "explicit.stat_720908147", Category: "explicit", Text: "#% increased Attack Speed per 20 Dexterity", Value: 8, Values: []float64{8}},
			found: true,
		},
		{
			name:  "charm qualifier applies on charms",
			mod:   parser.Mod{Text: "21% increased Duration", Type: parser.ModExplicit, ItemClass: "Charms"},
			want:  Match{ID: "explicit.stat_2541588185", Category: "explicit", Text: "#% increased Duration (Charm)", Value: 21, Values: []float64{21}},
			found: true,
		},
		{
			name:  "flask qualifier applies on flasks",
			mod:   parser.Mod{Text: "20% increased Duration", Type: parser.ModExplicit, ItemClass: "Life Flasks"},
			want:  Match{ID: "explicit.stat_1256719186", Category: "explicit", Text: "#% increased Duration (Flask)", Value: 20, Values: []float64{20}},
			found: true,
		},
		{
			name:  "jewel qualifier applies on jewels",
			mod:   parser.Mod{Text: "Recover 2% of maximum Mana on Kill", Type: parser.ModExplicit, ItemClass: "Jewels"},
			want:  Match{ID: "explicit.stat_1604736568", Category: "explicit", Text: "Recover #% of maximum Mana on Kill (Jewel)", Value: 2, Values: []float64{2}},
			found: true,
		},
		{
			name:  "unqualified variant elsewhere",
			mod:   parser.Mod{Text: "Recover 2% of maximum Mana on Kill", Type: parser.ModExplicit, ItemClass: "Rings"},
			want:  Match{ID: "explicit.stat_1030153674", Category: "explicit", Text: "Recover #% of maximum Mana on Kill", Value: 2, Values: []float64{2}},
			found: true,
		},
		{
			name:  "several against an 'an additional' template",
			mod:   parser.Mod{Text: "Loads 2 additional bolts", Type: parser.ModExplicit, ItemClass: "Crossbows"},
			want:  Match{ID: "explicit.stat_1967051901", Category: "explicit", Text: "Loads an additional bolt", Value: 2, Values: []float64{2}},
			found: true,
		},
		{
			name:  "'an additional' is the value 1",
			mod:   parser.Mod{Text: "Loads an additional bolt", Type: parser.ModImplicit, ItemClass: "Crossbows"},
			want:  Match{ID: "implicit.stat_1967051901", Category: "implicit", Text: "Loads an additional bolt", Value: 1, Values: []float64{1}},
			found: true,
		},
		{
			name:  "'an additional' against a '# additional' template",
			mod:   parser.Mod{Text: "Bow Attacks fire an additional Arrow", Type: parser.ModRune, ItemClass: "Bows"},
			want:  Match{ID: "rune.stat_3885405204", Category: "rune", Text: "Bow Attacks fire # additional Arrows", Value: 1, Values: []float64{1}},
			found: true,
		},
		{
			name:  "fixed 'an additional' beside a placeholder is not a value",
			mod:   parser.Mod{Text: "Bow Attacks have +50% Surpassing chance to fire an additional Projectile", Type: parser.ModImplicit, ItemClass: "Bows"},
			want:  Match{ID: "implicit.stat_2463230181", Category: "implicit", Text: "Bow Attacks have #% Surpassing chance to fire an additional Projectile", Value: 50, Values: []float64{50}},
			found: true,
		},
		{
			name:  "fixed 'an additional' does not take other counts",
			mod:   parser.Mod{Text: "Bow Attacks have +50% Surpassing chance to fire 2 additional Projectiles", Type: parser.ModImplicit, ItemClass: "Bows"},
			found: false,
		},
		{
			name:  "tablet implicit with its uses",
			mod:   parser.Mod{Text: "Adds Ritual Altars to a Map\n10 uses remaining", Type: parser.ModImplicit, ItemClass: "Tablet"},
			want:  Match{ID: "implicit.stat_3166002380", Category: "implicit", Text: "Adds Ritual Altars to a Map \n# use remaining", Value: 10, Values: []float64{10}},
			found: true,
		},
		{
			name:  "option stat in the enchant category",
			mod:   parser.Mod{Text: "Allocates Incendiary", Type: parser.ModEnchant, ItemClass: "Jewels"},
			want:  Match{ID: "enchant.stat_2954116742|62310", Category: "enchant", Text: "Allocates Incendiary", Option: 62310},
			found: true,
		},
		{
			// Option stats keep the listed "id|option" id: the bare id is not
			// a stat. A number in the text is still the value.
			name:  "option stat with a value",
			mod:   parser.Mod{Text: "+3 to Level of all Fireball Skills", Type: parser.ModExplicit, ItemClass: "Wands"},
			want:  Match{ID: "explicit.stat_448592698|57", Category: "explicit", Text: "+# to Level of all Fireball Skills", Value: 3, Values: []float64{3}, Option: 57},
			found: true,
		},
		{
			name:  "radius option stat",
			mod:   parser.Mod{Text: "Upgrades Radius to Medium", Type: parser.ModExplicit, ItemClass: "Jewels"},
			want:  Match{ID: "explicit.stat_3891355829|1", Category: "explicit", Text: "Upgrades Radius to Medium", Option: 1},
			found: true,
		},
		{
			name:  "wrong literal does not match",
			mod:   parser.Mod{Text: "8% increased Attack Speed per 15 Dexterity", Type: parser.ModExplicit},
			found: false,
		},
		{
			name:  "unknown text",
			mod:   parser.Mod{Text: "Some search forever for their path", Type: parser.ModExplicit},
			found: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ix.Match(tt.mod)
			if ok != tt.found {
				t.Fatalf("Match(%q) found = %v, want %v (got %+v)", tt.mod.Text, ok, tt.found, got)
			}
			if !ok {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Match(%q)\n got %+v\nwant %+v", tt.mod.Text, got, tt.want)
			}
		})
	}
}

func TestMatchNilIndex(t *testing.T) {
	var ix *Index
	if _, ok := ix.Match(parser.Mod{Text: "+10 to Strength"}); ok {
		t.Error("nil index matched")
	}
	var m Matcher = ix
	if _, ok := m.Match(parser.Mod{Text: "+10 to Strength"}); ok {
		t.Error("nil index via interface matched")
	}
	if ix.Len() != 0 {
		t.Error("nil index Len != 0")
	}
}

// Markup and old-style option blocks do not occur in today's snapshot; test them
// against a hand-written one.
func TestMatchMarkupAndOptionBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stats.json")
	os.WriteFile(path, []byte(`{"result":[{"id":"explicit","label":"Explicit","entries":[
		{"id":"explicit.stat_1","text":"+#% to [Resistances|Fire Resistance]","type":"explicit"},
		{"id":"explicit.stat_2","text":"Grants [Onslaught]","type":"explicit"},
		{"id":"explicit.stat_3","text":"Allocates #","type":"explicit","option":{"options":[{"id":101,"text":"Cooked"},{"id":"202","text":"Heavy Buffer"}]}}
	]}]}`), 0o644)
	ix, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		text string
		want Match
	}{
		{"+30% to Fire Resistance", Match{ID: "explicit.stat_1", Category: "explicit", Text: "+#% to [Resistances|Fire Resistance]", Value: 30, Values: []float64{30}}},
		{"Grants Onslaught", Match{ID: "explicit.stat_2", Category: "explicit", Text: "Grants [Onslaught]"}},
		{"Allocates Cooked", Match{ID: "explicit.stat_3", Category: "explicit", Text: "Allocates Cooked", Option: 101}},
		{"Allocates Heavy Buffer", Match{ID: "explicit.stat_3", Category: "explicit", Text: "Allocates Heavy Buffer", Option: 202}},
	}
	for _, tt := range tests {
		got, ok := ix.Match(parser.Mod{Text: tt.text, Type: parser.ModExplicit})
		if !ok || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Match(%q) = %+v, %v; want %+v", tt.text, got, ok, tt.want)
		}
	}
}
