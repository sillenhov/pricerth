package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/trade"
	"reflect"
	"strings"
	"testing"
	"time"
)

// ---- `pricerth check` with an unknown flag runs no check ----

// parseCheckFlags accepts every flag of the check, and names the first
// argument it cannot take.
func TestParseCheckFlags(t *testing.T) {
	f, err := parseCheckFlags([]string{"--file", "ring.txt", "--exclude-item", "a1,b2", "--exclude-item", "c3",
		"--debug", "--crafts", "--ui-debug", "--png", "out.png", "--tooltip", "2"})
	want := checkFlags{debug: true, crafts: true, excludeItems: []string{"a1", "b2", "c3"}, uiDebug: true,
		file: "ring.txt", png: "out.png", tooltip: 2}
	if err != nil || !reflect.DeepEqual(f, want) {
		t.Errorf("parseCheckFlags = %+v, %v; want %+v", f, err, want)
	}
	for _, one := range []string{"--json", "--dry-run"} {
		if _, err := parseCheckFlags([]string{one, "--file", "ring.txt"}); err != nil {
			t.Errorf("parseCheckFlags(%s) error %v", one, err)
		}
	}
	if f, err := parseCheckFlags(nil); err != nil || !reflect.DeepEqual(f, checkFlags{}) {
		t.Errorf("parseCheckFlags() = %+v, %v", f, err)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--dry-run", "--bogus"}, `unknown argument "--bogus"`},
		{[]string{"ring.txt"}, `unknown argument "ring.txt"`},
		{[]string{"-d"}, `unknown argument "-d"`},
		{[]string{"--file"}, "--file needs a value"},
		{[]string{"--file", "--dry-run"}, "--file needs a value"},
		{[]string{"--file", ""}, "--file needs a value"},
		{[]string{"--exclude-item"}, "--exclude-item needs a value"},
		{[]string{"--exclude-item", " , "}, "--exclude-item needs a value"},
		{[]string{"--png"}, "--png needs a value"},
		{[]string{"--tooltip"}, "--tooltip needs a value"},
		{[]string{"--tooltip", "x"}, `--tooltip: "x" is not a listing number`},
		{[]string{"--tooltip", "-1"}, `--tooltip: "-1" is not a listing number`},
		// One output at a time.
		{[]string{"--debug", "--json"}, "--debug and --json exclude each other"},
		{[]string{"--json", "--dry-run"}, "--json and --dry-run exclude each other"},
		{[]string{"--dry-run", "--debug"}, "--debug and --dry-run exclude each other"},
		{[]string{"--dry-run", "--json", "--debug", "--crafts"}, "--debug and --json exclude each other"},
	} {
		if _, err := parseCheckFlags(c.args); err == nil || err.Error() != c.want {
			t.Errorf("parseCheckFlags(%q) error %v, want %q", c.args, err, c.want)
		}
	}
}

// run: help to stdout with exit 0, a bad argument to stderr (one line
// naming it, then the usage line) with exit 2, and in neither case the
// check (which reads the config, the clipboard, or opens a window).
func TestRunDispatch(t *testing.T) {
	for _, c := range []struct {
		name            string
		args            []string
		code            int
		checked         bool
		stdout, stderr  string // prefixes; "" none at all
		stderrLineCount int
	}{
		{name: "help", args: []string{"help"}, stdout: "pricerth - Path of Exile 2 price checker"},
		{name: "--help", args: []string{"--help"}, stdout: "pricerth - Path of Exile 2 price checker"},
		{name: "-h", args: []string{"-h"}, stdout: "pricerth - Path of Exile 2 price checker"},
		{name: "check --help", args: []string{"check", "--help"}, stdout: "pricerth - Path of Exile 2 price checker"},
		{name: "check -h after flags", args: []string{"check", "--dry-run", "--file", "x.txt", "-h"}, stdout: "pricerth - Path of Exile 2 price checker"},
		{name: "check --help with a bad flag", args: []string{"check", "--bogus", "--help"}, stdout: "pricerth - Path of Exile 2 price checker"},
		{name: "unknown flag", args: []string{"check", "--bogus"}, code: 2,
			stderr: "pricerth check: unknown argument \"--bogus\"\n" + usageLine + "\n", stderrLineCount: 2},
		{name: "missing value", args: []string{"check", "--dry-run", "--file"}, code: 2,
			stderr: "pricerth check: --file needs a value\n" + usageLine + "\n", stderrLineCount: 2},
		{name: "bad value", args: []string{"check", "--tooltip", "x"}, code: 2,
			stderr: "pricerth check: --tooltip: \"x\" is not a listing number\n" + usageLine + "\n", stderrLineCount: 2},
		{name: "flags that do not go together", args: []string{"check", "--crafts"}, code: 2,
			stderr: "pricerth check: --crafts needs --debug\n" + usageLine + "\n", stderrLineCount: 2},
		{name: "two outputs", args: []string{"check", "--json", "--debug", "--file", "x.txt"}, code: 2,
			stderr: "pricerth check: --debug and --json exclude each other\n" + usageLine + "\n", stderrLineCount: 2},
		{name: "crafts beside json", args: []string{"check", "--json", "--crafts"}, code: 2,
			stderr: "pricerth check: --crafts needs --debug\n" + usageLine + "\n", stderrLineCount: 2},
		{name: "a check", args: []string{"check", "--dry-run", "--file", "x.txt"}, checked: true},
		{name: "no command", args: nil, code: 1, stdout: "pricerth - Path of Exile 2 price checker"},
		{name: "unknown command", args: []string{"chek"}, code: 1, stdout: "pricerth - Path of Exile 2 price checker", stderr: "Unknown command: chek\n"},
	} {
		var stdout, stderr bytes.Buffer
		var got *checkFlags
		code := run(c.args, &stdout, &stderr, func(f checkFlags) { got = &f })
		if code != c.code {
			t.Errorf("%s: exit %d, want %d", c.name, code, c.code)
		}
		if (got != nil) != c.checked {
			t.Errorf("%s: checked %v, want %v", c.name, got != nil, c.checked)
		}
		if c.checked && (got.file != "x.txt" || !got.dryRun) {
			t.Errorf("%s: flags %+v", c.name, *got)
		}
		if out := stdout.String(); (c.stdout == "") != (out == "") || !strings.HasPrefix(out, c.stdout) {
			t.Errorf("%s: stdout %q, want it to start with %q", c.name, out, c.stdout)
		}
		if errOut := stderr.String(); (c.stderr == "") != (errOut == "") || !strings.HasPrefix(errOut, c.stderr) {
			t.Errorf("%s: stderr %q, want it to start with %q", c.name, errOut, c.stderr)
		}
		if c.stderrLineCount > 0 && strings.Count(stderr.String(), "\n") != c.stderrLineCount {
			t.Errorf("%s: stderr %q, want %d lines", c.name, stderr.String(), c.stderrLineCount)
		}
	}
}

// The help's synopsis and the usage line printed after a bad argument name the file argument
// alike.
func TestUsageNamesFileAlike(t *testing.T) {
	var b strings.Builder
	printUsage(&b)
	if !strings.Contains(b.String(), "[--file PATH]") || strings.Contains(b.String(), "item.txt]") || !strings.Contains(usageLine, "[--file PATH]") {
		t.Errorf("help %q\nusage %q", b.String(), usageLine)
	}
}

// The dry run shows a unique's search with one socket fewer.
func TestPrintPlanFewerSockets(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("internal", "trade", "testdata", "items", "unique_alphas_howl_corrupted_2s.txt"))
	if err != nil {
		t.Fatal(err)
	}
	item, err := parser.Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	printPlan(&out, trade.BuildQuery(item, nil, nil))
	for _, want := range []string{"total_augment_sockets ≥ 2", "with one socket fewer (when none is listed): "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plan lacks %q:\n%s", want, out.String())
		}
	}
}

// --json carries betterBound.
func TestJSONBetterBound(t *testing.T) {
	for _, bound := range []bool{true, false} {
		b, err := json.Marshal(jsonResult(&price.Result{BetterBound: bound}))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if got, ok := m["betterBound"].(bool); !ok || got != bound {
			t.Errorf("betterBound = %v (%v), want %v", m["betterBound"], ok, bound)
		}
	}
}

// --json carries the bound's kind and sentence, omitted when the headline is the item's own
// price; --debug prints them above the cautions.
func TestJSONAndDebugBound(t *testing.T) {
	for _, c := range []struct {
		kind   price.BoundKind
		reason string
		better bool
	}{
		{price.BoundAggregator, "poe.ninja prices this item without its extra socket: treat it as a floor.", false},
		{price.BoundSearch, "None is listed with 2 sockets: priced from ones with fewer.", false},
		{price.BoundBetter, "A clearly better item is listed at 2 divine.", true},
		{price.BoundNone, "", false},
	} {
		res := &price.Result{BoundKind: c.kind, BoundReason: c.reason, BetterBound: c.better, Cautions: []string{"A caution."}}
		b, err := json.Marshal(jsonResult(res))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		kind, hasKind := m["boundKind"]
		reason, hasReason := m["boundReason"]
		if c.kind == price.BoundNone {
			if hasKind || hasReason {
				t.Errorf("no bound: json has boundKind %v, boundReason %v", kind, reason)
			}
		} else if kind != string(c.kind) || reason != c.reason {
			t.Errorf("%s: json boundKind %v, boundReason %v", c.kind, kind, reason)
		}
		if got, _ := m["betterBound"].(bool); got != c.better {
			t.Errorf("%s: betterBound %v", c.kind, got)
		}
		var out strings.Builder
		printOutcome(&out, res, 0, 0, time.Time{})
		line := "bound: " + string(c.kind) + ": " + c.reason + "\ncaution: A caution.\n"
		if c.kind == price.BoundNone {
			if strings.Contains(out.String(), "bound:") {
				t.Errorf("no bound: debug prints %q", out.String())
			}
		} else if !strings.Contains(out.String(), line) {
			t.Errorf("%s: debug\n%s\nlacks\n%s", c.kind, out.String(), line)
		}
	}
}

// The dry run shows a corrupted gem's two fallback searches.
func TestPrintPlanGemFallbacks(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("internal", "trade", "testdata", "items", "gem_herald_of_ice_corrupted.txt"))
	if err != nil {
		t.Fatal(err)
	}
	item, err := parser.Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	printPlan(&out, trade.BuildQuery(item, nil, nil))
	for _, want := range []string{
		"at a higher level (when none is listed at its level): type \"Herald of Ice\", corrupted=true, gem_level ≥ 18, gem_sockets ≥ 4",
		// Sent only when neither search above finds one.
		"with one socket fewer (when neither finds one): type \"Herald of Ice\", corrupted=true, gem_level = 18, gem_sockets ≥ 3",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plan lacks %q:\n%s", want, out.String())
		}
	}
}

// A range whose ends are equal prints "= n".
func TestBoundsEqualEnds(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		lo, hi *float64
		want   string
	}{{f(18), f(18), " = 18"}, {f(18), nil, " ≥ 18"}, {nil, f(5), " ≤ 5"}, {f(1), f(5), " ≥ 1 ≤ 5"}, {f(15), f(15), " = 15"}} {
		if got := bounds(c.lo, c.hi); got != c.want {
			t.Errorf("bounds = %q, want %q", got, c.want)
		}
	}
}

func TestOwnListingOutput(t *testing.T) {
	res := &price.Result{OwnListing: &price.Listing{ID: "test-private-id", Seller: "test-seller", Amount: 3, Currency: "divine", Divine: 3, Indexed: time.Unix(100, 0), Stuck: true}}
	b, err := json.Marshal(jsonResult(res))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	printOutcome(&buf, res, 0, 0, time.Unix(200, 0))
	if !bytes.Contains(b, []byte(`"ownListing":{"amount":3,"currency":"divine","divine":3,"indexed":"1970-01-01T00:01:40Z","stuck":true}`)) || !strings.Contains(buf.String(), "this item (excluded): 3 divine") {
		t.Error("missing excluded ask")
	}
	res.OwnListing.Inferred = true
	inferred, err := json.Marshal(jsonResult(res))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printOutcome(&out, res, 0, 0, time.Unix(200, 0))
	if !bytes.Contains(inferred, []byte(`"inferred":true`)) || !strings.Contains(out.String(), "exact copy (excluded): 3 divine") {
		t.Error("missing exact copy indicator")
	}
	for _, s := range []string{string(b), buf.String(), string(inferred), out.String()} {
		if strings.Contains(s, "test-private-id") || strings.Contains(s, "test-seller") {
			t.Fatal("private listing data in output")
		}
	}
}
