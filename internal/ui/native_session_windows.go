package ui

import (
	"context"
	"fmt"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"

	"pricerth/internal/clipboard"
)

// WindowSet belongs to the calling Win32 message loop. Register one class
// per process and route callbacks by HWND, including hidden workspaces.
type WindowSet struct {
	runes         runeLayer
	PriceShortcut func() (string, bool)
	Reopen        Reopen
	links         projectWindows
	class         windowClass
	windows       []*nativeWindow
	tray          bool
}

// TestShortcut intercepts only a user-armed test, before any game lookup.
func (set *WindowSet) TestShortcut() bool { return set.links.consumeShortcutTest() }
func NewResidentWindows() (*WindowSet, error) {
	// A separate class keeps the single-shot CLI's EndPrevious from finding
	// and destroying resident windows from another process.
	return newWindowSet("Pricerth.ResidentOverlay.v1")
}

func newWindowSet(name string) (*WindowSet, error) {
	guiLock.Lock()
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(2, nil, &instance); err != nil {
		guiLock.Unlock()
		return nil, err
	}
	arrow, _, _ := loadCursor.Call(0, 32512)
	cls := windowClass{Proc: callback, Instance: uintptr(instance), Cursor: arrow, Name: wide(name)}
	cls.Size = uint32(unsafe.Sizeof(cls))
	if ok, _, err := registerClass.Call(uintptr(unsafe.Pointer(&cls))); ok == 0 {
		guiLock.Unlock()
		return nil, fmt.Errorf("register overlay: %w", err)
	}
	active = &WindowSet{class: cls}
	return active, nil
}

func (set *WindowSet) lookup(h uintptr) *nativeWindow {
	if set != nil {
		for _, w := range set.windows {
			if w.handle == h {
				return w
			}
		}
	}
	return nil
}

func (set *WindowSet) Close() {
	if set == nil || set != active {
		return
	}
	set.runes.close()
	for _, w := range slices.Clone(set.windows) {
		w.close()
	}
	unregisterClass.Call(uintptr(unsafe.Pointer(set.class.Name)), set.class.Instance)
	active = nil
	guiLock.Unlock()
}

func (w *nativeWindow) destroyed() {
	w.vm.leave()
	w.cancel()
	w.handle = 0
	w.closeFonts()
	set := w.owner
	if set != nil {
		set.windows = slices.DeleteFunc(set.windows, func(other *nativeWindow) bool { return w == other })
		set.refreshHome()
	}
}

func (w *nativeWindow) giveBackFocus() {
	if uintptr(windows.GetForegroundWindow()) == w.handle && clipboard.GameWindow(w.previousGame) {
		user.NewProc("SetForegroundWindow").Call(uintptr(w.previousGame))
	}
}

func (w *nativeWindow) show() {
	w.hidden = false
	user.NewProc("ShowWindow").Call(w.handle, 5)
	user.NewProc("SetForegroundWindow").Call(w.handle)
	w.refresh()
}

func (w *nativeWindow) hide() {
	if w.hidden {
		return
	}
	w.giveBackFocus()
	user.NewProc("ShowWindow").Call(w.handle, 0)
	w.vm.cancelKeyTest()
	w.hidden = true
}

// Game returns a verified game HWND, or the game behind our own foreground
// overlay. A shortcut typed in any other program must have no side effects.
func (set *WindowSet) Game() windows.HWND {
	h := windows.GetForegroundWindow()
	if w := set.lookup(uintptr(h)); w != nil {
		h = w.previousGame
	}
	if clipboard.GameWindow(h) {
		return h
	}
	return 0
}

// SetTrayAvailable ensures that losing the tray never strands a workspace.
func (set *WindowSet) SetTrayAvailable(available bool) {
	if set == nil || set.tray == available {
		return
	}
	set.tray = available
	for _, w := range set.windows {
		if !available && w.hidden {
			w.hidden = false
			user.NewProc("ShowWindow").Call(w.handle, 4) // SW_SHOWNOACTIVATE
		}
		w.refresh()
	}
}

func (w *nativeWindow) persistent() bool { return w.vm.pinned || w.vm.desk.open }

func (set *WindowSet) prices() *nativeWindow {
	for _, w := range set.windows {
		if w.vm.live != nil {
			return w
		}
	}
	return nil
}

// Keep the native handle and its timer, but cancel the old check and
// retire its event queue before connecting the new model.
func (w *nativeWindow) replacePrice(old *nativeWindow) {
	w.handle, w.bounds, w.anchor = old.handle, old.bounds, old.anchor
	old.destroyed()
	set := w.owner
	set.windows = append(set.windows, w)
	set.links.join(w.vm, w.show)
}

// ShowPrices is a tray action. Opening it never interacts with the game.
func (set *WindowSet) ShowPrices(parent context.Context) error {
	if w := set.prices(); w != nil {
		w.show()
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	vm := (Check{}).model()
	vm.followChecks(Options{}, nil)
	_, err := set.open(vm, ctx, cancel, nil, nil, Options{}, 0)
	if err != nil {
		cancel()
	}
	return err
}

// HideAll dismisses a temporary check and parks every persistent window.
// The listener cancels any in-flight clipboard request first.
func (set *WindowSet) HideAll() {
	set.runes.dismissed = true
	set.runes.close()
	if !set.tray {
		return
	}
	for _, w := range slices.Clone(set.windows) {
		if w.persistent() {
			w.hide()
		} else {
			w.close()
		}
	}
}

// ShowHome is independent of item checks. It is always accessible from
// the same tray action, so it needs no second entry in Workspaces.
func (set *WindowSet) ShowHome(parent context.Context) error { return set.ShowAlert(parent, 0) }
func (set *WindowSet) ShowAlert(parent context.Context, id uint64) error {
	for _, w := range set.windows {
		if w.vm.home {
			w.vm.readSessions()
			w.vm.focusAlert(id)
			w.show()
			return nil
		}
	}
	c := HomeCheck()
	ctx, cancel := context.WithCancel(parent)
	vm := c.model()
	vm.focusAlert(id)
	vm.windows = set.homeWindows
	_, err := set.open(vm, ctx, cancel, nil, nil, c.Options, 0)
	if err != nil {
		cancel()
	}
	return err
}

func (set *WindowSet) refreshHome() {
	if set == nil {
		return
	}
	for _, w := range set.windows {
		if w.vm.home && !w.hidden {
			w.refresh()
		}
	}
}

func (set *WindowSet) homeWindows() []formRow {
	var rows []formRow
	for _, w := range set.windows {
		if w.vm.home || w.vm.live != nil {
			continue
		}
		label := w.vm.band().Title
		if w.vm.desk.open {
			label += " · " + w.vm.desk.page
		} else if w.vm.pinned {
			label += " · Pinned"
		}
		rows = append(rows, buttons(button(label, func() {
			if w.handle != 0 {
				w.show()
			}
		})))
	}
	return rows
}

// PrepareHover runs after key release. Closing a quick check cancels all
// work for that item. Expanded workspaces keep their controls and workers.
func (set *WindowSet) PrepareHover(game windows.HWND) bool {
	if game == 0 || set.Game() != game {
		return false
	}
	x, y := cursor()
	focus := uintptr(windows.GetForegroundWindow())
	for _, w := range slices.Clone(set.windows) {
		if !w.persistent() {
			w.close()
		} else if set.tray && (focus == w.handle || w.bounds.contains(x, y)) {
			w.hide()
		} else {
			w.giveBackFocus()
		}
	}
	return true
}

// ShowCheck takes ownership of cancel. A delayed result must never bring
// the game or an overlay to the front after the player switches apps.
func (set *WindowSet) ShowCheck(ctx context.Context, cancel context.CancelFunc, game windows.HWND, c Check) error {
	vm := c.model()
	if ctx.Err() != nil || windows.GetForegroundWindow() != game || !clipboard.GameWindow(game) {
		cancel()
		return context.Canceled
	}
	if old := set.prices(); old != nil {
		vm.followChecks(c.Options, old.vm)
	}
	_, err := set.open(vm, ctx, cancel, c.Updates, c.Final, c.Options, game)
	if err != nil {
		cancel()
	}
	return err
}

type WorkspaceLink struct {
	Label  string
	Recall func()
}

// Snapshot callbacks retain the specific window even if an asynchronous
// completion changes the set while TrackPopupMenu runs its nested loop.
func (set *WindowSet) Workspaces() []WorkspaceLink {
	var out []WorkspaceLink
	if set == nil {
		return nil
	}
	for i := len(set.windows) - 1; i >= 0; i-- {
		w := set.windows[i]
		if !w.persistent() || w.vm.home || w.vm.live != nil {
			continue
		}
		label := w.vm.band().Title
		if !w.vm.desk.open {
			label += " (pinned)"
		}
		out = append(out, WorkspaceLink{Label: label, Recall: func() {
			if w.handle != 0 && w.persistent() {
				w.show()
			}
		}})
	}
	return out
}
