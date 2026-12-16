package parser

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files in testdata")

const goldenSummaries = "testdata/parsed_fixtures.golden.json"

// fixtureSummary is the reviewed, stable view of a parsed fixture.
type fixtureSummary struct {
	Class     string   `json:"class"`
	Rarity    Rarity   `json:"rarity"`
	Name      string   `json:"name,omitempty"`
	BaseType  string   `json:"base"`
	ItemLevel int      `json:"ilvl,omitempty"`
	Flags     []string `json:"flags,omitempty"`
	Mods      []string `json:"mods,omitempty"` // "type/affix: text"
}

func summarize(it *Item) fixtureSummary {
	s := fixtureSummary{Class: it.Class, Rarity: it.Rarity, Name: it.Name, BaseType: it.BaseType, ItemLevel: it.ItemLevel}
	for _, f := range []struct {
		on   bool
		name string
	}{
		{it.Advanced, "advanced"}, {it.Corrupted, "corrupted"}, {it.TwiceCorrupted, "twice-corrupted"},
		{it.Sanctified, "sanctified"}, {it.Mirrored, "mirrored"}, {it.Unidentified, "unidentified"},
		{it.FracturedItem, "fractured"}, {it.Unmodifiable, "unmodifiable"}, {it.Note != nil, "note"},
		{it.Exceptional, "exceptional"},
	} {
		if f.on {
			s.Flags = append(s.Flags, f.name)
		}
	}
	for _, m := range it.Mods {
		s.Mods = append(s.Mods, modWant{m.Type, m.Affix, m.Text}.String())
	}
	return s
}

func fixtureFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, dir := range []string{"game", "rebuilt", "thirdparty"} {
		matches, err := filepath.Glob(filepath.Join(fixtureDir, dir, "*.txt"))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range matches {
			if filepath.Base(m) == "THIRD_PARTY_NOTICES.txt" {
				continue
			}
			files = append(files, filepath.ToSlash(filepath.Join(dir, filepath.Base(m))))
		}
	}
	sort.Strings(files)
	return files
}

// TestParseAllFixtures parses every clipboard fixture and compares the result with
// the reviewed golden summaries. Run with -update to rewrite them after a reviewed
// parser change.
func TestParseAllFixtures(t *testing.T) {
	files := fixtureFiles(t)
	if len(files) != 153 {
		t.Fatalf("found %d fixtures, want 153", len(files))
	}
	got := map[string]fixtureSummary{}
	for _, f := range files {
		got[f] = summarize(parseFixture(t, f))
	}
	if *update {
		b, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenSummaries, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(goldenSummaries)
	if err != nil {
		t.Fatalf("%v (run go test -run TestParseAllFixtures -update)", err)
	}
	var want map[string]fixtureSummary
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		g, _ := json.MarshalIndent(got[f], "", "  ")
		w, _ := json.MarshalIndent(want[f], "", "  ")
		if string(g) != string(w) {
			t.Errorf("%s differs from golden\n got: %s\nwant: %s", f, g, w)
		}
	}
}

var (
	headerLineRe = regexp.MustCompile(`^(Item Class|Rarity|Item Level): (.*)$`)
)

// TestParseFixtureInvariants checks, independently of the golden file, that the
// header values the game prints verbatim come through unchanged, and that mod
// texts are fully normalized.
func TestParseFixtureInvariants(t *testing.T) {
	for _, f := range fixtureFiles(t) {
		b, err := os.ReadFile(filepath.Join(fixtureDir, f))
		if err != nil {
			t.Fatal(err)
		}
		it := parseFixture(t, f)
		for _, line := range strings.Split(string(b), "\n") {
			m := headerLineRe.FindStringSubmatch(strings.TrimSpace(line))
			if m == nil {
				continue
			}
			switch m[1] {
			case "Item Class":
				if it.Class != m[2] {
					t.Errorf("%s: Class = %q, want %q", f, it.Class, m[2])
				}
			case "Rarity":
				if string(it.Rarity) != m[2] {
					t.Errorf("%s: Rarity = %q, want %q", f, it.Rarity, m[2])
				}
			case "Item Level":
				if n, _ := strconv.Atoi(m[2]); it.ItemLevel != n {
					t.Errorf("%s: ItemLevel = %d, want %d", f, it.ItemLevel, n)
				}
			}
		}
		if it.Raw != string(b) {
			t.Errorf("%s: Raw is not the input text", f)
		}
		for _, m := range it.Mods {
			for _, bad := range []string{"(implicit)", "(rune)", "(enchant)", "(crafted)", "(fractured)", "(desecrated)", "Unscalable Value", "{", "}"} {
				if strings.Contains(m.Text, bad) {
					t.Errorf("%s: mod text %q still contains %q", f, m.Text, bad)
				}
			}
			if regexp.MustCompile(`\d\(`).MatchString(m.Text) {
				t.Errorf("%s: mod text %q still contains a roll range", f, m.Text)
			}
			if len(m.Ranges) > len(m.Values) {
				t.Errorf("%s: mod %q has %d ranges for %d values", f, m.Text, len(m.Ranges), len(m.Values))
			}
			if m.ItemClass != it.Class {
				t.Errorf("%s: mod %q ItemClass = %q, want %q", f, m.Text, m.ItemClass, it.Class)
			}
		}
		if (it.IsCurrency() || it.IsGem()) && len(it.Mods) > 0 {
			t.Errorf("%s: currency/gem item has mods %v", f, it.Mods)
		}
	}
}
