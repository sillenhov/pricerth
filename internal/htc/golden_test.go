package htc

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"pricerth/internal/parser"
)

// writeInputs regenerates testdata/golden/*.input.json from the test items. tools/htc/golden.mjs then
// reads them and writes the golden files under Node:
//
//	go test ./internal/htc -run TestGolden -htc.write-inputs
//	node --permission --allow-fs-read=… --allow-fs-write=… tools/htc/golden.mjs   (see NOTICE.md)
var writeInputs = flag.Bool("htc.write-inputs", false, "rewrite testdata/golden/*.input.json")

// writeManifests rewrites testdata/golden/*.manifest.txt from what the wrapper lists and withholds.
// Every change it makes must be reviewed: it is a change to the steps the advisor can offer.
var writeManifests = flag.Bool("htc.write-manifests", false, "rewrite testdata/golden/*.manifest.txt")

// goldenItems are the items whose reading and every step's table are compared with Node's.
func goldenItems(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"ring_skull_whorl":       itemText(t, "ring_skull_whorl.txt"),
		"ring_dire_nail":         itemText(t, "ring_dire_nail.txt"),
		"ring_dire_nail_plain":   plainCopy(itemText(t, "ring_dire_nail.txt")),
		"ring_rift_eye":          itemText(t, "ring_rift_eye.txt"),
		"ring_normal_sapphire":   itemText(t, "ring_normal_sapphire.txt"),
		"ring_magic_prefix_only": magicRing(t, false),
		"amulet_sorrow_rosary":   itemText(t, "amulet_sorrow_rosary.txt"),
		"bow_plague_strike":      itemText(t, "bow_plague_strike.txt"),
		"bow_plague_thunder":     itemText(t, "bow_plague_thunder.txt"),
		"boots_mind_march":       itemText(t, "boots_mind_march.txt"),
	}
}

// goldenShort are the golden items -short keeps: a few steps each, so the race detector's run stays
// short. The full run takes every item.
var goldenShort = map[string]bool{"ring_normal_sapphire": true, "ring_magic_prefix_only": true, "ring_dire_nail_plain": true}

// goldenRun is one golden item under goja: the engine input, htcRead's and htcAll's JSON, and the
// Item, whose step cache holds that htcAll's tables.
type goldenRun struct {
	name  string
	input []byte
	read  string
	all   string // "" when the engine has no item
	it    *Item
}

var (
	goldenOnce sync.Once
	goldenAll  []*goldenRun
	goldenErr  error
)

// goldenRuns evaluates every golden item once for the test binary (the -short ones under -short).
func goldenRuns(t *testing.T) []*goldenRun {
	t.Helper()
	goldenOnce.Do(func() {
		e := engine(t)
		items := goldenItems(t)
		names := make([]string, 0, len(items))
		for name := range items {
			if !testing.Short() || goldenShort[name] {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		for _, name := range names {
			r, err := runGolden(e, name, items[name])
			if err != nil {
				goldenErr = fmt.Errorf("%s: %w", name, err)
				return
			}
			goldenAll = append(goldenAll, r)
		}
	})
	if goldenErr != nil {
		t.Fatal(goldenErr)
	}
	return goldenAll
}

func runGolden(e *Engine, name, text string) (*goldenRun, error) {
	p, err := parser.Parse(text)
	if err != nil {
		return nil, err
	}
	in, ok := inputOf(p)
	if !ok {
		return nil, fmt.Errorf("not an item: %q", p.Rarity)
	}
	input, err := json.MarshalIndent(in, "", "  ")
	if err != nil {
		return nil, err
	}
	r := &goldenRun{name: name, input: append(input, '\n')}
	if r.read, err = e.call("htcRead", string(r.input)); err != nil {
		return nil, err
	}
	if r.it, err = e.Read(p); err != nil {
		return nil, err
	}
	if r.it.state == nil {
		return r, nil
	}
	if r.all, err = e.call("htcAll", string(r.it.state)); err != nil {
		return nil, err
	}
	resp, err := decodeResponse("htcAll", r.all)
	if err != nil {
		return nil, err
	}
	c := r.it.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fillLocked(resp)
	return r, nil
}

// TestGoldenMatchesNode checks that the engine under goja gives what the same engine.js and glue.js
// give under Node (V8), for the reading and for every step's table, to 1e-12; and that what the API
// makes of Node's tables is what it makes of goja's.
func TestGoldenMatchesNode(t *testing.T) {
	e := engine(t)
	dir := filepath.Join("testdata", "golden")
	for _, r := range goldenRuns(t) {
		t.Run(r.name, func(t *testing.T) {
			inPath := filepath.Join(dir, r.name+".input.json")
			if *writeInputs {
				if err := os.WriteFile(inPath, r.input, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			committed, err := os.ReadFile(inPath)
			if err != nil {
				t.Fatalf("%v (regenerate: see writeInputs)", err)
			}
			if !bytes.Equal(committed, r.input) {
				t.Fatalf("%s no longer matches what the parser makes of the item; regenerate the golden files", inPath)
			}
			raw, err := os.ReadFile(filepath.Join(dir, r.name+".json"))
			if err != nil {
				t.Fatalf("%v (regenerate with tools/htc/golden.mjs)", err)
			}
			var golden struct {
				Read  json.RawMessage `json:"read"`
				Mods  json.RawMessage `json:"mods"`
				Steps json.RawMessage `json:"steps"`
			}
			if err := json.Unmarshal(raw, &golden); err != nil {
				t.Fatal(err)
			}
			sameJSON(t, "read", golden.Read, []byte(r.read))
			if r.all == "" {
				if string(golden.Steps) != "null" || string(golden.Mods) != "null" {
					t.Errorf("Node has steps for an item with no engine state")
				}
				return
			}
			var all struct {
				Mods  json.RawMessage `json:"mods"`
				Steps json.RawMessage `json:"steps"`
			}
			if err := json.Unmarshal([]byte(r.all), &all); err != nil {
				t.Fatal(err)
			}
			sameJSON(t, "mods", golden.Mods, all.Mods)
			sameJSON(t, "steps", golden.Steps, all.Steps)

			// The same through the API: every step, listed or withheld, from Node's table and goja's.
			node, err := decodeResponse("Node", `{"mods":`+string(golden.Mods)+`,"steps":`+string(golden.Steps)+`}`)
			if err != nil {
				t.Fatal(err)
			}
			nodeMods := node.dict()
			nodeByKey := map[stepKey]*tableJSON{}
			for i := range node.Steps {
				nodeByKey[node.Steps[i].Step.key()] = &node.Steps[i]
			}
			c, ok := r.it.cache.get()
			if !ok {
				t.Fatal("no tables kept")
			}
			if len(node.Steps) != len(c.order) {
				t.Errorf("Node has %d steps, goja %d", len(node.Steps), len(c.order))
			}
			for _, k := range c.order {
				s := c.all[k].step()
				nodeTable, ok := nodeByKey[k]
				if !ok {
					t.Errorf("%s: Node has no table for it", s)
					continue
				}
				want, werr := r.it.build(nodeTable, nodeMods)
				got, gerr := e.Outcomes(r.it, s)
				if (werr == nil) != (gerr == nil) || werr != nil && !sameSentinel(werr, gerr) {
					t.Errorf("%s: Node's table gives %v, goja's %v", s, werr, gerr)
					continue
				}
				if werr == nil {
					sameOutcomes(t, s, want, got)
				}
			}
		})
	}
}

func sameSentinel(a, b error) bool {
	for _, s := range []error{ErrNoEffect, ErrInconsistent, ErrUnknownStep, ErrTimeout} {
		if errors.Is(a, s) != errors.Is(b, s) {
			return false
		}
	}
	return true
}

// TestWithheldManifest pins, for every golden item, which steps are listed and which are withheld and
// why. The manifests are reviewed files: an upstream refresh or a change to the checks shows here as
// a changed line, whatever the golden files say.
func TestWithheldManifest(t *testing.T) {
	e := engine(t)
	for _, r := range goldenRuns(t) {
		t.Run(r.name, func(t *testing.T) {
			got := manifestOf(t, e, r.name, r.it)
			path := filepath.Join("testdata", "golden", r.name+".manifest.txt")
			if *writeManifests {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(want) != got {
				wl, gl := strings.Split(string(want), "\n"), strings.Split(got, "\n")
				for _, l := range wl {
					if !slices.Contains(gl, l) {
						t.Errorf("manifest says %q; the wrapper does not", l)
					}
				}
				for _, l := range gl {
					if !slices.Contains(wl, l) {
						t.Errorf("the wrapper says %q; the manifest does not", l)
					}
				}
			}
		})
	}
}

// manifestOf is one line per step the engine evaluates on the item, in catalogue order: "listed", or
// why it is withheld ("no-effect", "inconsistent", "timeout"). A refused item is the one line
// "refused".
func manifestOf(t *testing.T, e *Engine, name string, it *Item) string {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: every step the engine evaluates, listed or withheld and why (golden_test.go).\n", name)
	if it.Craftable() != nil {
		b.WriteString("refused\n")
		return b.String()
	}
	listed, err := e.Steps(it)
	if err != nil {
		t.Fatal(err)
	}
	withheld, err := e.Withheld(it)
	if err != nil {
		t.Fatal(err)
	}
	status := map[stepKey]string{}
	for _, s := range listed {
		status[s.key()] = "listed"
	}
	for _, w := range withheld {
		switch {
		case errors.Is(w, ErrNoEffect):
			status[w.Step.key()] = "no-effect"
		case errors.Is(w, ErrInconsistent):
			status[w.Step.key()] = "inconsistent"
		case errors.Is(w, ErrTimeout):
			status[w.Step.key()] = "timeout"
		default:
			status[w.Step.key()] = "other"
		}
	}
	c, _ := it.cache.get()
	for _, k := range c.order {
		fmt.Fprintf(&b, "%-13s%s\n", status[k], c.all[k].step())
	}
	return b.String()
}

// TestWithheldAsTheSpecSays: the steps the design says are withheld as inconsistent on the user's two
// rings (design §4.3 and §4.7 D8; htc-report §8), written from the spec, not from a run:
//   - the full Skull Whorl: the 7 Perfect Essences without an omen (D8: the removal can hit the full
//     other side, and those outcomes get P = 0);
//   - the level-51 Dire Nail: the Perfect Chaos Orb without an omen (its floor leaves some freed items
//     nothing to add, ΣP = 0.5), and the 6 boss-omen bones (desecrated modifiers need level 65).
func TestWithheldAsTheSpecSays(t *testing.T) {
	if testing.Short() {
		t.Skip("walks every step of two rare rings")
	}
	boss := []string{"OmenoftheBlackblooded", "OmenoftheLiege", "OmenoftheSovereign"}
	for _, tc := range []struct {
		item  string
		count int
		is    func(s Step) bool
	}{
		{"ring_skull_whorl", 7, func(s Step) bool { return s.Currency == "perfect-essence" && s.Omen == "" }},
		{"ring_dire_nail", 7, func(s Step) bool {
			return s.Currency == "chaos" && s.Strength == "perfect" && s.Omen == "" ||
				s.Currency == "desecrate" && slices.Contains(boss, s.Omen)
		}},
	} {
		var it *Item
		for _, r := range goldenRuns(t) {
			if r.name == tc.item {
				it = r.it
			}
		}
		if it == nil {
			t.Fatalf("no golden item %s", tc.item)
		}
		withheld, err := engine(t).Withheld(it)
		if err != nil {
			t.Fatal(err)
		}
		var inconsistent []string
		for _, w := range withheld {
			if errors.Is(w, ErrInconsistent) {
				inconsistent = append(inconsistent, w.Step.String())
				if !tc.is(w.Step) {
					t.Errorf("%s: %s is withheld as inconsistent (%s); the spec does not say so", tc.item, w.Step, w.Reason)
				}
			}
		}
		if len(inconsistent) != tc.count {
			t.Errorf("%s: %d steps withheld as inconsistent, want %d: %q", tc.item, len(inconsistent), tc.count, inconsistent)
		}
		listed, err := engine(t).Steps(it)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range listed {
			if tc.is(s) {
				t.Errorf("%s: %s is listed; the spec withholds it", tc.item, s)
			}
		}
	}
}

func outcomeKey(o Outcome) string {
	if o.Added == nil {
		return fmt.Sprintf("%d", o.Removed)
	}
	return fmt.Sprintf("%d %s %d %q", o.Removed, o.Added.ModID, o.Added.ItemLevel, o.Added.TierName)
}

func sameOutcomes(t *testing.T, s Step, want, got *Distribution) {
	t.Helper()
	if len(want.Outcomes) != len(got.Outcomes) || want.Exclusive != got.Exclusive || want.Assumed != got.Assumed || want.Offers != got.Offers {
		t.Errorf("%s: Node %d outcomes (%v %v %d), goja %d (%v %v %d)", s, len(want.Outcomes), want.Exclusive, want.Assumed, want.Offers,
			len(got.Outcomes), got.Exclusive, got.Assumed, got.Offers)
		return
	}
	byKey := map[string]float64{}
	for _, o := range want.Outcomes {
		byKey[outcomeKey(o)] += o.P
	}
	gotKey := map[string]float64{}
	for _, o := range got.Outcomes {
		gotKey[outcomeKey(o)] += o.P
	}
	for k, p := range gotKey {
		if q, ok := byKey[k]; !ok || math.Abs(p-q) > 1e-12 {
			t.Errorf("%s: %s: Node %v, goja %v", s, k, q, p)
		}
	}
	if len(byKey) != len(gotKey) {
		t.Errorf("%s: Node %d distinct outcomes, goja %d", s, len(byKey), len(gotKey))
	}
}

// sameJSON compares two JSON documents: numbers to 1e-12, everything else exactly.
func sameJSON(t *testing.T, what string, want, got []byte) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(want, &a); err != nil {
		t.Fatalf("%s: Node's: %v", what, err)
	}
	if err := json.Unmarshal(got, &b); err != nil {
		t.Fatalf("%s: goja's: %v", what, err)
	}
	if path, ok := sameTree(a, b, what); !ok {
		t.Errorf("goja and Node differ at %s", path)
	}
}

func sameTree(a, b any, path string) (string, bool) {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return path, false
		}
		for k, v := range x {
			if p, ok := sameTree(v, y[k], path+"."+k); !ok {
				return p, false
			}
		}
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return path, false
		}
		for i := range x {
			if p, ok := sameTree(x[i], y[i], fmt.Sprintf("%s[%d]", path, i)); !ok {
				return p, false
			}
		}
	case float64:
		y, ok := b.(float64)
		if !ok || math.Abs(x-y) > 1e-12 {
			return fmt.Sprintf("%s (%v vs %v)", path, a, b), false
		}
	default:
		if a != b {
			return fmt.Sprintf("%s (%v vs %v)", path, a, b), false
		}
	}
	return path, true
}
