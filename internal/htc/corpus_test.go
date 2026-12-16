package htc

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

var writeCorpus = flag.Bool("htc.write-corpus", false, "rewrite testdata/corpus/manifest.txt")

// corpusShare is the least share of the corpus the reading must take as craftable.
const corpusShare = 0.90

type corpusItem struct{ name, text string }

// corpusItems is testdata/corpus/rares-1.0.txt.gz: 530 real 1.0 rare trade listings converted to
// advanced copies (item text only), each after a line "=== <class>/<index>".
func corpusItems(t *testing.T) []corpusItem {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "corpus", "rares-1.0.txt.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var out []corpusItem
	sc := bufio.NewScanner(gz)
	for sc.Scan() {
		line := sc.Text()
		if name, ok := strings.CutPrefix(line, "=== "); ok {
			out = append(out, corpusItem{name: name})
			continue
		}
		if len(out) == 0 {
			t.Fatalf("corpus: a line before the first item: %q", line)
		}
		out[len(out)-1].text += line + "\n"
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// causeOf names why the item is refused, one label per kind of reason, sorted; "craftable" when it is
// not. Labels are coarse on purpose: the manifest pins which items are read and for what kind of
// reason, not the wording.
func causeOf(it *Item, err error) string {
	if err != nil {
		return "Read error"
	}
	cerr := it.Craftable()
	if cerr == nil {
		return "craftable"
	}
	var re *RefusalError
	if !errors.As(cerr, &re) {
		return "other error"
	}
	labels := map[string]bool{}
	for _, r := range re.Reasons {
		labels[reasonLabel(r)] = true
	}
	out := make([]string, 0, len(labels))
	for l := range labels {
		out = append(out, l)
	}
	sort.Strings(out)
	return strings.Join(out, " + ")
}

func reasonLabel(r string) string {
	switch {
	case strings.Contains(r, "is not a base in the"):
		return "base not in the data"
	case strings.HasPrefix(r, "this item has an effect the advisor cannot read: "):
		return "effect: " + strings.TrimPrefix(r, "this item has an effect the advisor cannot read: ")
	case strings.Contains(r, "no item holds both"):
		return "one modifier twice"
	case strings.Contains(r, "Sanctified"):
		return "rolled above every tier"
	case strings.Contains(r, "can be read"):
		return "ambiguous group"
	case strings.Contains(r, "more than a"):
		return "too many modifiers on a side"
	case strings.Contains(r, " is not read: "):
		_, why, _ := strings.Cut(r, " is not read: ")
		switch {
		case strings.Contains(why, "the lines under one header read as"):
			return "unread group: lines read as several modifiers"
		case strings.HasPrefix(why, "no ") && strings.Contains(why, " modifier reads "):
			return "unread group: a line no modifier of the base reads"
		case strings.Contains(why, "the roll does not fit tier"):
			return "unread group: roll outside the header's tier"
		case strings.Contains(why, "the roll fits no tier"):
			return "unread group: crafted roll fits no essence tier"
		case strings.Contains(why, "the header says Crafted"):
			return "unread group: crafted header, no essence modifier"
		case strings.Contains(why, "the header says Tier"):
			return "unread group: tier number"
		case strings.Contains(why, "with a tier named"):
			return "unread group: no modifier with the header's tier name"
		}
		return "unread group: other"
	}
	return "other"
}

// readingOf is what the item was read as, group by group: "<header>=<modifier>@<tier name>", with the
// essence in brackets for a crafted modifier, in printed order.
func readingOf(it *Item) string {
	if it == nil {
		return ""
	}
	parts := make([]string, 0, len(it.Mods))
	for _, p := range it.Mods {
		s := fmt.Sprintf("%d=%s@%s", p.Header, p.ModID, p.TierName)
		if p.Essence != "" {
			s += "[" + p.Essence + "]"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " ")
}

// TestCorpus reads every item of the corpus and pins, item by item, whether it is craftable and if
// not for what kind of reason, and what each of its groups was read as (testdata/corpus/manifest.txt),
// so a change that loses an item, or reads a group as another modifier or tier, fails; and the
// craftable share must stay at 90 % or above. After a deliberate change, review the differences
// and rewrite the manifest with -htc.write-corpus. Skipped under -short: under the race detector the
// 530 readings take about 90 s.
func TestCorpus(t *testing.T) {
	if testing.Short() {
		t.Skip("reads 530 items; run without -short")
	}
	e := engine(t)
	items := corpusItems(t)
	if len(items) != 530 {
		t.Fatalf("%d corpus items, want 530", len(items))
	}
	var got strings.Builder
	tally := map[string]int{}
	craftable := 0
	for _, c := range items {
		it, err := e.ReadText(c.text)
		cause := causeOf(it, err)
		if cause == "craftable" {
			craftable++
		}
		tally[cause]++
		reading := ""
		if err == nil {
			reading = readingOf(it)
		}
		fmt.Fprintf(&got, "%s\t%s\t%s\n", c.name, cause, reading)
	}
	share := float64(craftable) / float64(len(items))
	var sum strings.Builder
	fmt.Fprintf(&sum, "craftable %d of %d (%.1f %%)\n", craftable, len(items), 100*share)
	causes := make([]string, 0, len(tally))
	for c := range tally {
		causes = append(causes, c)
	}
	slices.SortFunc(causes, func(a, b string) int {
		if tally[a] != tally[b] {
			return tally[b] - tally[a]
		}
		return strings.Compare(a, b)
	})
	for _, c := range causes {
		fmt.Fprintf(&sum, "%5d  %s\n", tally[c], c)
	}
	t.Log("\n" + sum.String())

	path := filepath.Join("testdata", "corpus", "manifest.txt")
	head := "# TestCorpus (corpus_test.go): each corpus item; craftable, or the kinds of reason it is refused for; what its groups read as.\n"
	if *writeCorpus {
		if err := os.WriteFile(path, []byte(head+got.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, l := range strings.Split(strings.TrimPrefix(string(raw), head), "\n") {
		if name, rest, ok := strings.Cut(l, "\t"); ok {
			want[name] = rest
		}
	}
	for _, l := range strings.Split(strings.TrimSuffix(got.String(), "\n"), "\n") {
		name, rest, _ := strings.Cut(l, "\t")
		if w, ok := want[name]; !ok {
			t.Errorf("%s: not in the manifest (now %q)", name, rest)
		} else if w != rest {
			t.Errorf("%s:\n  now      %q\n  manifest %q", name, rest, w)
		}
		delete(want, name)
	}
	for name := range want {
		t.Errorf("%s: in the manifest, not in the corpus", name)
	}
	if share < corpusShare {
		t.Errorf("craftable share %.1f %% is below %.0f %%", 100*share, 100*corpusShare)
	}
}

// corpusText is one item of the corpus by its name ("items1/<file>").
func corpusText(t *testing.T, name string) string {
	t.Helper()
	for _, c := range corpusItems(t) {
		if c.name == name {
			return c.text
		}
	}
	t.Fatalf("no corpus item %s", name)
	return ""
}

// TestRefitWithoutQualityIsUpstreams: an item's rows are found again (refit) only when it has a
// catalyst; with a catalyst that applies to no modifier, every row is upstream's own — the same
// modifiers kept, values, tiers, pick and alternatives — for every header group, and the lines of every
// plain copy, of the fixtures and the corpus. Slow (every row is read twice by upstream's reader):
// skipped under -short.
func TestRefitWithoutQualityIsUpstreams(t *testing.T) {
	if testing.Short() {
		t.Skip("reads every group of the corpus twice")
	}
	type rowCase struct {
		Name     string   `json:"name"`
		Rarity   string   `json:"rarity"`
		BaseType string   `json:"baseType"`
		Level    int      `json:"level"`
		Lines    []string `json:"lines"`
	}
	texts := map[string]string{}
	files, _ := filepath.Glob(filepath.Join("testdata", "items", "*.txt"))
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts[filepath.Base(f)] = string(raw)
		texts[filepath.Base(f)+" (plain)"] = plainCopy(string(raw))
	}
	for _, c := range corpusItems(t) {
		texts[c.name] = c.text
		texts[c.name+" (plain)"] = plainCopy(c.text)
	}
	names := make([]string, 0, len(texts))
	for n := range texts {
		names = append(names, n)
	}
	sort.Strings(names)
	var cases []rowCase
	for _, n := range names {
		p, err := parser.Parse(texts[n])
		if err != nil {
			continue
		}
		in, ok := inputOf(p)
		if !ok {
			continue
		}
		for _, g := range in.Groups {
			cases = append(cases, rowCase{n, in.Rarity, in.BaseType, in.Level, g.Lines})
		}
		if len(in.Plain) > 0 {
			var lines []string
			for _, l := range in.Plain {
				lines = append(lines, l.Line)
			}
			cases = append(cases, rowCase{n, in.Rarity, in.BaseType, in.Level, lines})
		}
	}
	raw, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	e := engine(t)
	if err := e.setForTest("refitCases", string(raw)); err != nil {
		t.Fatal(err)
	}
	got, err := e.evalForTest(`(function () {
		var bad = [];
		var rows = 0;
		var row = function (x) {
			return { lines: x.lines, modIds: x.modIds, modId: x.modId, values: x.values, tiersOf: Array.from(x.tiersOf.entries()),
				tierNames: x.tierNames, tierName: x.tierName, sanctified: x.sanctified,
				alternative: x.alternative === undefined ? null : x.alternative.map(row) };
		};
		var key = function (r) { return JSON.stringify(r.resolved.map(row)) + JSON.stringify(r.unresolved); };
		JSON.parse(refitCases).forEach(function (c) {
			var match = c.rarity === 'magic' ? HTC.findBaseInName(BASE_INDEX, c.baseType) : HTC.findBase(BASE_INDEX, c.baseType);
			var base = match.id === undefined ? undefined : DATA.bases.get(match.id);
			if (base === undefined || base.category === HTC.TABLET_CATEGORY) return;
			var a = HTC.resolveMods(DATA, base, c.lines, c.level > 0 ? { level: c.level } : {});
			var b = resolve(base, c.lines, c.level, { header: 0 }, { type: 'No Such Tag', quality: 20 });
			rows += a.resolved.length;
			if (key(a) !== key(b)) bad.push(c.name + ': ' + key(a) + ' / ' + key(b));
		});
		return JSON.stringify({ rows: rows, bad: bad });
	})()`)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Rows int      `json:"rows"`
		Bad  []string `json:"bad"`
	}
	if err := json.Unmarshal([]byte(got), &res); err != nil {
		t.Fatal(err)
	}
	if res.Rows < 5000 || len(res.Bad) > 0 {
		t.Errorf("%d rows; %d cases differ from upstream's rows: %q", res.Rows, len(res.Bad), res.Bad)
	}
	t.Logf("%d rows, each upstream's", res.Rows)
}
