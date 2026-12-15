package stats

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
)

// answerKeys are live 1.0 listings with the stat id the trade site recorded
// for each mod, and how many mods with an id each holds.
var answerKeys = []struct {
	file string
	mods int
}{
	{"testdata/answer_key.json", 883},                // 180 armour and accessory items
	{"testdata/answer_key_weapons_jewels.json", 946}, // 190 jewel, weapon and fractured items
}

// answerKeyClass maps the answer key's trade category to the item class the game
// prints, so mods carry the same context the parser gives them.
var answerKeyClass = map[string]string{
	"armour.helmet":    "Helmets",
	"armour.chest":     "Body Armours",
	"armour.gloves":    "Gloves",
	"armour.boots":     "Boots",
	"armour.shield":    "Shields",
	"armour.focus":     "Foci",
	"accessory.ring":   "Rings",
	"accessory.amulet": "Amulets",
	"accessory.belt":   "Belts",
	"jewel":            "Jewels",
	"weapon.bow":       "Bows",
	"weapon.crossbow":  "Crossbows",
	"weapon.wand":      "Wands",
	"weapon.staff":     "Staves",
	"weapon.sceptre":   "Sceptres",
	"weapon.spear":     "Spears",
	"weapon.onemace":   "One Hand Maces",
	"weapon.twomace":   "Two Hand Maces",
}

// fracturedItemClass gives the item class of the "fractured_item" listings,
// which were searched without a category. items.json lists bases only under
// their top-level category (weapon, armour, ...), not by class, so the classes
// are read from the base names; TestAnswerKey checks each against items.json.
// The matcher only tells these classes apart by kind (weapon or armour); the
// one- or two-handedness of the swords is a guess that does not affect it.
var fracturedItemClass = map[string]string{
	"Cultist Bow":     "Bows",
	"Shortbow":        "Bows",
	"Gelid Staff":     "Staves",
	"Clamping Trap":   "Traps",
	"Arced Blade":     "One Hand Swords",
	"Sanctuary Sword": "One Hand Swords",
	"Bastard Sword":   "Two Hand Swords",
	"Linen Wraps":     "Gloves",
	"Chain Tiara":     "Helmets",
	"Shrouded Vest":   "Body Armours",
}

type answerKey struct {
	Items []struct {
		Query    string `json:"query"`
		BaseType string `json:"baseType"`
		Mods     []struct {
			Domain string `json:"domain"`
			Text   string `json:"text"`
			Hash   string `json:"hash"`
		} `json:"mods"`
	} `json:"items"`
}

// TestAnswerKey matches every mod of 370 live 1.0 listings against the stat id
// the trade site recorded for it.
func TestAnswerKey(t *testing.T) {
	ix := snapshotIndex(t)
	baseCategory := itemsCategories(t)
	allTotal, allHits := 0, 0
	for _, k := range answerKeys {
		t.Run(strings.TrimPrefix(k.file, "testdata/"), func(t *testing.T) {
			b, err := os.ReadFile(k.file)
			if err != nil {
				t.Fatal(err)
			}
			var key answerKey
			if err := json.Unmarshal(b, &key); err != nil {
				t.Fatal(err)
			}
			total, hits, hitsWithoutClass := 0, 0, 0
			var misses []string
			for _, it := range key.Items {
				class := answerKeyClass[it.Query]
				if it.Query == "fractured_item" {
					class = fracturedItemClass[it.BaseType]
					if top := baseCategory[it.BaseType]; top == "" || !strings.HasPrefix(gamedata.ClassCategory(class), top+".") {
						t.Fatalf("fractured %s: class %q does not fit items.json category %q", it.BaseType, class, top)
					}
				} else if gamedata.ClassCategory(class) != it.Query {
					t.Fatalf("answer key category %q: class %q maps to %q", it.Query, class, gamedata.ClassCategory(class))
				}
				for _, m := range it.Mods {
					if m.Hash == "" {
						continue
					}
					total++
					mod := parser.Mod{Text: m.Text, Type: parser.ModType(m.Domain)}
					if got, ok := ix.Match(mod); ok && got.ID == m.Hash {
						hitsWithoutClass++
					}
					mod.ItemClass = class
					got, ok := ix.Match(mod)
					if ok && got.ID == m.Hash {
						hits++
						continue
					}
					misses = append(misses, it.Query+" "+m.Domain+" "+strings.ReplaceAll(m.Text, "\n", `\n`)+": want "+m.Hash+", got "+got.ID)
				}
			}
			rate := float64(hits) / float64(total)
			t.Logf("answer key: %d/%d mods matched (%.2f%%)", hits, total, 100*rate)
			t.Logf("without Mod.ItemClass (no item context): %d/%d (%.2f%%)", hitsWithoutClass, total, 100*float64(hitsWithoutClass)/float64(total))
			for _, m := range misses {
				t.Logf("miss: %s", m)
			}
			if total != k.mods {
				t.Errorf("answer key has %d mods with a hash, want %d", total, k.mods)
			}
			if rate < 0.97 {
				t.Errorf("answer-key match rate %.2f%% is below 97%%", 100*rate)
			}
			allTotal += total
			allHits += hits
		})
	}
	t.Logf("all answer keys: %d/%d mods matched (%.2f%%)", allHits, allTotal, 100*float64(allHits)/float64(allTotal))
	if allTotal != 883+946 {
		t.Errorf("answer keys have %d mods with a hash, want %d", allTotal, 883+946)
	}
}

// itemsCategories maps each base type in items.json to its top-level category.
func itemsCategories(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("../gamedata/testdata/items.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result []struct {
			ID      string `json:"id"`
			Entries []struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"entries"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, c := range resp.Result {
		for _, e := range c.Entries {
			if e.Name == "" {
				out[e.Type] = c.ID
			}
		}
	}
	return out
}
