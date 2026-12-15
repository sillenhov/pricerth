package ui

import (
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
	"github.com/diamondburned/gotk4/pkg/pango"

	"pricerth/internal/price"
)

// appID is also the Wayland app_id, i.e. the Hyprland window class.
const appID = "com.pricerth.overlay"

// windowTitle is the overlay's window title.
const windowTitle = "pricerth"

// overlayWidth is the minimum content width, so the window does not change
// width as rows arrive.
const overlayWidth = 360

// overlayWideWidth is the width while the listings are shown (the maximum).
const overlayWideWidth = 420

// listingsMaxHeight is the height above which the listings scroll.
const listingsMaxHeight = 260

// overlay is one overlay window. vm and the widgets are only touched on the
// GTK main loop.
type overlay struct {
	opts  Options
	vm    *viewModel
	hypr  *hyprland // nil when not running under Hyprland
	place placement

	startX, startY int  // cursor position when the overlay opened
	haveStart      bool // startX/startY are valid

	app         *gtk.Application
	window      *gtk.ApplicationWindow
	tradeButton *gtk.Button

	winMu     sync.Mutex
	winRect   rect // the window's last known rectangle (placer / watchMouse)
	haveWin   bool
	prevRect  rect // the rectangle before the last change
	havePrev  bool
	changedAt time.Time // when winRect last changed

	finalSeen atomic.Bool  // the final result has been applied (main loop)
	finalAt   atomic.Int64 // when finalSeen was set (UnixNano)
	sticky    stickyState  // placer goroutine only
	useSticky bool         // reconcile places sticky (placer goroutine only)
	lastX     int          // top-left the placer last targeted (placer only)
	lastY     int

	sizes     chan sizeEvent // surface sizes for the placer goroutine
	lastSize  [2]int         // last size sent on sizes (main loop only)
	closed    atomic.Bool
	urlOpened bool
}

func newOverlay(vm *viewModel, opts Options) *overlay {
	if opts.CloseDistance <= 0 {
		opts.CloseDistance = DefaultCloseDistance
	}
	o := &overlay{opts: opts, vm: vm, sizes: make(chan sizeEvent, 1)}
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
		o.vm.setUnit(o.opts.StartUnit)
	}
	if o.opts.StartListings && o.vm.hasListings() {
		o.vm.ListingsOpen = true
	}
	o.render()
	if o.opts.DemoPNG != "" {
		glib.TimeoutAdd(300, func() bool {
			if err := o.savePNG(o.opts.DemoPNG); err != nil {
				fmt.Fprintln(os.Stderr, "pricerth/ui: png:", err)
			}
			o.close()
			return false
		})
	}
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
	_, w, _, _ := cw.Measure(gtk.OrientationHorizontal, -1)
	_, h, _, _ := cw.Measure(gtk.OrientationVertical, w)
	if w <= 0 || h <= 0 {
		return fmt.Errorf("content has no size (%dx%d)", w, h)
	}
	cw.Allocate(w, h, -1, nil)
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

// switchUnit shows every amount in u (no-op without rates). Main loop only.
func (o *overlay) switchUnit(u price.Unit) {
	if o.vm.setUnit(u) {
		o.render()
	}
}

func (o *overlay) toggleListings() {
	if o.vm.toggleListings() {
		o.render()
	}
}

// build creates the window, its controllers and the first content.
func (o *overlay) build() {
	loadCSS()

	w := gtk.NewApplicationWindow(o.app)
	o.window = w
	w.SetTitle(windowTitle)
	w.SetDecorated(false)
	// Not resizable: GTK then asks for a fixed size, which Hyprland floats
	// even without a window rule.
	w.SetResizable(false)
	w.AddCSSClass("pricerth")

	keys := gtk.NewEventControllerKey()
	keys.ConnectKeyPressed(func(keyval, keycode uint, state gdk.ModifierType) bool {
		cmd, unit := keyAction(keyval)
		switch cmd {
		case keyClose:
			o.close()
			return true
		case keyUnit:
			o.switchUnit(unit)
			return true
		case keyListings:
			o.toggleListings()
			return true
		case keyTradeSite:
			if o.vm.Done && o.vm.TradeURL != "" {
				o.openTradeSite()
				return true
			}
		}
		return false
	})
	w.AddController(keys)

	click := gtk.NewGestureClick()
	click.SetButton(gdk.BUTTON_SECONDARY) // right-click closes; other buttons only reach widgets
	click.ConnectReleased(func(nPress int, x, y float64) { o.close() })
	w.AddController(click)

	w.ConnectRealize(func() {
		surface := gdk.BaseSurface(w.Surface())
		surface.ConnectLayout(func(width, height int) { o.sizeChanged(width, height) })
	})

	o.render()
	w.Present()

	go o.placer()
	o.watchMouse()
	if o.opts.AutoClose > 0 {
		glib.TimeoutAdd(uint(o.opts.AutoClose/time.Millisecond), func() bool {
			o.close()
			return false
		})
	}
}

// close closes the overlay; safe to call more than once. Main loop only.
func (o *overlay) close() {
	if o.closed.Swap(true) {
		return
	}
	if o.window != nil {
		o.window.Close()
	}
	o.app.Quit()
}

// ---- placement ----

// sizeEvent is a surface size for the placer; Final is set when it was laid
// out after the final result was applied.
type sizeEvent struct {
	Size  [2]int
	Final bool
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
	ev := sizeEvent{Size: sz, Final: o.finalSeen.Load()}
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
func (o *overlay) placer() {
	if o.hypr == nil {
		return
	}
	pid := os.Getpid()
	c, ok := o.hypr.waitForWindow(pid, 2*time.Second)
	if !ok {
		o.debugf("overlay window not found in hyprctl clients; not positioning")
		return
	}
	sel := addressSelector(c.Address)
	o.reconcile(sel, pid, c)
	// Focus so Esc reaches the overlay.
	if err := o.hypr.focusWindow(sel); err != nil {
		o.debugf("focus: %v", err)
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
			o.useSticky = o.sticky.step(ev.Final)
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
				if c, ok := o.hypr.client(pid); ok {
					o.reconcile(sel, pid, c)
				}
			}
		}
	}
}

// reconcile moves the window to its target position for its current size and
// re-checks, since the compositor may still be applying a resize.
func (o *overlay) reconcile(sel string, pid int, c clientWindow) {
	for attempt := 0; attempt < 3; attempt++ {
		o.setWinRect(c)
		var x, y int
		if o.useSticky {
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
func (o *overlay) setWinRect(c clientWindow) {
	r := rect{c.At[0], c.At[1], c.Size[0], c.Size[1]}
	o.winMu.Lock()
	if !o.haveWin || r != o.winRect {
		// Keep the rectangle from before a burst of changes (resize, then the
		// placer's moves), not the intermediate ones.
		if o.haveWin && (!o.havePrev || time.Since(o.changedAt) >= graceAfterMove) {
			o.prevRect, o.havePrev = o.winRect, true
		}
		o.changedAt = time.Now()
	}
	o.winRect = r
	o.haveWin = true
	o.winMu.Unlock()
}

// windowState is the window rectangle, the one before its last change and the
// time since it changed.
func (o *overlay) windowState() (win rect, haveWin bool, prev rect, havePrev bool, since time.Duration) {
	o.winMu.Lock()
	defer o.winMu.Unlock()
	return o.winRect, o.haveWin, o.prevRect, o.havePrev, time.Since(o.changedAt)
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
		var prevX, prevY int
		havePrevCursor := false
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for range t.C {
			if o.closed.Load() {
				return
			}
			x, y, err := o.hypr.cursorPos()
			if err != nil {
				continue
			}
			if c, ok := o.hypr.client(pid); ok {
				o.setWinRect(c)
			}
			win, haveWin, prev, havePrev, since := o.windowState()
			in := closeInput{
				CX: x, CY: y, PrevCX: prevX, PrevCY: prevY, HavePrevCursor: havePrevCursor,
				StartX: o.startX, StartY: o.startY, Win: win, HaveWin: haveWin,
				Prev: prev, HavePrev: havePrev, SinceChange: since, Dist: o.opts.CloseDistance,
			}
			prevX, prevY, havePrevCursor = x, y, true
			if !haveWin && time.Since(began) < 2*time.Second {
				continue
			}
			if closeDecision(in) {
				glib.IdleAdd(o.close)
				return
			}
		}
	}()
}

// ---- trade site ----

// safeURL reports whether u may be handed to xdg-open.
func safeURL(u string) bool {
	return strings.HasPrefix(u, "https://") && !strings.ContainsAny(u, " \n\r\t")
}

func (o *overlay) openTradeSite() {
	u := o.vm.TradeURL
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
	o.close()
}

// ---- rendering ----

// render replaces the window content with a fresh widget tree built from vm.
func (o *overlay) render() {
	vm := o.vm
	root := gtk.NewBox(gtk.OrientationVertical, 0)
	root.AddCSSClass("overlay")
	width := overlayWidth
	if vm.ListingsOpen {
		width = overlayWideWidth
	}
	root.SetSizeRequest(width, -1)

	root.Append(o.header())

	body := gtk.NewBox(gtk.OrientationVertical, 6)
	body.AddCSSClass("body")
	switch {
	case vm.Error != "":
		msg := label(vm.Error, "error-text")
		msg.SetWrap(true)
		msg.SetWrapMode(pango.WrapWordChar)
		msg.SetMaxWidthChars(44)
		body.Append(msg)
	case vm.Done:
		body.Append(o.headline())
	default:
		status := gtk.NewBox(gtk.OrientationHorizontal, 8)
		status.AddCSSClass("status")
		sp := gtk.NewSpinner()
		sp.Start()
		status.Append(sp)
		status.Append(label("checking prices…", "status-text"))
		body.Append(status)
	}

	if len(vm.Rows) > 0 {
		body.Append(o.sourceGrid())
	}

	if vm.hasListings() {
		body.Append(o.listings())
	}

	if len(vm.Warnings) > 0 {
		warn := gtk.NewBox(gtk.OrientationVertical, 2)
		warn.AddCSSClass("warnings")
		for _, s := range vm.Warnings {
			l := label("⚠ "+s, "warning")
			l.SetWrap(true)
			l.SetWrapMode(pango.WrapWordChar)
			l.SetMaxWidthChars(52)
			warn.Append(l)
		}
		body.Append(warn)
	}

	o.tradeButton = nil
	if vm.Done && vm.Error == "" && safeURL(vm.TradeURL) {
		b := gtk.NewButtonWithLabel("Open on trade site")
		b.AddCSSClass("trade-button")
		b.SetFocusable(false) // keep key focus on the window (Esc / O)
		b.ConnectClicked(o.openTradeSite)
		o.tradeButton = b
		body.Append(b)
	}
	root.Append(body)

	root.Append(o.footer())
	o.window.SetChild(root)
}

func (o *overlay) header() gtk.Widgetter {
	vm := o.vm
	h := gtk.NewBox(gtk.OrientationVertical, 1)
	h.AddCSSClass("header")

	name := label(vm.Title, "item-name", rarityClass(vm.Rarity))
	name.SetEllipsize(pango.EllipsizeEnd)
	name.SetMaxWidthChars(34)
	name.SetTooltipText(vm.Title)
	h.Append(name)

	if vm.Subtitle != "" || len(vm.Flags) > 0 {
		line := gtk.NewBox(gtk.OrientationHorizontal, 6)
		if vm.Subtitle != "" {
			sub := label(vm.Subtitle, "item-sub")
			sub.SetEllipsize(pango.EllipsizeEnd)
			sub.SetMaxWidthChars(40)
			line.Append(sub)
		}
		for _, f := range vm.Flags {
			line.Append(label(f, "badge", "badge-"+strings.ToLower(strings.ReplaceAll(f, " ", "-"))))
		}
		h.Append(line)
	}
	return h
}

func (o *overlay) headline() gtk.Widgetter {
	vm := o.vm
	box := gtk.NewBox(gtk.OrientationVertical, 2)
	box.AddCSSClass("headline")
	if !vm.hasPrice() {
		box.Append(label("No price found", "headline-none"))
		return box
	}
	value, unit := headlineParts(vm.Headline)
	row := gtk.NewBox(gtk.OrientationHorizontal, 8)
	v := label(value, "headline-value")
	v.SetVAlign(gtk.AlignBaseline)
	row.Append(v)
	if unit != "" {
		u := label(unit, "headline-unit", "unit-"+unit)
		u.SetVAlign(gtk.AlignBaseline)
		row.Append(u)
	}
	box.Append(row)
	if eq := equivalents(vm.Headline, vm.Rates); len(eq) > 0 {
		line := gtk.NewBox(gtk.OrientationHorizontal, 4)
		line.AddCSSClass("equivalents")
		line.Append(label("≈", "equiv-sign"))
		for i, a := range eq {
			if i > 0 {
				line.Append(label("·", "equiv-sign"))
			}
			unit := a.Unit
			b := gtk.NewButtonWithLabel(a.String())
			b.AddCSSClass("flat")
			b.AddCSSClass("equiv-button")
			b.SetFocusable(false) // keep key focus on the window
			b.SetTooltipText("show prices in " + string(unit))
			b.ConnectClicked(func() { o.switchUnit(unit) })
			line.Append(b)
		}
		box.Append(line)
	}
	if vm.PerUnit != "" {
		box.Append(label(vm.PerUnit, "per-unit"))
	}

	meta := gtk.NewBox(gtk.OrientationHorizontal, 0)
	if vm.Summary != "" {
		meta.Append(label(vm.Summary, "summary"))
	}
	if ct := confidenceText(vm.Confidence); ct != "" {
		prefix := ""
		if vm.Summary != "" {
			prefix = " · "
		}
		meta.Append(label(prefix, "summary"))
		meta.Append(label(ct, "confidence", confidenceClass(vm.Confidence)))
	}
	box.Append(meta)
	if v := verdictSummary(vm.entries, vm.mine, o.opts.DemoCompare, vm.Unit, vm.Rates); v != "" {
		verdict := label(v, "verdict-summary")
		verdict.SetWrap(true)
		verdict.SetWrapMode(pango.WrapWordChar)
		verdict.SetMaxWidthChars(46)
		box.Append(verdict)
	}
	return box
}

func (o *overlay) sourceGrid() gtk.Widgetter {
	g := gtk.NewGrid()
	g.AddCSSClass("sources")
	g.SetColumnSpacing(10)
	g.SetRowSpacing(3)
	line := 0
	for _, r := range o.vm.Rows {
		dot, dotClass := "●", confidenceClass(r.Confidence)
		switch r.Status {
		case rowFailed:
			dot, dotClass = "✕", "dot-failed"
		case rowEmpty:
			dot, dotClass = "○", "dot-empty"
		}
		cells := []*gtk.Label{
			label(dot, "dot", dotClass),
			label(r.Label, "src-name"),
			label(r.Price, "src-price"),
			label(r.Detail, "src-detail"),
		}
		cells[2].SetXAlign(1)
		if r.Status == rowFailed {
			cells[3].AddCSSClass("src-error")
		}
		cells[3].SetEllipsize(pango.EllipsizeEnd)
		cells[3].SetMaxWidthChars(24)
		cells[3].SetHExpand(true)
		for col, c := range cells {
			if r.Tooltip != "" {
				c.SetTooltipText(r.Tooltip)
			}
			g.Attach(c, col, line, 1, 1)
		}
		line++
		if r.Note != "" {
			// The note is often the most useful part ("mostly listed at 1
			// Chaos Orb"): its own line under the row, wrapped, never cut.
			note := label(r.Note, "src-note")
			note.SetWrap(true)
			note.SetWrapMode(pango.WrapWordChar)
			note.SetMaxWidthChars(46)
			g.Attach(note, 1, line, 3, 1)
			line++
		}
	}
	return g
}

// listings is the toggle button and, when open, the scrollable listing rows.
func (o *overlay) listings() gtk.Widgetter {
	vm := o.vm
	box := gtk.NewBox(gtk.OrientationVertical, 4)
	box.AddCSSClass("listings")
	b := gtk.NewButtonWithLabel(listingsToggleText(len(vm.entries), vm.ListingsOpen))
	b.AddCSSClass("flat")
	b.AddCSSClass("listings-toggle")
	b.SetHAlign(gtk.AlignStart)
	b.SetFocusable(false)
	b.ConnectClicked(o.toggleListings)
	box.Append(b)
	if !vm.ListingsOpen {
		return box
	}
	if v := listingVerdict(vm.entries, vm.mine, o.opts.DemoCompare, vm.Unit, vm.Rates); v != "" {
		verdict := label(v, "listing-verdict")
		verdict.SetWrap(true)
		verdict.SetWrapMode(pango.WrapWordChar)
		verdict.SetMaxWidthChars(52)
		box.Append(verdict)
	}
	g := gtk.NewGrid()
	g.AddCSSClass("listing-grid")
	g.SetColumnSpacing(14)
	g.SetRowSpacing(3)
	// Columns: price · match · arrow · age · tag.
	head := listingHeaderFor(vm.entries)
	for col, text := range []string{head[0], head[1], "", head[2]} {
		h := label(text, "l-head")
		if col == 0 {
			h.SetXAlign(1)
			h.SetWidthChars(15)
		}
		g.Attach(h, col, 0, 1, 1)
	}
	for i, r := range listingRows(vm.entries, vm.mine, o.opts.DemoCompare, vm.Unit, vm.Rates, time.Now()) {
		line := i + 1
		value := label(r.Value, "l-value")
		value.SetXAlign(1)
		value.SetWidthChars(15)
		match := label(r.Match, "l-match", "match-"+r.MatchClass)
		arrow := label(r.Arrow, "l-arrow", "arrow-"+r.ArrowClass)
		arrow.SetXAlign(0.5)
		age := label(r.Age, "l-age")
		tag := label(r.Tag, "l-tag")
		tag.SetHExpand(true)
		tag.SetXAlign(1)
		cells := []*gtk.Label{value, match, arrow, age, tag}
		if r.Stock != "" { // bulk offers: stock instead of match + arrow
			match.SetText(r.Stock)
			match.AddCSSClass("l-stock")
			g.Attach(match, 1, line, 2, 1)
			g.Attach(value, 0, line, 1, 1)
			g.Attach(age, 3, line, 1, 1)
			g.Attach(tag, 4, line, 1, 1)
			cells = []*gtk.Label{value, match, age, tag}
		} else {
			for col, c := range cells {
				g.Attach(c, col, line, 1, 1)
			}
		}
		for _, c := range cells {
			if r.Dim {
				c.AddCSSClass("l-dim")
			}
			if r.Strike {
				c.AddCSSClass("l-strike")
			}
		}
		if vm.entries[i].Item != nil {
			entry := vm.entries[i]
			for _, c := range cells {
				c.SetHasTooltip(true)
				c.ConnectQueryTooltip(func(x, y int, keyboard bool, tip *gtk.Tooltip) bool {
					v := tooltipModelWith(o.opts.DemoCompare, entry, vm.mine, vm.Unit, vm.Rates, time.Now())
					if !v.OK {
						return false
					}
					tip.SetCustom(tooltipWidget(v))
					return true
				})
			}
		}
	}
	sw := gtk.NewScrolledWindow()
	sw.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	sw.SetPropagateNaturalHeight(true)
	sw.SetMaxContentHeight(listingsMaxHeight)
	sw.SetChild(g)
	box.Append(sw)
	if h := hiddenRowsText(hiddenRows(min(len(vm.entries), maxListingRows))); h != "" {
		box.Append(label(h, "listing-more"))
	}
	if n := o.opts.DemoTooltip; n >= 1 && n <= len(vm.entries) {
		v := tooltipModelWith(o.opts.DemoCompare, vm.entries[n-1], vm.mine, vm.Unit, vm.Rates, time.Now())
		if v.OK {
			frame := tooltipWidget(v)
			frame.AddCSSClass("tip-inline")
			box.Append(frame)
		}
	}
	return box
}

func (o *overlay) footer() gtk.Widgetter {
	f := gtk.NewBox(gtk.OrientationHorizontal, 8)
	f.AddCSSClass("footer")
	league := label(o.vm.League, "footer-text")
	league.SetHExpand(true)
	league.SetEllipsize(pango.EllipsizeEnd)
	f.Append(league)
	hint := label(footerHint(o.opts, o.vm.Done && o.vm.Error == "" && safeURL(o.vm.TradeURL)), "footer-text")
	hint.SetXAlign(1)
	f.Append(hint)
	return f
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
