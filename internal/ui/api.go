package ui

// CONTRACT FILE — shared by the UX worker and the controller (main.go).
// Owner: UX. Functions and fields may be ADDED. Do not rename or remove anything
// here without telling the controller.

import (
	"fmt"
	"os"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// Options configures the overlay.
type Options struct {
	CloseOnMouseMove bool   // close when the cursor moves more than CloseDistance px
	CloseDistance    int    // pixels; 0 = 50
	Position         string // "cursor" (default) or "fixed"
	FixedX, FixedY   int    // used when Position == "fixed" (global layout coordinates, as hyprctl reports them)
	League           string // shown in the footer

	// AutoClose closes the overlay after this long; 0 = stay open until closed.
	AutoClose time.Duration
	// Debug logs the hyprctl commands used for positioning to stderr.
	Debug bool

	// StartUnit and StartListings show the overlay already switched to a unit
	// and with the listings expanded, once the final result arrives (cmd/uidemo,
	// for screenshots). Zero values leave the defaults.
	StartUnit     price.Unit
	StartListings bool
	// DemoTooltip (1-based entry index, 0 = off) renders that listing's tooltip
	// inline under the listings, for screenshots without hovering.
	DemoTooltip int
	// DemoPNG, when set, renders the window content to this PNG file once the
	// final result is shown, then closes the overlay (cmd/uidemo -png, run
	// under GTK broadway so nothing appears on the desktop).
	DemoPNG string
	// DemoCompare replaces price.Compare (cmd/uidemo only).
	DemoCompare func(mine, theirs *price.ItemSummary) price.Comparison
}

// pngAllowed reports whether rendering to png may proceed on gdkBackend (the
// GDK_BACKEND value): only under broadway, so a stray -png run never opens a
// window on the desktop.
func pngAllowed(png, gdkBackend string) bool { return png == "" || gdkBackend == "broadway" }

// refusePNG prints the refusal and reports true when opts asks for a PNG
// outside broadway.
func refusePNG(opts Options) bool {
	if pngAllowed(opts.DemoPNG, os.Getenv("GDK_BACKEND")) {
		return false
	}
	fmt.Fprintln(os.Stderr, "pricerth/ui: -png needs GDK_BACKEND=broadway (refusing to open a window)")
	return true
}

// DefaultCloseDistance is used when Options.CloseDistance is 0.
const DefaultCloseDistance = 50

// Show opens the overlay immediately for item and fills it in as source updates
// arrive on updates and the combined result arrives on final. It blocks until the
// overlay is closed. Either channel may be closed by the sender when done.
//
// The window first shows the item name and "checking prices…", adds one row per
// source as each Update arrives, and shows the headline price, range, listing
// count, confidence, warnings and an "Open on trade site" button when the final
// Result arrives. All GTK calls run on the GTK main loop.
func Show(item *parser.Item, updates <-chan price.Update, final <-chan *price.Result, opts Options) {
	if refusePNG(opts) {
		return
	}
	defer claimDefault()()
	o := newOverlay(newViewModel(item, opts.League), opts)
	o.run(func() { go o.consume(updates, final) })
}

// ShowError shows an error-only overlay and blocks until it is closed.
func ShowError(err error, opts Options) {
	if refusePNG(opts) {
		return
	}
	defer claimDefault()()
	o := newOverlay(errorViewModel(err, opts.League), opts)
	o.run(nil)
}
