package craft

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

var (
	sharedOnce sync.Once
	sharedEng  *htc.Engine
	sharedErr  error
)

// engine returns one Engine for the whole test binary (loading parses 4 MB of data). The budget is a
// runaway guard: the race detector slows the interpreter so much that the defaults would turn steps
// into ErrTimeout.
func engine(t testing.TB) *htc.Engine {
	t.Helper()
	sharedOnce.Do(func() {
		sharedEng, sharedErr = htc.New()
		if sharedErr == nil {
			sharedEng.SetBudget(5 * time.Minute)
		}
	})
	if sharedErr != nil {
		t.Fatalf("htc.New: %v", sharedErr)
	}
	return sharedEng
}

func itemText(t testing.TB, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "items", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// parse parses item text that must be an item.
func parse(t testing.TB, text string) *parser.Item {
	t.Helper()
	p, err := parser.Parse(text)
	if err != nil {
		t.Fatalf("parser.Parse: %v", err)
	}
	return p
}

// item is the parsed fixture.
func item(t testing.TB, name string) *parser.Item {
	t.Helper()
	return parse(t, itemText(t, name))
}

// read reads a parsed item with the shared engine.
func read(t testing.TB, p *parser.Item) *htc.Item {
	t.Helper()
	it, err := engine(t).Read(p)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return it
}

// plainCopy turns an advanced copy into the plain Ctrl+C form (a copy of internal/htc/read_test.go's
// helper): the "{ … }" header lines go, and the implicit lines get " (implicit)".
func plainCopy(text string) string {
	var out []string
	implicit := false
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "{"):
			implicit = strings.Contains(l, "Implicit Modifier")
			continue
		case l == "--------":
			implicit = false
		case implicit && l != "":
			l += " (implicit)"
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// fake is a Valuer with fixed answers. value nil values every item at 1 divine with high confidence;
// a name absent from costs has an unknown price.
type fake struct {
	value       func(*parser.Item) Valuation
	costs       map[string]float64
	replaceable func(*parser.Item) []int
	search      func(ctx context.Context, it *parser.Item, wait func(time.Duration)) (int, error)
	widen       func(ctx context.Context, wait func(time.Duration)) (int, []string, error)

	mu       sync.Mutex
	seen     []*parser.Item
	searched int
	widened  int // Widen calls
	before   int // items valued before the first Widen call
}

func (f *fake) Widen(ctx context.Context, wait func(time.Duration)) (int, []string, error) {
	f.mu.Lock()
	if f.widened == 0 {
		f.before = len(f.seen)
	}
	f.widened++
	f.mu.Unlock()
	if f.widen == nil {
		return 0, nil, nil
	}
	return f.widen(ctx, wait)
}

// modelled is a fake with a value model (a Modeler, as pricerth's valuer is).
type modelled struct {
	*fake
	model func() ValueModel
}

func (m modelled) Model() ValueModel { return m.model() }

func (f *fake) Value(it *parser.Item) Valuation {
	f.mu.Lock()
	f.seen = append(f.seen, it)
	f.mu.Unlock()
	if f.value == nil {
		return Valuation{Divine: 1, Low: 1, High: 1, Confidence: High, Listings: 10}
	}
	return spread(f.value(it))
}

// spread gives a valuation that sets only Divine its range: Low = High = Divine (the guarded net
// reads Low), so fakes written before ratio values keep their meaning.
func spread(v Valuation) Valuation {
	if v.Low == 0 && v.High == 0 {
		v.Low, v.High = v.Divine, v.Divine
	}
	return v
}

func (f *fake) Search(ctx context.Context, it *parser.Item, wait func(time.Duration)) (int, error) {
	f.mu.Lock()
	f.searched++
	f.mu.Unlock()
	if f.search == nil {
		return 0, nil
	}
	return f.search(ctx, it, wait)
}

func (f *fake) Cost(_ context.Context, name string) (float64, bool) {
	v, ok := f.costs[name]
	return v, ok
}

func (f *fake) Replaceable(it *parser.Item) []int {
	if f.replaceable == nil {
		return nil
	}
	return f.replaceable(it)
}

func (f *fake) sawItem() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.seen)
}

// explicit reports whether m is one of the item's explicit modifiers (under a prefix or suffix header).
func explicit(m parser.Mod) bool {
	return m.Affix == parser.AffixPrefix || m.Affix == parser.AffixSuffix
}

// fire values an item at v0, plus bonus when it has an explicit Fire Resistance modifier.
func fire(v0, bonus float64) func(*parser.Item) Valuation {
	return func(it *parser.Item) Valuation {
		v := v0
		for _, m := range it.Mods {
			if explicit(m) && strings.HasSuffix(m.Text, "to Fire Resistance") {
				v += bonus
				break
			}
		}
		return Valuation{Divine: v, Confidence: High, Listings: 10}
	}
}

// stepOf finds the step of the kind, strength and omen among the rows and their variants.
func stepOf(a *Advice, kind Kind, strength, omen string) *Step {
	for _, s := range allSteps(a) {
		if s.Kind == kind && s.Engine.Strength == strength && s.Engine.Omen == omen {
			return s
		}
	}
	return nil
}

// allSteps is every row and every variant of the advice.
func allSteps(a *Advice) []*Step {
	var out []*Step
	for _, s := range a.Steps {
		out = append(out, s)
		out = append(out, s.Variants...)
	}
	return out
}

// wrapped is an Engine with some calls replaced.
type wrapped struct {
	Engine
	read     func(*parser.Item) (*htc.Item, error)
	steps    func(*htc.Item) ([]htc.Step, error)
	withheld func(*htc.Item) ([]*htc.StepError, error)
	outcomes func(*htc.Item, htc.Step) (*htc.Distribution, error)
}

func (w wrapped) Outcomes(it *htc.Item, s htc.Step) (*htc.Distribution, error) {
	if w.outcomes != nil {
		return w.outcomes(it, s)
	}
	return w.Engine.Outcomes(it, s)
}

func (w wrapped) Read(p *parser.Item) (*htc.Item, error) {
	if w.read != nil {
		return w.read(p)
	}
	return w.Engine.Read(p)
}

func (w wrapped) Steps(it *htc.Item) ([]htc.Step, error) {
	if w.steps != nil {
		return w.steps(it)
	}
	return w.Engine.Steps(it)
}

func (w wrapped) Withheld(it *htc.Item) ([]*htc.StepError, error) {
	if w.withheld != nil {
		return w.withheld(it)
	}
	return w.Engine.Withheld(it)
}

// advise runs Advise with a fresh context and fails on an error.
func advise(t testing.TB, in Inputs) *Advice {
	t.Helper()
	if in.Engine == nil && in.EngineErr == nil {
		in.Engine = engine(t)
	}
	a, err := Advise(context.Background(), in)
	if err != nil {
		t.Fatalf("Advise: %v", err)
	}
	if a == nil {
		t.Fatal("Advise returned nil advice")
	}
	return a
}

// mods returns the Text of every mod of p.
func modTexts(p *parser.Item) []string {
	var out []string
	for _, m := range p.Mods {
		out = append(out, m.Text)
	}
	return out
}

func hasMod(p *parser.Item, text string) bool {
	for _, m := range p.Mods {
		if m.Text == text {
			return true
		}
	}
	return false
}
