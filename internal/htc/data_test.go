package htc

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// numericSlot is a value slot in a template: a "#" or a number upstream baked into the text.
var numericSlot = regexp.MustCompile(`[+-]?(#|\d+(\.\d+)?)`)

// TestEveryTierRendersByTheAdvisorsRule checks that every tier's template and ranges fit one of the
// first three cases of the rule the craft advisor uses to print an outcome (design §4.5):
//  1. one "#" per range;
//  2. as many numeric slots ("#" or a baked number) as ranges;
//  3. no "#", and every range fixed.
//
// The rule itself is the advisor's; this test only notices a data refresh that breaks it.
func TestEveryTierRendersByTheAdvisorsRule(t *testing.T) {
	raw, err := gunzip("data/mods.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Mods []struct {
			ID    string  `json:"id"`
			Text  *string `json:"text"`
			Tiers []struct {
				Name   string       `json:"name"`
				Ranges [][2]float64 `json:"ranges"`
			} `json:"tiers"`
		} `json:"mods"`
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatal(err)
	}
	tiers, baked := 0, 0
	for _, m := range data.Mods {
		if m.Text == nil {
			t.Errorf("%s has no text", m.ID)
			continue
		}
		hashes := strings.Count(*m.Text, "#")
		slots := len(numericSlot.FindAllString(*m.Text, -1))
		for _, tier := range m.Tiers {
			tiers++
			n := len(tier.Ranges)
			fixed := true
			for _, r := range tier.Ranges {
				fixed = fixed && r[0] == r[1]
			}
			switch {
			case hashes == n:
			case slots == n:
				baked++
			case hashes == 0 && fixed:
			default:
				t.Errorf("%s %q: %q with %d ranges fits no case", m.ID, tier.Name, *m.Text, n)
			}
		}
	}
	if len(data.Mods) != 3140 || tiers != 9905 {
		t.Errorf("%d modifiers, %d tiers; the 1.0.0 data has 3140 and 9905", len(data.Mods), tiers)
	}
	t.Logf("%d tiers of %d modifiers; %d render by case 2", tiers, len(data.Mods), baked)
}
