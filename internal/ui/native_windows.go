package ui

import (
	"context"
	"fmt"
	"os"
	"pricerth/internal/project"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"

	"pricerth/internal/clipboard"
	"pricerth/internal/price"
)

const (
	nativeClass       = "Pricerth.PriceOverlay.v1"
	textNoItemHint    = "Or copy the item with Ctrl+Alt+C, then run pricerth check."
	textCopyFailedDo  = "Windows could not copy the item."
	textCopyFailedFix = "Use Ctrl+Alt+C in the game and run pricerth check."
	wmDestroy         = 0x0002
	wmMove            = 0x0003
	wmHitTest         = 0x0084
	wmExitSizeMove    = 0x0232
	wmPaint           = 0x000F
	wmClose           = 0x0010
	wmEraseBackground = 0x0014
	wmKeyDown         = 0x0100
	wmChar            = 0x0102
	wmTimer           = 0x0113
	wmMouseMove       = 0x0200
	wmLeftDown        = 0x0201
	wmRightDown       = 0x0204
	wmWheel           = 0x020A
	vkF2              = 0x71
	vkF3              = 0x72
)

var (
	user             = windows.NewLazySystemDLL("user32.dll")
	createWindow     = user.NewProc("CreateWindowExW")
	registerClass    = user.NewProc("RegisterClassExW")
	unregisterClass  = user.NewProc("UnregisterClassW")
	cursorPosition   = user.NewProc("GetCursorPos")
	monitorAt        = user.NewProc("MonitorFromRect")
	monitorInfo      = user.NewProc("GetMonitorInfoW")
	findOverlay      = user.NewProc("FindWindowW")
	postMessage      = user.NewProc("PostMessageW")
	defaultProc      = user.NewProc("DefWindowProcW")
	getMessage       = user.NewProc("GetMessageW")
	translateMessage = user.NewProc("TranslateMessage")
	dispatchMessage  = user.NewProc("DispatchMessageW")
	destroyWindow    = user.NewProc("DestroyWindow")
	invalidate       = user.NewProc("InvalidateRect")
	moveWindow       = user.NewProc("SetWindowPos")
	windowOpacity    = user.NewProc("SetLayeredWindowAttributes")
	loadCursor       = user.NewProc("LoadCursorW")
	setCursor        = user.NewProc("SetCursor")
	callback         = windows.NewCallback(nativeProc)
	// One GUI thread owns every overlay in this process.
	guiLock sync.Mutex
	active  *WindowSet
)

type windowClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	SmallIcon                          uintptr
}
type message struct {
	Window         uintptr
	ID             uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}
type hitRegion struct {
	rect
	action func()
}
type scrollRegion struct {
	rect
	pos, limit int
}

type nativeWindow struct {
	currencyHits      []currencyHit
	benchTips         []currencyHit
	tipHover          string
	tipSince          time.Time
	slotTip           string
	dropItem          rect
	titleArea         rect
	drag              *currencyHit
	dock              int
	vm                *viewModel
	owner             *WindowSet
	hidden            bool
	previousGame      windows.HWND
	opts              Options
	handle            uintptr
	ctx               context.Context
	cancel            context.CancelFunc
	cancelGoals       context.CancelFunc
	cancelFilters     context.CancelFunc
	cancelCrafts      context.CancelFunc
	ignorePlanChar    bool
	input             nativeInput
	deskPage          string
	pages             map[string]nativePage
	resume            nativePage
	large, dim        bool
	showLeague        bool
	focusStep         int
	events            chan func()
	updates           <-chan price.Update
	final             <-chan *price.Result
	anchor            placement
	bounds            rect
	cursorX, cursorY  int
	prevX, prevY      int
	mouseX, mouseY    int
	until             time.Time
	lastSize          time.Time
	oldBounds, shrunk rect
	haveShrunk        bool
	hits              []hitRegion
	scroll            [3]scrollRegion
	detail            string
	fonts             [5]uintptr
}

func wide(text string) *uint16 {
	p, _ := windows.UTF16PtrFromString(strings.ReplaceAll(text, "\x00", ""))
	return p
}

func cursor() (int, int) {
	var p struct{ X, Y int32 }
	cursorPosition.Call(uintptr(unsafe.Pointer(&p)))
	return int(p.X), int(p.Y)
}

func activeArea(x, y int) rect {
	r := windows.Rect{Left: int32(x), Right: int32(x + 1), Top: int32(y), Bottom: int32(y + 1)}
	h, _, _ := monitorAt.Call(uintptr(unsafe.Pointer(&r)), 2)
	var info struct {
		Size       uint32
		Full, Work windows.Rect
		Flags      uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := monitorInfo.Call(h, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return rect{0, 0, 1024, 768}
	}
	b := info.Work
	return rect{int(b.Left), int(b.Top), int(b.Right - b.Left), int(b.Bottom - b.Top)}
}

// EndPrevious requests a normal close on our own window class. It never
// signals an unrelated process or relies on a stale process ID.
func EndPrevious() {
	class := wide(nativeClass)
	h, _, _ := findOverlay.Call(uintptr(unsafe.Pointer(class)), 0)
	if h == 0 {
		return
	}
	postMessage.Call(h, wmClose, 0, 0)
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
		prev, _, _ := findOverlay.Call(uintptr(unsafe.Pointer(class)), 0)
		if prev != h && uintptr(windows.GetForegroundWindow()) != h {
			return
		}
	}
}

func runUI(vm *viewModel, updates <-chan price.Update, final <-chan *price.Result, opts Options) {
	if opts.DemoPNG != "" {
		fmt.Fprintln(os.Stderr, "PNG snapshots require GTK on Linux.")
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	set, err := newWindowSet(nativeClass)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	defer set.Close()
	EndPrevious()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	game := windows.GetForegroundWindow()
	if !clipboard.GameWindow(game) {
		game = 0
	}
	w, err := set.open(vm, ctx, cancel, updates, final, opts, game)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	var msg message
	for w.handle != 0 {
		ok, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			break
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
	if w.handle != 0 {
		w.close()
	}
}

func (set *WindowSet) open(vm *viewModel, ctx context.Context, cancel context.CancelFunc, updates <-chan price.Update, final <-chan *price.Result, opts Options, game windows.HWND) (*nativeWindow, error) {
	vm.openOffer = func(c Check) {
		child, stop := context.WithCancel(context.Background())
		if _, err := set.open(c.model(), child, stop, c.Updates, c.Final, c.Options, 0); err != nil {
			stop()
			vm.desk.problem = err.Error()
			vm.redraw()
		}
	}
	if set.Reopen != nil && !opts.Practice {
		vm.priceKey = set.PriceShortcut
		vm.desk.items.open = func(entry project.WorkItem) {
			child, stop := context.WithCancel(context.Background())
			c := set.Reopen(child, entry)
			if _, err := set.open(c.model(), child, stop, c.Updates, c.Final, c.Options, 0); err != nil {
				stop()
				vm.desk.problem = err.Error()
				vm.redraw()
			}
		}
	}
	x, y := cursor()
	p := placement{fixed: strings.EqualFold(opts.Position, "fixed"), anchorX: x, anchorY: y, haveArea: true}
	if p.fixed {
		p.anchorX, p.anchorY = opts.FixedX, opts.FixedY
	}
	p.area = activeArea(p.anchorX, p.anchorY)
	if opts.CloseDistance <= 0 {
		opts.CloseDistance = DefaultCloseDistance
	}
	w := &nativeWindow{owner: set, previousGame: game, vm: vm, opts: opts, ctx: ctx, cancel: cancel, events: make(chan func(), 128), updates: updates, final: final, anchor: p, cursorX: x, cursorY: y, prevX: x, prevY: y, mouseX: -1, mouseY: -1}
	w.bindModel()
	if opts.AutoClose > 0 {
		w.until = time.Now().Add(opts.AutoClose)
	}
	if vm.Done && opts.StartDetails {
		vm.togglePanel(panelDetails)
	}
	if vm.live != nil {
		if old := set.prices(); old != nil {
			w.replacePrice(old)
			w.openFonts()
			w.setOpacity(false)
			if old.hidden {
				user.NewProc("ShowWindow").Call(w.handle, 4) // SW_SHOWNOACTIVATE
			}
			w.refresh()
			return w, nil
		}
	}
	// WS_EX_LAYERED | WS_EX_TOPMOST | WS_EX_TOOLWINDOW, WS_POPUP.
	px, py := p.target(564, 162)
	h, _, err := createWindow.Call(0x80088, uintptr(unsafe.Pointer(set.class.Name)), uintptr(unsafe.Pointer(wide("Pricerth"))), 0x80000000, uintptr(px), uintptr(py), 564, 162, 0, 0, set.class.Instance, 0)
	if h == 0 {
		return nil, fmt.Errorf("create overlay: %w", err)
	}
	w.handle = h
	set.windows = append(set.windows, w)
	set.links.join(vm, w.show)
	vm.retireCompanion = w.close
	w.openFonts()
	w.setOpacity(false)
	if ok, _, err := user.NewProc("SetTimer").Call(h, 1, 32, 0); ok == 0 {
		destroyWindow.Call(h)
		return nil, fmt.Errorf("start overlay timer: %w", err)
	}
	w.show()
	set.refreshHome()
	return w, nil
}

func nativeProc(h, id, wp, lp uintptr) uintptr {
	w := active.lookup(h)
	if w != nil {
		switch id {
		case wmHitTest:
			// Use the system move loop only on the title, never on a
			// button or a currency drag. Monitors may have negative origins.
			x, y := int(int16(lp))-w.bounds.X, int(int16(lp>>16))-w.bounds.Y
			if w.persistent() && w.titleArea.contains(x, y) {
				return 2 // HTCAPTION
			}
		case wmMove:
			w.bounds.X, w.bounds.Y = int(int16(lp)), int(int16(lp>>16))
		case wmExitSizeMove:
			w.anchor.area = activeArea(w.bounds.X+w.bounds.W/2, w.bounds.Y+w.bounds.H/2)
			w.haveShrunk = false
			w.refresh()
		case 0x0215: // WM_CAPTURECHANGED
			w.drag = nil
			w.refresh()
			return 0
		case 0x0202: // WM_LBUTTONUP
			if w.drag != nil {
				w.releaseCurrency(int(int16(lp)), int(int16(lp>>16)))
				return 0
			}
		case wmRightDown:
			if w.drag != nil {
				w.cancelCurrency()
				return 0
			}
			if w.vm.benchKey(27) {
				return 0
			}
			if !w.vm.pinned && !w.vm.desk.open {
				w.close()
			}
			return 0
		case wmClose:
			w.close()
			return 0
		case wmDestroy:
			w.destroyed()
			return 0
		case wmEraseBackground:
			return 1
		case wmPaint:
			w.paint()
			return 0
		case wmTimer:
			w.tick()
			return 0
		case wmKeyDown:
			// A held F2 must toggle exactly once. WM_CHAR still repeats
			// letters in the planner, and Backspace can keep deleting.
			if lp&(1<<30) == 0 || wp == 8 {
				w.key(wp)
			}
			return 0
		case wmChar:
			if w.ignorePlanChar {
				w.ignorePlanChar = false
				if wp == 'p' || wp == 'P' {
					return 0
				}
			}
			if w.input.edit != nil {
				w.inputChar(wp)
				return 0
			}
			if w.inPlanner() && w.vm.target.previewTab == "" && wp >= 32 && wp < 127 && len(w.vm.target.query) < 64 {
				w.setPlanQuery(w.vm.target.query + string(rune(wp)))
			}
			return 0
		case wmWheel:
			x, y := int(int16(lp))-w.bounds.X, int(int16(lp>>16))-w.bounds.Y
			for i := range w.scroll {
				r := &w.scroll[i]
				if r.contains(x, y) {
					r.pos = max(0, min(r.limit, r.pos-int(int16(wp>>16))*68/120))
					w.refresh()
					break
				}
			}
			return 0
		case wmMouseMove, wmLeftDown:
			w.mouseX, w.mouseY = int(int16(lp)), int(int16(lp>>16))
			if id == wmMouseMove && w.drag != nil {
				if w.handle != 0 {
					invalidate.Call(w.handle, 0, 0)
				}
				return 0
			}
			if id == wmLeftDown && w.input.edit != nil {
				w.input = nativeInput{}
				w.refresh()
			}
			if id == wmLeftDown && w.grabCurrency() {
				return 0
			}
			for i := len(w.hits) - 1; i >= 0; i-- {
				hit := w.hits[i]
				if hit.contains(w.mouseX, w.mouseY) {
					if id == wmLeftDown {
						hit.action()
						w.refresh()
					} else {
						hand, _, _ := loadCursor.Call(0, 32649)
						setCursor.Call(hand)
					}
					break
				}
			}
			return 0
		}
	}
	ret, _, _ := defaultProc.Call(h, id, wp, lp)
	return ret
}

// Give keyboard focus back to the game before destroying the active
// overlay. Closing after the player switches applications leaves focus alone.
func (w *nativeWindow) close() {
	w.giveBackFocus()
	destroyWindow.Call(w.handle)
}

func (w *nativeWindow) refresh() {
	if w.handle != 0 {
		w.vm.saveDraft()
		invalidate.Call(w.handle, 0, 0)
	}
}

// Drain posted work on the window thread. Timer-driven dispatch allows
// a slow pricing request or craft solver to be cancelled at any time.
func (w *nativeWindow) tick() {
	dirty := false
	for range 128 {
		select {
		case u, ok := <-w.updates:
			if !ok {
				w.updates = nil
				continue
			}
			w.vm.applyUpdate(u)
		case res, ok := <-w.final:
			// A buffered source update may still be waiting when select
			// chooses the final channel first.
			for range len(w.updates) {
				w.vm.applyUpdate(<-w.updates)
			}
			w.updates, w.final = nil, nil
			if !ok {
				res = nil
			}
			w.vm.applyFinal(res)
			if w.opts.StartUnit != "" {
				w.vm.chooseUnit(w.opts.StartUnit)
			}
			switch {
			case w.vm.desk.open: // An explicit workspace request takes priority.
			case w.opts.Workspace != "" && w.vm.res != nil:
				w.vm.desk.page = w.opts.Workspace
				w.vm.toggleWorkspace()
			case w.opts.StartTargets || w.vm.autoPlan():
				w.action(keyTargets, "")
			case w.opts.StartCrafts:
				w.action(keyCrafts, "")
			case w.opts.StartListings:
				w.action(keyListings, "")
			case w.opts.StartDetails:
				w.action(keyDetails, "")
			}
		case f := <-w.events:
			f()
		default:
			goto done
		}
		dirty = true
	}
done:
	if len(w.benchTips) > 0 || w.tipHover != "" {
		x, y := cursor()
		if w.updateSlotTip(time.Now(), x-w.bounds.X, y-w.bounds.Y) && w.handle != 0 {
			invalidate.Call(w.handle, 0, 0)
		}
	}
	if dirty {
		w.refresh()
	}
	if w.vm.desk.open || w.vm.holdTimer() {
		return
	}
	if !w.until.IsZero() && time.Now().After(w.until) {
		w.close()
		return
	}
	if !w.opts.CloseOnMouseMove || w.bounds.W == 0 {
		return
	}
	x, y := cursor()
	if w.bounds.contains(x, y) {
		w.haveShrunk = false
	}
	if closeDecision(closeInput{
		CX: x, CY: y, PrevCX: w.prevX, PrevCY: w.prevY, HavePrevCursor: true,
		StartX: w.cursorX, StartY: w.cursorY, Win: w.bounds, HaveWin: true, Dist: w.opts.CloseDistance,
		Prev: w.oldBounds, HavePrev: w.oldBounds.W != 0, SinceChange: time.Since(w.lastSize),
		Shrunk: w.shrunk, HaveShrunk: w.haveShrunk,
	}) {
		w.close()
	}
	w.prevX, w.prevY = x, y
}

func (w *nativeWindow) post(f func()) {
	select {
	case w.events <- f:
	case <-w.ctx.Done():
	}
}

func (w *nativeWindow) key(k uintptr) {
	if clipboard.KeyDown(0x11) || clipboard.KeyDown(0x12) || clipboard.KeyDown(0x5b) || clipboard.KeyDown(0x5c) {
		return
	}
	w.handleKey(k)
}

func (w *nativeWindow) handleKey(k uintptr) {
	if w.drag != nil {
		w.cancelCurrency()
		return
	}
	if w.input.edit == nil && w.vm.benchKey(int(k)) {
		return
	}
	// Win32 virtual key F2 shares the codepoint for lowercase q. Resolve
	// it before routing ordinary commands or planner search keystrokes.
	if k == vkF2-1 {
		w.input = nativeInput{}
		w.vm.toggleCommands()
		return
	}
	if w.vm.desk.find.active && k < vkF2 {
		key := rune(k)
		if k == 38 {
			key = -1
		} else if k == 40 {
			key = -2
		}
		if w.vm.commandKey(key) {
			return
		}
	}
	if w.vm.home && (k == vkF2 || k == vkF3) {
		return
	}
	if k == vkF2 {
		w.action(keyPin, "")
		return
	}
	if k > vkF3 && k <= vkF3+3 {
		if w.vm.workspaceKey(int(k - vkF3 - 1)) {
			w.input = nativeInput{}
		}
		return
	}
	if k == vkF3 {
		w.vm.toggleWorkspace()
		return
	}
	if w.input.edit != nil {
		w.inputKey(k)
		return
	}
	if w.vm.desk.open {
		if w.vm.renderPage() == "Plan" && w.vm.target.previewTab != "" {
			if k == 27 {
				w.vm.target.previewTab = ""
				w.redraw()
			}
			return
		}
		if k == 27 {
			if w.vm.home {
				if w.owner != nil && w.owner.tray {
					w.hide()
				} else {
					w.close()
				}
				return
			}
			w.vm.toggleWorkspace()
			return
		}
		if !w.inPlanner() {
			return
		}
	}
	if w.inPlanner() {
		s := &w.vm.target
		switch k {
		case 8:
			if s.query != "" {
				_, size := utf8.DecodeLastRuneInString(s.query)
				w.setPlanQuery(s.query[:len(s.query)-size])
			}
		case 27:
			if s.editing != "" {
				s.editing = ""
				w.resetChoices()
			} else if s.query != "" {
				w.setPlanQuery("")
			} else {
				w.action(keyTargets, "")
			}
		}
		return
	}
	cmd, unit := ordinaryKey(uint(k))
	// TranslateMessage also queues a WM_CHAR for the shortcut that
	// opens the planner. It must not become the first search letter.
	w.ignorePlanChar = cmd == keyTargets
	w.action(cmd, unit)
}

func (w *nativeWindow) action(cmd keyCommand, u price.Unit) {
	vm := w.vm
	switch cmd {
	case keyClose:
		w.close()
		return
	case keyPin:
		if vm.live != nil {
			vm.openLiveCopy(false)
			return
		}
		vm.pinned = !vm.pinned
		w.owner.refreshHome()
		if !vm.pinned {
			w.restartDismissal()
		}
	case keyUnit:
		vm.chooseUnit(u)
	case keyTradeSite:
		if url := vm.tradeURL(); safeURL(url) {
			if err := windows.ShellExecute(windows.Handle(w.handle), nil, wide(url), nil, nil, 1); err != nil {
				fmt.Fprintln(os.Stderr, err)
			} else if !vm.pinned {
				// Leave focus with the browser as it opens.
				w.previousGame = 0
				w.close()
				return
			}
		}
	case keyCrafts, keyTargets, keyListings, keyDetails, keyFilters:
		if cmd == keyTargets && vm.openPlan() {
			return
		}
		if !vm.togglePanel(panelFor(cmd)) {
			return
		}
		w.input = nativeInput{}
		w.detail = ""
		w.focusStep = 0
		w.scroll = [3]scrollRegion{}
		switch vm.Panel {
		case panelCrafts:
			w.startCrafts()
		case panelTargets:
			w.startTargets()
		}
	default:
		if cmd < keyCraftFirst || cmd > keyCraftLast || !vm.selectCraftPage(int(cmd-keyCraftFirst)) {
			return
		}
		w.scroll[0].pos = 0
		w.detail = ""
	}
	w.refresh()
}

func (w *nativeWindow) startCrafts() {
	vm := w.vm
	if w.opts.Crafts == nil || vm.res == nil {
		return
	}
	run, ok := vm.craftStart()
	if !ok {
		return
	}
	res := vm.res
	ctx, cancel := context.WithCancel(w.ctx)
	w.cancelCrafts = cancel
	go func() {
		defer cancel()
		var returned atomic.Bool
		a := cloneAdvice(w.opts.Crafts(ctx, res, func(st CraftStatus) {
			if returned.Load() || ctx.Err() != nil {
				return
			}
			if st.Advice != nil {
				copy := cloneAdvice(*st.Advice)
				st.Advice = &copy
			}
			w.post(func() { vm.craftReport(run, st) })
		}))
		returned.Store(true)
		if ctx.Err() != nil {
			return
		}
		w.post(func() {
			if vm.craft.id != run {
				return
			}
			w.cancelCrafts = nil
			vm.craftDone(run, a)
			if n := w.opts.StartCraftPage; n > 0 {
				vm.selectCraftPage(n - 1)
			}
		})
	}()
}

func (w *nativeWindow) startTargets() {
	s := &w.vm.target
	if s.loading || s.backend != nil || w.opts.Targets == nil || w.vm.res == nil {
		return
	}
	s.loading = true
	s.problem = ""
	res := w.vm.res
	go func() {
		b, err := loadTargets(w.ctx, w.opts.Targets, res)
		w.post(func() {
			s.loading = false
			if err != nil {
				s.problem = err.Error()
				return
			}
			if b == nil {
				s.problem = "No modifier pool available."
				return
			}
			s.backend = b
			s.mods = b.Mods()
			w.vm.restoreSession()
			w.vm.enterBench()
			if w.opts.StartTargets {
				s.preview(w.opts.DemoGoals)
				s.query = w.opts.DemoQuery
			}
			if s.selectedCount() > 0 {
				w.solveGoals()
			}
		})
	}()
}
func (w *nativeWindow) setPlanQuery(query string) {
	w.vm.target.query = query
	w.vm.target.editing = ""
	w.resetChoices()
}

func (w *nativeWindow) resetChoices() { w.scroll[1].pos = 0; w.scroll[2].pos = 0; w.refresh() }
func (w *nativeWindow) solveGoals() {
	if w.cancelGoals != nil {
		w.cancelGoals()
	}
	w.scroll[0].pos = 0
	w.showLeague = false
	w.focusStep = 0
	s := &w.vm.target
	id, goals := s.begin()
	if !w.vm.canSpend() {
		s.solving = false
		w.refresh()
		return
	}
	if !s.solving {
		return
	}
	ctx, cancel := context.WithCancel(w.ctx)
	w.cancelGoals = cancel
	b := w.vm.sessionPlanner()
	keep, remove := slices.Clone(s.keep), slices.Clone(s.remove)
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(110 * time.Millisecond):
		}
		result, err := solveTargets(ctx, b, goals, keep, remove)
		w.post(func() {
			if ctx.Err() == nil {
				w.vm.finishPlan(id, b, result, err)
			}
		})
	}()
}

func (w *nativeWindow) openCheckedURL(url string) {
	if safeURL(url) {
		if err := windows.ShellExecute(windows.Handle(w.handle), nil, wide(url), nil, nil, 1); err != nil {
			w.vm.desk.problem = err.Error()
			w.redraw()
		}
	}
}
