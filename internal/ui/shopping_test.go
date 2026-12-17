package ui

import (
	"context"
	"os"
	"strings"
	"testing"

	"pricerth/internal/character"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func TestShoppingExcludesUnusableOffersAndRanksByCost(t *testing.T) {
	item := &parser.Item{Class: "Helmets"}
	c := func(name string, cost float64) candidate {
		return candidate{name: name, cost: cost, item: item, raw: name}
	}
	entries := []candidate{c("large", 4), c("partial", 1), c("free", 0), c("best", 1), c("expensive", 6), c("failed", 2), c("loss", 3)}
	s := shopReport{slot: "Helmet", budget: 5}
	n := 0
	err := s.check(context.Background(), "build", entries, func(_ context.Context, b, slot, raw string) (character.Performance, error) {
		if b != "build" || slot != "Helmet" {
			t.Fatal(b, slot)
		}
		n++
		delta := map[string]float64{"large": 100, "best": 60, "partial": 500, "loss": -100}[raw]
		if raw == "failed" {
			return character.Performance{}, context.DeadlineExceeded
		}
		return character.Performance{Partial: raw == "partial", Changes: []character.Change{{Label: "Life", Before: 300, After: 300 + delta}}}, nil
	})
	if err != nil || n != 5 || s.partial != 1 || s.skipped != 2 || s.failed != 1 {
		t.Fatal(err, s)
	}
	ranks := s.rank("Life")
	if len(ranks) != 2 || ranks[0].gain != 60 || ranks[1].gain != 25 || s.results[ranks[0].index].name != "best" {
		t.Fatal(ranks)
	}
	if len(s.rank("Full DPS")) != 0 {
		t.Fatal("missing metric")
	}
	entries = nil
	for i := range 9 {
		entries = append(entries, c("x", float64(i+1)))
	}
	s = shopReport{slot: "Helmet"}
	if err = s.check(context.Background(), "", entries, func(context.Context, string, string, string) (character.Performance, error) {
		return character.Performance{}, nil
	}); err != nil || s.limited != 3 || len(s.results) != 6 {
		t.Fatal(err, s)
	}
}
func TestShoppingTextAndInvalidation(t *testing.T) {
	raw, err := os.ReadFile("../craft/testdata/items/magic_tiara.txt")
	if err != nil {
		t.Fatal(err)
	}
	vm := deskFixture(t)
	d := &vm.desk.library
	d.input, d.ask = string(raw)+"\n--------\nNote: ~price 5 divine", "2"
	vm.addCandidate()
	if len(d.manual) != 1 {
		t.Fatal(vm.desk.problem)
	}
	c := d.manual[0]
	if c.item.Raw != "" || c.item.Note != nil || strings.Contains(c.raw, "~price") || !strings.Contains(c.raw, "Tiara") {
		t.Fatal("wrong session text")
	}
	c.offer = &price.Listing{}
	c.item.Mods = append(c.item.Mods, parser.Mod{Type: parser.ModSkill, Text: "Grants Skill"})
	if swapText(c) != "" {
		t.Fatal("unsafe reconstruction")
	}
	vm.desk.hero.shopping = &shopReport{}
	vm.invalidateCandidates()
	if vm.desk.hero.shopping != nil {
		t.Fatal("stale comparison")
	}
}

func TestShoppingLocalEngine(t *testing.T) {
	if os.Getenv("PRICERTH_POB_TEST") != "1" {
		t.Skip("requires local PoB2")
	}
	input := `<PathOfBuilding2><Build className="Witch" level="85" characterLevelAutoMode="false"><PlayerStat stat="Life" value="65"/></Build><Items/></PathOfBuilding2>`
	text, err := os.ReadFile("../craft/testdata/items/magic_tiara.txt")
	if err != nil {
		t.Fatal(err)
	}
	it, raw, err := candidateCopy(string(text))
	if err != nil {
		t.Fatal(err)
	}
	s := shopReport{source: &price.Result{}, slot: "Helmet"}
	entries := []candidate{{name: "manual", cost: 2, item: it, raw: raw}, {name: "offer", cost: 1, item: it, offer: &price.Listing{}}}
	if err = s.check(context.Background(), input, entries, character.CalculateSwap); err != nil {
		t.Fatal(err)
	}
	t.Logf("PoB2 results %+v", s)
	r := s.rank("Energy shield")
	if len(r) != 2 || r[0].gain != 214 || r[1].gain != 107 || len(s.rank("Lightning resistance")) != 2 {
		t.Fatalf("invalid swap results for %q", swapText(entries[1]))
	}
}

func TestShoppingTabRequiresOptIn(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Opportunities"
	_, right := vm.deskRows()
	pressForm(t, right, "PoB2")
	_, right = vm.deskRows()
	if vm.desk.job != "" || vm.desk.hero.shopping != nil {
		t.Fatal("automatic simulation")
	}
	pressForm(t, right, "Open Character")
	h := vm.characterView()
	h.shopping = &shopReport{}
	h.imported = "private"
	left, _ := vm.deskRows()
	pressForm(t, left, "Forget build data")
	if h.imported != "" || h.shopping != nil {
		t.Fatal("forgotten build survived")
	}
}
