package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
	"pricerth/internal/ui"
)

const (
	skullWhorlFile = "internal/htc/testdata/items/ring_skull_whorl.txt"
	direNailFile   = "internal/parser/testdata/clipboard/game/gear_Dire_Nail.txt"
	kaomsHeartFile = "internal/parser/testdata/clipboard/game/mk_uniq_Kaom_s_Heart__d149e29d.txt"
	dreadPeltFile  = "internal/htc/testdata/items/body_dread_pelt.txt"
)

// rates: 1 divine = 195.8 exalted = 30.8 chaos.
var rates = price.Rates{ExaltedPerDivine: 195.8, ChaosPerDivine: 30.8, Source: "poe.ninja"}

var (
	sharedEngine    *htc.Engine
	sharedEngineErr error
	sharedEngineMu  sync.Once
)

// testEngine is the one engine the tests share, with a budget -race cannot exhaust.
func testEngine(t testing.TB) *htc.Engine {
	t.Helper()
	sharedEngineMu.Do(func() {
		sharedEngine, sharedEngineErr = htc.New()
		if sharedEngineErr == nil {
			sharedEngine.SetBudget(5 * time.Minute)
		}
	})
	if sharedEngineErr != nil {
		t.Fatal(sharedEngineErr)
	}
	return sharedEngine
}

func parseFile(t testing.TB, path string) *parser.Item {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	it, err := parser.Parse(string(b))
	if err != nil || it == nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return it
}

// fakeValuer values an item at v0, plus fire when it has an explicit Fire Resistance modifier, at
// high confidence (low for those with Fire Resistance when lowFire); costs are by the game's name.
type fakeValuer struct {
	v0, fire float64
	lowFire  bool
	costs    map[string]float64
	searched *int
	widened  *int
	widen    func(ctx context.Context, wait func(time.Duration)) (int, []string, error)
}

func (f fakeValuer) Widen(ctx context.Context, wait func(time.Duration)) (int, []string, error) {
	if f.widened != nil {
		*f.widened++
	}
	if f.widen == nil {
		return 0, nil, nil
	}
	return f.widen(ctx, wait)
}

func (f fakeValuer) Value(it *parser.Item) craft.Valuation {
	v, c := f.v0, craft.High
	for _, m := range it.Mods {
		if (m.Affix == parser.AffixPrefix || m.Affix == parser.AffixSuffix) && strings.HasSuffix(m.Text, "to Fire Resistance") {
			v += f.fire
			if f.lowFire {
				c = craft.Low
			}
			break
		}
	}
	return craft.Valuation{Divine: v, Low: v, High: v, Confidence: c, Listings: 10}
}

func (f fakeValuer) Search(context.Context, *parser.Item, func(time.Duration)) (int, error) {
	if f.searched != nil {
		*f.searched++
	}
	return 0, nil
}

func (f fakeValuer) Cost(_ context.Context, name string) (float64, bool) {
	v, ok := f.costs[name]
	return v, ok
}

func (f fakeValuer) Replaceable(*parser.Item) []int { return nil }

// skullWhorl is the end-to-end setup: the user's ring, a 1.2 divine check, and a crafter on the
// shared engine whose valuer is the fake (V0 1.2 high; Fire Resistance +1).
func skullWhorl(t *testing.T) (*crafter, *price.Result) {
	t.Helper()
	res := &price.Result{Item: parseFile(t, skullWhorlFile), Headline: price.Amount{Value: 1.2, Unit: price.UnitDivine}, Rates: rates}
	c := newCrafter(price.Options{}, func() price.Deps { return price.Deps{} }, func() (*htc.Engine, error) { return testEngine(t), nil })
	c.newValuer = func(context.Context, *price.Result) (craft.Valuer, error) {
		return fakeValuer{v0: 1.2, fire: 1, costs: map[string]float64{"Chaos Orb": 0.01, "Orb of Annulment": 0.02, "Omen of Light": 0.28}}, nil
	}
	return c, res
}

func TestParseFlagsCrafts(t *testing.T) {
	f, err := parseCheckFlags([]string{"--debug", "--crafts"})
	if err != nil || !f.crafts || !f.debug {
		t.Fatalf("parseCheckFlags(--debug --crafts) = %+v, %v", f, err)
	}
	if err := flagError(f); err != nil {
		t.Errorf("flagError(--debug --crafts) = %v, want nil", err)
	}
	crafts, err := parseCheckFlags([]string{"--crafts"})
	if err != nil {
		t.Fatal(err)
	}
	if err := flagError(crafts); err == nil || err.Error() != "--crafts needs --debug" {
		t.Errorf("flagError(--crafts) = %v, want --crafts needs --debug", err)
	}
	none, err := parseCheckFlags(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := flagError(none); err != nil {
		t.Errorf("flagError() = %v, want nil", err)
	}
}

func TestUILines(t *testing.T) {
	details := []string{"Cost\t0.07 div", "Exalted Orb 0.01 div."}
	in := []craft.Line{
		{Kind: craft.LineVerdict, Text: "Best next step: Exalted Orb."},
		{Kind: craft.LineFact, Text: "Cost", Indent: 1, Right: "0.07 div"},
		{Kind: craft.LineDetail, Text: "Exalted Orb 0.01 div.", Indent: 1},
		{Kind: craft.LineHeading, Text: "Also profitable on average"},
		{Kind: craft.LineStep, Text: "Chaos Orb", Indent: 1, Right: "+0.02 div", Gain: 1, Details: details},
		{Kind: craft.LineNote, Text: "Odds from POE2 How To Craft, patch 1.0.0."},
	}
	want := []ui.CraftLine{
		{Kind: ui.CraftVerdict, Text: "Best next step: Exalted Orb."},
		{Kind: ui.CraftFact, Text: "Cost", Indent: 1, Cost: "0.07 div"},
		{Kind: ui.CraftDetail, Text: "Exalted Orb 0.01 div.", Indent: 1},
		{Kind: ui.CraftHeading, Text: "Also profitable on average"},
		{Kind: ui.CraftStep, Text: "Chaos Orb", Indent: 1, Cost: "+0.02 div", Gain: 1, Details: details},
		{Kind: ui.CraftNote, Text: "Odds from POE2 How To Craft, patch 1.0.0."},
	}
	if got := uiLines(in); !reflect.DeepEqual(got, want) {
		t.Errorf("uiLines =\n%+v\nwant\n%+v", got, want)
	}
	if got := uiLines([]craft.Line{{Kind: craft.LineStep, Text: "x", Gain: -1, Right: "−0.3 div"}}); got[0].Gain != -1 {
		t.Errorf("a loss lost its sign: %+v", got[0])
	}
	if got := uiLines(nil); len(got) != 0 {
		t.Errorf("uiLines(nil) = %+v", got)
	}
}

// A cheap item priced in exalted; every amount in a unit that shows it.
func TestCraftMoneyCheapItem(t *testing.T) {
	exalted := moneyFor(&price.Result{Headline: price.Amount{Value: 0.5, Unit: price.UnitExalted}, Rates: rates})
	divine := moneyFor(&price.Result{Headline: price.Amount{Value: 7, Unit: price.UnitDivine}, Rates: rates})
	none := moneyFor(&price.Result{Rates: rates})
	noRates := moneyFor(&price.Result{Headline: price.Amount{Value: 7, Unit: price.UnitDivine}})
	for _, c := range []struct {
		name  string
		money craft.Money
		v     float64
		sig   int
		want  string
	}{
		{"exalted headline", exalted, 0.0051, 3, "0.999 ex"},
		{"exalted headline, under 0.01 ex", exalted, 0.00001, 3, "511 per ex"},
		{"divine headline, quoted", divine, 0.004, 3, "0.123 chaos"},
		{"one exalt on a divine headline", divine, 1 / rates.ExaltedPerDivine, 3, "1 ex"},
		{"divine headline, estimate", divine, 0.004, 2, "0.12 chaos"},
		{"divine headline, over 1", divine, 1.1, 2, "1.1 div"},
		{"no headline", none, 1.1, 2, "1.1 div"},
		{"no headline, small", none, 0.004, 2, "0.12 chaos"},
		{"no rates", noRates, 0.004, 2, "250 per div"},
		{"no result", moneyFor(nil), 0.004, 2, "250 per div"},
	} {
		if got := c.money(c.v, c.sig); got != c.want {
			t.Errorf("%s: money(%v, %d) = %q, want %q", c.name, c.v, c.sig, got, c.want)
		}
	}
}

func TestValuerAdapter(t *testing.T) {
	got := craftValuation(price.Valuation{Divine: 1.5, Low: 1, High: 2, Confidence: "medium", Support: 3.5, Listings: 7, Unpriced: price.UnpricedDPS})
	want := craft.Valuation{Divine: 1.5, Low: 1, High: 2, Confidence: craft.Medium, Support: 3.5, Listings: 7, Unpriced: craft.PricedByDPS}
	if got != want {
		t.Errorf("craftValuation = %+v, want %+v", got, want)
	}
	for in, want := range map[price.Confidence]craft.Confidence{"high": craft.High, "medium": craft.Medium, "low": craft.Low, "": craft.NoConfidence} {
		if got := craftValuation(price.Valuation{Divine: 1, Confidence: in}).Confidence; got != want {
			t.Errorf("confidence %q → %v, want %v", in, got, want)
		}
	}
	for in, want := range map[string]craft.Why{"": craft.Valued, price.UnpricedDPS: craft.PricedByDPS,
		price.UnpricedDefences: craft.PricedByDefences, price.UnpricedNoStat: craft.NoTradeStat} {
		if got := craftValuation(price.Valuation{Unpriced: in}).Unpriced; got != want {
			t.Errorf("unpriced %q → %v, want %v", in, got, want)
		}
	}
}

// Revaluer.Value can return Divine 0 with no confidence and no Unpriced (nothing in the pool is close
// enough to weigh), and will name that with a new Unpriced code: both are "could not be valued", never
// "worth 0".
func TestValuerAdapterNoValue(t *testing.T) {
	for _, v := range []price.Valuation{
		{},
		{Divine: 0, Confidence: "medium", Listings: 3},
		{Divine: -1, Confidence: "high"},
		{Divine: math.NaN(), Confidence: "high"},
		{Divine: math.Inf(1), Confidence: "high"},
		{Divine: 1.5, Confidence: "medium", Unpriced: "no support"},
	} {
		got := craftValuation(v)
		if got != (craft.Valuation{}) || got.Confidence != craft.NoConfidence || got.Unpriced != craft.Valued {
			t.Errorf("craftValuation(%+v) = %+v, want no value (zero, NoConfidence: the advisor's NoPrice)", v, got)
		}
	}
	// A known reason keeps its reason, with no numbers.
	if got := craftValuation(price.Valuation{Unpriced: price.UnpricedNoStat}); got != (craft.Valuation{Unpriced: craft.NoTradeStat}) {
		t.Errorf("no stat → %+v", got)
	}
}

// The advisor's search bounds are price's: the targeted searches it sends and the pools it widens.
func TestSearchBoundsAgree(t *testing.T) {
	if got := []int{craft.MaxTargetedSearches, price.MaxAdviceSearches}; !slices.Equal(got, []int{5, 5}) {
		t.Errorf("craft.MaxTargetedSearches, price.MaxAdviceSearches = %v, want both 5", got)
	}
	// Revision 7: the advisor shows the widening line for the pools price widens.
	if got := []int{craft.WidenBelow, price.WidenBelow, price.MaxWidenSearches}; !slices.Equal(got, []int{12, 12, 2}) {
		t.Errorf("craft.WidenBelow, price.WidenBelow, price.MaxWidenSearches = %v, want 12, 12, 2", got)
	}
}

func TestCraftsForOnlyOffered(t *testing.T) {
	c := newCrafter(price.Options{}, func() price.Deps { return price.Deps{} }, htc.New)
	if craftsFor(parseFile(t, kaomsHeartFile), c) == nil {
		t.Error("Kaom's Heart should offer corruption choices")
	}
	if craftsFor(parseFile(t, direNailFile), c) == nil {
		t.Error("craftsFor(Dire Nail) is nil; a rare ring gets S")
	}
}

// The engine is slow to build the first time: making the crafter and offering S (what runCheck does
// before the overlay opens) must not build it; the first run builds it, and only once.
func TestCraftsEngineLazy(t *testing.T) {
	built := 0
	c, res := skullWhorl(t)
	c2 := newCrafter(price.Options{}, func() price.Deps { return price.Deps{} }, func() (*htc.Engine, error) {
		built++
		return testEngine(t), nil
	})
	c2.newValuer = c.newValuer
	f := craftsFor(res.Item, c2)
	if f == nil || built != 0 {
		t.Fatalf("craftsFor: func set %v, engine built %d times; want set and 0", f != nil, built)
	}
	for range 2 {
		if a := f(context.Background(), res, func(ui.CraftStatus) {}); len(a.Lines) == 0 {
			t.Fatal("no advice")
		}
	}
	if built != 1 {
		t.Errorf("two runs built the engine %d times, want 1", built)
	}
}

func TestCraftsSkullWhorlEndToEnd(t *testing.T) {
	c, res := skullWhorl(t)
	var (
		mu      sync.Mutex
		reports []ui.CraftStatus
	)
	a := c.run(context.Background(), res, func(s ui.CraftStatus) {
		mu.Lock()
		defer mu.Unlock()
		reports = append(reports, s)
	})
	lines := a.Lines
	if a.Retry || len(lines) < 3 {
		t.Fatalf("advice = %+v", a)
	}
	dump := func() string {
		var b strings.Builder
		for i, l := range lines {
			b.WriteString(strings.Repeat("  ", l.Indent))
			b.WriteString(l.Text + "  " + l.Cost)
			if i < len(lines)-1 {
				b.WriteByte('\n')
			}
		}
		return b.String()
	}
	if want := (ui.CraftLine{Kind: ui.CraftVerdict, Text: "Best next step: Chaos Orb."}); !reflect.DeepEqual(lines[0], want) {
		t.Errorf("lines[0] = %+v, want %+v\n%s", lines[0], want, dump())
	}
	// With this fake no removal changes the value, so the plain orb (−0.02) out-nets Light
	// (−0.30), and a group shows its best net: the Light variant is in --debug
	// (TestPrintCrafts).
	if i := slices.IndexFunc(lines, func(l ui.CraftLine) bool {
		return l.Kind == ui.CraftStep && strings.HasPrefix(l.Text, "Orb of Annulment")
	}); i < 0 || lines[i].Text != "Orb of Annulment" || lines[i].Cost != "−0.02 div" || lines[i].Gain != -1 || len(lines[i].Details) == 0 {
		t.Errorf("Orb of Annulment row missing or wrong:\n%s", dump())
	}
	for _, name := range []string{"Auric Gold", "Eternal Gold", "Bloodvial of Rithva", "Fracturing Orb", "Sanctification", "Vaal Orb"} {
		if !strings.Contains(dump(), name) {
			t.Errorf("missing %s in %s", name, dump())
		}
	}
	h := slices.IndexFunc(lines, func(l ui.CraftLine) bool { return l.Kind == ui.CraftHeading && l.Text == "Cannot be used on this item" })
	blocked := [][2]string{{"Exalted Orb", "no open slot"}, {"Desecration", "already desecrated"},
		{"Omen of Whittling", "not confirmed here"}}
	if h < 0 || h+len(blocked) >= len(lines) {
		t.Fatalf("no heading Cannot be used on this item, or too few lines after it:\n%s", dump())
	}
	for i, b := range blocked {
		if l := lines[h+1+i]; l.Kind != ui.CraftStep || l.Text != b[0] || l.Cost != b[1] {
			t.Errorf("line %d = %+v, want step %q %q\n%s", h+1+i, l, b[0], b[1], dump())
		}
	}
	for _, l := range lines[len(lines)-2:] {
		if l.Kind != ui.CraftNote {
			t.Errorf("last lines are not notes: %+v", l)
		}
	}
	// Bones are legal only in the comparison after Light has removed
	// the desecrated modifier. Gnawed bones still exceed the level cap.
	section, lightBones := "", 0
	for _, l := range lines {
		if l.Kind == ui.CraftHeading {
			section = l.Text
		}
		if l.Kind != ui.CraftStep {
			continue
		}
		if strings.Contains(l.Text, "Exalted Orb with") || strings.Contains(l.Text, "Gnawed") {
			t.Errorf("unexpected row %q", l.Text)
		}
		if strings.Contains(l.Text, "Collarbone") {
			if section != "Omen of Light followed by a bone" || len(l.Details) == 0 || l.Gain != 0 {
				t.Errorf("incorrect bone row under %q: %+v", section, l)
			}
			lightBones++
		}
	}
	if lightBones == 0 {
		t.Error("missing comparison after Light")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reports) == 0 || !reflect.DeepEqual(reports[0], ui.CraftStatus{Text: "Working out the crafts…"}) {
		t.Errorf("first report = %+v, want the status Working out the crafts… without advice", reports)
	}
}

// Pressing S sends at most the widening searches (spec Revision 7): the valuer is asked to widen once,
// with the widening line while it runs; even with low-confidence outcomes the targeted Search is never
// called and no report carries a first pass.
func TestCraftsWidenOnly(t *testing.T) {
	c, res := skullWhorl(t)
	searched, widened := 0, 0
	c.newValuer = func(context.Context, *price.Result) (craft.Valuer, error) {
		return fakeValuer{v0: 1.2, fire: 1, lowFire: true, searched: &searched, widened: &widened,
			costs: map[string]float64{"Chaos Orb": 0.01, "Orb of Annulment": 0.02, "Omen of Light": 0.28},
			widen: func(context.Context, func(time.Duration)) (int, []string, error) {
				return 3, []string{"near: 3 listings, 3 added"}, nil
			}}, nil
	}
	var (
		mu      sync.Mutex
		reports []ui.CraftStatus
	)
	a := c.run(context.Background(), res, func(s ui.CraftStatus) {
		mu.Lock()
		defer mu.Unlock()
		reports = append(reports, s)
	})
	mu.Lock()
	defer mu.Unlock()
	if searched != 0 || widened != 1 || len(a.Lines) == 0 || a.Retry {
		t.Errorf("%d targeted searches, %d widenings, advice %+v; want 0, 1 and final advice", searched, widened, a)
	}
	if !slices.ContainsFunc(reports, func(s ui.CraftStatus) bool { return s.Text == widening }) {
		t.Errorf("reports %+v lack %q", reports, widening)
	}
	for _, s := range reports {
		if s.Advice != nil || strings.HasPrefix(s.Text, "Searching") || strings.HasPrefix(s.Text, "Waiting") {
			t.Errorf("report %+v: no first pass and no targeted search status", s)
		}
	}
}

// widening is the status line while a widening search runs (spec Revision 7).
const widening = "Looking at more listings to learn what each modifier is worth…"

// Closing the panel cancels a running widening search: run ends with Retry and no lines, and the
// search sees its context cancelled.
func TestCraftsWidenCancelled(t *testing.T) {
	c, res := skullWhorl(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	seen := make(chan error, 1)
	c.newValuer = func(context.Context, *price.Result) (craft.Valuer, error) {
		return fakeValuer{v0: 1.2, fire: 1, widen: func(ctx context.Context, _ func(time.Duration)) (int, []string, error) {
			select {
			case <-ctx.Done():
				seen <- ctx.Err()
				return 0, nil, ctx.Err()
			case <-time.After(10 * time.Second):
				seen <- nil
				return 0, nil, nil
			}
		}}, nil
	}
	a := c.run(ctx, res, func(s ui.CraftStatus) {
		if s.Text == widening {
			cancel() // the panel closes while the search runs
		}
	})
	if err := <-seen; !errors.Is(err, context.Canceled) {
		t.Errorf("the widening search saw %v, want context.Canceled", err)
	}
	if len(a.Lines) != 0 || !a.Retry {
		t.Errorf("run = %+v, want Retry and no lines", a)
	}
}

// stderrTo points the crafter's error output at a buffer for the test.
func stderrTo(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := stderr
	stderr = &b
	t.Cleanup(func() { stderr = old })
	return &b
}

type panicValuer struct{ fakeValuer }

func (panicValuer) Value(*parser.Item) craft.Valuation { panic("boom in the valuer") }

// A panic under the advisor must not take the overlay down: one line, Retry, the panic and its
// stack on stderr.
func TestCraftsPanicRecovered(t *testing.T) {
	internal := ui.CraftAdvice{Lines: []ui.CraftLine{{Kind: ui.CraftDetail, Text: "The craft advisor stopped with an internal error."}}, Retry: true}

	errs := stderrTo(t)
	c, res := skullWhorl(t)
	c.newValuer = func(context.Context, *price.Result) (craft.Valuer, error) { return panicValuer{}, nil }
	if a := c.run(context.Background(), res, func(ui.CraftStatus) {}); !reflect.DeepEqual(a, internal) {
		t.Errorf("panicking valuer: %+v, want %+v", a, internal)
	}
	if out := errs.String(); !strings.HasPrefix(out, "pricerth: craft advisor: boom in the valuer\n") || !strings.Contains(out, "goroutine") {
		t.Errorf("stderr = %q, want the panic and its stack", out[:min(len(out), 200)])
	}

	// A panicking engine build: sync.OnceValues panics again on every call, so every S gets the line.
	b := newCrafter(price.Options{}, func() price.Deps { return price.Deps{} }, func() (*htc.Engine, error) { panic("build") })
	b.newValuer = func(context.Context, *price.Result) (craft.Valuer, error) { return fakeValuer{v0: 1.2}, nil }
	for i := range 2 {
		if a := b.run(context.Background(), res, nil); !reflect.DeepEqual(a, internal) {
			t.Errorf("S %d with a panicking build: %+v", i+1, a)
		}
	}

	// --crafts prints the panic instead of dying.
	errs.Reset()
	var out bytes.Buffer
	printCrafts(&out, context.Background(), c, res)
	if got := out.String(); got != "\n=== crafts ===\ncrafts: internal error: boom in the valuer\n" || !strings.Contains(errs.String(), "goroutine") {
		t.Errorf("printCrafts = %q, stderr %q", got, errs.String()[:min(errs.Len(), 120)])
	}
}

// --debug --crafts on a check that ended without a result says so.
func TestPrintCraftsNoResult(t *testing.T) {
	c, _ := skullWhorl(t)
	var b bytes.Buffer
	printCrafts(&b, context.Background(), c, nil)
	if got := b.String(); got != "\n=== crafts ===\ncrafts: no result to value with\n" {
		t.Errorf("printCrafts(nil) = %q", got)
	}
}

// The real adapter over a real Revaluer on a hand-made result: the Divine Orb costs 1,
// Replaceable passes through, a line the stat data cannot match is NoTradeStat.
func TestPriceValuerAdapter(t *testing.T) {
	_, res := skullWhorl(t)
	res = &price.Result{Item: res.Item, League: "Standard", Headline: res.Headline, Rates: rates,
		Compared: []price.Listing{{ID: "a", Divine: 1.2, Amount: 1.2, Currency: "divine", Status: price.ListingUsed, Cmp: &price.Comparison{}}}}
	dir := t.TempDir()
	c := newCrafter(price.Options{League: "Standard", DisableNinja: true}, func() price.Deps {
		return price.Deps{CacheDir: dir, Stats: &stats.Index{}, HTTP: noNetwork(t)}
	}, htc.New)
	v, err := c.newValuer(context.Background(), res)
	if err != nil || v == nil {
		t.Fatalf("newValuer = %v, %v", v, err)
	}
	pv, ok := v.(priceValuer)
	if !ok {
		t.Fatalf("newValuer gave %T, want priceValuer", v)
	}
	if d, ok := v.Cost(context.Background(), "Divine Orb"); d != 1 || !ok {
		t.Errorf("Cost(Divine Orb) = %v, %v; want 1, true", d, ok)
	}
	if got, want := v.Replaceable(res.Item), pv.rv.Replaceable(res.Item); !slices.Equal(got, want) {
		t.Errorf("Replaceable = %v, the Revaluer's %v", got, want)
	}
	h := *res.Item
	h.Mods = append(slices.Clone(res.Item.Mods), parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Header: 99,
		Text: "+20% to Fire Resistance", Values: []float64{20}})
	if got := v.Value(&h); got.Unpriced != craft.NoTradeStat {
		t.Errorf("Value(an unmatched line) = %+v, want NoTradeStat", got)
	}
}

// The adapter's model and Widen on the recorded ring's pool: a real model (listings, a fitted
// slope and V0 all set) passes through field by field, and Widen on a pool that is not thin
// sends nothing (the HTTP client fails the test on any request).
func TestPriceValuerAdapterModel(t *testing.T) {
	c, res, _ := recordedRing(t, craft.NoConfidence)
	v, err := c.revaluer(context.Background(), res)
	if err != nil || v == nil {
		t.Fatalf("revaluer = %v, %v", v, err)
	}
	pv := v.(priceValuer)
	b, n, fitted, hasFit, v0 := pv.rv.Model()
	if n < price.WidenBelow || !hasFit || fitted == 0 || v0 == 0 || b == fitted {
		t.Fatalf("the Revaluer's model b %v, n %d, fitted %v (%v), V0 %v: the case needs every field set and distinct", b, n, fitted, hasFit, v0)
	}
	if got, want := v.(craft.Modeler).Model(), (craft.ValueModel{Slope: b, Listings: n, Fitted: fitted, HasFit: true, Now: v0}); got != want {
		t.Errorf("Model() = %+v, the Revaluer's %+v", got, want)
	}
	// The recorded pool is wide, so its Revaluer cannot widen it.
	if v.(craft.WidenChecker).CanWiden() {
		t.Errorf("CanWiden() on a pool of %d listings with a fitted slope = true, want false", n)
	}
	added, tried, err := v.Widen(context.Background(), func(time.Duration) { t.Error("a rate-limit wait") })
	if added != 0 || len(tried) != 0 || err != nil {
		t.Errorf("Widen on a pool of %d listings = %d, %q, %v; want nothing sent", n, added, tried, err)
	}
}

// On a thin pool (the recorded ring's first 6 listings) whose check sent no ladder search, the
// Revaluer can widen, and the adapter says so. Nothing is sent.
func TestPriceValuerAdapterCanWiden(t *testing.T) {
	c, res, _ := recordedRing(t, craft.NoConfidence)
	res.Compared = res.Compared[:6]
	v, err := c.revaluer(context.Background(), res)
	if err != nil || v == nil {
		t.Fatalf("revaluer = %v, %v", v, err)
	}
	if m := v.(craft.Modeler).Model(); m.Listings >= price.WidenBelow || !(m.Now > 0) {
		t.Fatalf("model %+v: the case needs a thin pool with a value", m)
	}
	if !v.(craft.WidenChecker).CanWiden() {
		t.Error("CanWiden() on a thin pool with ladder searches left = false, want true")
	}
}

// noNetwork is an HTTP client that fails the test on any request.
func noNetwork(t *testing.T) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Errorf("network request: %s %s", r.Method, r.URL)
		return nil, errors.New("no network in tests")
	})}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The overlay closed while the advisor works. Nothing is shown and the next S runs again.
func TestCraftsCancelledRetry(t *testing.T) {
	c, res := skullWhorl(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	reported := 0
	a := c.run(ctx, res, func(ui.CraftStatus) { reported++ })
	if !reflect.DeepEqual(a, ui.CraftAdvice{Retry: true}) || reported != 0 {
		t.Errorf("cancelled run = %+v with %d reports, want {Retry: true} and none", a, reported)
	}

	// Cancelled while it works (at its first report).
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	a = c.run(ctx, res, func(ui.CraftStatus) { cancel() })
	if !reflect.DeepEqual(a, ui.CraftAdvice{Retry: true}) {
		t.Errorf("run cancelled while working = %+v, want {Retry: true}", a)
	}
}

// "Press S to try again" must be true: an engine that ran out of time asks the overlay to run again.
func TestCraftsEngineTimeoutRetry(t *testing.T) {
	_, res := skullWhorl(t)
	slow, err := htc.New()
	if err != nil {
		t.Fatal(err)
	}
	slow.SetBudget(time.Microsecond)
	c := newCrafter(price.Options{}, func() price.Deps { return price.Deps{} }, func() (*htc.Engine, error) { return slow, nil })
	c.newValuer = func(context.Context, *price.Result) (craft.Valuer, error) { return fakeValuer{v0: 1.2}, nil }
	a := c.run(context.Background(), res, func(ui.CraftStatus) {})
	want := "No ordinary roll estimate · working out the odds took too long. Close this panel and press S to try again."
	if len(a.Lines) == 0 || a.Lines[0].Text != want || !a.Retry {
		t.Errorf("advice = %+v, want %q with Retry", a, want)
	}
}

// No price: the check has no comparable listing, so the default valuer is nil (V14), not an error.
func TestCraftsNoPriceValuer(t *testing.T) {
	c := newCrafter(price.Options{League: "Standard"}, func() price.Deps { return price.Deps{} }, htc.New)
	v, err := c.newValuer(context.Background(), &price.Result{Item: parseFile(t, skullWhorlFile)})
	if err != nil || v != nil {
		t.Errorf("newValuer without listings = %v, %v; want nil, nil", v, err)
	}
}

func TestPrintCrafts(t *testing.T) {
	c, res := skullWhorl(t)
	var b bytes.Buffer
	printCrafts(&b, context.Background(), c, res)
	out := b.String()
	if testing.Verbose() {
		t.Log("\n" + out)
	}
	at := 0
	for _, s := range []string{"=== crafts ===\n", "Best next step: Chaos Orb.", "--- variants ---\n",
		"Orb of Annulment with Omen of Light: net −0.3 div", "--- outcomes: ",
		"--- searches ---\n", "--- withheld ---\n", "--- reading ---\n", "--- engine ---\n"} {
		i := strings.Index(out[at:], s)
		if i < 0 {
			t.Fatalf("%q missing after offset %d:\n%s", s, at, out)
		}
		at += i + len(s)
	}
	want := "POE2 How To Craft 9ff1ada19e035e4a93675ce6bd92e908933b7481 (2026-12-16), patch 1.0.0\n"
	if out[at:] != want {
		t.Errorf("engine line = %q, want %q", out[at:], want)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b.Reset()
	printCrafts(&b, ctx, c, res)
	if got := b.String(); got != "\n=== crafts ===\ncrafts: context canceled\n" {
		t.Errorf("cancelled printCrafts = %q", got)
	}
}

// ---- the end to end on the recorded ring pool (spec Revision 5) -----------------------------

// ringCosts are assumed currency prices in divine (poe.ninja is off in tests).
var ringCosts = map[string]float64{"Exalted Orb": 0.002, "Greater Exalted Orb": 0.02, "Perfect Exalted Orb": 0.3,
	"Chaos Orb": 0.01, "Greater Chaos Orb": 0.05, "Perfect Chaos Orb": 0.5, "Orb of Annulment": 0.02,
	"Omen of Light": 0.28, "Omen of Whittling": 0.1, "Omen of Dextral Erasure": 0.2, "Omen of Sinistral Erasure": 0.2,
	"Omen of Dextral Exaltation": 0.05, "Omen of Sinistral Exaltation": 0.05}

// fixedCosts is the real valuer with assumed currency prices and a count of searches; with confidence
// set, every value carries it (the live check's medium on the recorded pool).
type fixedCosts struct {
	craft.Valuer
	searched   *int
	confidence craft.Confidence
}

func (f fixedCosts) Value(it *parser.Item) craft.Valuation {
	v := f.Valuer.Value(it)
	if f.confidence != craft.NoConfidence && v.Confidence != craft.NoConfidence {
		v.Confidence = f.confidence
	}
	return v
}

func (f fixedCosts) Cost(_ context.Context, name string) (float64, bool) {
	v, ok := ringCosts[name]
	if name == "Divine Orb" {
		return 1, true
	}
	return v, ok
}

func (f fixedCosts) Search(context.Context, *parser.Item, func(time.Duration)) (int, error) {
	*f.searched++
	return 0, errors.New("no search in this test")
}

// Widen is the real valuer's: a pool that is not thin sends nothing (the test's HTTP client fails the
// test on any request).
func (f fixedCosts) Widen(ctx context.Context, wait func(time.Duration)) (int, []string, error) {
	return f.Valuer.Widen(ctx, wait)
}

func (f fixedCosts) Model() craft.ValueModel { return f.Valuer.(craft.Modeler).Model() }

var (
	snapshotOnce sync.Once
	snapshot     *stats.Index
	snapshotErr  error
)

// recordedRing is the check of the user's ring as the first live run made it: the item as copied, the
// listings recorded from the trade site (internal/price/testdata/pools/skull_whorl.json) with roles from
// the default rules, the stat data snapshot, the real engine and the real price.Revaluer behind the
// adapter, no network. confidence, when set, replaces the values' confidence (see fixedCosts).
func recordedRing(t *testing.T, confidence craft.Confidence) (*crafter, *price.Result, *int) {
	t.Helper()
	snapshot := loadSnapshot(t)
	raw, err := os.ReadFile("internal/price/testdata/pools/skull_whorl.json")
	if err != nil {
		t.Fatal(err)
	}
	var pool struct {
		Class    string
		Mine     price.ItemSummary
		Listings []struct {
			ID       string
			Amount   float64
			Currency string
			Divine   float64
			AgeHours float64
			Item     price.ItemSummary
		}
	}
	if err := json.Unmarshal(raw, &pool); err != nil {
		t.Fatal(err)
	}
	rules := modvalue.Default()
	roles := func(s *price.ItemSummary) {
		for i := range s.Mods {
			s.Mods[i].Role = rules.Role(pool.Class, s.Mods[i].Text)
		}
	}
	mine := pool.Mine
	roles(&mine)
	mine.OpenSlotValue = rules.OpenSlotValue
	now := time.Now()
	var compared []price.Listing
	for _, l := range pool.Listings {
		item := l.Item
		roles(&item)
		item.OpenSlotValue = 0
		c := price.Compare(&mine, &item)
		compared = append(compared, price.Listing{ID: l.ID, Amount: l.Amount, Currency: l.Currency, Divine: l.Divine,
			Indexed: now.Add(-time.Duration(l.AgeHours * float64(time.Hour))), Item: &item, Cmp: &c})
	}
	res := &price.Result{Item: parseFile(t, skullWhorlFile), League: "Standard", Mine: &mine, Compared: compared,
		Headline: price.Amount{Value: 6, Unit: price.UnitDivine}, Rates: rates}
	dir := t.TempDir()
	c := newCrafter(price.Options{League: "Standard", DisableNinja: true}, func() price.Deps {
		return price.Deps{Stats: snapshot, Mods: rules, CacheDir: dir, HTTP: noNetwork(t)}
	}, func() (*htc.Engine, error) { return testEngine(t), nil })
	searched := 0
	c.newValuer = func(ctx context.Context, res *price.Result) (craft.Valuer, error) {
		v, err := c.revaluer(ctx, res)
		if v == nil || err != nil {
			return v, err
		}
		return fixedCosts{Valuer: v, searched: &searched, confidence: confidence}, nil
	}
	return c, res, &searched
}

// TestCraftsRecordedRing is the live case of spec Revisions 5 and 6 on its recorded pool: no search,
// the verdict is "leave it" (V7 or V8), the Orb of Annulment is under "Loses on average"
// with its net, and no outcome that only removes a modifier that counts raises the value. The recorded
// check is low confidence (V0 7.82 div, the pool golden): the panel says so in one note and nowhere
// else. At the live check's medium confidence the panel is the same without that note (Revision 6:
// the confidence decides no group and no verdict).
func TestCraftsRecordedRing(t *testing.T) {
	var panels []string
	for _, tc := range []struct {
		name       string
		confidence craft.Confidence
		now        craft.Confidence
	}{
		{"as recorded", craft.NoConfidence, craft.Low},
		{"at the live check's medium", craft.Medium, craft.Medium},
	} {
		t.Run(tc.name, func(t *testing.T) { panels = append(panels, recordedRingCase(t, tc.confidence, tc.now)) })
	}
	if len(panels) == 2 && strings.Replace(panels[0], lowPriceNote+"\n", "", 1) != panels[1] {
		t.Errorf("the confidence changed more than the note:\n%s\n---\n%s", panels[0], panels[1])
	}
}

// lowPriceNote is the note of a low-confidence item price (spec Revision 6 rule 5).
const lowPriceNote = "This item's price is a low-confidence estimate; profits and losses scale with it."

// recordedRingCase checks the ring at one confidence and returns its panel text.
func recordedRingCase(t *testing.T, confidence, now craft.Confidence) string {
	c, res, searched := recordedRing(t, confidence)
	a, err := c.advise(context.Background(), res, nil)
	if err != nil || a == nil {
		t.Fatalf("advise: %v", err)
	}
	if a.Now.Confidence != now || a.Model == nil || math.Abs(a.Now.Divine-a.Model.Now) > 1e-9 || math.Abs(a.Now.Divine-7.81948) > 1e-4 {
		t.Fatalf("V0 %+v, model %+v: want the pool golden 7.81948 div at %v", a.Now, a.Model, now)
	}
	var out bytes.Buffer
	printCrafts(&out, context.Background(), c, res)
	text := out.String()
	if testing.Verbose() {
		t.Log("\n" + text)
	}
	if *searched != 0 || len(a.Searches) != 0 || !strings.Contains(text, "--- searches ---\nnone\n") {
		t.Errorf("%d searches, lines %q", *searched, a.Searches)
	}
	// The Perfect Essence's price is unknown, but it is worth less than now before its cost: a
	// loss, so every row has a usable net and the verdict is V7.
	if a.Verdict.ID != craft.VNoGain {
		t.Errorf("verdict %+v, want V7", a.Verdict)
	}

	// The Orb of Annulment's row: under Loses, its net as the right text, ending worth less than now.
	lines := uiLines(craft.Render(a, moneyFor(res)))
	section := ""
	found, essence := false, false
	var panel bytes.Buffer
	if err := craft.WriteText(&panel, craft.Render(a, moneyFor(res))); err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		if l.Kind == ui.CraftHeading {
			section = l.Text
		}
		if l.Kind == ui.CraftStep && l.Text == "Orb of Annulment" {
			found = true
			if section != "Loses on average" || !strings.HasPrefix(l.Cost, "−") || !strings.HasSuffix(l.Cost, " div") {
				t.Errorf("%q (%s) is under %q, want its net under Loses on average", l.Text, l.Cost, section)
			}
			if !slices.Contains(l.Details, "Chance it ends worth less\tover 99%") && !slices.Contains(l.Details, "Chance it ends worth less\t100%") {
				t.Errorf("%q details %q: want it to end worth less than now", l.Text, l.Details)
			}
		}
		if l.Kind == ui.CraftStep && strings.HasPrefix(l.Text, "Perfect Essence") {
			essence = true
			if section != "Loses on average" || !strings.HasPrefix(l.Cost, "−") || !strings.HasSuffix(l.Cost, " div before cost") ||
				l.Gain != -1 || !slices.Contains(l.Details, "The cost is not known, so no profit can be given.") {
				t.Errorf("%q (%s, tone %d) under %q, details %q: want its loss before cost under Loses, its cost lines kept",
					l.Text, l.Cost, l.Gain, section, l.Details)
			}
		}
	}
	if !essence {
		t.Error("no Perfect Essence row")
	}
	if note := strings.Count(panel.String(), lowPriceNote); note != map[bool]int{true: 1, false: 0}[now == craft.Low] {
		t.Errorf("the low-confidence note %d times at %v", note, now)
	}
	if strings.Contains(text, "Rough estimate: the price of the item") {
		t.Error("a rough-estimate line about the item's price")
	}
	if !found {
		t.Error("no Orb of Annulment row")
	}
	// No outcome that only removes a modifier that counts (not trash) raises the value: over every
	// variant, and as --debug lists the shown rows.
	rules := modvalue.Default()
	for _, s := range a.Steps {
		for _, v := range append([]*craft.Step{s}, s.Variants...) {
			for _, o := range v.Outcomes {
				if o.Added == "" && o.Removed != "" && o.Why == craft.Valued && rules.Role(res.Item.Class, o.Removed) != modvalue.Trash &&
					o.Value.Divine > a.Now.Divine {
					t.Errorf("%s: without %q is worth %v > now %v", craft.Title(v, ""), o.Removed, o.Value.Divine, a.Now.Divine)
				}
			}
		}
	}
	inRaises := false
	for _, l := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(l, "--- "):
			inRaises = false
		case l == "raises the value":
			inRaises = true
		case l == "same value" || l == "lowers the value" || l == "not valued":
			inRaises = false
		case inRaises && strings.Contains(l, "  without "):
			t.Errorf("--debug lists a removal under raises the value: %q", l)
		}
	}
	return panel.String()
}

// loadSnapshot is the stat data snapshot, loaded once.
func loadSnapshot(t *testing.T) *stats.Index {
	t.Helper()
	snapshotOnce.Do(func() { snapshot, snapshotErr = stats.LoadFile("internal/gamedata/testdata/stats.json") })
	if snapshotErr != nil {
		t.Fatal(snapshotErr)
	}
	return snapshot
}

// dreadPelt is the check of the user's body armour: the item as copied, a hand-made pool of 14
// listings of the same base around it (its own lines with a modifier more, a modifier less or a
// lower Life roll, priced by how much they hold: 0.6 to 3 ex), summarised as the price package
// summarises an item (itemsummary.go's mineSummaryWith, written out: stat ids from the snapshot,
// roles from the default rules, local defence lines in the properties), the real engine and
// Revaluer, the assumed currency prices, no network.
func dreadPelt(t *testing.T) (*crafter, *price.Result) {
	t.Helper()
	ix := loadSnapshot(t)
	it := parseFile(t, dreadPeltFile)
	rules := modvalue.Default()
	summary := func(mods []parser.Mod) price.ItemSummary {
		s := price.ItemSummary{Name: it.Name, BaseType: it.BaseType, Rarity: string(it.Rarity), ItemLevel: it.ItemLevel, SlotsKnown: true}
		for _, name := range []string{"Armour", "Energy Shield"} {
			s.Props = append(s.Props, price.ItemProp{Name: name, Value: math.Round(modvalue.QualityNorm(it.Properties[name], it.Quality))})
		}
		used := map[string]bool{}
		for _, m := range mods {
			side := map[parser.Affix]string{parser.AffixPrefix: "P", parser.AffixSuffix: "S"}[m.Affix]
			used[side+strconv.Itoa(m.Header)] = true
			mod := price.ItemMod{Text: m.Text, Domain: string(m.Type), Affix: side, Role: rules.Role(it.Class, m.Text),
				InProps: trade.IsLocalDefenceText(m.Text)}
			if m.Tier > 0 {
				mod.Tier = side + strconv.Itoa(m.Tier)
			}
			if len(m.Values) > 0 {
				mod.Value = m.Values[0]
			}
			if match, ok := ix.Match(parser.Mod{Text: m.Text, Type: m.Type, Values: m.Values}); ok && match.ID != "" {
				mod.StatID, mod.Value = match.ID, match.Value
			}
			s.Mods = append(s.Mods, mod)
		}
		for k := range used {
			switch k[0] {
			case 'P':
				s.OpenPrefixes++
			case 'S':
				s.OpenSuffixes++
			}
		}
		s.OpenPrefixes, s.OpenSuffixes = 3-s.OpenPrefixes, 3-s.OpenSuffixes
		return s
	}
	suffix := func(header int, text string, v float64) parser.Mod {
		return parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Header: header, Tier: 4, Text: text, Values: []float64{v}}
	}
	without := func(ending string) func([]parser.Mod) []parser.Mod {
		return func(ms []parser.Mod) []parser.Mod {
			return slices.DeleteFunc(ms, func(m parser.Mod) bool { return strings.HasSuffix(m.Text, ending) })
		}
	}
	with := func(extra ...parser.Mod) func([]parser.Mod) []parser.Mod {
		return func(ms []parser.Mod) []parser.Mod { return append(ms, extra...) }
	}
	life := func(v float64) func([]parser.Mod) []parser.Mod {
		return func(ms []parser.Mod) []parser.Mod {
			for i, m := range ms {
				if strings.HasSuffix(m.Text, "to maximum Life") {
					ms[i].Text, ms[i].Values = "+"+strconv.Itoa(int(v))+" to maximum Life", []float64{v}
				}
			}
			return ms
		}
	}
	fire, lightning, chaos := suffix(20, "+30% to Fire Resistance", 30), suffix(21, "+28% to Lightning Resistance", 28),
		suffix(22, "+15% to Chaos Resistance", 15)
	mine := summary(it.Mods)
	mine.OpenSlotValue = rules.OpenSlotValue
	now := time.Now()
	var compared []price.Listing
	for i, l := range []struct {
		ex   float64
		edit func([]parser.Mod) []parser.Mod
	}{
		{1, nil}, {1.1, nil}, {0.9, nil},
		{1.5, with(fire)}, {1.45, with(lightning)}, {2.3, with(fire, lightning)}, {1.35, with(chaos)}, {2, with(fire, chaos)},
		{3, with(fire, lightning, chaos)},
		{0.7, without("to Cold Resistance")}, {0.6, without("to maximum Life")}, {0.85, life(180)},
		{1.3, with(suffix(23, "+25% to Fire Resistance", 25))}, {0.75, without("to Cold Resistance")},
	} {
		mods := slices.Clone(it.Mods)
		if l.edit != nil {
			mods = l.edit(mods)
		}
		item := summary(mods)
		c := price.Compare(&mine, &item)
		compared = append(compared, price.Listing{ID: "pelt" + strconv.Itoa(i), Amount: l.ex, Currency: "exalted",
			Divine: l.ex / rates.ExaltedPerDivine, Indexed: now.Add(-time.Hour), Item: &item, Cmp: &c})
	}
	res := &price.Result{Item: it, League: "Standard", Mine: &mine, Compared: compared,
		Headline: price.Amount{Value: 1, Unit: price.UnitExalted}, Rates: rates}
	dir := t.TempDir()
	c := newCrafter(price.Options{League: "Standard", DisableNinja: true}, func() price.Deps {
		return price.Deps{Stats: ix, Mods: rules, CacheDir: dir, HTTP: noNetwork(t)}
	}, func() (*htc.Engine, error) { return testEngine(t), nil })
	searched := 0
	c.newValuer = func(ctx context.Context, res *price.Result) (craft.Valuer, error) {
		v, err := c.revaluer(ctx, res)
		if v == nil || err != nil {
			return v, err
		}
		return fixedCosts{Valuer: v, searched: &searched}, nil
	}
	return c, res
}

// Recompute armour and energy shield from the changed item's modifiers so both Chaos Orb and Orb
// of Annulment have a net value.
func TestCraftsDreadPelt(t *testing.T) {
	c, res := dreadPelt(t)
	a, err := c.advise(context.Background(), res, nil)
	if err != nil || a == nil {
		t.Fatalf("advise: %v", err)
	}
	if a.Model == nil || a.Model.Listings < price.WidenBelow || !a.Model.HasFit || a.Now.Divine <= 0 {
		t.Fatalf("model %+v, now %+v: the case needs a pool that is not thin and a value now", a.Model, a.Now)
	}
	var out bytes.Buffer
	printCrafts(&out, context.Background(), c, res)
	if testing.Verbose() {
		t.Log("\n" + out.String())
	}
	lines := uiLines(craft.Render(a, moneyFor(res)))
	for _, title := range []string{"Chaos Orb", "Orb of Annulment"} {
		i := slices.IndexFunc(lines, func(l ui.CraftLine) bool { return l.Kind == ui.CraftStep && l.Text == title })
		if i < 0 {
			t.Errorf("no %s row:\n%s", title, out.String())
			continue
		}
		l := lines[i]
		if !strings.HasPrefix(l.Cost, "−") && !strings.HasPrefix(l.Cost, "+") || !strings.HasSuffix(l.Cost, " ex") {
			t.Errorf("%s: %q, want a net in ex", title, l.Cost)
		}
		if slices.ContainsFunc(l.Details, func(d string) bool { return strings.Contains(d, "cannot be valued") }) {
			t.Errorf("%s: details %q still have outcomes that cannot be valued", title, l.Details)
		}
	}
}

// boundPanel is the recorded ring's advice and panel with the check's headline as basis says;
// with better, a listing like the item with every roll 60% higher is listed at 1 divine, which
// sets V0.
func boundPanel(t *testing.T, basis price.Basis, better bool) (*craft.Advice, []craft.Line) {
	t.Helper()
	c, res, _ := recordedRing(t, craft.NoConfidence)
	if better {
		item := *res.Mine
		item.OpenSlotValue = 0
		item.Mods = slices.Clone(res.Mine.Mods)
		for i := range item.Mods {
			item.Mods[i].Value *= 1.6
		}
		cmp := price.Compare(res.Mine, &item)
		res.Compared = append(res.Compared, price.Listing{ID: "better", Amount: 1, Currency: "divine", Divine: 1,
			Indexed: time.Now().Add(-10 * time.Hour), Item: &item, Cmp: &cmp})
	}
	res.Basis = basis
	a, err := c.advise(context.Background(), res, nil)
	if err != nil || a == nil {
		t.Fatalf("advise: %v", err)
	}
	return a, craft.Render(a, moneyFor(res))
}

// rowsOf are a panel's rows as "heading | title | right".
func rowsOf(lines []craft.Line) []string {
	var out []string
	heading := ""
	for _, l := range lines {
		switch l.Kind {
		case craft.LineHeading:
			heading = l.Text
		case craft.LineStep:
			out = append(out, heading+" | "+l.Text+" | "+l.Right)
		}
	}
	return out
}

// The advisor reads the check's basis. Under "under X" (a ceiling) nothing is recommended, a
// loss stays a loss and the worth now reads "under"; under "over X" (a floor) one note says
// profits may be larger and the rows are as without a bound.
func TestCraftsPriceBound(t *testing.T) {
	t.Run("ceiling", func(t *testing.T) {
		// On the recorded ring every valued step loses, so no step is moved for the ceiling and
		// V7, the stronger true statement, stands; the worth now still reads "under".
		a, lines := boundPanel(t, price.BasisBelow, true)
		if a.Verdict.ID != craft.VNoGain || lines[0].Text != "Keep it as it is. No reliable profit from ordinary crafts." {
			t.Fatalf("verdict %+v %q; want V7", a.Verdict, lines[0].Text)
		}
		loss := false
		for _, l := range lines {
			if l.Text == "Profitable on average" || l.Text == "Also profitable on average" || strings.HasPrefix(l.Text, "Best next step") ||
				l.Right == "price is a ceiling" {
				t.Errorf("a ceiling's panel has %q %q", l.Text, l.Right)
			}
			for _, d := range l.Details {
				if strings.HasPrefix(d, "Worth now\t") && d != "Worth now\tunder 1 div" {
					t.Errorf("%s: %q, want the worth now under 1 div", l.Text, d)
				}
			}
		}
		for _, r := range rowsOf(lines) {
			loss = loss || strings.HasPrefix(r, "Loses on average | Orb of Annulment | −")
		}
		if !loss {
			t.Errorf("the Orb of Annulment's loss is not under Loses: %q", rowsOf(lines))
		}
	})
	t.Run("floor", func(t *testing.T) {
		_, none := boundPanel(t, price.BasisSimilar, false)
		a, lines := boundPanel(t, price.BasisAbove, false)
		if a.Verdict.ID != craft.VNoGain || len(lines) < 2 || lines[1].Kind != craft.LineDetail || lines[1].Text != "The price above is a floor: profits may be larger." {
			t.Fatalf("verdict %+v, lines %+v; want V7 and the floor's note under it", a.Verdict, lines[:min(2, len(lines))])
		}
		if a.Plan != nil || len(a.SpecialOffers) != 0 || a.Market != nil {
			t.Error("a price floor cannot support a plan or outcome comparison")
		}
		ordinary := slices.DeleteFunc(rowsOf(none), func(row string) bool {
			return strings.HasPrefix(row, "Two steps · ") || strings.HasPrefix(row, "Two-step comparison | ") || strings.HasPrefix(row, "Omen of Light followed by a bone | ") || strings.HasPrefix(row, "Boss omens | ")
		})
		if got := rowsOf(lines); !slices.Equal(got, ordinary) {
			t.Errorf("single-step rows with a floor %q, without a bound %q", got, ordinary)
		}
		_, row, _ := stepRow(lines, "Orb of Annulment")
		if !slices.ContainsFunc(row.Details, func(d string) bool { return strings.HasPrefix(d, "Worth now\tover ") }) {
			t.Errorf("Orb of Annulment details %q: want the worth now over", row.Details)
		}
	})
	t.Run("no bound", func(t *testing.T) {
		a, lines := boundPanel(t, price.BasisSimilar, false)
		if a.PriceBound != craft.BoundNone || len(lines) > 1 && lines[1].Kind == craft.LineDetail {
			t.Errorf("bound %d, second line %+v", a.PriceBound, lines[1])
		}
	})
}

// stepRow is the step row titled title and the heading over it.
func stepRow(lines []craft.Line, title string) (string, craft.Line, bool) {
	heading := ""
	for _, l := range lines {
		switch {
		case l.Kind == craft.LineHeading:
			heading = l.Text
		case l.Kind == craft.LineStep && l.Text == title:
			return heading, l, true
		}
	}
	return "", craft.Line{}, false
}

// Poe.ninja switched off in the config and no currency price known: one note under the verdict
// says why. The recorded ring's own run (costs from the test's table) has no note.
func TestCraftsCostSourceOff(t *testing.T) {
	const note = "Craft costs come from poe.ninja, which is switched off in config.json."
	c, res, _ := recordedRing(t, craft.NoConfidence)
	c.newValuer = c.revaluer // the Revaluer's own costs: poe.ninja, switched off here
	a, err := c.advise(context.Background(), res, nil)
	if err != nil || a == nil {
		t.Fatalf("advise: %v", err)
	}
	lines := craft.Render(a, moneyFor(res))
	if !c.opts.DisableNinja || len(lines) < 2 || lines[1].Text != note || lines[1].Kind != craft.LineDetail {
		t.Errorf("want %q under the verdict: %+v", note, lines[:min(3, len(lines))])
	}
	_, withCosts := boundPanel(t, price.BasisSimilar, false)
	if slices.ContainsFunc(withCosts, func(l craft.Line) bool { return l.Text == note }) {
		t.Error("the note shows although the costs are known")
	}
}

func TestCraftFinishingOnly(t *testing.T) {
	p := parseFile(t, "internal/trade/testdata/items/gem_herald_of_ice_corrupted.txt")
	c := newCrafter(price.Options{}, nil, func() (*htc.Engine, error) { t.Fatal("loaded engine"); return nil, nil })
	c.newValuer = func(context.Context, *price.Result) (craft.Valuer, error) { t.Fatal("loaded valuer"); return nil, nil }
	res := &price.Result{Item: p, Headline: price.Amount{Value: 2, Unit: price.UnitDivine}, Rates: rates}
	a, err := c.advise(context.Background(), res, nil)
	if err != nil || len(a.Finishes) != 1 || a.Finishes[0].Uses[0].Name != "Crystallised Corruption" {
		t.Fatalf("gem %v, %v", a, err)
	}
	a.Finishes[0].Cost = 1
	a.Finishes[0].Known = true
	out := renderAdvice(a, res)
	if len(out.Finishes) != 1 || out.Finishes[0].Cost != 1 || out.Finishes[0].Name != "Double corruption" || out.Finishes[0].Materials != "Crystallised Corruption" {
		t.Fatal(out.Finishes)
	}
	for u, want := range map[price.Unit]string{price.UnitExalted: " ex", price.UnitChaos: " chaos", price.UnitDivine: " div"} {
		lines := out.ByUnit[u]
		if u == price.UnitDivine {
			lines = out.Lines
		}
		if !slices.ContainsFunc(lines, func(l ui.CraftLine) bool {
			return l.Kind == ui.CraftStep && strings.HasSuffix(l.Cost, want) && strings.Contains(l.Hint, "at risk")
		}) {
			t.Errorf("%v amounts %v", u, lines)
		}
	}
}
