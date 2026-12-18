package ui

import (
	"context"
	"fmt"
	"os"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

// Options configures the overlay.
type ValuerFunc func(context.Context, *price.Result) (craft.Valuer, error)
type RecentQuote struct {
	Amount price.Amount
	At     time.Time
}

// Check is one independently cancellable price check in a desktop session.
type Check struct {
	snapshot *liveCopy
	Home     bool
	Item     *parser.Item
	Err      error
	Options  Options
	Updates  <-chan price.Update
	Final    <-chan *price.Result
}

type Reopen func(context.Context, project.WorkItem) Check

type Options struct {
	RefreshOffers    func(context.Context, []price.FilterChoice) *price.Result
	Opportunity      bool
	offerGuide       *offerGuide
	offerDisplay     *deskPrefs
	Icons            *gamedata.Icons
	Practice         bool
	Review           *project.WatchOrigin
	Asks             [2]float64
	AlertID          uint64
	Remember, Stored bool
	NoHistory        bool
	Recent           RecentQuote
	Summarize        func(*parser.Item) *price.ItemSummary
	Valuer           ValuerFunc
	ProjectDir       string
	Workspace        string // optional initial workspace page for offline previews
	// Reprice checks the same item and league with item-specific search preferences.
	Reprice          func(context.Context, []price.FilterChoice) *price.Result
	CloseOnMouseMove bool   // close when the cursor moves more than CloseDistance px
	CloseDistance    int    // pixels; 0 = 50
	Position         string // "cursor" (default) or "fixed"
	FixedX, FixedY   int    // used when Position == "fixed" (global layout coordinates, as hyprctl reports them)
	League           string // shown in the Details panel until the result names one

	// AutoClose closes the overlay after this long; 0 = stay open until closed.
	AutoClose time.Duration
	// Debug logs the hyprctl commands used for positioning to stderr.
	Debug bool

	// StartUnit, StartListings, StartDetails and StartCrafts show the
	// overlay already switched to a unit and with that panel open, once the
	// final result arrives (cmd/uidemo, for screenshots). Zero values leave
	// the defaults.
	StartUnit      price.Unit
	StartListings  bool
	StartDetails   bool
	StartCrafts    bool
	StartCraftPage int // 1-based selection for a demo after the advisor finishes
	// DemoTooltip (1-based, 0 = off) renders a tooltip beside the open
	// panel, for screenshots without hovering: the n-th listing row's
	// comparison (Listings, in panel order), or the n-th step row's details
	// (Crafts, with StartCrafts).
	DemoTooltip int
	// DemoPNG, when set, renders the window content to this PNG file once the
	// final result is shown, then closes the overlay (cmd/uidemo -png, run
	// under GTK broadway so nothing appears on the desktop).
	DemoPNG string
	// DemoPNGAt, when set with DemoPNG, renders the PNG this long after the
	// window opens instead of after the final result (or the craft
	// advisor's answer): for the waiting and partial states, and crafts
	// results so far.
	DemoPNGAt time.Duration

	// Crafts, when set, offers craft advice: the S action and the Crafts
	// panel (overlay spec §7.3), once the check is done with a result. The
	// overlay calls it in a goroutine when the panel opens and keeps its
	// answer; it calls it again on a later opening only when the answer was
	// empty or asked for a retry. See CraftsFunc.
	Crafts       CraftsFunc
	Targets      TargetsFunc
	StartTargets bool     // open the desired-mod planner for an offline preview
	DemoGoals    []string // initial search matches for StartTargets
	DemoQuery    string
	TargetBudget float64 // in divine orbs, zero for no cap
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
// The window first shows the item's band and "Checking prices…", shows a
// price as soon as a source has one, and the full answer (headline, meaning,
// asking prices, trust, cautions) with its actions when the final
// Result arrives. All GTK calls run on the GTK main loop.
func Show(item *parser.Item, updates <-chan price.Update, final <-chan *price.Result, opts Options) {
	if refusePNG(opts) {
		return
	}
	vm := (Check{Item: item, Options: opts}).model()
	runUI(vm, updates, final, opts)
}

func (c Check) model() *viewModel {
	opts := c.Options
	if c.Err != nil {
		return errorViewModel(c.Err, opts.League)
	}
	vm := newViewModel(c.Item, opts.League)
	vm.art.icons = opts.Icons
	vm.practice = opts.Practice
	vm.offerCopy = opts.Opportunity
	vm.offerGuide = opts.offerGuide
	vm.pinned = opts.Practice
	vm.recent = opts.Recent
	vm.desk.items.review = opts.Review
	vm.desk.items.asks = opts.Asks
	vm.desk.items.enabled, vm.desk.items.preview = opts.Remember, opts.Stored
	if opts.Stored {
		vm.pinned = true
	}
	vm.setupSessions(opts)
	if copy := c.snapshot; copy != nil {
		vm.desk.page, vm.desk.find, vm.desk.pendingOpen = copy.page, copy.find, copy.expanded
		vm.chosen = copy.unit
		vm.pinned, vm.snapshot = true, true
	}
	if c.Home {
		vm.home, vm.pinned, vm.Done = true, true, true
		vm.desk.open, vm.desk.page = true, "Projects"
		vm.focusAlert(opts.AlertID)
		return vm
	}
	vm.cmp = opts.DemoCompare
	vm.crafts = opts.Crafts != nil
	vm.targets = opts.Targets != nil
	vm.reprice = opts.Reprice != nil
	return vm
}

// ShowError shows an error-only overlay and blocks until it is closed.
func ShowError(err error, opts Options) {
	if refusePNG(opts) {
		return
	}
	runUI(errorViewModel(err, opts.League), nil, nil, opts)
}
