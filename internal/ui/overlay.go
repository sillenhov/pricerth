//go:build !windows

package ui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"pricerth/internal/price"
)

// appID is also the Wayland app_id, i.e. the Hyprland window class.
const appID = "com.pricerth.overlay"

// windowTitle is the overlay's window title.
const windowTitle = "pricerth"

// overlay is one overlay window. vm and the widgets are only touched on the
// GTK main loop.
type overlay struct {
	dropItem   *gtk.Button
	cancelDrag func()
	title      string
	release    func() // non-nil on windows owned by the resident application
	detach     func()
	opts       Options
	vm         *viewModel
	hypr       *hyprland // nil when not running under Hyprland
	place      placement

	startX, startY int  // cursor position when the overlay opened
	haveStart      bool // startX/startY are valid

	app    *gtk.Application
	window *gtk.ApplicationWindow
	clamp  *gtk.ScrolledWindow

	motion     bool // animations on (GTK setting, and never for PNGs)
	priceShown bool // the price has been shown (it fades in once)

	// The open panel's scroll position, kept across renders (spec §7):
	// scrollPanel is the panel it belongs to, scrollGen the render whose
	// scrolled window may store it.
	deskScroll   *[3]float64
	pages        map[string]*[3]float64
	editFocus    map[string]string
	restoreEntry *gtk.Entry
	deskPage     string
	scrollPanel  panelKind
	scrollValue  float64
	scrollGen    int
	// afterLayout are this render's updates that read the laid-out widgets
	// (the panels' fold lines); savePNG runs them before its snapshot.
	afterLayout []func()

	// The hover tooltip (view_tip.go): the open popover, the widget it is
	// placed against (this render's root), a counter that cancels a pending
	// open, and when one last closed (moving on to the next row opens it at
	// once). Main loop only.
	tip       *gtk.Popover
	tipParent *gtk.Box
	tipGen    int
	tipHidden time.Time
	// The hovered row: its key and widget (set on enter, the tooltip open
	// or due), when the hover began, and across a render the key it had and
	// whether its tooltip was open (hoverTip keeps it for the new row).
	tipKey     string
	tipRow     *gtk.Box
	tipSince   time.Time
	tipWant    string
	tipWasOpen bool
	tipWantAt  time.Time // the render that set tipWant
	// The pointer over the window, in window coordinates.
	ptrX, ptrY float64
	ptrIn      bool
	// clock is the hover tooltips' clock; nil is time.Now (tests set it).
	clock func() time.Time
	// demoRow is the row DemoTooltip shows the tooltip of (PNG renders).
	demoRow *gtk.Box

	ctx            context.Context // cancelled when the overlay closes (craft advisor)
	cancel         context.CancelFunc
	targetView     *targetWidgets
	targetCancel   context.CancelFunc
	craftCancel    context.CancelFunc
	filterCancel   context.CancelFunc
	pinButton      *gtk.Button
	dragHandle     *gtk.WindowHandle
	mousePaused    atomic.Bool // let watchMouse sleep while pinned
	resumed        time.Time
	pngAfterCrafts bool // DemoPNG waits for the craft advisor's answer

	winMu     sync.Mutex
	winRect   rect // the window's last known rectangle (placer / watchMouse)
	haveWin   bool
	prevRect  rect // the rectangle before the last change
	havePrev  bool
	changedAt time.Time // when winRect last changed
	// shrunk is the area the window covered before it shrank once placement
	// was sticky; it counts as inside until the pointer moves into the window.
	shrunk      rect
	haveShrunk  bool
	placedStuck bool // the placer places sticky: shrinks are recorded

	finalSeen   atomic.Bool  // the final result has been applied (main loop)
	finalAt     atomic.Int64 // when finalSeen was set (UnixNano)
	panelOpened atomic.Bool  // a panel has been opened (main loop)
	sticky      stickyState  // placer goroutine only
	useSticky   bool         // reconcile places sticky (placer goroutine only)
	lastX       int          // top-left the placer last targeted (placer only)
	lastY       int
	moved       *placement // position chosen by dragging the title (placer only)

	sizes     chan sizeEvent // surface sizes for the placer goroutine
	dock      atomic.Int32
	lastSize  [2]int // last size sent on sizes (main loop only)
	closed    atomic.Bool
	urlOpened bool
}

func newOverlay(vm *viewModel, opts Options) *overlay {
	if opts.CloseDistance <= 0 {
		opts.CloseDistance = DefaultCloseDistance
	}
	o := &overlay{opts: opts, vm: vm, sizes: make(chan sizeEvent, 1)}
	o.ctx, o.cancel = context.WithCancel(context.Background())
	o.hypr = newHyprland(opts.Debug)
	if o.hypr == nil {
		return o
	}
	// Read the cursor and monitors before GTK starts: the cursor position is
	// the anchor for placement and for close-on-mouse-move.
	if x, y, err := o.hypr.cursorPos(); err == nil {
		o.startX, o.startY, o.haveStart = x, y, true
	} else {
		o.debugf("cursorpos: %v", err)
	}
	o.place = placement{fixed: strings.EqualFold(opts.Position, "fixed")}
	switch {
	case o.place.fixed:
		o.place.anchorX, o.place.anchorY = opts.FixedX, opts.FixedY
	case o.haveStart:
		o.place.anchorX, o.place.anchorY = o.startX, o.startY
	default:
		o.place.anchorX, o.place.anchorY = 100, 100
	}
	if ms, err := o.hypr.monitors(); err == nil {
		o.place.area, o.place.haveArea = monitorFor(ms, o.place.anchorX, o.place.anchorY)
	} else {
		o.debugf("monitors: %v", err)
	}
	return o
}

func (o *overlay) debugf(format string, args ...any) {
	if o.opts.Debug {
		fmt.Fprintf(os.Stderr, "pricerth/ui: "+format+"\n", args...)
	}
}

// run starts GTK, builds the window and blocks until it is closed. start runs
// on the main loop once the window exists.
func (o *overlay) run(start func()) {
	// NonUnique: every `pricerth check` is its own process with its own item;
	// without it a second check would just re-activate the first overlay.
	o.app = gtk.NewApplication(appID, gio.ApplicationNonUnique)
	o.app.ConnectActivate(func() {
		o.build()
		if start != nil {
			start()
		}
	})
	o.app.Run(nil)
	o.closed.Store(true)
}

func displayArea(x, y int) (rect, bool) {
	display := gdk.DisplayGetDefault()
	if display == nil {
		return rect{}, false
	}
	list := display.Monitors()
	var first rect
	for i := uint(0); i < list.NItems(); i++ {
		obj := list.Item(i)
		if obj == nil {
			continue
		}
		m, ok := obj.Cast().(*gdk.Monitor)
		if !ok {
			continue
		}
		g := m.Geometry()
		area := rect{g.X(), g.Y(), g.Width(), g.Height()}
		if area.W <= 0 || area.H <= 0 {
			continue
		}
		if area.contains(x, y) {
			return area, true
		}
		if first.W == 0 {
			first = area
		}
	}
	return first, first.W != 0
}

// consume forwards updates and the final result to the main loop, in order.
func (o *overlay) consume(updates <-chan price.Update, final <-chan *price.Result) {
	for updates != nil || final != nil {
		select {
		case u, ok := <-updates:
			if !ok {
				updates = nil
				continue
			}
			glib.IdleAdd(func() { o.applyUpdate(u) })
		case res, ok := <-final:
			final = nil
			// Apply updates that are already queued before the final result.
			for drained := false; !drained && updates != nil; {
				select {
				case u, ok := <-updates:
					if !ok {
						updates = nil
						break
					}
					glib.IdleAdd(func() { o.applyUpdate(u) })
				default:
					drained = true
				}
			}
			if !ok {
				res = nil
			}
			glib.IdleAdd(func() { o.applyFinal(res) })
		}
	}
}

func (o *overlay) applyUpdate(u price.Update) {
	if o.closed.Load() {
		return
	}
	o.vm.applyUpdate(u)
	o.render()
}

func (o *overlay) applyFinal(res *price.Result) {
	if o.closed.Load() {
		return
	}
	o.finalAt.Store(time.Now().UnixNano())
	o.finalSeen.Store(true)
	o.vm.applyFinal(res)
	if o.opts.StartUnit != "" {
		o.vm.chooseUnit(o.opts.StartUnit)
	}
	switch {
	case o.vm.desk.open: // An explicit workspace request takes priority.
	case o.opts.StartTargets || o.vm.autoPlan():
		if o.vm.togglePanel(panelTargets) {
			o.startTargets()
		}
	case o.opts.StartCrafts:
		if o.vm.togglePanel(panelCrafts) {
			o.pngAfterCrafts = o.opts.DemoPNG != ""
			o.startCrafts()
		}
	case o.opts.StartListings || o.opts.DemoTooltip > 0:
		o.vm.togglePanel(panelListings)
	case o.opts.StartDetails:
		o.vm.togglePanel(panelDetails)
	}
	if o.opts.Workspace != "" && !o.vm.desk.open {
		o.vm.desk.page = o.opts.Workspace
		o.vm.toggleWorkspace()
	}
	if o.vm.Panel != panelNone {
		o.panelOpened.Store(true)
	}
	o.render()
	if o.opts.DemoPNG != "" && o.opts.DemoPNGAt <= 0 && !o.pngAfterCrafts && o.vm.Panel != panelTargets {
		o.schedulePNG(300 * time.Millisecond)
	}
}

// startCrafts runs the craft advisor when the Crafts panel needs it: in a
// goroutine, with its reports and the answer sent to the main loop. Never
// with a nil result. Main loop only.
func (o *overlay) startCrafts() {
	if o.opts.Crafts == nil || o.vm.res == nil {
		return
	}
	run, ok := o.vm.craftStart()
	if !ok {
		return
	}
	res := o.vm.res
	ctx, cancel := context.WithCancel(o.ctx)
	o.craftCancel = cancel
	go func() {
		defer cancel()
		var returned atomic.Bool
		report := func(st CraftStatus) {
			if returned.Load() { // the contract: ignored once Crafts returned
				return
			}
			if st.Advice != nil { // the advisor may reuse its values
				a := cloneAdvice(*st.Advice)
				st.Advice = &a
			}
			glib.IdleAdd(func() {
				if o.closed.Load() || o.vm.res != res {
					return
				}
				o.vm.craftReport(run, st)
				if o.vm.showingCrafts() {
					o.render()
				}
			})
		}
		adv := cloneAdvice(o.opts.Crafts(ctx, res, report))
		returned.Store(true)
		glib.IdleAdd(func() {
			if o.closed.Load() || o.vm.res != res || o.vm.craft.id != run {
				return
			}
			o.craftCancel = nil
			o.vm.craftDone(run, adv)
			if o.opts.StartCraftPage > 0 {
				o.vm.selectCraftPage(o.opts.StartCraftPage - 1)
			}
			if o.vm.showingCrafts() || o.vm.priceCard() || o.vm.desk.open && o.vm.renderPage() == "Valuation" {
				o.render()
			}
			if o.pngAfterCrafts && o.opts.DemoPNGAt <= 0 {
				o.schedulePNG(300 * time.Millisecond)
			}
		})
	}()
}

// schedulePNG renders the PNG after d, then closes the overlay (DemoPNG).
func (o *overlay) schedulePNG(d time.Duration) {
	glib.TimeoutAdd(uint(d/time.Millisecond), func() bool {
		if o.closed.Load() {
			return false
		}
		if err := o.savePNG(o.opts.DemoPNG); err != nil {
			fmt.Fprintln(os.Stderr, "pricerth/ui: png:", err)
		}
		o.close()
		return false
	})
}

// savePNG renders the window's content to a PNG file. Main loop only.
func (o *overlay) savePNG(path string) error {
	child := o.window.Child()
	if child == nil {
		return fmt.Errorf("no content")
	}
	// The frame clock may not have laid the window out (off-screen backends),
	// so size the content explicitly at its natural size.
	cw := gtk.BaseWidget(child)
	layout := func() error {
		_, w, _, _ := cw.Measure(gtk.OrientationHorizontal, -1)
		_, h, _, _ := cw.Measure(gtk.OrientationVertical, w)
		if w <= 0 || h <= 0 {
			return fmt.Errorf("content has no size (%dx%d)", w, h)
		}
		cw.Allocate(w, h, -1, nil)
		return nil
	}
	if err := layout(); err != nil {
		return err
	}
	// What a panel works out from its own layout (the Crafts fold) runs
	// after layout, in an idle callback the snapshot would come before.
	if len(o.afterLayout) > 0 {
		for _, f := range o.afterLayout {
			f()
		}
		if err := layout(); err != nil {
			return err
		}
	}
	snap := gtk.NewSnapshot()
	o.window.SnapshotChild(child, snap)
	rr := o.window.Renderer()
	if rr == nil {
		return fmt.Errorf("no renderer")
	}
	if err := snapshotToPNG(snap, rr, path); err != nil {
		return err
	}
	return nil
}

// switchUnit shows every amount in u (no-op without rates); the choice holds
// for the life of the overlay. Main loop only.
func (o *overlay) switchUnit(u price.Unit) {
	if o.vm.chooseUnit(u) {
		o.render()
	}
}

// togglePanel opens panel p (closing another) or closes it, at once (spec
// §4.4). From the first panel on, the window keeps its top-left. Main loop
// only.
func (o *overlay) togglePanel(p panelKind) {
	if !o.vm.togglePanel(p) {
		return
	}
	if o.vm.Panel != panelNone {
		o.panelOpened.Store(true)
	}
	if o.vm.Panel == panelCrafts {
		o.startCrafts()
	}
	if o.vm.Panel == panelTargets {
		o.startTargets()
	}
	o.render()
}

// build creates the window, its controllers and the first content.
func (o *overlay) build() {
	loadCSS()

	w := o.window
	reuse := w != nil
	if !reuse {
		w = gtk.NewApplicationWindow(o.app)
		o.window = w
	}
	if o.title == "" {
		o.title = windowTitle
	}
	w.SetTitle(o.title)
	w.SetDecorated(false)
	// Not resizable: GTK then asks for a fixed size, which Hyprland floats
	// even without a window rule.
	w.SetResizable(false)
	w.AddCSSClass("pricerth")

	keys := gtk.NewEventControllerKey()
	pinKeyDown := false
	keys.ConnectKeyReleased(func(keyval, keycode uint, state gdk.ModifierType) {
		if keyval == gdk.KEY_F2 {
			pinKeyDown = false
		}
	})
	// Capture Find keystrokes before a focused button consumes Enter or Space.
	palette := gtk.NewEventControllerKey()
	palette.SetPropagationPhase(gtk.PhaseCapture)
	palette.ConnectKeyPressed(func(keyval, keycode uint, state gdk.ModifierType) bool {
		if state&chordMods == 0 {
			if keyval == gdk.KEY_Escape && o.vm.desk.open && o.vm.renderPage() == "Plan" && o.vm.target.previewTab != "" {
				o.vm.target.previewTab = ""
				o.vm.redraw()
				return true
			}
			if keyval == gdk.KEY_Escape && o.cancelDrag != nil {
				o.cancelDrag()
				return true
			}
			if keyval == gdk.KEY_Escape && o.vm.benchKey(27) {
				return true
			}
			if o.vm.renderPage() == "Sandbox" && o.vm.desk.open {
				switch w.Focus().(type) {
				case *gtk.Entry, *gtk.Text:
				default:
					k := int(keyval)
					if keyval == gdk.KEY_Return || keyval == gdk.KEY_KP_Enter {
						k = 13
					}
					if o.vm.benchKey(k) {
						return true
					}
				}
			}
			if keyval == gdk.KEY_F1 {
				o.vm.toggleCommands()
				return true
			}
			if o.vm.desk.find.active {
				k := rune(keyval)
				switch keyval {
				case gdk.KEY_Return, gdk.KEY_KP_Enter:
					k = 13
				case gdk.KEY_Escape:
					k = 27
				case gdk.KEY_BackSpace:
					k = 8
				case gdk.KEY_Up:
					k = -1
				case gdk.KEY_Down:
					k = -2
				}
				if o.vm.commandKey(k) {
					return true
				}
			}
		}
		return false
	})
	w.AddController(palette)
	keys.ConnectKeyPressed(func(keyval, keycode uint, state gdk.ModifierType) bool {
		if o.vm.home && keyval == gdk.KEY_Escape && state&chordMods == 0 {
			o.vm.cancelKeyTest()
			o.window.SetVisible(false)
			return true
		}
		if keyval >= gdk.KEY_F4 && keyval <= gdk.KEY_F6 && state&chordMods == 0 {
			return o.vm.workspaceKey(int(keyval - gdk.KEY_F4))
		}
		if keyval == gdk.KEY_F3 && state&chordMods == 0 {
			o.vm.toggleWorkspace()
			return true
		}
		if o.vm.desk.open {
			if keyval == gdk.KEY_Escape && state&chordMods == 0 {
				if v := o.targetView; v != nil {
					if o.vm.target.editing != "" {
						o.vm.target.editing = ""
						o.refreshGoalLists()
						return true
					}
					if v.search.Text() != "" {
						v.search.SetText("")
						return true
					}
				}
				o.vm.toggleWorkspace()
				return true
			}
			return false
		}
		if keyval == gdk.KEY_F2 && state&chordMods == 0 {
			if !pinKeyDown {
				pinKeyDown = true
				o.command(keyPin, "")
			}
			return true
		}
		if o.vm.Panel == panelTargets {
			if keyval == gdk.KEY_Escape && state&chordMods == 0 {
				if o.vm.target.editing != "" {
					o.vm.target.editing = ""
					o.refreshGoalLists()
					return true
				}
				if v := o.targetView; v != nil && v.search.Text() != "" {
					v.search.SetText("")
					return true
				}
				o.togglePanel(panelTargets)
				return true
			}
			// While the search is open, letters and digits belong to the
			// text field. Even a partially typed word must not open Trade.
			return false
		}
		return o.command(keyAction(keyval, state))
	})
	w.AddController(keys)

	// The pointer over the window: a tooltip kept across a render needs
	// it, and closes when the pointer leaves its row (view_tip.go).
	pointer := gtk.NewEventControllerMotion()
	pointer.ConnectEnter(o.pointerMoved)
	pointer.ConnectMotion(o.pointerMoved)
	pointer.ConnectLeave(o.pointerLeft)
	w.AddController(pointer)

	click := gtk.NewGestureClick()
	click.SetButton(gdk.BUTTON_SECONDARY) // right-click closes; other buttons only reach widgets
	click.ConnectReleased(func(nPress int, x, y float64) {
		if !o.vm.benchKey(27) {
			o.dismiss()
		}
	})
	w.AddController(click)

	var disconnectLayout func()
	watchLayout := func() {
		if disconnectLayout != nil {
			disconnectLayout()
		}
		surface := gdk.BaseSurface(w.Surface())
		handler := surface.ConnectLayout(func(width, height int) { o.sizeChanged(width, height) })
		disconnectLayout = func() { surface.HandlerDisconnect(handler) }
	}
	realize := w.ConnectRealize(watchLayout)
	if w.Realized() {
		watchLayout()
	}
	if o.release != nil {
		request := w.ConnectCloseRequest(func() bool { o.close(); return true })
		// The controllers and child widgets hold callbacks into this overlay.
		// Break the cycle before destroying a resident window.
		o.detach = func() {
			w.HandlerDisconnect(request)
			w.HandlerDisconnect(realize)
			if disconnectLayout != nil {
				disconnectLayout()
			}
			w.RemoveController(keys)
			w.RemoveController(palette)
			w.RemoveController(pointer)
			w.RemoveController(click)
			o.clearContent()
			w.SetChild(nil)
		}
	}

	// Desktop sessions without compositor geometry still need a limit in
	// logical pixels, especially with larger text and scaled displays.
	if !o.place.haveArea && o.opts.DemoPNG == "" {
		o.place.area, o.place.haveArea = displayArea(o.place.anchorX, o.place.anchorY)
	}
	o.motion = o.opts.DemoPNG == "" && animationsEnabled()
	if o.vm.Done && o.opts.StartDetails && o.vm.togglePanel(panelDetails) {
		// ShowError: no final result will come to open it (cmd/uidemo).
		o.panelOpened.Store(true)
	}
	o.mousePaused.Store(o.vm.pinned)
	o.render()
	if reuse {
		w.SetVisible(true)
	} else {
		w.Present()
	}
	if o.opts.DemoPNG != "" {
		switch {
		case o.opts.DemoPNGAt > 0:
			o.schedulePNG(o.opts.DemoPNGAt)
		case o.vm.Done: // ShowError: no final result will come
			o.schedulePNG(300 * time.Millisecond)
		}
	}

	go o.placer(reuse)
	if o.vm.live != nil {
		return
	}
	o.watchMouse()
	if o.opts.AutoClose > 0 {
		glib.TimeoutAdd(uint(o.opts.AutoClose/time.Millisecond), func() bool {
			if o.closed.Load() {
				return false
			}
			if o.vm.holdTimer() || time.Since(o.resumed) < o.opts.AutoClose {
				return true
			}
			o.close()
			return false
		})
	}
}

// Recheck on the main loop in case the pin was pressed after a mouse
// movement was queued.
func (o *overlay) dismiss() {
	if !o.vm.pinned {
		o.close()
	}
}

// close closes the overlay; safe to call more than once. Main loop only.
func (o *overlay) close() {
	o.finish(false)
}

func (o *overlay) finish(keepWindow bool) {
	if o.closed.Swap(true) {
		return
	}
	if o.vm != nil {
		o.vm.saveDraft()
	}
	if o.cancel != nil {
		o.cancel()
	}
	o.armTip() // a pending tooltip never opens on the closed overlay
	o.hideTip()
	if o.release != nil {
		o.release()
		o.release = nil
		if o.detach != nil {
			o.detach()
			o.detach = nil
		}
		o.afterLayout, o.targetView, o.tipParent = nil, nil, nil
		if !keepWindow {
			o.window.Destroy()
		}
		o.dragHandle = nil
		o.pinButton, o.window, o.tipRow, o.demoRow = nil, nil, nil, nil
		return
	}
	if o.window != nil {
		o.window.Close()
	}
	if o.app != nil {
		o.app.Quit()
	}
}

// ---- placement ----

// sizeEvent is a surface size for the placer; Final is set when it was laid
// out after the final result was applied, Panel when a panel had been opened.
type sizeEvent struct {
	Size  [2]int
	Final bool
	Panel bool
}

// sizeChanged hands a new surface size to the placer (latest wins). Main loop
// only.
func (o *overlay) sizeChanged(w, h int) {
	sz := [2]int{w, h}
	if sz == o.lastSize {
		return // relayout without a resize
	}
	o.lastSize = sz
	o.debugf("surface size %dx%d", w, h)
	// final is read here, on the main loop, so it says whether this size was
	// laid out after the final result was applied.
	ev := sizeEvent{Size: sz, Final: o.finalSeen.Load(), Panel: o.panelOpened.Load()}
	select {
	case o.sizes <- ev:
	default:
		select {
		case <-o.sizes:
		default:
		}
		o.sizes <- ev
	}
}

// placer moves the window to the cursor (or fixed position), clamped to the
// monitor, focuses it, and puts it back in place whenever it changes size.
func (o *overlay) placer(reuse bool) {
	if o.hypr == nil {
		return
	}
	pid := os.Getpid()
	c, ok := o.hypr.waitForWindow(pid, 2*time.Second)
	if !ok || o.closed.Load() {
		o.debugf("overlay window not found in hyprctl clients; not positioning")
		return
	}
	sel := addressSelector(c.Address)
	o.reconcile(sel, pid, c)
	// Focus so Esc reaches the overlay.
	if o.closed.Load() {
		return
	}
	if !reuse {
		if err := o.hypr.focusWindow(sel); err != nil {
			o.debugf("focus: %v", err)
		}
	}
	for {
		select {
		case ev := <-o.sizes:
			// Hyprland applies the new size on the client's next commit and
			// keeps a floating window's centre when it resizes, so let it
			// settle, then move the window back to where it belongs.
			time.Sleep(40 * time.Millisecond)
			select {
			case ev = <-o.sizes: // a newer size replaces it (its Final is the newer one)
			default:
			}
			if o.closed.Load() {
				return
			}
			if ev.Panel {
				o.sticky.panelOpened()
			}
			o.useSticky = o.sticky.step(ev.Final)
			o.setPlacedSticky(o.useSticky)
			if c, ok := o.hypr.client(pid); ok {
				o.reconcile(sel, pid, c)
			}
		case <-time.After(250 * time.Millisecond):
			if o.closed.Load() {
				return
			}
			// The final result laid out at the same size: no size event, so the
			// current size is the final placement. Wait until the final layout
			// has had time to report a size change, so a tick that lands between
			// applyFinal and its layout event does not stick at the old size.
			if act, sticky := o.sticky.idle(finalSettled(o.finalSeen.Load(), o.finalAt.Load(), time.Now(), len(o.sizes))); act {
				o.useSticky = sticky
				o.setPlacedSticky(sticky)
				if c, ok := o.hypr.client(pid); ok {
					o.reconcile(sel, pid, c)
				}
			}
		}
	}
}

// Hyprland keeps the centre of a floating window on resize. Remove that
// offset before deciding if its owner also moved it, allowing for rounding.
func draggedPosition(before rect, c clientWindow) (int, int, bool) {
	x := c.At[0] + (c.Size[0]-before.W)/2
	y := c.At[1] + (c.Size[1]-before.H)/2
	if c.At == [2]int{before.X, before.Y} || x >= before.X-1 && x <= before.X+1 && y >= before.Y-1 && y <= before.Y+1 {
		return before.X, before.Y, false
	}
	return x, y, true
}

// reconcile moves the window to its target position for its current size and
// re-checks, since the compositor may still be applying a resize.
func (o *overlay) reconcile(sel string, pid int, c clientWindow) {
	if old, ok, _, _, _ := o.windowState(); ok && o.mousePaused.Load() && o.dock.Load() == 0 {
		if x, y, moved := draggedPosition(old, c); moved {
			p := o.place
			p.fixed, p.anchorX, p.anchorY = true, x, y
			if ms, err := o.hypr.monitors(); err == nil {
				p.area, p.haveArea = monitorFor(ms, x+old.W/2, y+old.H/2)
			}
			o.moved = &p
		}
	}
	for attempt := 0; attempt < 3 && !o.closed.Load(); attempt++ {
		o.setWinRect(c)
		var x, y int
		if dock := int(o.dock.Load()); dock > 0 && o.place.haveArea {
			x, y = dockPosition(o.place.area, dock, c.Size[0], c.Size[1])
		} else if o.moved != nil {
			x, y = o.moved.target(c.Size[0], c.Size[1])
		} else if o.useSticky {
			// Placed already: keep the top-left (not c.At: Hyprland keeps a
			// resized window's centre), only clamp into the monitor.
			x, y = o.place.stickyTarget(o.lastX, o.lastY, c.Size[0], c.Size[1])
		} else {
			x, y = o.place.target(c.Size[0], c.Size[1])
		}
		o.lastX, o.lastY = x, y
		if c.At[0] == x && c.At[1] == y {
			return
		}
		if err := o.hypr.moveWindow(sel, x, y); err != nil {
			o.debugf("move: %v", err)
			return
		}
		time.Sleep(30 * time.Millisecond)
		var ok bool
		if c, ok = o.hypr.client(pid); !ok {
			return
		}
	}
}

// setWinRect records the window's current rectangle.
func (o *overlay) setWinRect(c clientWindow) { o.setWinRectAt(c, time.Now()) }

// setWinRectAt records the window's rectangle as seen at now. A shrink is
// recorded only once placement is sticky: before that the window follows the
// cursor and nothing closed under the pointer.
func (o *overlay) setWinRectAt(c clientWindow, now time.Time) {
	r := rect{c.At[0], c.At[1], c.Size[0], c.Size[1]}
	o.winMu.Lock()
	if !o.haveWin || r != o.winRect {
		// Keep the rectangle from before a burst of changes (resize, then the
		// placer's moves), not the intermediate ones.
		if o.haveWin && (!o.havePrev || now.Sub(o.changedAt) >= graceAfterMove) {
			o.prevRect, o.havePrev = o.winRect, true
		}
		// A grow keeps the area: it is forgotten once the cursor is inside
		// the grown window (shrunkArea), not while it is still outside.
		if o.haveWin && o.placedStuck {
			o.shrunk, o.haveShrunk = shrinkArea(o.shrunk, o.haveShrunk, o.winRect, r)
		}
		o.changedAt = now
	}
	o.winRect = r
	o.haveWin = true
	o.winMu.Unlock()
}

// setPlacedSticky records whether the placer places sticky (placer goroutine).
func (o *overlay) setPlacedSticky(v bool) {
	o.winMu.Lock()
	o.placedStuck = v
	o.winMu.Unlock()
}

// windowState is the window rectangle, the one before its last change and the
// time since it changed.
func (o *overlay) windowState() (win rect, haveWin bool, prev rect, havePrev bool, since time.Duration) {
	return o.windowStateAt(time.Now())
}

func (o *overlay) windowStateAt(now time.Time) (win rect, haveWin bool, prev rect, havePrev bool, since time.Duration) {
	o.winMu.Lock()
	defer o.winMu.Unlock()
	return o.winRect, o.haveWin, o.prevRect, o.havePrev, now.Sub(o.changedAt)
}

// settleTime is how long the window's rectangle must stay unchanged before a
// cursor inside it counts as being in the window: Hyprland re-centres a
// resized floating window before the placer moves it back (about 40 ms
// later), and a cursor inside that passing rectangle, still or jittering,
// has not entered the window.
const settleTime = 300 * time.Millisecond

// shrunkArea is the area the window covered before it shrank. It is
// forgotten once the cursor (x, y) is inside the window and the window has
// not changed for settleTime (since is the time since it last changed),
// whether the cursor moved or not; a window that grew forgets it the same
// way, its first rectangle possibly being Hyprland's re-centred one. While
// the cursor is outside the window the area stays.
func (o *overlay) shrunkArea(x, y int, since time.Duration) (rect, bool) {
	o.winMu.Lock()
	defer o.winMu.Unlock()
	if o.haveShrunk && o.haveWin && since >= settleTime && o.winRect.contains(x, y) {
		o.shrunk, o.haveShrunk = rect{}, false
	}
	return o.shrunk, o.haveShrunk
}

// cursorAt is the cursor at a watchMouse tick; Have is false before the first.
type cursorAt struct {
	X, Y int
	Have bool
}

// mouseInput is the close decision's input for the cursor at (x, y) at now;
// prev is the cursor at the previous tick.
func (o *overlay) mouseInput(x, y int, prev cursorAt, now time.Time) closeInput {
	win, haveWin, prevRect, havePrev, since := o.windowStateAt(now)
	shrunk, haveShrunk := o.shrunkArea(x, y, since)
	return closeInput{
		CX: x, CY: y, PrevCX: prev.X, PrevCY: prev.Y, HavePrevCursor: prev.Have,
		StartX: o.startX, StartY: o.startY, Win: win, HaveWin: haveWin,
		Prev: prevRect, HavePrev: havePrev, SinceChange: since,
		Shrunk: shrunk, HaveShrunk: haveShrunk, Dist: o.opts.CloseDistance,
	}
}

// ---- closing ----

// watchMouse closes the overlay once the cursor is outside both the radius
// around where the overlay opened and the overlay's window grown by that
// radius, so the overlay can be inspected with the mouse. It reads the window's
// current position every tick (the placer may still be moving it); until the
// window is known it does not close, up to a short grace period.
func (o *overlay) watchMouse() {
	if !o.opts.CloseOnMouseMove || o.hypr == nil || !o.haveStart {
		return
	}
	go func() {
		began := time.Now()
		pid := os.Getpid()
		var prev cursorAt
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			if o.closed.Load() {
				return
			}
			if o.mousePaused.Load() {
				prev = cursorAt{}
				continue
			}
			x, y, err := o.hypr.cursorPos()
			if err != nil {
				continue
			}
			if c, ok := o.hypr.client(pid); ok {
				o.setWinRect(c)
			}
			in := o.mouseInput(x, y, prev, time.Now())
			prev = cursorAt{x, y, true}
			if !in.HaveWin && time.Since(began) < 2*time.Second {
				continue
			}
			if closeDecision(in) {
				glib.IdleAdd(o.dismiss)
			}
		}
	}()
}

// ---- trade site ----

// command runs a key's command; it reports whether the key was used.
func (o *overlay) command(cmd keyCommand, unit price.Unit) bool {
	if cmd >= keyCraftFirst && cmd <= keyCraftLast {
		if !o.vm.selectCraftPage(int(cmd - keyCraftFirst)) {
			return false
		}
		o.scrollValue = 0
		o.render()
		return true
	}
	switch cmd {
	case keyClose:
		o.close()
		return true
	case keyUnit:
		o.switchUnit(unit)
		return true
	case keyPin:
		if o.vm.live != nil {
			o.vm.openLiveCopy(false)
			return true
		}
		o.vm.pinned = !o.vm.pinned
		o.mousePaused.Store(o.vm.pinned)
		o.resumed = time.Now()
		o.updatePin()
		if o.vm.Panel == panelDetails {
			o.render()
		}
		return true
	case keyListings, keyDetails, keyCrafts, keyTargets, keyFilters:
		if cmd == keyTargets && o.vm.openPlan() {
			return true
		}
		o.togglePanel(panelFor(cmd))
		return true
	case keyTradeSite:
		if safeURL(o.vm.tradeURL()) {
			o.openTradeSite()
			return true
		}
	}
	return false
}

func (o *overlay) openTradeSite() {
	o.openCheckedURL(o.vm.tradeURL())
}
func (o *overlay) openCheckedURL(u string) {
	if o.urlOpened || !safeURL(u) {
		return
	}
	o.urlOpened = true
	cmd := exec.Command("xdg-open", u)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // outlive the overlay
	if err := cmd.Start(); err != nil {
		o.debugf("xdg-open: %v", err)
	} else {
		go cmd.Wait() //nolint:errcheck // reap
	}
	if o.vm.pinned {
		glib.TimeoutAdd(500, func() bool { o.urlOpened = false; return false })
	} else {
		o.close()
	}
}

// label makes a left-aligned label with CSS classes.
func label(text string, classes ...string) *gtk.Label {
	l := gtk.NewLabel(text)
	l.SetXAlign(0)
	for _, c := range classes {
		if c != "" {
			l.AddCSSClass(c)
		}
	}
	return l
}

var cssLoaded bool

func loadCSS() {
	if cssLoaded {
		return
	}
	cssLoaded = true
	provider := gtk.NewCSSProvider()
	provider.LoadFromString(cssStyle)
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), provider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
}

// finalLayoutGrace is how long after the final result the placer waits for
// the final layout's size event before treating the current size as final.
const finalLayoutGrace = 200 * time.Millisecond

// finalSettled reports whether the final result was applied at least
// finalLayoutGrace ago and no size event is waiting.
func finalSettled(seen bool, atNano int64, now time.Time, pending int) bool {
	return seen && pending == 0 && now.Sub(time.Unix(0, atNano)) >= finalLayoutGrace
}

func runUI(vm *viewModel, updates <-chan price.Update, final <-chan *price.Result, opts Options) {
	defer claimDefault()()
	registerFonts(opts.Debug)
	o := newOverlay(vm, opts)
	o.bindModel()
	if updates == nil && final == nil {
		o.run(nil)
		return
	}
	o.run(func() { go o.consume(updates, final) })
}

func (o *overlay) bindModel() {
	vm := o.vm
	vm.workCtx, vm.openTargets = o.ctx, o.startTargets
	vm.startAdvice = o.startCrafts
	vm.requestFilters = func(reset bool) {
		if reset {
			vm.filters.reset()
		}
		o.applyFilters()
	}
	vm.stopPlan = func() {
		if o.targetCancel != nil {
			o.targetCancel()
		}
	}
	vm.browse = o.openCheckedURL
	if vm.openOffer == nil {
		vm.openOffer = func(c Check) {
			child := newOverlay(c.model(), c.Options)
			child.app = o.app
			child.title = fmt.Sprintf("%s · offer %d", windowTitle, time.Now().UnixNano())
			if child.hypr != nil {
				child.hypr.title = child.title
			}
			child.release = func() {}
			child.bindModel()
			child.build()
			go child.consume(c.Updates, c.Final)
		}
	}
	vm.post = func(f func()) {
		glib.IdleAdd(func() {
			if !o.closed.Load() {
				f()
			}
		})
	}
	vm.redraw = func() {
		if !o.closed.Load() {
			o.mousePaused.Store(vm.pinned)
			o.resumed = time.Now()
			o.render()
		}
	}
	vm.solve = o.solveGoals
	vm.refresh = func() { o.refreshTargets(true) }
}
