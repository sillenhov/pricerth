// Package htc runs the crafting engine of POE2 How To Craft (https://github.com/Dboire9/POE2_HTC,
// AGPL-3.0) inside pricerth and answers three questions about one item in Go:
//
//   - Read: what is this item, as the engine sees it — base, modifiers, tiers, limits — and what in
//     the copy could it not settle;
//   - Steps: which single uses of one currency (with at most one omen) do something to it;
//   - Outcomes: what one such use does, with the engine's own odds.
//
// The engine is upstream's TypeScript, bundled unmodified into engine.js by tools/htc/build.sh and run
// by the goja interpreter with no file, network or process access. glue.js is pricerth's JavaScript
// that calls it. The patch data (mods, bases, essences) is embedded, so New works offline.
//
// The item comes from pricerth's parser (Read), whose advanced-copy headers settle each modifier's
// side, tier and flags; upstream's own text reader is not used (it misses 1.0's two-word headers).
//
// The wrapper returns what the engine computes and refuses where an answer could be wrong: an item
// with a group it could not read, a group it could read several ways, an effect it cannot apply, or
// anything upstream itself refuses, yields an Item whose Craftable reports why, and Steps and Outcomes
// return that error instead of odds. Every outcome table is checked before it is handed out (see
// Outcomes); a step whose table fails is withheld (see Withheld). No game rule of pricerth's is applied
// here: the advisor's rules live with the advisor.
package htc

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"sync"
	"time"

	"github.com/dop251/goja"
)

//go:embed engine.js glue.js UPSTREAM.json LICENSE data/mods.json.gz data/base_items.json.gz data/essences.json.gz
var embedded embed.FS

// The time a call into the interpreter may run before it is interrupted (ErrTimeout).
//
// DefaultBudget bounds one call: a Read, an Outcomes, and Steps' evaluation of every step at once,
// the slowest call (on a desktop CPU about 0.5 s for a six-modifier ring, 0.83 s for the Sorrow Rosary
// amulet). When that evaluation runs out or fails, Steps evaluates the steps one call each, StepBudget
// each, until twice DefaultBudget has been spent on the item (see Steps). The budgets guard against a
// runaway script and keep the advice within the design's 3 s; they are not targets.
const (
	DefaultBudget = 3 * time.Second
	StepBudget    = 500 * time.Millisecond
)

// initBudget bounds New's indexing of the embedded data (about 50 ms), which no item drives.
const initBudget = 30 * time.Second

// ErrTimeout is returned (wrapped; test with errors.Is) when a call into the interpreter ran longer
// than its budget and was interrupted. The Engine stays usable.
var ErrTimeout = errors.New("htc: an engine call took too long")

// ErrNotItem is returned (wrapped) by Read and ReadText for what is not an item the engine reads:
// text pricerth's parser does not take for an item (empty, garbage), and anything that is not normal,
// magic, rare or unique (a stack of currency, a gem, a card).
var ErrNotItem = errors.New("htc: not an item")

// Upstream says which upstream build the embedded engine is, for a Details panel and --debug.
type Upstream struct {
	Repository string
	Commit     string // full commit hash
	CommitDate time.Time
	Patch      string // the game patch of the embedded data
	License    string
	Esbuild    string            // the esbuild version that made engine.js
	Files      map[string]string // sha256 of each generated file, by its path under internal/htc
}

// Engine is the upstream engine plus its data, loaded once. Safe for concurrent use: calls are
// serialised onto one interpreter.
type Engine struct {
	mu     sync.Mutex
	vm     *goja.Runtime
	fns    map[string]goja.Callable
	b      budgets
	broken bool // a Go panic unwound through the interpreter: rebuild it before the next call
	up     Upstream
	patch  string
}

// budgets are the Engine's time limits: one call, one step of the step-by-step fallback, and the
// whole of Steps on one item.
type budgets struct{ batch, step, total time.Duration }

func budgetsFor(d time.Duration) budgets {
	// DefaultBudget / StepBudget is 6; dividing by it first keeps d from overflowing int64 nanoseconds.
	return budgets{batch: d, step: d / (DefaultBudget / StepBudget), total: 2 * d}
}

// glueFunctions are the functions of glue.js the Engine calls.
var glueFunctions = []string{"htcInit", "htcRead", "htcAll", "htcOutcomes", "htcCatalogue"}

// New loads the embedded engine and data. It touches no file and no network.
func New() (*Engine, error) {
	up, err := readUpstream()
	if err != nil {
		return nil, err
	}
	e := &Engine{b: budgetsFor(DefaultBudget), up: up}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.load(); err != nil {
		return nil, err
	}
	// Written here only: load, which also runs on a rebuild, compares and never assigns, so Patch needs
	// no lock.
	e.patch = e.up.Patch
	return e, nil
}

// load builds a fresh interpreter with the engine, the glue and the data. e.mu must be held.
func (e *Engine) load() error {
	e.broken = true // until the new interpreter is complete
	vm := goja.New()
	for _, name := range []string{"engine.js", "glue.js"} {
		src, err := embedded.ReadFile(name)
		if err != nil {
			return err
		}
		prg, err := goja.Compile(name, string(src), true)
		if err != nil {
			return fmt.Errorf("htc: compile %s: %w", name, err)
		}
		if _, err := vm.RunProgram(prg); err != nil {
			return fmt.Errorf("htc: run %s: %w", name, err)
		}
	}
	fns := map[string]goja.Callable{}
	for _, name := range glueFunctions {
		fn, ok := goja.AssertFunction(vm.Get(name))
		if !ok {
			return fmt.Errorf("htc: glue.js defines no function %s", name)
		}
		fns[name] = fn
	}
	var data [3]string
	for i, name := range []string{"data/mods.json.gz", "data/base_items.json.gz", "data/essences.json.gz"} {
		var err error
		if data[i], err = gunzip(name); err != nil {
			return err
		}
	}
	e.vm, e.fns = vm, fns
	out, err := e.callLocked(initBudget, "htcInit", fns["htcInit"], data[0], data[1], data[2])
	if err != nil {
		return err
	}
	var info struct {
		Patch string `json:"patch"`
	}
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return fmt.Errorf("htc: htcInit: %w", err)
	}
	if info.Patch != e.up.Patch {
		return fmt.Errorf("htc: embedded data is patch %q, UPSTREAM.json says %q", info.Patch, e.up.Patch)
	}
	e.broken = false
	return nil
}

// Patch is the game patch of the embedded data ("1.0.0").
func (e *Engine) Patch() string { return e.patch }

// Upstream describes the embedded upstream build.
func (e *Engine) Upstream() Upstream {
	up := e.up
	up.Files = maps.Clone(e.up.Files)
	return up
}

// SetBudget sets how long one call into the interpreter may run, in place of DefaultBudget; the step
// budget and the total for Steps scale with it (d/6 and 2d, as StepBudget and twice DefaultBudget do).
// d <= 0 restores the defaults.
//
// The budgets bound the time a call holds the interpreter, not wall time. Calls are serialised onto
// one interpreter, so a call (or Steps on one item) used concurrently with others also waits while
// theirs run: its wall time can exceed its budget by the time other calls hold the interpreter.
// Nothing here bounds that wait; a caller that needs a wall-clock bound must set its own.
func (e *Engine) SetBudget(d time.Duration) {
	if d <= 0 {
		d = DefaultBudget
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.b = budgetsFor(d)
}

func (e *Engine) budgets() budgets {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.b
}

func readUpstream() (Upstream, error) {
	raw, err := embedded.ReadFile("UPSTREAM.json")
	if err != nil {
		return Upstream{}, err
	}
	var m struct {
		Repository string            `json:"repository"`
		Commit     string            `json:"commit"`
		CommitDate string            `json:"commitDate"`
		Patch      string            `json:"patch"`
		License    string            `json:"license"`
		Esbuild    string            `json:"esbuild"`
		Files      map[string]string `json:"files"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return Upstream{}, fmt.Errorf("htc: UPSTREAM.json: %w", err)
	}
	date, err := time.Parse(time.RFC3339, m.CommitDate)
	if err != nil {
		return Upstream{}, fmt.Errorf("htc: UPSTREAM.json commitDate: %w", err)
	}
	return Upstream{
		Repository: m.Repository, Commit: m.Commit, CommitDate: date, Patch: m.Patch,
		License: m.License, Esbuild: m.Esbuild, Files: m.Files,
	}, nil
}

func gunzip(name string) (string, error) {
	raw, err := embedded.ReadFile(name)
	if err != nil {
		return "", err
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("htc: %s: %w", name, err)
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		return "", fmt.Errorf("htc: %s: %w", name, err)
	}
	return string(b), nil
}

// call runs one glue function with string arguments under the Engine's budget for one call.
func (e *Engine) call(name string, args ...string) (string, error) {
	return e.callWith(e.budgets().batch, name, args...)
}

// callWith runs one glue function with string arguments under budget, first rebuilding an
// interpreter a Go panic went through.
func (e *Engine) callWith(budget time.Duration, name string, args ...string) (string, error) {
	out, _, err := e.callTimed(budget, name, args...)
	return out, err
}

// callTimed is callWith that also says how long the call held the interpreter, from the moment it got
// the lock: what the call costs its item, without the time spent waiting for another item's call.
func (e *Engine) callTimed(budget time.Duration, name string, args ...string) (out string, held time.Duration, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	began := time.Now()
	if e.broken {
		if err := e.load(); err != nil {
			return "", time.Since(began), fmt.Errorf("htc: rebuilding the interpreter: %w", err)
		}
	}
	out, err = e.callLocked(budget, name, e.fns[name], args...)
	return out, time.Since(began), err
}

// budgetHit is the value an interrupt carries, so an interrupt can be told from a script error.
type budgetHit struct{}

// callLocked calls fn on the interpreter, interrupting it after budget. e.mu must be held.
//
// The interrupt is requested from a timer goroutine. If the timer fired at all — even after the call
// had already returned — the request is waited for and cleared, so it can never land on the next call.
// A Go panic that unwinds through the interpreter is returned as an error, and the interpreter, whose
// state it may have left half-changed, is rebuilt before the next call.
func (e *Engine) callLocked(budget time.Duration, name string, fn goja.Callable, args ...string) (out string, err error) {
	if fn == nil {
		return "", fmt.Errorf("htc: no function %s", name)
	}
	if budget <= 0 {
		return "", fmt.Errorf("%w: %s had no time left", ErrTimeout, name)
	}
	vals := make([]goja.Value, len(args))
	for i, a := range args {
		vals[i] = e.vm.ToValue(a)
	}
	fired := make(chan struct{})
	started := time.Now()
	timer := time.AfterFunc(budget, func() {
		e.vm.Interrupt(budgetHit{})
		close(fired)
	})
	defer func() {
		if !timer.Stop() {
			<-fired
			e.vm.ClearInterrupt()
		}
		if r := recover(); r != nil {
			e.broken = true
			out, err = "", fmt.Errorf("htc: %s: interpreter panic: %v", name, r)
		}
	}()
	v, err := fn(goja.Undefined(), vals...)
	if err != nil {
		var ie *goja.InterruptedError
		if errors.As(err, &ie) {
			if _, ok := ie.Value().(budgetHit); ok {
				return "", fmt.Errorf("%w: %s stopped after %v", ErrTimeout, name, budget)
			}
		}
		return "", fmt.Errorf("htc: %s: %w", name, err)
	}
	// A short call can finish after its deadline before the timer
	// goroutine gets scheduled. Enforce the budget on this path as well.
	if time.Since(started) >= budget {
		return "", fmt.Errorf("%w: %s exceeded %v", ErrTimeout, name, budget)
	}
	s, ok := v.Export().(string)
	if !ok {
		return "", fmt.Errorf("htc: %s returned %T, not a string", name, v.Export())
	}
	return s, nil
}
