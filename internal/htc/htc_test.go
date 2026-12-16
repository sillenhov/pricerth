package htc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// pinnedCommit is the upstream commit tools/htc/build.sh pins (9ff1ada, 2026-12-16).
const pinnedCommit = "9ff1ada19e035e4a93675ce6bd92e908933b7481"

var (
	sharedOnce sync.Once
	sharedEng  *Engine
	sharedErr  error
)

// engine returns one Engine for the whole test binary: loading parses 4 MB of data, and the Engine is
// safe for concurrent use, which the race test relies on anyway.
func engine(t testing.TB) *Engine {
	t.Helper()
	sharedOnce.Do(func() {
		sharedEng, sharedErr = New()
		if sharedErr == nil {
			// The race detector slows the interpreter twentyfold; the budget is a runaway guard.
			sharedEng.SetBudget(5 * time.Minute)
		}
	})
	if sharedErr != nil {
		t.Fatalf("New: %v", sharedErr)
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

// ---- 1. Load ----------------------------------------------------------------------------------

// New reads only embedded files; that the script has no way out is TestScriptHasNoHostAccess.
func TestNewLoadsEmbeddedEngineOffline(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := e.Patch(); got != "1.0.0" {
		t.Errorf("Patch() = %q, want 1.0.0", got)
	}
	up := e.Upstream()
	if up.Commit != pinnedCommit {
		t.Errorf("Upstream().Commit = %q, want %q", up.Commit, pinnedCommit)
	}
	if up.Repository != "https://github.com/Dboire9/POE2_HTC" {
		t.Errorf("Upstream().Repository = %q", up.Repository)
	}
	if up.CommitDate.IsZero() || up.CommitDate.Format("2006-01-02") != "2026-12-16" {
		t.Errorf("Upstream().CommitDate = %v, want 2026-12-16", up.CommitDate)
	}
	if up.Patch != "1.0.0" || up.License != "AGPL-3.0" || up.Esbuild == "" {
		t.Errorf("Upstream() = %+v", up)
	}
}

func TestEmbeddedFilesMatchUpstreamJSON(t *testing.T) {
	var manifest struct {
		Commit string            `json:"commit"`
		Files  map[string]string `json:"files"`
	}
	raw, err := embedded.ReadFile("UPSTREAM.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	want := []string{"engine.js", "LICENSE", "data/mods.json.gz", "data/base_items.json.gz", "data/essences.json.gz"}
	if len(manifest.Files) != len(want) {
		t.Errorf("UPSTREAM.json lists %d files, want %d: %v", len(manifest.Files), len(want), manifest.Files)
	}
	for _, name := range want {
		b, err := embedded.ReadFile(name)
		if err != nil {
			t.Errorf("%s is not embedded: %v", name, err)
			continue
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != manifest.Files[name] {
			t.Errorf("sha256(%s) = %s, UPSTREAM.json says %s", name, got, manifest.Files[name])
		}
	}
	// The glue is ours and not generated, but it is embedded too.
	if _, err := embedded.ReadFile("glue.js"); err != nil {
		t.Errorf("glue.js is not embedded: %v", err)
	}
}

// ---- 5. Safety --------------------------------------------------------------------------------

func TestScriptHasNoHostAccess(t *testing.T) {
	e := engine(t)
	for _, name := range []string{"require", "process", "fetch", "XMLHttpRequest", "Deno", "globalThis.os", "Bun", "setTimeout"} {
		got, err := e.evalForTest("typeof " + name)
		if err != nil {
			t.Fatalf("typeof %s: %v", name, err)
		}
		if got != "undefined" {
			t.Errorf("typeof %s = %q, want undefined", name, got)
		}
	}
}

// TestInterruptMidwayLeavesNothingBehind interrupts a real evaluation of every step partway through
// (at 40% of the time it takes) and checks the next evaluation is byte for byte the uninterrupted
// one: the budget stops the engine without leaving state behind.
func TestInterruptMidwayLeavesNothingBehind(t *testing.T) {
	e := engine(t)
	texts := map[string]string{"magic ring": magicRing(t, false)}
	if !testing.Short() {
		for _, name := range []string{"ring_dire_nail.txt", "ring_skull_whorl.txt", "amulet_sorrow_rosary.txt", "bow_plague_strike.txt"} {
			texts[name] = itemText(t, name)
		}
	}
	for name, text := range texts {
		it, err := e.ReadText(text)
		if err != nil || it.Craftable() != nil {
			t.Fatalf("%s: %v %v", name, err, it.Craftable())
		}
		start := time.Now()
		want, err := e.call("htcAll", string(it.state))
		took := time.Since(start)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.interruptedForTest(took*2/5, "htcAll", string(it.state)); !errors.Is(err, ErrTimeout) {
			t.Errorf("%s: interrupted at 40%% of %v: err = %v, want ErrTimeout", name, took, err)
		}
		got, err := e.call("htcAll", string(it.state))
		if err != nil {
			t.Fatalf("%s: after an interrupted call: %v", name, err)
		}
		if got != want {
			t.Errorf("%s: the evaluation after an interrupted one differs", name)
		}
	}
	// A script that never ends is stopped too.
	if _, err := e.callForTest(50*time.Millisecond, "(function () { for (;;) {} })"); !errors.Is(err, ErrTimeout) {
		t.Errorf("endless call: err = %v, want ErrTimeout", err)
	}
}

func TestSetBudget(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if e.budgets() != (budgets{batch: DefaultBudget, step: StepBudget, total: 2 * DefaultBudget}) {
		t.Errorf("default budgets %+v", e.budgets())
	}
	// 30 s and up overflowed int64 nanoseconds once (d * StepBudget before dividing).
	for _, d := range []time.Duration{6 * time.Second, 30 * time.Second, time.Minute, 5 * time.Minute} {
		e.SetBudget(d)
		if b := e.budgets(); b != (budgets{batch: d, step: d / 6, total: 2 * d}) || b.step <= 0 {
			t.Errorf("SetBudget(%v) = %+v; want call %v, step %v, total %v", d, b, d, d/6, 2*d)
		}
	}
	for _, d := range []time.Duration{0, -time.Second} {
		e.SetBudget(d)
		if e.budgets() != budgetsFor(DefaultBudget) {
			t.Errorf("SetBudget(%v) = %+v, want the defaults", d, e.budgets())
		}
	}
	if _, err := e.ReadText(itemText(t, "ring_skull_whorl.txt")); err != nil {
		t.Errorf("Read after SetBudget(0): %v", err)
	}
}

// TestPanicRebuildsTheInterpreter: a Go panic that unwinds through the interpreter is an error, and the
// next call runs on a fresh interpreter, not on one the panic may have left half-changed.
func TestPanicRebuildsTheInterpreter(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.runForTest("var leftOver = 1;"); err != nil {
		t.Fatal(err)
	}
	if err := e.setForTest("goPanic", func() { panic("a Go panic") }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.callForTest(time.Second, "(function () { goPanic(); })"); err == nil || !strings.Contains(err.Error(), "interpreter panic") {
		t.Fatalf("panicking call: err = %v", err)
	}
	it, err := e.ReadText(itemText(t, "ring_dire_nail.txt"))
	if err != nil || it.Craftable() != nil {
		t.Fatalf("Read after a panic: %v %v", err, it.Craftable())
	}
	if got, err := e.evalForTest("typeof leftOver"); err != nil || got != "undefined" {
		t.Errorf("after a panic the interpreter was not rebuilt: typeof leftOver = %q (%v)", got, err)
	}
	if _, err := e.Outcomes(it, Step{Currency: "exalt"}); err != nil {
		t.Errorf("Outcomes on the rebuilt interpreter: %v", err)
	}
}

// TestPatchDuringARebuild: Patch is read without the lock while a panic's rebuild runs; -race reports it
// if the rebuild writes what Patch reads.
func TestPatchDuringARebuild(t *testing.T) {
	e, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if err := e.setForTest("goPanic", func() { panic("a Go panic") }); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				if p := e.Patch(); p != "1.0.0" {
					t.Errorf("Patch() = %q during a rebuild", p)
					return
				}
			}
		}
	}()
	if _, err := e.callForTest(time.Second, "(function () { goPanic(); })"); err == nil {
		t.Fatal("the panicking call returned no error")
	}
	if _, err := e.ReadText(itemText(t, "ring_dire_nail.txt")); err != nil { // rebuilds
		t.Errorf("Read after a panic: %v", err)
	}
	close(stop)
	wg.Wait()
}

func TestConcurrentReadsAndOutcomes(t *testing.T) {
	e := engine(t)
	texts := []string{magicRing(t, false), magicRing(t, true), itemText(t, "ring_normal_sapphire.txt")}
	if !testing.Short() {
		for _, n := range []string{"ring_skull_whorl.txt", "ring_dire_nail.txt", "ring_golem_grip.txt", "amulet_sorrow_rosary.txt"} {
			texts = append(texts, itemText(t, n))
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			text := texts[g%len(texts)]
			it, err := e.ReadText(text)
			if err != nil {
				errs <- err
				return
			}
			if it.Craftable() != nil {
				return
			}
			steps, err := e.Steps(it)
			if err != nil {
				errs <- err
				return
			}
			for i, s := range steps {
				if i%7 != g%7 { // a different slice of the steps per goroutine
					continue
				}
				if _, err := e.Outcomes(it, s); err != nil {
					errs <- err
					return
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestReadRejectsNonItemsWithoutPanicking(t *testing.T) {
	e := engine(t)
	for _, text := range []string{"", "   \n\n", "hello world", "--------\n--------", "Rarity:", "{ Prefix Modifier }", strings.Repeat("x", 10000)} {
		it, err := e.ReadText(text)
		if !errors.Is(err, ErrNotItem) {
			t.Errorf("ReadText(%.20q) = %v, %v; want ErrNotItem", text, it, err)
		}
	}
}
