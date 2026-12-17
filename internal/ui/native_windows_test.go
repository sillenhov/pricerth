package ui

import (
	"context"
	"testing"
	"time"
	"unsafe"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

func TestNativeLayouts(t *testing.T) {
	if unsafe.Sizeof(windowClass{}) != 80 || unsafe.Sizeof(message{}) != 48 || unsafe.Sizeof(paintData{}) != 72 {
		t.Fatal("Win64 layout mismatch in WNDCLASSEXW, MSG or PAINTSTRUCT")
	}
}

func TestNativeDrainsSourcesBeforeFinal(t *testing.T) {
	for range 24 {
		u := make(chan price.Update, 1)
		u <- price.Update{Source: price.SourceResult{Source: price.SourceTrade, Note: "one"}}
		f := make(chan *price.Result, 1)
		f <- &price.Result{}
		w := &nativeWindow{vm: newViewModel(nil, ""), updates: u, final: f}
		w.tick()
		if !w.vm.Done || len(w.vm.sources) != 1 || w.vm.sources[0].Note != "one" {
			t.Fatal("queued update lost during finalization")
		}
	}
}

// Exercise character routing without opening windows or sending input.
func TestPlanShortcutIsNotTypedIntoTheSearch(t *testing.T) {
	guiLock.Lock()
	defer guiLock.Unlock()
	w := &nativeWindow{vm: newViewModel(nil, ""), ignorePlanChar: true}
	w.vm.Panel = panelTargets
	before := active
	active = w
	defer func() { active = before }()
	for _, r := range "Pphys" {
		nativeProc(0, wmChar, uintptr(r), 0)
	}
	if got := w.vm.target.query; got != "phys" {
		t.Fatalf("got query %q", got)
	}
}

func nativeTestWindow(t *testing.T) *nativeWindow {
	t.Helper()
	res := similarResult()
	res.Filters = []price.FilterRow{{ID: "life", Label: "+70 to maximum Life"}, {ID: "local", Label: "25% increased Evasion", LockOnly: true}}
	vm := newViewModel(rareRing(), "")
	vm.crafts, vm.reprice = true, true
	vm.applyFinal(res)
	return &nativeWindow{vm: vm, ctx: t.Context(), events: make(chan func(), 4)}
}

func nativeEvent(t *testing.T, w *nativeWindow) func() {
	t.Helper()
	select {
	case f := <-w.events:
		return f
	case <-time.After(4 * time.Second):
		t.Fatal("expected a completion on the overlay thread")
		return nil
	}
}

func TestNativePinAndSearch(t *testing.T) {
	w := nativeTestWindow(t)
	w.opts.AutoClose = time.Second
	w.until = time.Now().Add(-1 * time.Second)
	w.vm.Panel = panelTargets
	w.vm.target.query = "fier res"
	w.handleKey(vkF2)
	w.handleKey('F')
	if !w.vm.pinned || w.vm.Panel != panelTargets || w.vm.target.query != "fier res" {
		t.Fatal("F2 or F disrupted the planner search")
	}
	w.handleKey(27)
	w.handleKey(27)
	w.handleKey('F')
	if !w.vm.pinned || w.vm.Panel != panelFilters {
		t.Fatal("pin lost across panels or shortcut did not open Filters")
	}
	w.handleKey('I')
	w.tick()
	if !w.vm.pinned || w.vm.Panel != panelDetails {
		t.Fatal("pin lost on details")
	}
	w.handleKey(vkF2)
	if w.vm.pinned || w.until.Before(time.Now()) {
		t.Fatal("unpin did not restart auto-close")
	}
}

func TestNativeRepriceRefreshesCrafts(t *testing.T) {
	w := nativeTestWindow(t)
	vm := w.vm
	original := vm.res
	next := similarResult()
	next.Headline = div(9)
	oldStopped := make(chan struct{})
	w.opts.Crafts = func(ctx context.Context, res *price.Result, _ func(CraftStatus)) CraftAdvice {
		if res == original {
			<-ctx.Done()
			close(oldStopped)
			return CraftAdvice{}
		}
		return CraftAdvice{Lines: []CraftLine{{Kind: CraftVerdict, Text: "New comparison"}}}
	}
	w.opts.Reprice = func(_ context.Context, choices []price.FilterChoice) *price.Result {
		if len(choices) != 2 || choices[0].Weight != 1.5 || !choices[1].Required || choices[1].Weight != 1 {
			t.Errorf("unexpected draft: %+v", choices)
		}
		return next
	}
	w.handleKey(vkF2)
	w.handleKey('F')
	vm.filters.adjust(0, 1)
	vm.filters.adjust(1, 1)
	vm.filters.toggle(1)
	w.applyFilters(false)
	if !vm.filters.pending || vm.filters.canApply() {
		t.Fatal("duplicate check allowed while pending")
	}
	w.handleKey('S')
	nativeEvent(t, w)()
	nativeEvent(t, w)()
	if vm.res != next || !vm.filters.active() || vm.craft.run != craftDone || vm.runs != 2 || !vm.pinned {
		t.Fatal("the current craft panel did not refresh after repricing")
	}
	select {
	case <-oldStopped:
	case <-time.After(4 * time.Second):
		t.Fatal("advisor for previous result kept running")
	}
	w.handleKey('F')
	w.applyFilters(true)
	if vm.res != original || vm.filters.active() || vm.filters.dirty() || vm.craft.run != craftIdle || !vm.pinned {
		t.Fatal("reset failed to restore the original estimate")
	}
}

func TestNativeResetIgnoresQueuedReprice(t *testing.T) {
	w := nativeTestWindow(t)
	before := w.vm.res
	w.opts.Reprice = func(context.Context, []price.FilterChoice) *price.Result { return similarResult() }
	w.vm.filters.toggle(0)
	w.applyFilters(false)
	finish := nativeEvent(t, w)
	w.applyFilters(true)
	finish()
	if w.vm.res != before || w.vm.filters.pending || w.vm.filters.active() || w.vm.filters.problem != "" {
		t.Fatal("stale completion changed the restored price")
	}
}

func TestNativeStrategyFacts(t *testing.T) {
	vm := nativeTestWindow(t).vm
	for _, tc := range []struct {
		method       craft.Strategy
		cost, chance string
	}{
		{craft.Strategy{Evidence: "Estimated", Known: true, Cost: 1, OddsKnown: true, Chance: .25}, vm.targetCost(1), "Approx. 25.0%"},
		{craft.Strategy{Evidence: "Reported", Known: true, Cost: 2, Chance: .5}, vm.targetCost(2), ""},
		{craft.Strategy{Evidence: "Verified", OddsKnown: true, Chance: 1}, "Unknown", "100%"},
		{craft.Strategy{Evidence: "Unsupported", Cost: 3, Chance: 1}, "Unknown", ""},
	} {
		cost, chance := vm.strategyFacts(tc.method)
		if cost != tc.cost || chance != tc.chance {
			t.Errorf("%s got %q and %q, want %q and %q", tc.method.Evidence, cost, chance, tc.cost, tc.chance)
		}
	}
}
