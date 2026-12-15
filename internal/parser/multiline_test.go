package parser

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

const statsSnapshot = "../gamedata/testdata/stats.json"

// The embedded list of multi-line stat templates must be exactly the set of
// templates containing "\n" in the trade stats snapshot. Run with -update after
// refreshing the snapshot.
func TestMultiLineListMatchesStatsSnapshot(t *testing.T) {
	b, err := os.ReadFile(statsSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result []struct {
			Entries []struct {
				Text string `json:"text"`
			} `json:"entries"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var texts []string
	for _, c := range resp.Result {
		for _, e := range c.Entries {
			if strings.Contains(e.Text, "\n") && !seen[e.Text] {
				seen[e.Text] = true
				texts = append(texts, e.Text)
			}
		}
	}
	sort.Strings(texts)
	want := strings.Join(texts, "\n\n") + "\n"
	if *update {
		if err := os.WriteFile("multiline_stats.txt", []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if multiLineStatsText != want {
		t.Fatalf("multiline_stats.txt is out of date with %s (run go test -run TestMultiLineList -update)", statsSnapshot)
	}
	if len(texts) < 100 {
		t.Errorf("only %d multi-line templates in the snapshot; expected over 100", len(texts))
	}
}

func TestLineSkeleton(t *testing.T) {
	// Skeletons ignore numbers, markup, case, spacing and plural endings, and
	// read "an additional" as a number.
	tests := map[string]string{
		"Bolts fired by Crossbow Attacks have 25% chance to not": "bolt fired by crossbow attack have #% chance to not",
		"Bolts fired by Crossbow Attacks have #% chance to not":  "bolt fired by crossbow attack have #% chance to not",
		"+#% to [Resistances|Fire Resistance]":                   "#% to fire resistance",
		"-4 Physical Damage taken from [Attack] Hits":            "# physical damage taken from attack hit",
		"stay within 1.5 metres for 0.5  seconds":                "stay within # metre for # second",
		"17 uses remaining":                                      "# use remaining",
		"# use remaining":                                        "# use remaining",
		"Loads an additional bolt":                               "load # additional bolt",
	}
	for in, want := range tests {
		if got := lineSkeleton(in); got != want {
			t.Errorf("lineSkeleton(%q) = %q, want %q", in, got, want)
		}
	}
}
