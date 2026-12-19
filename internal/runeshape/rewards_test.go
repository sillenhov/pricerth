package runeshape

import (
	"context"
	"testing"

	"pricerth/internal/sources"
)

func TestGemOnlyPanel(t *testing.T) {
	m, _ := fakeMarket(t.Context())
	m.get = func(context.Context, string, string) (*sources.NinjaExchangeOverview, *sources.Response, error) {
		// An unrelated uncut gem with the same level is not a valid match.
		return &sources.NinjaExchangeOverview{
			Core:  sources.NinjaCore{Primary: "divine"},
			Items: []sources.NinjaItem{{ID: "other", Name: "Uncut Skill Gem (Level 20)"}},
			Lines: []sources.NinjaExchangeLine{{ID: "other", PrimaryValue: 14}},
		}, &sources.Response{}, nil
	}
	rows := inspect(sample(1385, true, [2]int{230, 0}, [2]int{291, 1}, [2]int{348, 2}, [2]int{405, 3}, [2]int{463, 4}), 1385).rows
	lines := []string{"Skill Level 20: Conductive Runcs", "Verisium Pile", "Support: Concussive Runes", "Skill: Conductive Runes", "8 Undiscovered"}
	labels, missing := readings(m.lookup(t.Context(), rows, lines)).visible(rows)
	if len(missing) != 0 || len(labels) != 4 {
		t.Fatal(labels, missing)
	}
	for i, want := range []string{"No quote", "Varies", "No quote", "No quote"} {
		if labels[i].Text != want || labels[i].Y != rows[i].y || labels[i].Best {
			t.Errorf("row %d: %+v", i, labels[i])
		}
	}
}

func TestRuneshapeVariants(t *testing.T) {
	for _, line := range []string{"Very Rare Unique item", "Unique Body Armour", "Rare Unique ltem", "Unique One Hand Mace", "5x Random Currency", "Verisium Pile"} {
		if r, q := identify(line); r.count != 0 || q.text != "Varies" || q.value != 0 {
			t.Errorf("random reward %q: %+v %+v", line, r, q)
		}
	}
	for _, line := range []string{"Medved’s Boon", "1x Vorana's Boon"} {
		if r, q := identify(line); r.count != 0 || q.text != "Quest item" {
			t.Error(line, r, q)
		}
	}
	if r, q := identify("Uncut Skill Gem"); r.count != 0 || q.text != "No quote" {
		t.Error(r, q)
	}
	for _, line := range []string{"", "?", "Undiscovered", "8 Undiscovered", "UMiSCDVGMi", "Skill Level 2O: Repulsion", "0x Exalted Orb", "x Exalted Orb", "Exalted Orb"} {
		if r, q := identify(line); r.count != 0 || q != (quote{}) {
			t.Errorf("unsafe reward %q: %+v %+v", line, r, q)
		}
	}
	for line, want := range map[string]reward{
		"Skill Level 20: Repulsion":      {name: "Repulsion (Level 20)", count: 1, gem: "skill"},
		"Skill: Repulsion":               {name: "Repulsion", count: 1, gem: "skill"},
		"Support: Concussive Runes":      {name: "Concussive Runes", count: 1, gem: "support"},
		"1x Uncut Spirit Gem (Level 19)": {name: "Uncut Spirit Gem (Level 19)", count: 1},
		"Thaumaturgic Flux Level 20":     {name: "Thaumaturgic Flux (Level 20)", count: 1},
		"Uncut Skill Gem (Level 20)":     {name: "Uncut Skill Gem (Level 20)", count: 1},
	} {
		if got, _ := identify(line); got != want {
			t.Errorf("%s became %+v", line, got)
		}
	}
}
