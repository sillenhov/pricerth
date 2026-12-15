package gamedata

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCategory(t *testing.T) {
	// Every item class that appears in the clipboard fixtures, plus a few more.
	tests := map[string]string{
		"Amulets":             "accessory.amulet",
		"Rings":               "accessory.ring",
		"Belts":               "accessory.belt",
		"Helmets":             "armour.helmet",
		"Body Armours":        "armour.chest",
		"Gloves":              "armour.gloves",
		"Boots":               "armour.boots",
		"Shields":             "armour.shield",
		"Bucklers":            "armour.buckler",
		"Foci":                "armour.focus",
		"Quivers":             "armour.quiver",
		"Bows":                "weapon.bow",
		"Crossbows":           "weapon.crossbow",
		"Quarterstaves":       "weapon.warstaff",
		"Sceptres":            "weapon.sceptre",
		"Spears":              "weapon.spear",
		"Staves":              "weapon.staff",
		"Talismans":           "weapon.talisman",
		"Two Hand Maces":      "weapon.twomace",
		"One Hand Maces":      "weapon.onemace",
		"Wands":               "weapon.wand",
		"Jewels":              "jewel",
		"Life Flasks":         "flask.life",
		"Mana Flasks":         "flask.mana",
		"Charms":              "flask.charm",
		"Waystones":           "map.waystone",
		"Map Fragments":       "map.fragment",
		"Tablet":              "map.tablet",
		"Relics":              "sanctum.relic",
		"Skill Gems":          "gem.activegem",
		"Support Gems":        "gem.supportgem",
		"Uncut Skill Gems":    "gem",
		"Uncut Spirit Gems":   "gem",
		"Uncut Support Gems":  "gem",
		"Stackable Currency":  "currency",
		"Omen":                "currency.omen",
		"Augment":             "currency.socketable",
		"Unknown":             "",
		"":                    "",
		"Completely New Kind": "",
	}
	d := New("")
	for class, want := range tests {
		if got := d.Category(class); got != want {
			t.Errorf("Category(%q) = %q, want %q", class, got, want)
		}
		if got := ClassCategory(class); got != want {
			t.Errorf("ClassCategory(%q) = %q, want %q", class, got, want)
		}
	}
}

// Every category the table returns must be a real option of the trade
// type_filters.category filter in the filters snapshot.
func TestCategoryTableMatchesFiltersSnapshot(t *testing.T) {
	b, err := os.ReadFile("testdata/filters.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result []struct {
			ID      string `json:"id"`
			Filters []struct {
				ID     string `json:"id"`
				Option struct {
					Options []struct {
						ID *string `json:"id"`
					} `json:"options"`
				} `json:"option"`
			} `json:"filters"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatal(err)
	}
	valid := map[string]bool{}
	for _, g := range resp.Result {
		for _, f := range g.Filters {
			if f.ID != "category" {
				continue
			}
			for _, o := range f.Option.Options {
				if o.ID != nil {
					valid[*o.ID] = true
				}
			}
		}
	}
	if len(valid) == 0 {
		t.Fatal("no category options found in filters snapshot")
	}
	for class, cat := range classCategories {
		if !valid[cat] {
			t.Errorf("class %q maps to %q, which is not a category option in filters.json", class, cat)
		}
	}
}
