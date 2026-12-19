//go:build !windows

package ui

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"pricerth/internal/deskenv"
	"pricerth/internal/project"
	"pricerth/internal/runeshape"
)

// DesktopCommand is submitted by a local shortcut, the tray or a CLI client.
// Only an explicit check asks for clipboard input.
type DesktopCommand struct {
	AlertID      uint64
	Action, Text string
}

type desktop struct {
	runes       *runeLayer
	reopen      Reopen
	links       projectWindows
	app         *gtk.Application
	windows     []*overlay
	check       func(context.Context, string, func(Check))
	capture     func() (string, error)
	copying     sync.Mutex
	pending     context.CancelFunc
	serial      uint64
	paused      bool
	stopped     bool
	closedCount uint64
	collecting  atomic.Bool
}

// RunDesktop holds the GTK loop even when the last window has closed.
func RunDesktop(commands <-chan DesktopCommand, reopen Reopen, check func(context.Context, string, func(Check)), capture func() (string, error)) int {
	registerFonts(false)
	d := &desktop{reopen: reopen, app: gtk.NewApplication(appID, gio.ApplicationNonUnique), check: check, capture: capture}
	done := make(chan struct{})
	defer close(done)
	d.app.ConnectActivate(func() {
		d.app.Hold()
		loadCSS()
		d.watchRunes(runeshape.Automatic)
		go func() {
			for {
				select {
				case command, ok := <-commands:
					if !ok {
						glib.IdleAdd(d.stop)
						return
					}
					glib.IdleAdd(func() { d.command(command) })
				case <-done:
					return
				}
			}
		}()
	})
	return d.app.Run(nil)
}

func (d *desktop) stop() {
	if d.stopped {
		return
	}
	d.stopped = true
	d.stopRunes()
	if d.pending != nil {
		d.pending()
	}
	for _, o := range slices.Clone(d.windows) {
		o.close()
	}
	d.app.Quit()
}

func (d *desktop) prices() *overlay {
	for _, w := range d.windows {
		if w.vm.live != nil {
			return w
		}
	}
	return nil
}

func (d *desktop) command(c DesktopCommand) {
	if d.stopped {
		return
	}
	switch c.Action {
	case "quit":
		d.stop()
	case "runeshapes":
		if !d.paused {
			d.toggleRunes()
		}
	case "pause":
		d.stopRunes()
		d.paused = true
		if d.pending != nil {
			d.pending()
			d.pending = nil
		}
	case "resume":
		if d.paused {
			d.watchRunes(runeshape.Automatic)
		}
		d.paused = false
	case "prices":
		if w := d.prices(); w != nil {
			w.window.Present()
		} else {
			d.present(0, Check{}, func() {}, true)
		}
	case "home":
		for _, o := range d.windows {
			if o.vm.home {
				o.vm.readSessions()
				o.vm.focusAlert(c.AlertID)
				o.render()
				o.window.Present()
				return
			}
		}
		home := HomeCheck()
		home.Options.AlertID = c.AlertID
		d.present(0, home, func() {}, false)
	case "hide":
		if d.runes != nil {
			d.watchRunes(runeshape.Dismissed)
		}
		if d.pending != nil {
			d.pending()
			d.pending = nil
		}
		for _, o := range d.windows {
			o.hide()
		}
	case "workspace":
		// Restore every pinned window. Preserve the active page and editor.
		restored := false
		for _, o := range d.windows {
			if !o.vm.home && (o.vm.pinned || o.vm.desk.open) {
				o.window.Present()
				restored = true
			}
		}
		if !restored && len(d.windows) == 0 {
			d.command(DesktopCommand{Action: "home"})
		}
		if !restored && len(d.windows) > 0 {
			o := d.windows[len(d.windows)-1]
			if !o.vm.desk.open {
				o.vm.toggleWorkspace()
			}
			o.window.Present()
		}
	case "check", "open":
		if c.Action == "check" && (d.paused || d.links.consumeShortcutTest()) {
			return
		}
		d.request(c)
	}
}

// Pinned items and workspaces own their context until explicitly closed.
// Only the newest pending capture can create another window.
func (d *desktop) request(c DesktopCommand) {
	if d.pending != nil {
		d.pending()
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.pending = cancel
	d.serial++
	id := d.serial
	for _, o := range slices.Clone(d.windows) {
		if !o.vm.pinned && !o.vm.desk.open {
			o.close()
		} else if c.Action == "check" && o.window.IsActive() {
			// Let the game regain focus, retaining the workspace in the tray.
			o.hide()
		}
	}
	deliver := func(ch Check) {
		glib.IdleAdd(func() {
			if ctx.Err() != nil || d.stopped || id != d.serial {
				cancel()
				return
			}
			d.pending = nil
			if c.Action == "check" && !gameStillActive() {
				cancel()
				return
			}
			d.present(id, ch, cancel, d.prices() != nil)
		})
	}
	go func() {
		text := c.Text
		if c.Action == "check" {
			d.copying.Lock()
			if ctx.Err() != nil {
				d.copying.Unlock()
				return
			}
			var err error
			text, err = d.capture()
			d.copying.Unlock()
			if err != nil {
				deliver(Check{Err: err})
				return
			}
		}
		if ctx.Err() == nil {
			d.check(ctx, text, deliver)
		}
	}()
}

func (o *overlay) rememberPosition() {
	if o.wm == nil {
		return
	}
	if c, ok := o.wm.client(os.Getpid()); ok {
		o.setWinRect(c)
	}
}

func (o *overlay) hide() {
	if o.vm.live != nil {
		o.rememberPosition()
	}
	o.vm.cancelKeyTest()
	o.window.SetVisible(false)
}

func (d *desktop) present(id uint64, c Check, cancel context.CancelFunc, live bool) {
	o := newOverlay(c.model(), c.Options)
	o.app = d.app
	o.title = fmt.Sprintf("%s · %d", windowTitle, id)
	if live {
		o.title = "Pricerth · Price checks"
		var previous *viewModel
		if old := d.prices(); old != nil {
			// Hand over the native surface only. Retiring the old controllers
			// and jobs also fences off any updates waiting on the GTK loop.
			old.rememberPosition()
			previous, o.window, o.place = old.vm, old.window, old.place
			if r, ok, _, _, _ := old.windowState(); ok && o.wm != nil {
				o.place.fixed, o.place.anchorX, o.place.anchorY = true, r.X, r.Y
				if ms, err := o.wm.monitors(); err == nil {
					o.place.area, o.place.haveArea = monitorFor(ms, r.X+r.W/2, r.Y+r.H/2)
				}
			}
			old.finish(true)
		}
		o.vm.followChecks(c.Options, previous)
	}
	o.vm.openOffer = func(copy Check) { d.present(uint64(time.Now().UnixNano()), copy, func() {}, false) }
	if d.reopen != nil && !c.Options.Practice {
		o.vm.priceKey = func() (string, bool) { return shortcutName(), d.paused }
		o.vm.desk.items.open = func(w project.WorkItem) {
			ctx, stop := context.WithCancel(context.Background())
			d.present(uint64(time.Now().UnixNano()), d.reopen(ctx, w), stop, false)
		}
	}
	if c.Home {
		o.vm.windows = func() []formRow {
			var rows []formRow
			for _, w := range d.windows {
				if w == o || w.vm.live != nil {
					continue
				}
				name := w.vm.band().Title
				if w.vm.desk.open {
					name += " · " + w.vm.desk.page
				}
				rows = append(rows, buttons(button(name, func() {
					if !w.closed.Load() {
						w.window.Present()
					}
				})))
			}
			return rows
		}
	}
	if o.wm != nil {
		o.wm.setTitle(o.title)
	}
	d.links.join(o.vm, func() { o.window.Present() })
	o.vm.retireCompanion = o.close
	o.release = func() {
		o.vm.leave()
		cancel()
		d.windows = slices.DeleteFunc(d.windows, func(w *overlay) bool { return w == o })
		// Nested GTK widgets release their C children across successive Go
		// collections. Their native allocation size is invisible to Go's
		// pacer, so run an occasional collection off the display thread.
		d.closedCount++
		if !d.stopped && d.closedCount%8 == 0 && d.collecting.CompareAndSwap(false, true) {
			go func() { defer d.collecting.Store(false); runtime.GC() }()
		}
	}
	d.windows = append(d.windows, o)
	o.bindModel()
	o.build()
	if c.Updates != nil || c.Final != nil {
		go o.consume(c.Updates, c.Final)
	}
}

func gameFocused(class, title string) bool {
	switch strings.ToLower(strings.TrimSpace(class)) {
	case "steam_app_2694490", "pathofexile.exe", "pathofexilesteam.exe", "pathofexile_x64.exe", "pathofexile_x64steam.exe", "pathofexile2.exe":
		return true
	}
	return strings.EqualFold(class, "wine") && strings.EqualFold(strings.TrimSpace(title), "Path of Exile 2")
}

// A closed overlay can briefly own focus, even after GTK destroys it.
// Never send Ctrl+C to a terminal or a workbench during that transition.
func WaitForGame() error {
	deadline := time.Now().Add(endTimeout)
	for time.Now().Before(deadline) {
		w, err := activeWindow(min(time.Until(deadline), 150*time.Millisecond))
		if err != nil {
			return fmt.Errorf("cannot verify the game window: %w", err)
		}
		if gameFocused(w.Class, w.Title) {
			return nil
		}
		if w.Class != "" && w.Class != appID {
			break
		}
		time.Sleep(endPoll)
	}
	return fmt.Errorf("focus Path of Exile 2 and press the shortcut again")
}

// A first league lookup can finish after the player switches applications.
func gameStillActive() bool {
	w, err := activeWindow(150 * time.Millisecond)
	return err == nil && gameFocused(w.Class, w.Title)
}

// shortcutName names the price shortcut in the setup page: the Hyprland
// binding, or a desktop shortcut running `pricerth check` elsewhere.
func shortcutName() string {
	if deskenv.X11() {
		return "desktop shortcut"
	}
	return "Hyprland binding"
}
