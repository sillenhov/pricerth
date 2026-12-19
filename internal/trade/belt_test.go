package trade

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

func checkBeltGroup(t *testing.T, q Query, want int) {
	t.Helper()
	found := 0
	for _, group := range q.Stats {
		for _, f := range group.Filters {
			if f.ID != "implicit.stat_1416292992" {
				continue
			}
			found++
			if group.Type != "and" || f.Value == nil || f.Value.Min == nil || *f.Value.Min != float64(want) ||
				(want == 1 && (f.Value.Max == nil || *f.Value.Max != 1)) || (want == 2 && f.Value.Max != nil) {
				t.Errorf("wrong belt filter for group %d: %+v", want, f)
			}
		}
	}
	if want == 0 && found != 0 || want != 0 && found != 1 {
		t.Errorf("want group %d, found %d belt filters in %+v", want, found, q.Stats)
	}
}

func TestBeltCharmSlotsKeptThroughAllSearches(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	data, err := os.ReadFile(filepath.Join("..", "parser", "testdata", "clipboard", "thirdparty", "sidekick_Gloom_Lash_30154a14.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		text  string
		slots int
	}{
		{"Has 1(1-2) Charm Slot", 1},
		{"Has 2(1-2) Charm Slots", 2},
		{"Has 3(1-3) Charm Slots", 3},
		{"Has +2 Charm Slots", 2},
	} {
		belt, err := parser.Parse(strings.Replace(string(data), "Has 1(1-3) Charm Slot", tc.text, 1))
		if err != nil {
			t.Fatal(err)
		}
		if got := BeltCharmSlots(belt); got != tc.slots {
			t.Fatalf("parsed %q as %d", tc.text, got)
		}
		for _, tune := range []SearchTuning{{}, {KeepBase: true}} {
			p := BuildQueryAdjusted(belt, ix, game, nil, tune)
			l := p.Ladder
			if l == nil || len(l.Stats()) < 2 {
				t.Fatal("missing belt ladder")
			}
			checkBeltGroup(t, p.Search.Query, min(2, tc.slots))
			for _, step := range []*FallbackSearch{l.Near(), l.NearWithout([]int{0}), l.Subset([]int{0}), l.Loose()} {
				if step == nil {
					t.Fatal("missing fallback")
				}
				checkBeltGroup(t, step.Search.Query, min(2, tc.slots))
			}
		}
	}
}

func TestBeltCharmSlotsAreBaseSpecific(t *testing.T) {
	item := &parser.Item{Class: "Belts", Rarity: parser.RarityNormal, BaseType: "Heavy Belt", ItemLevel: 81, Mods: []parser.Mod{{Type: parser.ModImplicit, Text: "Has 2 Charm Slots"}}}
	p := BuildQuery(item, nil, gameStub{})
	checkBeltGroup(t, p.Search.Query, 2)
	if p.Ladder != nil || *p.Search.Query.Filters[GroupType].Filters["ilvl"].Min != 81 {
		t.Fatal("charm slots broadened a crafting base")
	}
	item.Unidentified = true
	item.Rarity = parser.RarityRare
	checkBeltGroup(t, BuildQuery(item, nil, gameStub{}).Search.Query, 2)
	item.Unidentified = false
	item.Rarity = parser.RarityUnique
	item.Name = "Headhunter"
	p = BuildQuery(item, nil, gameStub{})
	checkBeltGroup(t, p.Search.Query, 2)
	if p.Search.Query.Name != "Headhunter" {
		t.Error("lost unique name")
	}
	for _, typ := range []parser.ModType{parser.ModRune, parser.ModExplicit} {
		item.Mods[0].Type = typ
		checkBeltGroup(t, BuildQuery(item, nil, gameStub{}).Search.Query, 0)
	}
	item.Mods[0].Type = parser.ModImplicit
	item.Class = "Body Armours"
	checkBeltGroup(t, BuildQuery(item, nil, gameStub{}).Search.Query, 0)
	item.Class = "Belts"
	item.Mods[0].Text = "14% reduced Charm Charges used"
	checkBeltGroup(t, BuildQuery(item, nil, gameStub{}).Search.Query, 0)
}
