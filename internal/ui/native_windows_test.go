package ui

import (
	"context"
	"strings"
	"testing"
	"time"
	"unsafe"

	"pricerth/internal/craft"
	"pricerth/internal/price"
	"pricerth/internal/project"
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
	active = &WindowSet{windows: []*nativeWindow{w}}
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

func TestNativeFormFocus(t *testing.T) {
	w := nativeTestWindow(t)
	w.vm.Panel = panelTargets
	w.vm.target.query = "fier res"
	draft := "12"
	w.focusInput(field("Budget", &draft, ""))
	for _, r := range "1.25" {
		w.inputChar(uintptr(r))
		if draft != w.input.raw {
			t.Fatalf("edit callback lagged at %q", draft)
		}
	}
	w.handleKey(vkF2)
	w.handleKey(37) // Left
	w.handleKey(8)
	if draft != "1.5" || !w.vm.pinned || w.vm.target.query != "fier res" {
		t.Fatal("editing affected the search or pin shortcut", draft)
	}
	w.handleKey(27)
	if draft != "12" || w.input.edit != nil || w.vm.Panel != panelTargets {
		t.Fatal("Escape should undo one entry and leave Plan open")
	}
	w.focusInput(field("Action", &draft, ""))
	w.inputChar('é')
	w.inputChar(0xd83d)
	w.inputChar(0xdca0)
	if draft != "é💠" {
		t.Fatalf("invalid UTF-16 input %q", draft)
	}
	w.handleKey(8)
	w.handleKey(13)
	if draft != "é" || w.input.edit != nil {
		t.Fatalf("Enter should retain edits, got %q", draft)
	}
	w.handleKey(8)
	if w.vm.target.query != "fier re" || draft != "é" {
		t.Fatal("focus didn't return to search")
	}
}

func TestNativeFormPaste(t *testing.T) {
	w := nativeTestWindow(t)
	var item string
	w.focusInput(field("Item", &item, ""))
	raw := "Item Class: Body Armours\r\nRarity: Rare\r\nBramble Cloak"
	w.input.replace(0, 0, raw)
	if item != raw || inputPreview(item, len(item)) != "3 lines · Item Class: Body Armours" {
		t.Fatal("pasted data was altered or its preview leaked extra lines")
	}
	w.input.replace(0, 0, strings.Repeat("x", 1<<20))
	if w.input.problem == "" || item != raw {
		t.Fatal("oversized paste damaged the previous value")
	}
	w.inputChar(1) // Ctrl+A
	w.handleKey(8)
	if item != "" || w.input.problem != "" {
		t.Fatal("could not replace a pasted item")
	}
	(&canvas{w: w}).form(nil)
	if w.input.edit != nil {
		t.Fatal("removed field kept focus")
	}
}

func TestNativeSessionPauseCancelsPreviousPlan(t *testing.T) {
	w := nativeTestWindow(t)
	w.vm.target = *targetFixture()
	s := &w.vm.target
	s.setIntent("hp", "Add")
	if s.selectedCount() != 1 {
		t.Fatal("missing goal")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w.cancelGoals = cancel
	oldID, _ := s.begin()
	oldResult := craft.TargetResult{Routes: []craft.TargetRoute{{Steps: []string{"Old route"}}}}
	s.result = oldResult
	w.vm.sessions.current = &project.CraftSession{}
	w.vm.sessions.review = true
	w.solveGoals()
	if ctx.Err() == nil || s.solving || len(s.result.Routes) != 0 || s.finish(oldID, oldResult, nil) {
		t.Fatal("review must stop planning and discard any pending recommendation")
	}
}

func TestNativeWorkspaceNavigation(t *testing.T) {
	w := nativeTestWindow(t)
	w.opts.AutoClose = time.Second
	w.opts.CloseOnMouseMove = true
	w.bindModel()
	vm := w.vm
	vm.setupWorkspace(w.opts)
	vm.targets = true
	vm.Panel = panelDetails
	w.handleKey(vkF3)
	if !vm.desk.open || !w.inPlanner() || !vm.pinned || vm.Panel != panelDetails {
		t.Fatal("workspace should overlay the current panel and focus Plan")
	}
	vm.target.query = "es"
	w.handleKey(8)
	if vm.target.query != "e" {
		t.Fatal("workspace Plan did not receive search input")
	}
	vm.changePage("Compare")
	w.handleKey(8)
	if vm.target.query != "e" || w.inPlanner() {
		t.Fatal("search leaked outside Plan")
	}
	w.scroll[1].pos = 230
	w.focusInput(field("First item cost", &vm.desk.base, ""))
	w.inputChar('4')
	w.handleKey(27)
	if vm.desk.base != "" || !vm.desk.open {
		t.Fatal("field undo should keep the workspace open")
	}
	w.handleKey(vkF2)
	w.until = time.Now().Add(-time.Second)
	w.tick()
	w.handleKey(27)
	if vm.desk.open || vm.pinned || vm.Panel != panelDetails || w.scroll[1].pos != 0 || w.until.Before(time.Now()) {
		t.Fatal("Esc should restore previous compact view and restart dismissal")
	}
	w.handleKey(vkF2)
	w.handleKey(vkF3)
	w.handleKey(vkF3)
	if !vm.pinned || vm.desk.open {
		t.Fatal("F3 lost the original pin")
	}
}

func TestNativeWorkspacePreviewAndSize(t *testing.T) {
	w := nativeTestWindow(t)
	w.bindModel()
	vm := w.vm
	vm.setupWorkspace(w.opts)
	w.opts.Workspace = "Display"
	results := make(chan *price.Result, 1)
	results <- similarResult()
	w.final = results
	w.tick()
	if !vm.desk.open || vm.desk.page != "Display" {
		t.Fatal("initial page did not open after final result")
	}
	w.anchor.area = rect{-1200, 0, 1000, 700}
	if width, height := w.paintSize(); width != 1000-2*screenMargin || height != 700-2*screenMargin {
		t.Fatalf("workspace exceeded monitor: %dx%d", width, height)
	}
	w.anchor.area = rect{0, 0, 1920, 1080}
	if width, height := w.paintSize(); width != vm.desk.prefs.Width || height != vm.desk.prefs.Height {
		t.Fatal("custom size not used")
	}
	w.handleKey(27)
	if width, _ := w.paintSize(); width != 564 {
		t.Fatal("compact view kept workspace size")
	}
}

func TestNativeWorkspaceFormColumns(t *testing.T) {
	w := nativeTestWindow(t)
	var draft string
	w.focusInput(field("Right-side edit", &draft, ""))
	w.input.column = 1
	(&canvas{w: w, column: 0}).form(nil)
	if w.input.edit == nil {
		t.Fatal("painting left pane stole right field focus")
	}
	(&canvas{w: w, column: 1}).form(nil)
	if w.input.edit != nil {
		t.Fatal("inactive field kept receiving keystrokes")
	}
}

func TestNativeWorkspaceJobDelivery(t *testing.T) {
	w := nativeTestWindow(t)
	w.bindModel()
	vm := w.vm
	vm.setupWorkspace(w.opts)
	w.handleKey(vkF3)
	applied := 0
	work := func(context.Context) (func(), error) {
		return func() { applied++ }, nil
	}
	vm.runJob("Check", work)
	first := nativeEvent(t, w)
	if applied != 0 {
		t.Fatal("worker changed view outside the overlay thread")
	}
	first()
	if applied != 1 || vm.desk.job != "" {
		t.Fatal("workspace completion not applied")
	}
	vm.runJob("Check", work)
	stale := nativeEvent(t, w)
	w.handleKey(27)
	stale()
	if applied != 1 {
		t.Fatal("completion for the closed workspace was applied")
	}
}

func TestResidentWindowLifetimes(t *testing.T) {
	set := new(WindowSet)
	newWindow := func(h uintptr, name string) *nativeWindow {
		w := nativeTestWindow(t)
		w.owner, w.handle = set, h
		w.vm.item.Name = name
		w.ctx, w.cancel = context.WithCancel(t.Context())
		t.Cleanup(w.cancel)
		set.windows = append(set.windows, w)
		return w
	}
	desk := newWindow(1, "Expanded")
	desk.vm.desk.open = true
	quick := newWindow(2, "Quick")
	pin := newWindow(3, "Pinned")
	pin.vm.pinned = true
	home := newWindow(4, "Home")
	home.vm.desk.open, home.vm.home, home.hidden = true, true, true
	if rows := set.homeWindows(); len(rows) != 3 || rows[1].buttons[0].label != "Quick" {
		t.Fatalf("home must list every item window: %+v", rows)
	}
	menu := set.Workspaces()
	if len(menu) != 2 || menu[0].Label != "Pinned (pinned)" || menu[1].Label != "Expanded" {
		t.Fatalf("expected pinned and expanded windows only, got %+v", menu)
	}
	if set.lookup(2) != quick || set.lookup(3) != pin || set.lookup(5) != nil {
		t.Fatal("incorrect message route")
	}
	quick.destroyed()
	if quick.ctx.Err() == nil || set.lookup(2) != nil || desk.ctx.Err() != nil || pin.ctx.Err() != nil {
		t.Fatal("closing a quick check should cancel just that item")
	}
	pin.destroyed()
	menu[0].Recall() // The original HWND could have been reused.
	if got := set.Workspaces(); len(got) != 1 || got[0].Label != "Expanded" {
		t.Fatalf("destroyed window remained in tray menu: %+v", got)
	}
}

func TestSectionsNativeKeys(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	w := &nativeWindow{vm: vm}
	w.handleKey(vkF2 - 1)
	for _, k := range "TRE" {
		w.handleKey(uintptr(k))
	}
	if w.inPlanner() || vm.desk.find.query != "tre" {
		t.Fatal(vm.desk.find)
	}
	w.handleKey(13)
	if vm.renderPage() != "Trends" {
		t.Fatal(vm.renderPage())
	}
}

func TestPendingNativeKeys(t *testing.T) {
	w := &nativeWindow{vm: waitingForPrice()}
	w.handleKey(vkF3)
	if !w.vm.desk.pendingOpen {
		t.Fatal("F3 ignored")
	}
	w.handleKey(vkF2 - 1)
	for _, k := range "TREN" {
		w.handleKey(uintptr(k))
	}
	w.handleKey(13)
	w.vm.applyFinal(similarResult())
	if w.vm.renderPage() != "Trends" || !w.vm.desk.open {
		t.Fatal(w.vm.renderPage())
	}
}

// Paint into a memory DC so this journey uses the same clipped hit regions
// and font measurements as the resident Windows workspace.
func TestNativeSettingsClickAndSearch(t *testing.T) {
	guiLock.Lock()
	defer guiLock.Unlock()
	for _, width := range []int{940, 1120} {
		t.Run(count(width), func(t *testing.T) {
			dc, _, _ := createDC.Call(0)
			if dc == 0 {
				t.Fatal("no memory DC")
			}
			defer deleteDC.Call(dc)
			brush, _, _ := getStock.Call(18)
			w := nativeTestWindow(t)
			w.owner = &WindowSet{}
			w.bindModel()
			w.large = width == 940
			w.openFonts()
			defer w.closeFonts()
			vm := w.vm
			vm.home = true
			vm.setupSessions(Options{ProjectDir: t.TempDir()})
			vm.desk.open, vm.desk.page = true, "Projects"
			vm.desk.prefs.Large = w.large
			vm.priceKey = func() (string, bool) { return "Ctrl+Shift+F", false }
			w.owner.links.join(vm, func() {})
			vm.redraw()
			paint := func() {
				w.hits = nil
				c := canvas{w: w, dc: dc, brush: brush, width: width, clip: rect{0, 0, width, 580}}
				c.workspace(580)
			}
			click := func(x, y int) {
				t.Helper()
				for i := len(w.hits) - 1; i >= 0; i-- {
					if h := w.hits[i]; h.contains(x, y) {
						h.action()
						return
					}
				}
				t.Fatal("no visible control at", x, y)
			}
			paint()
			click(width-180, 18) // Settings, just before Find.
			if vm.renderPage() != "Display" || vm.desk.find.active {
				t.Fatal("Settings click landed in", vm.renderPage())
			}
			paint()
			click(64, w.scroll[0].Y+12)
			paint()
			if w.input.label != "Search settings" || w.input.column != 0 {
				t.Fatalf("search focus = %q", w.input.label)
			}
			for _, ch := range "backup" {
				w.inputChar(uintptr(ch))
				w.tick()
				paint()
			}
			if vm.desk.settings.query != "backup" {
				t.Fatal("query lost across repaints")
			}
			// One search result under the entry. Click its real clipped rectangle.
			var last hitRegion
			for _, h := range w.hits {
				if h.X < width/2 && h.Y > last.Y {
					last = h
				}
			}
			click(last.X+5, last.Y+4)
			if vm.desk.settings.tools.tab != "Backup" {
				t.Fatal("missed backup preview", vm.desk.settings.tools.tab)
			}
		})
	}
}

func TestNativeBenchDropAndSearch(t *testing.T) {
	guiLock.Lock()
	defer guiLock.Unlock()
	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		t.Fatal("no DC")
	}
	defer deleteDC.Call(dc)
	brush, _, _ := getStock.Call(18)
	w := nativeTestWindow(t)
	vm := w.vm
	vm.desk.open, vm.desk.page = true, "Sandbox"
	w.openFonts()
	defer w.closeFonts()
	selected, dropped := 0, 0
	slot := benchTile{icon: "Regal Orb", title: "Regal Orb", caption: "2 ex", tip: "Adds a modifier · 2 ex", press: func() { selected++ }, drop: func() { dropped++ }}
	canvas := canvas{w: w, dc: dc, brush: brush, width: 448, clip: rect{0, 14, 940, 500}}
	canvas.tileRow([]benchTile{slot})
	canvas.x = 480
	canvas.tileRow(itemTile(vm.item, "Simulated copy", nil).tiles)
	if len(w.currencyHits) != 1 || w.dropItem.W == 0 {
		t.Fatal("no currency or drop target")
	}
	w.mouseX, w.mouseY = 30, 5
	if w.grabCurrency() {
		t.Fatal("offscreen input")
	}
	w.mouseY = 48
	now := time.Now()
	if w.updateSlotTip(now, 30, 48) || !w.updateSlotTip(now.Add(time.Second), 30, 48) || w.slotTip != slot.tip {
		t.Fatal("missing delayed currency tooltip")
	}
	canvas.drawSlotTip(940, 500)
	if !w.updateSlotTip(now.Add(2*time.Second), 399, 48) || w.slotTip != "" {
		t.Fatal("left stale tooltip visible")
	}
	drop := func(x, y int) {
		t.Helper()
		if !w.grabCurrency() {
			t.Fatal("tile not visible")
		}
		w.releaseCurrency(x, y)
	}
	drop(30, 48)
	drop(399, 48)
	drop(w.dropItem.X+8, w.dropItem.Y+8)
	if selected != 1 || dropped != 1 || w.drag != nil {
		t.Fatal("bad gestures", selected, dropped)
	}
	vm.redraw = func() {}
	row := vm.benchSearch("Search by base or class")[0]
	w.focusInput(row)
	for _, r := range "Tiara" {
		w.inputChar(uintptr(r))
	}
	w.inputKey(13)
	if vm.desk.sim.search != "Tiara" || w.input.edit != nil {
		t.Fatal("base search not submitted")
	}
}

func TestNativeNarrowCraftControls(t *testing.T) {
	guiLock.Lock()
	defer guiLock.Unlock()
	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		t.Fatal("no DC")
	}
	defer deleteDC.Call(dc)
	brush, _, _ := getStock.Call(18)
	w := nativeTestWindow(t)
	vm := simulationFixture(t)
	w.vm = vm
	vm.desk.open, vm.desk.page = true, "Sandbox"
	wait := jobQueue(vm)
	vm.startSimulation()
	wait(t)
	w.openFonts()
	defer w.closeFonts()
	for _, width := range []int{708, 1100} {
		w.currencyHits = nil
		c := canvas{w: w, dc: dc, brush: brush, width: width, clip: rect{0, 0, width, 860}}
		c.workspace(860)
		if w.dropItem.H == 0 || len(w.currencyHits) == 0 {
			t.Fatal("missing tiles", width)
		}
		h := w.currencyHits[0]
		if width == 708 {
			if h.Y < w.dropItem.Y+w.dropItem.H || w.scroll[0].rect.Y <= w.dropItem.Y {
				t.Fatal("covered item", h, w.dropItem)
			}
		} else if h.X >= w.dropItem.X {
			t.Fatal("no columns")
		}
	}
	vm.desk.page = "Plan"
	c := canvas{w: w, dc: dc, brush: brush, width: 708, clip: rect{0, 0, 708, 860}}
	c.workspace(860)
	if w.scroll[1].rect.Y >= w.scroll[0].rect.Y || w.scroll[1].rect.X >= w.scroll[2].rect.X {
		t.Fatal("goals should appear above the steps")
	}
}

func TestNativeLivePriceHandoff(t *testing.T) {
	set := new(WindowSet)
	makeWindow := func() *nativeWindow {
		w := nativeTestWindow(t)
		w.owner = set
		w.ctx, w.cancel = context.WithCancel(t.Context())
		w.vm.followChecks(Options{}, nil)
		t.Cleanup(w.cancel)
		return w
	}
	old := makeWindow()
	old.handle = 12
	old.bounds = rect{-900, 80, 440, 280}
	old.anchor = placement{fixed: true, anchorX: -900, anchorY: 80}
	set.windows = []*nativeWindow{old}
	set.links.join(old.vm, old.show)
	old.events <- func() { t.Fatal("old result reached new check") }
	next := makeWindow()
	next.replacePrice(old)
	if set.prices() != next || set.lookup(12) != next || old.handle != 0 || next.bounds != old.bounds || next.anchor != old.anchor || old.ctx.Err() == nil || next.ctx.Err() != nil || len(next.events) != 0 {
		t.Fatal("broken live window handoff")
	}
	if len(set.Workspaces()) != 0 || len(set.links) != 1 || old.vm.links != nil {
		t.Fatal("duplicate tray entry or stale window")
	}
	next.destroyed()
	if set.prices() != nil || next.ctx.Err() == nil || len(set.links) != 0 {
		t.Fatal("closed window still receiving checks")
	}
}

func TestNativePinnedTitleDrags(t *testing.T) {
	guiLock.Lock()
	defer guiLock.Unlock()
	w := nativeTestWindow(t)
	before := active
	active = &WindowSet{windows: []*nativeWindow{w}}
	defer func() { active = before }()
	w.bounds = rect{-800, 80, 440, 280}
	w.titleArea = rect{0, 0, 248, 80}
	hit := func(x, y int) uintptr {
		pos := uintptr(uint16(x)) | uintptr(uint16(y))<<16
		return nativeProc(0, wmHitTest, 0, pos)
	}
	if hit(-704, 119) == 2 {
		t.Fatal("temporary popup accepts caption drag")
	}
	w.vm.pinned = true
	if hit(-704, 119) != 2 || hit(-449, 119) == 2 || hit(-704, 212) == 2 {
		t.Fatal("drag overlaps controls or content")
	}
}
