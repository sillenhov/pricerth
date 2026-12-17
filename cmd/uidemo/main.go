// Command uidemo opens the pricerth overlay with a fake item and fake price
// updates, for checking the look without the game or any price API.
//
//	go run ./cmd/uidemo                          # rare item at the cursor
//	go run ./cmd/uidemo -scenario unique -x 300 -y 300 -close-after 8s
//	go run ./cmd/uidemo -scenario error
//
// Off-screen, under GTK broadway (nothing opens on the desktop):
//
//	uidemo -scenario rare -listings -png out.png
//	uidemo -scenario rare -tooltip 2 -png out.png   # the 2nd listing row's comparison
//	uidemo -scenario rare -details -png out.png
//	uidemo -scenario targets -goals "es;life" -png out.png  # real rolls, illustrative costs
//	uidemo -scenario crafts -crafts -png out.png             # canned craft advice
//	uidemo -scenario crafts -crafts -tooltip 2 -png out.png  # the 2nd step's details
//
// Scenarios (-scenario list prints them): rare (priced from similar
// listings), rare-many (many like it: high confidence), rare-below,
// rare-above, rare-caution, listed, unique, currency, cheap,
// waystone, armour (a body armour: its tooltip leaves out the lines already
// in its defences), crafts (a robust profit, craft spec sketch 2), crafts-rough (no
// step recommended, one rough profit, low confidence), crafts-leave (only
// losses, sketch 1), crafts-none (no listing close enough), crafts-timeout
// (the odds took too long), noprice,
// ratelimit, maintenance (the trade site is down for maintenance),
// maintenance-unique (poe.ninja still prices it), partial, partial-low (a
// low-confidence price held back), waiting, waiting-rate, nofinal, legacy (a
// result as the pricing code produced before the overlay's content fields:
// shows the fallbacks), error (no item copied), error-other (no connection),
// error-http, error-generic, error-maintenance, error-copy (ydotool could
// not send Ctrl+C), error-clipboard (wl-paste missing), error-empty (no item
// text arrived after Ctrl+C).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"pricerth/internal/clipboard"
	"pricerth/internal/craft"
	"pricerth/internal/modvalue"
	"pricerth/internal/numfmt"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/trade"
	"pricerth/internal/ui"
)

func main() {
	scenario := flag.String("scenario", "rare", "scenario to show; \"list\" prints them")
	x := flag.Int("x", -1, "fixed X position (global layout coordinates); -1 = at the cursor")
	y := flag.Int("y", -1, "fixed Y position")
	slow := flag.Float64("slow", 1, "stretch the fake timeline by this factor (e.g. 5 to watch the progressive states)")
	closeAfter := flag.Duration("close-after", 0, "close the overlay automatically after this long")
	mouse := flag.Bool("close-on-mouse-move", false, "close when the cursor moves away (as in real use)")
	debug := flag.Bool("debug", false, "log hyprctl commands and font registration")
	league := flag.String("league", "Conquerors of Wraeclast", "league shown in Details until the result names one")
	listings := flag.Bool("listings", false, "start with the Listings panel open")
	details := flag.Bool("details", false, "start with the Details panel open")
	workspace := flag.String("workspace", "", "open a workspace page")
	projects := flag.String("projects", "", "use a local project directory")
	goals := flag.String("goals", "", "semicolon-separated modifier searches for targets, prefix a removal with -")
	query := flag.String("query", "", "initial modifier search for targets")
	craftPage := flag.Int("craft-page", 0, "show this Crafts tab (1-based)")
	crafts := flag.Bool("crafts", false, "start with the Crafts panel open (scenario crafts)")
	unit := flag.String("unit", "", "start in this display unit: exalted, chaos or divine")
	tooltip := flag.Int("tooltip", 0, "show the tooltip of this row (1-based, panel order) beside the panel: a listing's comparison (implies -listings), or with -crafts a step's details")
	png := flag.String("png", "", "render the window content to this PNG after the final result, then exit (use under GTK broadway)")
	pngAt := flag.Duration("png-at", 0, "with -png: render this long after the window opens instead (default: the scenario's, for waiting and partial)")
	flag.Parse()

	if *scenario == "list" {
		var names []string
		for n := range scenarios {
			names = append(names, n)
		}
		names = append(names, "bramble", "targets", "error", "error-other", "error-http", "error-generic", "error-maintenance", "error-copy", "error-clipboard",
			"error-empty")
		sort.Strings(names)
		fmt.Println(strings.Join(names, "\n"))
		return
	}

	opts := ui.Options{Workspace: *workspace, ProjectDir: *projects,
		CloseOnMouseMove: *mouse,
		League:           *league,
		AutoClose:        *closeAfter,
		Debug:            *debug,
		StartUnit:        price.Unit(*unit),
		StartListings:    *listings || *tooltip > 0,
		StartDetails:     *details,
		StartCrafts:      *crafts || *craftPage > 0,
		StartCraftPage:   *craftPage,
		DemoTooltip:      *tooltip,
		DemoPNG:          *png,
		DemoPNGAt:        *pngAt,
		DemoCompare:      demoCompare,
	}
	if *x >= 0 && *y >= 0 {
		opts.Position, opts.FixedX, opts.FixedY = "fixed", *x, *y
	}

	switch *scenario {
	case "error": // main.go's message when nothing was copied
		ui.ShowError(errors.New("could not read item data: hover an item in game, then press the hotkey"), opts)
		return
	case "error-other": // main.go's league error, offline: no connection
		dns := &url.Error{Op: "Get", URL: "https://www.pathofexile.com/api/trade2/data/leagues", Err: &net.OpError{Op: "dial", Net: "tcp",
			Err: &net.DNSError{Err: "no such host", Name: "www.pathofexile.com", IsNotFound: true}}}
		ui.ShowError(fmt.Errorf(`could not detect the current league (set "league" in ~/.config/pricerth/config.json): %w`, dns), opts)
		return
	case "error-http": // the trade site answers with an error
		ui.ShowError(fmt.Errorf(`could not detect the current league (set "league" in ~/.config/pricerth/config.json): %w`,
			&trade.APIError{Endpoint: "data/leagues", Status: 503, Message: "Service Unavailable"}), opts)
		return
	case "error-generic": // anything else
		ui.ShowError(errors.New("could not load the stat data: unexpected end of JSON input"), opts)
		return
	case "error-maintenance": // the trade site is down for maintenance
		ui.ShowError(fmt.Errorf(`could not detect the current league (set "league" in ~/.config/pricerth/config.json): %w`,
			errMaintenance("data/leagues", 503)), opts)
		return
	case "error-copy": // ydotool could not send Ctrl+C (ydotoold not running)
		ui.ShowError(fmt.Errorf("failed to read the item from the clipboard: %w", &clipboard.CopyError{
			Err: errors.New("exit status 2: failed to connect socket `/tmp/.ydotool_socket': No such file or directory")}), opts)
		return
	case "error-clipboard": // wl-clipboard is not installed
		ui.ShowError(fmt.Errorf("failed to read the item from the clipboard: %w", &clipboard.ReadError{Tool: "wl-paste",
			Err: &exec.Error{Name: "wl-paste", Err: exec.ErrNotFound}}), opts)
		return
	case "error-empty": // Ctrl+C went out, but no item text arrived
		ui.ShowError(fmt.Errorf("failed to read the item from the clipboard: %w", clipboard.ErrNoText), opts)
		return
	}

	sc, ok := scenarios[*scenario]
	if *scenario == "bramble" {
		sc, ok = brambleExample(&opts), true
	}
	if *scenario == "targets" {
		sc, ok = targetExample(&opts, *goals, *query), true
	}
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown scenario %q (-scenario list)\n", *scenario)
		os.Exit(2)
	}
	if opts.DemoPNG != "" && opts.DemoPNGAt == 0 {
		opts.DemoPNGAt = sc.pngAt
	}
	if sc.crafts != nil {
		slowed := *slow
		opts.Crafts = func(ctx context.Context, res *price.Result, report func(ui.CraftStatus)) ui.CraftAdvice {
			return sc.crafts(ctx, slowed, report)
		}
	}
	updates := make(chan price.Update, 8)
	final := make(chan *price.Result, 1)
	go func() {
		start := time.Now()
		wait := func(at time.Duration) {
			if d := time.Duration(float64(at)**slow) - time.Since(start); d > 0 {
				time.Sleep(d)
			}
		}
		for _, st := range sc.steps {
			wait(st.at)
			st.src.Elapsed = st.at
			updates <- price.Update{Source: st.src, Basis: st.basis, Like: st.like, ConfidenceReason: st.reason}
		}
		close(updates)
		wait(sc.finalAt)
		if sc.result == nil { // nofinal: the sender gives up without a result
			close(final)
			return
		}
		res := *sc.result
		res.Item = sc.item
		if res.Sources == nil {
			for _, st := range sc.steps {
				if !st.src.Pending {
					res.Sources = append(res.Sources, st.src)
				}
			}
		}
		final <- &res
		close(final)
	}()
	ui.Show(sc.item, updates, final, opts)
}

type step struct {
	at  time.Duration
	src price.SourceResult
	// The trade source's pool estimate on its update (price.Update): what
	// the number means and the listings like yours so far.
	basis  price.Basis
	like   int
	reason string
}

type scenario struct {
	item    *parser.Item
	steps   []step
	finalAt time.Duration
	result  *price.Result
	pngAt   time.Duration // -png renders this long after opening (waiting, partial)
	// crafts, when set, is canned craft advice (the S action and panel).
	crafts func(ctx context.Context, slow float64, report func(ui.CraftStatus)) ui.CraftAdvice
}

// errMaintenance is the trade client's error for the site's maintenance page
// (an HTML answer with 405 or 503), as its text reads.
func errMaintenance(endpoint string, status int) error {
	return fmt.Errorf("trade %s: HTTP %d: the trade site is down for maintenance", endpoint, status)
}

// ---- fake items ----

func mod(text, stat string, v float64, tier, affix string) price.ItemMod {
	return price.ItemMod{Text: text, Domain: "explicit", StatID: "explicit." + stat, Value: v, Tier: tier, Affix: affix}
}

func withRole(m price.ItemMod, r modvalue.Role) price.ItemMod {
	m.Role = r
	return m
}

// ringMods are the user's ring's mods scaled by f (1 = the user's rolls).
// lack drops stats by their id; extra adds a cast speed mod.
func ringMods(f float64, lack map[string]bool, extra bool) []price.ItemMod {
	all := []price.ItemMod{
		mod(fmt.Sprintf("+%.0f to maximum Mana", 158*f), "mana", round(158*f), "P3", "P"),
		mod(fmt.Sprintf("Adds 3 to %.0f Lightning damage to Attacks", 66*f), "lightning_attacks", round((3+66*f)/2), "P4", "P"),
		mod(fmt.Sprintf("+%.0f%% to Fire Resistance", 38*f), "fire", round(38*f), "S2", "S"),
		mod(fmt.Sprintf("+%.0f%% to Lightning Resistance", 45*f), "lightning", round(45*f), "S1", "S"),
		withRole(mod(fmt.Sprintf("%.0f%% increased Rarity of Items found", 14*f), "rarity", round(14*f), "S3", "S"), modvalue.Valuable),
		withRole(mod("15% increased Light Radius", "light", 15, "S6", "S"), modvalue.Trash),
	}
	var out []price.ItemMod
	for _, m := range all {
		if !lack[strings.TrimPrefix(m.StatID, "explicit.")] {
			out = append(out, m)
		}
	}
	if extra {
		out = append(out, mod("16% increased Cast Speed", "cast_speed", 16, "S2", "S"))
	}
	return out
}

func round(v float64) float64 { return float64(int(v + 0.5)) }

// demoItem is a ring the demo prices: the user's, how its listed copies are
// made, what buyers pay for on it, and the searches behind its result.
type demoItem struct {
	mine    func() *price.ItemSummary
	theirs  func(n int, f float64, lack map[string]bool, extra bool) *price.ItemSummary
	drivers func() []price.Driver
	tried   func(rows []listing, headline float64) []string
	// class, when set, is the item class the comparison judges sockets by
	// (the estimator's compareIn; price.Compare has none).
	class string
}

var (
	skullWhorl = demoItem{mine: demoMine, theirs: theirs, drivers: ringDrivers, tried: ringTried}
	direNail   = demoItem{mine: direNailMine, theirs: direNailTheirs, drivers: direNailDrivers, tried: direNailTried}
	longRing   = demoItem{
		mine: func() *price.ItemSummary {
			s := demoMine()
			s.Mods = longMods(1, nil, false)
			return s
		},
		theirs: func(n int, f float64, lack map[string]bool, extra bool) *price.ItemSummary {
			t := theirs(n, f, lack, extra)
			t.Mods = longMods(f, lack, extra)
			return t
		},
		drivers: ringDrivers,
		tried:   ringTried,
	}
)

// longMods are the ring's mods with a key mod whose name is long.
func longMods(f float64, lack map[string]bool, extra bool) []price.ItemMod {
	long := withRole(mod(fmt.Sprintf("Minions have %.0f%% increased maximum Life and %.0f%% additional Physical Damage Reduction", 12*f, 8*f),
		"minion_life_reduction", round(12*f), "P1", "P"), modvalue.Key)
	return append([]price.ItemMod{long}, ringMods(f, lack, extra)...)
}

// demoMine is the user's ring.
func demoMine() *price.ItemSummary {
	return &price.ItemSummary{
		Name: "Skull Whorl", BaseType: "Topaz Ring", Rarity: "Rare", ItemLevel: 75,
		OpenPrefixes: 1, OpenSuffixes: 0, SlotsKnown: true,
		Mods: ringMods(1, nil, false),
	}
}

var ringNames = []string{"Bramble Quill", "Viper Loop", "Storm Band", "Dusk Coil", "Golem Circle", "Rune Twirl",
	"Pain Spiral", "Gale Knot", "Hate Hoop", "Cruel Ring", "Mind Turn", "Ghoul Band", "Brood Loop", "Woe Whorl", "Grim Gyre"}

// theirs is a listed ring: the user's rolls scaled by f, minus lack.
func theirs(n int, f float64, lack map[string]bool, extra bool) *price.ItemSummary {
	return &price.ItemSummary{
		Name: ringNames[n%len(ringNames)], BaseType: "Topaz Ring", Rarity: "Rare", ItemLevel: 70 + n*3%15,
		OpenPrefixes: n % 2, OpenSuffixes: (n + 1) % 3, SlotsKnown: true,
		Mods: ringMods(f, lack, extra),
	}
}

// direNailMods are the Dire Nail's mods (gear_Dire_Nail.txt: Topaz Ring,
// item level 51, two prefixes and two suffixes) scaled by f; lack drops stats
// by their id; extra adds a fire resistance suffix.
func direNailMods(f float64, lack map[string]bool, extra bool) []price.ItemMod {
	implicit := mod(fmt.Sprintf("+%.0f%% to Lightning Resistance", 27*f), "lightning", round(27*f), "", "")
	implicit.Domain, implicit.StatID = "implicit", "implicit.lightning"
	all := []price.ItemMod{
		implicit,
		mod(fmt.Sprintf("+%.0f to maximum Life", 74*f), "life", round(74*f), "P4", "P"),
		withRole(mod(fmt.Sprintf("%.0f%% increased Rarity of Items found", 13*f), "rarity", round(13*f), "P2", "P"), modvalue.Valuable),
		mod(fmt.Sprintf("+%.0f%% to Cold Resistance", 25*f), "cold", round(25*f), "S5", "S"),
		mod(fmt.Sprintf("%.0f%% increased Cast Speed", 18*f), "cast_speed", round(18*f), "S2", "S"),
	}
	var out []price.ItemMod
	for _, m := range all {
		id := strings.TrimPrefix(strings.TrimPrefix(m.StatID, "explicit."), "implicit.")
		if !lack[id] {
			out = append(out, m)
		}
	}
	if extra {
		out = append(out, mod("+22% to Fire Resistance", "fire", 22, "S5", "S"))
	}
	return out
}

// peltMods are the Dread Pelt's lines scaled by f (1 = the user's rolls;
// items/body_dread_pelt.txt). Its local defence lines are InProps: their
// effect is already in the Armour and Energy Shield rows. lack drops stats
// by their id; extra adds a fire resistance and an immunity to curses.
func peltMods(f float64, lack map[string]bool, extra bool) []price.ItemMod {
	local := func(m price.ItemMod) price.ItemMod {
		m.InProps = true
		return m
	}
	all := []price.ItemMod{
		local(mod(fmt.Sprintf("+%.0f to Armour", 31*f), "armour", round(31*f), "P3", "P")),
		local(mod(fmt.Sprintf("+%.0f to maximum Energy Shield", 9*f), "energy_shield", round(9*f), "P3", "P")),
		local(mod(fmt.Sprintf("%.0f%% increased Armour and Energy Shield", 32*f), "armour_es", round(32*f), "P3", "P")),
		local(mod(fmt.Sprintf("%.0f%% increased Armour and Energy Shield", 38*f), "armour_es", round(38*f), "P7", "P")),
		mod(fmt.Sprintf("+%.0f to maximum Life", 209*f), "life", round(209*f), "P2", "P"),
		mod(fmt.Sprintf("+%.0f%% to Cold Resistance", 21*f), "cold", round(21*f), "S5", "S"),
	}
	var out []price.ItemMod
	for _, m := range all {
		if !lack[strings.TrimPrefix(m.StatID, "explicit.")] {
			out = append(out, m)
		}
	}
	if extra {
		// A line without a number: the tooltip reads "–" / "yes".
		out = append(out, mod("+28% to Fire Resistance", "fire", 28, "S4", "S"), mod("Immune to Curses", "immune_curses", 0, "S1", "S"))
	}
	return out
}

// dreadPelt is the user's body armour (items/body_dread_pelt.txt): its
// defences as at 20 % quality, no open prefix, two open suffixes.
var dreadPelt = demoItem{
	mine: func() *price.ItemSummary {
		return &price.ItemSummary{Name: "Dread Pelt", BaseType: "Wolfskin Mantle", Rarity: "Rare", ItemLevel: 79,
			Props:        []price.ItemProp{{Name: "Armour", Value: 620}, {Name: "Energy Shield", Value: 174}},
			OpenPrefixes: 0, OpenSuffixes: 2, SlotsKnown: true, Mods: peltMods(1, nil, false)}
	},
	theirs: func(n int, f float64, lack map[string]bool, extra bool) *price.ItemSummary {
		open := 2
		if extra {
			open = 1
		}
		return &price.ItemSummary{Name: peltNames[n%len(peltNames)], BaseType: "Wolfskin Mantle", Rarity: "Rare",
			ItemLevel:    76 + n*3%8,
			Props:        []price.ItemProp{{Name: "Armour", Value: round(620 * f)}, {Name: "Energy Shield", Value: round(174 * (2 - f))}},
			OpenPrefixes: 0, OpenSuffixes: open, SlotsKnown: true, Mods: peltMods(f, lack, extra)}
	},
	drivers: func() []price.Driver {
		return []price.Driver{
			{Label: "Maximum Life", Amount: "209", Units: 1.6, Role: "normal"},
			{Label: "Armour", Amount: "620", Units: 1.2, Role: "normal"},
			{Label: "Energy Shield", Amount: "174", Units: 1.0, Role: "normal"},
			{Label: "Cold Resistance", Amount: "21%", Units: 0.4, Role: "normal"},
			{Label: "Open slots", Amount: "0 prefixes, 2 suffixes", Units: 0.5},
		}
	},
	tried: func(rows []listing, headline float64) []string {
		return []string{
			"exact: 0 listings",
			"near: 2 listings",
			fmt.Sprintf("without +21%% to Cold Resistance: %d listings, ~%s (used)", len(rows), div(headline)),
		}
	},
}

// peltNames name the listed body armours.
var peltNames = []string{"Gale Shroud", "Grim Hide", "Storm Mantle", "Dusk Pelt", "Viper Coat"}

// peltRows are listed body armours like the Dread Pelt.
func peltRows() []listing {
	return []listing{
		{div: 2.4, standing: price.StandingClose, gap: "−29 life", age: 3 * h, f: 0.88, extra: true},
		{div: 3, standing: price.StandingBetter, gap: "+31 life", age: 7 * h, f: 1.15},
		{div: 3.5, standing: price.StandingSame, gap: "same stats", age: 20 * h},
		{div: 1.1, standing: price.StandingWorse, gap: "no life", age: 5 * h, lack: "life"},
		{div: 1.6, standing: price.StandingWorse, gap: "−63 life", age: 30 * h, f: 0.7},
	}
}

// direNailMine is the user's Dire Nail: one open prefix, one open suffix.
func direNailMine() *price.ItemSummary {
	return &price.ItemSummary{
		Name: "Dire Nail", BaseType: "Topaz Ring", Rarity: "Rare", ItemLevel: 51,
		OpenPrefixes: 1, OpenSuffixes: 1, SlotsKnown: true,
		Mods: direNailMods(1, nil, false),
	}
}

// direNailTheirs is a listed ring like the Dire Nail.
func direNailTheirs(n int, f float64, lack map[string]bool, extra bool) *price.ItemSummary {
	open := 1
	if extra {
		open = 0
	}
	return &price.ItemSummary{
		Name: ringNames[(n+5)%len(ringNames)], BaseType: "Topaz Ring", Rarity: "Rare", ItemLevel: 48 + n*5%20,
		OpenPrefixes: n % 2, OpenSuffixes: open, SlotsKnown: true,
		Mods: direNailMods(f, lack, extra),
	}
}

// direNailDrivers are what buyers pay for on the Dire Nail (Details).
func direNailDrivers() []price.Driver {
	return []price.Driver{
		{Label: "Rarity of Items found", Amount: "13%", Units: 1.9, Role: "valuable"},
		{Label: "Maximum Life", Amount: "74", Units: 1.1, Role: "normal"},
		{Label: "Cast Speed", Amount: "18%", Units: 0.9, Role: "normal"},
		{Label: "Total Elemental Resistance", Amount: "52%", Units: 0.8, Role: "normal"},
		{Label: "Open slots", Amount: "1 prefix, 1 suffix", Units: 0.6},
	}
}

// direNailTried are the searches behind the Dire Nail's result.
func direNailTried(rows []listing, headline float64) []string {
	return []string{
		"exact: 0 listings",
		"near: 1 listing",
		"without +18% increased Cast Speed: 41 listings, ~0.4 divine",
		fmt.Sprintf("without +18%% increased Cast Speed, +25%% to Cold Resistance: %d listings, ~%s (used)", len(rows), div(headline)),
	}
}

// demoRates: 1 divine = 195.8 exalted = 30.8 chaos.
var demoRates = price.Rates{ExaltedPerDivine: 195.8, ChaosPerDivine: 30.8, Source: "poe.ninja"}

var demoNow = time.Now()

// listing is one compared trade listing priced in divines.
type listing struct {
	div      float64
	standing price.Standing
	gap      string
	age      time.Duration
	f        float64
	lack     string // comma list of stat ids theirs lacks
	extra    bool
	status   price.ListingStatus
	sets     bool
	stuck    bool
	seller   string
}

// compared builds Result.Compared from rows, comparing each with the user's
// ring as the estimator would (price.Compare). Cheapest first.
func compared(mine *price.ItemSummary, rows []listing) []price.Listing {
	return comparedFor(skullWhorl, mine, rows)
}

// comparedFor is compared for item d.
func comparedFor(d demoItem, mine *price.ItemSummary, rows []listing) []price.Listing {
	var out []price.Listing
	for i, r := range rows {
		lack := map[string]bool{}
		for _, s := range strings.Split(r.lack, ",") {
			if s != "" {
				lack[s] = true
			}
		}
		st := r.status
		if st == "" {
			st = price.ListingUsed
		}
		f := r.f
		if f == 0 {
			f = 1
		}
		l := price.Listing{
			ID: fmt.Sprintf("demo%02d", i), Amount: r.div, Currency: "divine", CurrencyName: "Divine Orb", Divine: r.div,
			Seller: r.seller, Indexed: demoNow.Add(-r.age), Status: st,
			Item: d.theirs(i, f, lack, r.extra), Standing: r.standing, Gap: r.gap, Sets: r.sets, Stuck: r.stuck,
		}
		if st == price.ListingUnpriced {
			l.Amount, l.Currency, l.CurrencyName, l.Divine = 2, "mirror", "Mirror of Kalandra", 0
		}
		c := demoCompare(mine, l.Item)
		if d.class != "" {
			c = withSockets(d.class, mine, l.Item, c)
		}
		if st == price.ListingIncomparable {
			c.Incomparable, c.Reason = true, "14% increased Rarity of Items found"
		}
		l.Cmp = &c
		out = append(out, l)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Divine, out[j].Divine
		if (a == 0) != (b == 0) {
			return b == 0
		}
		return a < b
	})
	return out
}

// like is how many of rows are like yours: compared (not left out) and
// better, the same or slightly worse. Result.Like, the trade source's
// listing count and the meaning line all use it.
func like(rows []listing) int {
	n := 0
	for _, r := range rows {
		if r.status != "" && r.status != price.ListingUsed {
			continue
		}
		switch r.standing {
		case price.StandingBetter, price.StandingSame, price.StandingClose:
			n++
		}
	}
	return n
}

// leftOutRows is how many rows the search excluded.
func leftOutRows(rows []listing) int {
	n := 0
	for _, r := range rows {
		if r.status != "" && r.status != price.ListingUsed {
			n++
		}
	}
	return n
}

// ringDrivers are what buyers pay for on the user's ring (Details).
func ringDrivers() []price.Driver {
	return []price.Driver{
		{Label: "Rarity of Items found", Amount: "14%", Units: 2.2, Role: "valuable"},
		{Label: "Lightning damage to Attacks", Amount: "3–66", Units: 1.75, Role: "normal"},
		{Label: "Total Elemental Resistance", Amount: "83%", Units: 1.5, Role: "normal"},
		{Label: "Maximum Mana", Amount: "158", Units: 1.4, Role: "normal"},
		{Label: "Light Radius", Amount: "15%", Units: 0, Role: "minor"},
		{Label: "Open slots", Amount: "1 prefix, 0 suffixes", Units: 0.5},
	}
}

const h = time.Hour

// similarRows: three as good or better, one slightly worse, eight worse, and
// three left out (same seller, no key mod, unknown currency).
func similarRows() []listing {
	return []listing{
		{div: 7, standing: price.StandingBetter, gap: "+19 mana", age: 14 * h, f: 1.12, sets: true},
		{div: 8, standing: price.StandingSame, gap: "same stats", age: 8 * h, f: 1},
		{div: 10, standing: price.StandingBetter, gap: "+14% rarity", age: 2 * h, f: 1.1, extra: true},
		{div: 5.5, standing: price.StandingClose, gap: "−6% fire resistance", age: 5 * h, f: 0.86},
		{div: 0.65, standing: price.StandingWorse, gap: "no rarity", age: 26 * h, lack: "rarity"},
		{div: 3.2, standing: price.StandingWorse, gap: "no lightning resistance", age: 3 * h, lack: "lightning"},
		{div: 4, standing: price.StandingWorse, gap: "−40 mana", age: 40 * time.Minute, f: 0.75},
		{div: 4.5, standing: price.StandingWorse, gap: "no rarity", age: 9 * h, lack: "rarity"},
		{div: 6, standing: price.StandingWorse, gap: "−9% lightning resistance", age: 30 * h, f: 0.8},
		{div: 6.5, standing: price.StandingWorse, gap: "no fire resistance", age: 50 * h, lack: "fire"},
		{div: 9, standing: price.StandingWorse, gap: "lower mana and rarity", age: 12 * time.Minute, f: 0.7},
		{div: 25, standing: price.StandingWorse, gap: "no rarity, no mana", age: 80 * h, lack: "rarity,mana"},
		{div: 7.5, standing: price.StandingSame, status: price.ListingDuplicate, age: 6 * h},
		{div: 2, standing: price.StandingWorse, status: price.ListingIncomparable, age: 4 * h, lack: "rarity"},
		{div: 0, standing: price.StandingWorse, status: price.ListingUnpriced, age: 20 * time.Minute},
	}
}

// ringTried are the searches behind a ring result: the last one found rows.
func ringTried(rows []listing, headline float64) []string {
	used := fmt.Sprintf("without +45%% to Lightning Resistance: %d listings, ~%s (used)", len(rows), div(headline))
	if n := leftOutRows(rows); n > 0 {
		used = fmt.Sprintf("without +45%% to Lightning Resistance: %d listings (%d excluded), ~%s (used)", len(rows), n, div(headline))
	}
	return []string{
		"exact: 0 listings",
		"near: 0 listings",
		"without +158 to maximum Mana, +45% to Lightning Resistance: 256 listings, ~161 exalted",
		used,
	}
}

func ring(corrupted bool) *parser.Item {
	return &parser.Item{Class: "Rings", Rarity: parser.RarityRare, Name: "Skull Whorl", BaseType: "Topaz Ring",
		ItemLevel: 75, Corrupted: corrupted, Advanced: true}
}

func div(v float64) price.Amount { return price.Amount{Value: v, Unit: price.UnitDivine} }
func ex(v float64) price.Amount  { return price.Amount{Value: v, Unit: price.UnitExalted} }

const (
	demoTradeURL    = "https://www.pathofexile.com/trade2/search/poe2/Conquerors%20of%20Wraeclast/demo"
	demoExchangeURL = "https://www.pathofexile.com/trade2/exchange/poe2/Conquerors%20of%20Wraeclast/demo"
	demoLeague      = "Conquerors of Wraeclast"
)

// rareResult is the final result for the ring with the given basis.
func rareResult(basis price.Basis, headline float64, rows []listing) *price.Result {
	return rareResultFor(skullWhorl, basis, headline, rows)
}

// rareResultFor is rareResult for item d.
func rareResultFor(d demoItem, basis price.Basis, headline float64, rows []listing) *price.Result {
	mine := d.mine()
	c := comparedFor(d, mine, rows)
	n := like(rows)
	return &price.Result{
		Headline: div(headline), Confidence: price.ConfidenceMedium, ConfidenceReason: "few listings as good as yours",
		Listings: n, Like: n, HeadlineSource: price.SourceTrade, Basis: basis,
		TradeURL: demoTradeURL, Rates: demoRates, Mine: mine, League: demoLeague, Compared: c,
		Diagnostics: []string{"league auto-detected: " + demoLeague},
		Drivers:     d.drivers(),
		Sources: []price.SourceResult{{
			Source: price.SourceTrade, Estimate: div(headline), Listings: n, Total: len(rows), Confidence: price.ConfidenceMedium,
			URL: demoTradeURL, Tried: d.tried(rows, headline),
		}},
	}
}

// rareSteps are the trade search's interim updates: searching, then a first
// price with conf confidence: the pool estimate so far, which reads like the
// final result (basis, listings like yours).
func rareSteps(basis price.Basis, headline float64, conf price.Confidence, rows []listing) []step {
	return rareStepsFor(skullWhorl, basis, headline, conf, rows)
}

// rareStepsFor is rareSteps for item d.
func rareStepsFor(d demoItem, basis price.Basis, headline float64, conf price.Confidence, rows []listing) []step {
	tried := d.tried(rows, headline)
	soFar := max(1, like(rows)-1)
	return []step{
		{at: 300 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true, URL: demoTradeURL,
			Note: "exact: 0 listings; near: 0 listings — searching…", Tried: tried[:2]}},
		{at: 1100 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(headline * 1.1),
			Listings: 8, Confidence: conf, URL: demoTradeURL, Note: "refining…", Tried: tried[:3]},
			basis: basis, like: soFar, reason: "few listings as good as yours"},
	}
}

func init() {
	// rare-caution: corrupted, a stuck listing, three cautions.
	cautionRows := similarRows()
	cautionRows[4].stuck = true
	res := rareResult(price.BasisSimilar, 7, cautionRows)
	res.Cautions = []string{ // the backend's forms (internal/price/pool.go)
		"A similar item has sat unsold for 26 h at 0.65 divine.",
		`2 mods are not in the price: "Grants 1 additional Skill Slot" and "Unrevealed Desecrated Modifier".`,
		"The trade search did not finish in time.",
	}
	scenarios["rare-caution"] = scenario{item: ring(true), steps: rareSteps(price.BasisSimilar, 7, price.ConfidenceMedium, cautionRows), finalAt: 1500 * time.Millisecond, result: res}

	res = rareResult(price.BasisSimilar, 7, similarRows())
	res.EstimatedAt = time.Now()
	res.OwnListing = &price.Listing{Amount: 3, Currency: "divine", Divine: 3, Indexed: res.EstimatedAt.Add(-48 * time.Hour), Status: price.ListingOwn, Item: res.Mine, Stuck: true}
	res.Confidence, res.ConfidenceReason = price.ConfidenceLow, "unsold at half this price or less"
	scenarios["listed"] = scenario{
		item: ring(false), steps: rareSteps(price.BasisSimilar, 7, price.ConfidenceLow, similarRows()),
		finalAt: 1500 * time.Millisecond, result: res,
	}

	// rare-below: every close listing is better than yours.
	below := []listing{
		{div: 2.4, standing: price.StandingBetter, gap: "+31 mana", age: 3 * h, f: 1.2, sets: true},
		{div: 2.8, standing: price.StandingBetter, gap: "+6% rarity", age: 20 * h, f: 1.4},
		{div: 3.5, standing: price.StandingBetter, gap: "+12% lightning resistance", age: 6 * h, f: 1.25},
		{div: 4, standing: price.StandingBetter, gap: "+16% cast speed", age: 45 * time.Minute, f: 1.1, extra: true},
		{div: 6, standing: price.StandingBetter, gap: "higher rolls throughout", age: 2 * h, f: 1.35},
		{div: 9, standing: price.StandingBetter, gap: "+40 mana, +8% rarity", age: 70 * h, f: 1.5},
	}
	res = rareResult(price.BasisBelow, 2, below)
	res.Confidence, res.ConfidenceReason = price.ConfidenceLow, "every listing found is better than yours"
	scenarios["rare-below"] = scenario{item: ring(false), steps: rareSteps(price.BasisBelow, 2, price.ConfidenceLow, below), finalAt: 1500 * time.Millisecond, result: res}

	// rare-above: nothing listed is as good as yours.
	above := []listing{
		{div: 3, standing: price.StandingWorse, gap: "no rarity", age: 4 * h, lack: "rarity"},
		{div: 4.5, standing: price.StandingWorse, gap: "−60 mana", age: 9 * h, f: 0.6},
		{div: 5, standing: price.StandingWorse, gap: "no lightning resistance", age: 26 * h, lack: "lightning"},
		{div: 6, standing: price.StandingClose, gap: "−5% rarity", age: 1 * h, f: 0.85, sets: true},
		{div: 8, standing: price.StandingWorse, gap: "no fire resistance", age: 2 * h, lack: "fire"},
		{div: 9.5, standing: price.StandingWorse, gap: "lower rolls throughout", age: 30 * time.Minute, f: 0.7},
	}
	res = rareResult(price.BasisAbove, 12, above)
	res.Confidence, res.ConfidenceReason = price.ConfidenceLow, "nothing as good as yours is listed"
	scenarios["rare-above"] = scenario{item: ring(false), steps: rareSteps(price.BasisAbove, 12, price.ConfidenceLow, above), finalAt: 1500 * time.Millisecond, result: res}

	// rare-many: the ring with many listings like it, high confidence. The estimator's reason,
	// "12 listings like yours", repeats the meaning line, so the confidence line is the level
	// alone (spec §6.4).
	var many []listing
	for i, d := range []float64{5.5, 6, 6, 6.5, 6.5, 7, 7, 7.5, 8, 8.5, 9, 10} {
		st := []price.Standing{price.StandingSame, price.StandingBetter, price.StandingClose}[i%3]
		many = append(many, listing{div: d, standing: st, gap: "same stats", age: time.Duration(i+1) * h, f: 1 + float64(i%3)*0.04})
	}
	many = append(many, listing{div: 2, standing: price.StandingWorse, gap: "no rarity", age: 5 * h, lack: "rarity"},
		listing{div: 3.5, standing: price.StandingWorse, gap: "−40 mana", age: 9 * h, f: 0.75})
	res = rareResult(price.BasisSimilar, 7, many)
	res.Diagnostics = nil
	res.Confidence, res.ConfidenceReason = price.ConfidenceHigh, fmt.Sprintf("%d listings like yours", res.Like)
	scenarios["rare-many"] = scenario{item: ring(false), steps: rareSteps(price.BasisSimilar, 7, price.ConfidenceHigh, many),
		finalAt: 1500 * time.Millisecond, result: res}

	// armour: the Dread Pelt, a body armour whose local defence lines are in
	// its Armour and Energy Shield (the comparison tooltip leaves them out).
	pelt := &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, Name: "Dread Pelt", BaseType: "Wolfskin Mantle",
		ItemLevel: 79, Advanced: true}
	res = rareResultFor(dreadPelt, price.BasisSimilar, 3, peltRows())
	res.Diagnostics = nil
	scenarios["armour"] = scenario{item: pelt, steps: rareStepsFor(dreadPelt, price.BasisSimilar, 3, price.ConfidenceMedium, peltRows()),
		finalAt: 1500 * time.Millisecond, result: res}

	// crafts: a ring with an open prefix and an open suffix, craft advice
	// offered (canned).
	cheapRows := []listing{
		{div: 0.3, standing: price.StandingBetter, gap: "+8 life", age: 2 * h, f: 1.1, sets: true},
		{div: 0.35, standing: price.StandingSame, gap: "same stats", age: 5 * h},
		{div: 0.5, standing: price.StandingBetter, gap: "+2% rarity", age: 20 * h, f: 1.15},
		{div: 0.2, standing: price.StandingWorse, gap: "no rarity", age: 3 * h, lack: "rarity"},
		{div: 0.25, standing: price.StandingWorse, gap: "−15 life", age: 9 * h, f: 0.8},
	}
	nail := &parser.Item{Class: "Rings", Rarity: parser.RarityRare, Name: "Dire Nail", BaseType: "Topaz Ring",
		ItemLevel: 51, Advanced: true}
	res = rareResultFor(direNail, price.BasisSimilar, 0.35, cheapRows)
	res.Diagnostics = nil
	steps := rareStepsFor(direNail, price.BasisSimilar, 0.35, price.ConfidenceMedium, cheapRows)
	scenarios["crafts"] = scenario{item: nail, steps: steps,
		finalAt: 1500 * time.Millisecond, result: res, crafts: cannedCrafts(sketchGain)}
	guide := *res
	guide.Suggestions = &price.ListingPrices{Quick: .3, Fair: .35, Patient: .45, Sellers: 3}
	guide.History = &price.PriceHistory{Previous: .38, At: time.Date(2026, 12, 15, 12, 30, 0, 0, time.UTC), Count: 6, Min: .27, Max: .4}
	scenarios["prices"] = scenario{item: nail, steps: steps, finalAt: 1500 * time.Millisecond, result: &guide, crafts: cannedCrafts(sketchGain)}
	scenarios["crafts-plan"] = scenario{item: nail, steps: steps, finalAt: 1500 * time.Millisecond, result: &guide, crafts: cannedCrafts(sketchPlan)}
	scenarios["crafts-base"] = scenario{item: &parser.Item{Class: "Rings", Rarity: parser.RarityNormal, BaseType: "Sapphire Ring", ItemLevel: 12}, finalAt: 200 * time.Millisecond, result: &price.Result{}, crafts: cannedCrafts(sketchBase)}
	res2 := res
	// crafts-rough: V9, one rough profit, the item priced at low confidence.
	low := rareResultFor(direNail, price.BasisSimilar, 0.35, cheapRows)
	low.Diagnostics = nil
	low.Confidence, low.ConfidenceReason = price.ConfidenceLow, "prices vary widely"
	scenarios["crafts-rough"] = scenario{item: nail, steps: rareStepsFor(direNail, price.BasisSimilar, 0.35, price.ConfidenceLow, cheapRows),
		finalAt: 1500 * time.Millisecond, result: low, crafts: cannedCrafts(sketchRough)}
	// crafts-none: V13, nothing close enough to value a craft.
	scenarios["crafts-none"] = scenario{item: nail, steps: steps,
		finalAt: 1500 * time.Millisecond, result: res, crafts: cannedCrafts(sketchNone)}
	// crafts-leave: the user's ring at 6 div, only losses (V7).
	rich := leaveRows()
	for i := range rich {
		rich[i].div *= 5
	}
	res = rareResult(price.BasisSimilar, 6, rich)
	scenarios["crafts-leave"] = scenario{item: ring(false), steps: rareSteps(price.BasisSimilar, 6, price.ConfidenceMedium, rich),
		finalAt: 1500 * time.Millisecond, result: res, crafts: cannedCrafts(sketchLeave)}
	// crafts-timeout: the engine ran out of time; S again retries.
	scenarios["crafts-timeout"] = scenario{item: nail, steps: steps,
		finalAt: 1500 * time.Millisecond, result: res2, crafts: cannedCrafts(sketchTimeout)}

	// partial: the trade search has a price with medium confidence but is
	// still refining.
	// Then a later update with low confidence that waits for the rate limit:
	// the price shown stays; only the progress line changes.
	partial := append(rareSteps(price.BasisSimilar, 7, price.ConfidenceMedium, similarRows()),
		step{at: 1300 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(2.1),
			Listings: 2, Confidence: price.ConfidenceLow, URL: demoTradeURL, Note: "waiting 5 s for the trade rate limit…"},
			basis: price.BasisSimilar, like: 1})
	scenarios["partial"] = scenario{item: ring(false), steps: partial, finalAt: time.Minute,
		result: rareResult(price.BasisSimilar, 7, similarRows()), pngAt: 1500 * time.Millisecond}
	// partial-low: the price so far has low confidence: not shown yet.
	scenarios["partial-low"] = scenario{item: ring(false), finalAt: time.Minute,
		steps: []step{
			{at: 300 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true, URL: demoTradeURL,
				Note: "exact: 0 listings; near: 0 listings — searching…"}},
			{at: 900 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: div(2.2),
				Listings: 2, Confidence: price.ConfidenceLow, URL: demoTradeURL,
				Note: "waiting 5 s for the trade rate limit…"}},
		},
		result: rareResult(price.BasisSimilar, 7, similarRows()), pngAt: 1500 * time.Millisecond}
	// floor: worth less than one exalted (live pass).
	nailItem := &parser.Item{Class: "Rings", Rarity: parser.RarityRare, Name: "Dire Nail", BaseType: "Topaz Ring",
		ItemLevel: 51, Advanced: true}
	scenarios["floor"] = scenario{item: nailItem, finalAt: 1200 * time.Millisecond, result: floorResult(),
		steps: []step{{at: 300 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true, URL: demoTradeURL,
			Note: "exact: 0 listings; near: 0 listings — searching…"}}}}

	// waiting: nothing has answered yet.
	scenarios["waiting"] = scenario{item: ring(false), finalAt: time.Minute,
		result: rareResult(price.BasisSimilar, 7, similarRows()), pngAt: 700 * time.Millisecond}
	// waiting-rate: the trade source waits for the rate limit before searching.
	scenarios["waiting-rate"] = scenario{item: ring(false), finalAt: time.Minute,
		steps: []step{{at: 100 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Pending: true,
			Note: "waiting 12 s for the trade rate limit…"}}},
		result: rareResult(price.BasisSimilar, 7, similarRows()), pngAt: 900 * time.Millisecond}
}

// floorRows are the live pass's cheap item: the listings as good or better
// all ask 1 exalted, some for two days; a few worse ones too. Prices are in
// divines here; floorResult quotes them in exalted.
func floorRows() []listing {
	var rows []listing
	gaps := []string{"+8 life", "same stats", "+3% rarity", "+11 life", "+6% cast speed"}
	for i := 0; i < 22; i++ {
		st := price.StandingBetter
		if i%4 == 1 {
			st = price.StandingSame
		}
		rows = append(rows, listing{div: 1 / demoRates.ExaltedPerDivine, standing: st, gap: gaps[i%len(gaps)],
			age: time.Duration(2+i*3) * h, f: 1.05 + float64(i%3)*0.05, sets: i == 0})
	}
	for i, g := range []string{"no rarity", "−20 life", "no cast speed"} {
		rows = append(rows, listing{div: 1 / demoRates.ExaltedPerDivine, standing: price.StandingWorse, gap: g,
			age: time.Duration(5+i*7) * h, f: 0.8, lack: map[int]string{0: "rarity"}[i]})
	}
	return rows
}

// floorResult is the Dire Nail priced under one exalted by the trade search:
// "under 1 exalted", "Not worth listing." (overlay spec §6.4).
func floorResult() *price.Result {
	rows := floorRows()
	res := rareResultFor(direNail, price.BasisSimilar, 0.63/demoRates.ExaltedPerDivine, rows)
	res.Headline, res.Low, res.High = ex(0.63), ex(0.4), ex(1)
	// The estimator's wording; the confidence line leaves it out, as it repeats "Based on {n}
	// listings like yours." (spec §6.4).
	res.Confidence, res.ConfidenceReason = price.ConfidenceHigh, fmt.Sprintf("%d listings like yours", res.Like)
	res.Diagnostics = nil
	for i := range res.Compared {
		l := &res.Compared[i]
		l.Amount, l.Currency, l.CurrencyName = math.Round(l.Divine*demoRates.ExaltedPerDivine), "exalted", "Exalted Orb"
	}
	res.Sources[0].Estimate = ex(0.63)
	res.Sources[0].Tried = []string{"exact: 0 listings", "near: 0 listings",
		fmt.Sprintf("without +18%% increased Cast Speed: %d listings, ~0.63 exalted (used)", len(rows))}
	return res
}

// leaveRows are the listings behind sketch 1 (the user's ring at 1.2 div).
func leaveRows() []listing {
	return []listing{
		{div: 1.1, standing: price.StandingSame, gap: "same stats", age: 3 * h, sets: true},
		{div: 1.2, standing: price.StandingBetter, gap: "+8 mana", age: 9 * h, f: 1.05},
		{div: 1.4, standing: price.StandingBetter, gap: "+4% rarity", age: 20 * h, f: 1.15},
		{div: 0.6, standing: price.StandingWorse, gap: "no rarity", age: 6 * h, lack: "rarity"},
		{div: 0.9, standing: price.StandingWorse, gap: "−30 mana", age: 2 * h, f: 0.8},
	}
}

// Craft amounts in divine, through the overlay's number rules (craft spec
// §9): values and nets are estimates, costs are quoted.
func val(v float64) string  { return numfmt.Num(v, numfmt.SigEstimate) + " div" }
func cost(v float64) string { return numfmt.Num(v, numfmt.SigQuoted) + " div" }
func netDiv(v float64) string {
	if v < 0 {
		return "−" + val(-v)
	}
	return "+" + val(v)
}

// Craft advice lines, as main will convert them from the advisor.
func summaryFact(label, value string, gain int) ui.CraftLine {
	l := fact(label, value, gain)
	l.Summary = true
	return l
}
func verdict(t string) ui.CraftLine { return ui.CraftLine{Kind: ui.CraftVerdict, Text: t} }
func fact(label, value string, gain int) ui.CraftLine {
	return ui.CraftLine{Kind: ui.CraftFact, Text: label, Cost: value, Gain: gain}
}
func detail(t string) ui.CraftLine  { return ui.CraftLine{Kind: ui.CraftDetail, Text: t} }
func heading(t string) ui.CraftLine { return ui.CraftLine{Kind: ui.CraftHeading, Text: t} }
func note(t string) ui.CraftLine    { return ui.CraftLine{Kind: ui.CraftNote, Text: t} }
func craftStep(title, right string, gain int, details ...string) ui.CraftLine {
	return ui.CraftLine{Kind: ui.CraftStep, Text: title, Cost: right, Gain: gain, Details: details}
}

// craftNotes are the notes under the rows (craft spec §9.4, Revisions 5
// and 6); lowConfidence adds the first, on items priced at low confidence.
func craftNotes(lowConfidence bool) []ui.CraftLine {
	var out []ui.CraftLine
	if lowConfidence {
		out = append(out, note("This item's price is a low-confidence estimate; profits and losses scale with it."))
	}
	return append(out,
		note("Profit is the average worth after a step, minus the worth now and the step's cost. Values are this item's price, scaled by what its modifiers are worth after the craft."),
		note("Odds from POE2 How To Craft, patch 1.0.0."))
}

// roughLine is line 13 of a step with a profit that the guarded net does
// not confirm (craft spec Revision 6, rule 5).
const roughLine = "Rough estimate: the profit does not hold if buyers pay less for each modifier than estimated."

// essenceTitle is the longest step title the advisor writes.
const essenceTitle = "Perfect Essence of the Mind with Omen of Sinistral Crystallisation"

// sketchLeave is "Leave it as it is" with only losses (craft spec sketch 1,
// V7): the user's ring at 6 div, its best modifier desecrated.
func sketchLeave() []ui.CraftLine {
	lines := []ui.CraftLine{
		verdict("Leave it as it is: no step makes a profit on average."),
		heading("Loses on average"),
		craftStep(essenceTitle, netDiv(-0.48), -1,
			"Cost\t"+cost(0.60), fmt.Sprintf("Perfect Essence of the Mind %s and Omen of Sinistral Crystallisation %s.", cost(0.45), cost(0.15)),
			"Worth now\t"+val(6), "Worth after, on average\t"+val(6.1),
			"Chance of a profit\t8%", "Chance it ends worth less\t35%",
			fmt.Sprintf("Most likely gain: +(25–29)%% to Fire Resistance in place of \"+45%% to Lightning Resistance\", 22%%, then worth about %s.", val(6.5)),
			"5 outcomes from 5 modifiers."),
		craftStep("Divine Orb", netDiv(-1.6), -1,
			"Rerolls every modifier value on the item, the good rolls too.",
			"Cost\t"+cost(1), "Worth now\t"+val(6), "Worth after, on average\t"+val(5.4),
			"Chance of a profit\t21%", "Chance it ends worth less\t52%",
			"Valued over 200 sample rerolls."),
		craftStep("Chaos Orb with Omen of Dextral Erasure", netDiv(-2.1), -1,
			"Cost\t"+cost(0.31), fmt.Sprintf("Chaos Orb %s and Omen of Dextral Erasure %s.", cost(0.01), cost(0.30)),
			"Worth now\t"+val(6), "Worth after, on average\t"+val(4.2),
			"Chance of a profit\t6%", "Chance it ends worth less\t71%",
			"No outcome makes a profit.",
			"48 outcomes from 14 modifiers."),
		craftStep("Orb of Annulment with Omen of Light", netDiv(-4.4), -1,
			`Removes "13% increased Rarity of Items found", the item's desecrated modifier.`,
			"Cost\t"+cost(0.30), fmt.Sprintf("Orb of Annulment %s and Omen of Light %s.", cost(0.02), cost(0.28)),
			"Worth now\t"+val(6), "Worth after, on average\t"+val(1.9),
			"Chance it ends worth less\t100%",
			"No outcome makes a profit."),
		heading("Cannot be used on this item"),
		craftStep("Exalted Orb", "no open slot", 0, "Exalted Orb: no open slot."),
		craftStep("Desecration", "already desecrated", 0, "Desecration: the item already has a desecrated modifier (one per item)."),
		craftStep("Omen of Whittling", "not confirmed here", 0,
			"Omen of Whittling: the lowest-level modifier is desecrated; what Whittling does then is not confirmed."),
		craftStep("Reforge", "nothing to mark", 0, "Reforge: no modifier to mark; every modifier counts for the price."),
	}
	return append(lines, craftNotes(false)...)
}

// sketchGain is a verdict with a robust profit (craft spec sketch 2, V6): the
// Dire Nail, an open prefix and an open suffix, V0 0.35 div.
func sketchGain() []ui.CraftLine {
	lines := []ui.CraftLine{
		verdict("Best next step: Exalted Orb with Omen of Dextral Exaltation."),
		fact("Cost", cost(0.07), 0),
		detail(fmt.Sprintf("Exalted Orb %s and Omen of Dextral Exaltation %s.", cost(0.01), cost(0.06))),
		fact("Worth now", val(0.35), 0),
		fact("Worth after, on average", val(0.84), 1),
		summaryFact("Estimated profit", netDiv(0.42), 1),
		summaryFact("Chance of a profit", "34%", 0),
		summaryFact("Chance it ends worth less", "41%", 0),
		fact("Chance of a modifier buyers ignore", "30%", 0),
		fact("One result in twenty is worth at least", val(2.2), 0),
		detail(fmt.Sprintf("Most likely gain: +(16–30)%% to Fire Resistance, 5%%, then worth about %s.", val(0.9))),
		detail("66 outcomes from 16 modifiers."),
		detail("About 17% of these odds rest on estimated weights."),
		heading("Also profitable on average"),
		craftStep("Chaos Orb with Omen of Whittling", netDiv(0.3)+", rough", 1,
			"Cost\t"+cost(0.05), fmt.Sprintf("Chaos Orb %s and Omen of Whittling %s.", cost(0.01), cost(0.04)),
			"Worth now\t"+val(0.35), "Worth after, on average\t"+val(0.7),
			"Chance of a profit\t22%", "Chance it ends worth less\t38%",
			fmt.Sprintf("Most likely gain: +(16–30)%% to Fire Resistance in place of \"9%% increased Rarity of Items found\", 6%%, then worth about %s.", val(0.6)),
			"52 outcomes from 15 modifiers.", roughLine),
		heading("Could not be valued"),
		craftStep(essenceTitle, "34% not valued", 0,
			"Cost\t"+cost(0.60), "Worth now\t"+val(0.35),
			"34% of outcomes cannot be valued (no trade stat); they count as the lowest valued outcome, and never as more than the item is worth now.",
			"5 outcomes from 5 modifiers."),
		craftStep("Greater Exalted Orb", "price unknown", 0,
			"Cost\tprice unknown", "Worth now\t"+val(0.35), "Worth after, on average\t"+val(0.52),
			"Chance it ends worth more\t40%",
			"The cost is not known, so no profit can be given.",
			"41 outcomes from 12 modifiers."),
		craftStep("Preserved Collarbone", "rough odds", 0,
			"Cost\t"+cost(0.04),
			"It offers three modifiers and you keep one.",
			"Rough odds: the weights of desecrated modifiers are not published.",
			"At least one offer makes a profit\tat least 40% of bones",
			"+(16–30)% to Fire Resistance\tat least 12% of bones",
			"+(10–14)% to Chaos Resistance\tat least 9% of bones",
			"(7–12)% increased Rarity of Items found\tat least 7% of bones"),
		heading("Loses on average"),
		craftStep("Swift Alloy", netDiv(-0.05), -1,
			"Cost\t"+cost(0.10), "Worth now\t"+val(0.35), "Worth after, on average\t"+val(0.40),
			"Chance of a profit\t18%", "Chance it ends worth less\t30%",
			"No outcome makes a profit.",
			"3 outcomes from 1 modifier."),
		craftStep("Orb of Annulment", netDiv(-0.08), -1,
			"Cost\t"+cost(0.02), "Worth now\t"+val(0.35), "Worth after, on average\t"+val(0.29),
			"Chance of a profit\t9%", "Chance it ends worth less\t74%",
			"No outcome makes a profit.",
			"4 outcomes from 4 modifiers."),
		heading("Cannot be used on this item"),
		craftStep("Perfect Exalted Orb", "item level too low", 0,
			"Perfect Exalted Orb: no modifier of level 50 or more can roll at item level 51."),
		craftStep("Reforge", "nothing to mark", 0, "Reforge: no modifier to mark; every modifier counts for the price."),
	}
	return append(lines, craftNotes(false)...)
}

// sketchRough is V9 with one rough profit, on an item priced at low
// confidence (craft spec Revision 6): no step is recommended.
func sketchRough() []ui.CraftLine {
	lines := []ui.CraftLine{
		verdict("No step could be valued well enough to recommend; the possible ones are below."),
		heading("Profitable on average"),
		craftStep("Chaos Orb with Omen of Whittling", netDiv(0.3)+", rough", 1,
			"Cost\t"+cost(0.05), fmt.Sprintf("Chaos Orb %s and Omen of Whittling %s.", cost(0.01), cost(0.04)),
			"Worth now\t"+val(0.35), "Worth after, on average\t"+val(0.7),
			"Chance of a profit\t22%", "Chance it ends worth less\t38%",
			"52 outcomes from 15 modifiers.", roughLine),
		heading("Could not be valued"),
		craftStep("Divine Orb", "too close to call", 0,
			"Rerolls every modifier value on the item, the good rolls too.",
			"What it does to fractured and desecrated values is not confirmed.",
			"Cost\t"+cost(1), "Worth now\t"+val(0.35), "Worth after, on average\t"+val(1.5),
			"Valued over 200 sample rerolls."),
		craftStep(essenceTitle, "34% not valued", 0,
			"Cost\t"+cost(0.60), "Worth now\t"+val(0.35),
			"34% of outcomes cannot be valued (no trade stat); they count as the lowest valued outcome, and never as more than the item is worth now."),
		heading("Loses on average"),
		craftStep("Orb of Annulment", netDiv(-0.08), -1,
			"Cost\t"+cost(0.02), "Worth now\t"+val(0.35), "Worth after, on average\t"+val(0.29),
			"No outcome makes a profit.",
			"4 outcomes from 4 modifiers."),
	}
	return append(lines, craftNotes(true)...)
}

// sketchNone is V13 with the reason of Revision 5: the item itself has no
// value to scale.
func sketchNone() []ui.CraftLine {
	return []ui.CraftLine{verdict("No craft advice: no listing is close enough to this item to value a craft.")}
}

// sketchTimeout is V13 after the engine ran out of time: the overlay runs
// the advisor again on the next S.
func sketchTimeout() []ui.CraftLine {
	return []ui.CraftLine{verdict("No craft advice: working out the odds took too long. Close this panel and press S to try again.")}
}

// cannedCrafts answers with the lines of a sketch after the advisor's status
// lines (no trade search: craft spec Revision 5).
func cannedCrafts(sketch func() []ui.CraftLine) func(ctx context.Context, slow float64, report func(ui.CraftStatus)) ui.CraftAdvice {
	return func(ctx context.Context, slow float64, report func(ui.CraftStatus)) ui.CraftAdvice {
		pause := func(d time.Duration) bool {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(time.Duration(float64(d) * slow)):
				return true
			}
		}
		report(ui.CraftStatus{Text: "Working out the crafts…"})
		if !pause(150 * time.Millisecond) {
			return ui.CraftAdvice{Retry: true}
		}
		const n = 12
		for i := 1; i <= n; i++ {
			report(ui.CraftStatus{Text: fmt.Sprintf("Valuing outcomes (%d of %d)…", i, n)})
			if !pause(100 * time.Millisecond) {
				return ui.CraftAdvice{Retry: true}
			}
		}
		lines := sketch()
		return ui.CraftAdvice{Lines: lines, Retry: len(lines) == 1 && strings.HasSuffix(lines[0].Text, "press S to try again.")}
	}
}

// uniqueEntries are trade listings of the unique, without comparison.
func uniqueEntries() []price.Listing {
	e := func(amount float64, cur string, age time.Duration, st price.ListingStatus, seller string) price.Listing {
		l := price.Listing{Amount: amount, Currency: cur, Seller: seller, Status: st, Indexed: demoNow.Add(-age)}
		switch cur {
		case "exalted":
			l.CurrencyName, l.Divine = "Exalted Orb", amount/demoRates.ExaltedPerDivine
		case "divine":
			l.CurrencyName, l.Divine = "Divine Orb", amount
		case "chaos":
			l.CurrencyName, l.Divine = "Chaos Orb", amount/demoRates.ChaosPerDivine
		}
		return l
	}
	return []price.Listing{
		e(3, "exalted", 5*time.Minute, price.ListingBait, "Fraudster"),
		e(30, "exalted", 3*h, price.ListingUsed, "Mirrorlord"),
		e(34, "exalted", 12*time.Minute, price.ListingUsed, "Kalandra"),
		e(36, "exalted", 3*h, price.ListingDuplicate, "Kalandra"),
		e(6, "chaos", 26*h, price.ListingUsed, "Tinkerer"),
		e(38, "exalted", 50*h, price.ListingUsed, "Hoarder"),
		e(42, "exalted", 2*h, price.ListingUsed, "Greedy"),
		e(55, "exalted", 6*h, price.ListingAbove, "Seller7"),
	}
}

// waystoneEntries are trade listings of the waystone near its 4.24 ex.
func waystoneEntries() []price.Listing {
	e := func(amount float64, age time.Duration, st price.ListingStatus, seller string) price.Listing {
		return price.Listing{Amount: amount, Currency: "exalted", CurrencyName: "Exalted Orb", Divine: amount / demoRates.ExaltedPerDivine,
			Seller: seller, Status: st, Indexed: demoNow.Add(-age)}
	}
	return []price.Listing{
		e(0.5, 4*time.Minute, price.ListingBait, "Lure"),
		e(0.8, 9*time.Minute, price.ListingBait, "Lure2"),
		e(3.5, 40*time.Minute, price.ListingUsed, "Mapper"),
		e(3.8, 2*h, price.ListingUsed, "Atlas"),
		e(4, 25*time.Minute, price.ListingUsed, "Tablet"),
		e(4.2, 5*h, price.ListingUsed, "Runner"),
		e(4.24, 3*h, price.ListingUsed, "Delver"),
		e(4.3, 12*time.Minute, price.ListingUsed, "Shocker"),
		e(4.5, 8*h, price.ListingUsed, "Breach"),
		e(4.6, 6*time.Minute, price.ListingDuplicate, "Breach"),
		e(5, 26*h, price.ListingUsed, "Ritual"),
		e(5.5, 1*h, price.ListingUsed, "Expedition"),
		e(6, 3*h, price.ListingUsed, "Delirium"),
	}
}

func offers(price1 float64) []price.Listing {
	e := func(amount float64, stock int) price.Listing {
		return price.Listing{Amount: amount, Currency: "exalted", CurrencyName: "Exalted Orb",
			Divine: amount / demoRates.ExaltedPerDivine, Stock: stock, Status: price.ListingUsed, Indexed: demoNow.Add(-7 * time.Minute)}
	}
	return []price.Listing{e(price1, 1200), e(price1*1.01, 200), e(price1*1.02, 8000), e(price1*1.05, 90)}
}

var scenarios = map[string]scenario{
	"rare": {
		item: ring(false), steps: rareSteps(price.BasisSimilar, 7, price.ConfidenceMedium, similarRows()), finalAt: 1500 * time.Millisecond,
		result: rareResult(price.BasisSimilar, 7, similarRows()),
	},
	// rare-long: the ring with a key mod whose name is long, so its tooltip
	// label wraps to a second line.
	"rare-long": {
		item: ring(false), steps: rareStepsFor(longRing, price.BasisSimilar, 7, price.ConfidenceMedium, similarRows()), finalAt: 1500 * time.Millisecond,
		result: rareResultFor(longRing, price.BasisSimilar, 7, similarRows()),
	},
	"unique": {
		item: &parser.Item{Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kingsguard", BaseType: "Conqueror Plate",
			ItemLevel: 79, Corrupted: true},
		steps: []step{
			{at: 500 * time.Millisecond, src: price.SourceResult{Source: price.SourceNinja, Estimate: ex(42), Listings: 88,
				Confidence: price.ConfidenceHigh, URL: "https://poe.ninja/poe2/economy/conquerors-of-wraeclast/unique-armours"}},
			{at: 1100 * time.Millisecond, src: price.SourceResult{Source: price.SourceScout,
				Err: errors.New("context deadline exceeded (Client.Timeout exceeded while awaiting headers)")}},
			{at: 1600 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Estimate: ex(38), Low: ex(30), High: ex(55),
				Listings: 6, Total: 8, Confidence: price.ConfidenceMedium, URL: demoTradeURL, Entries: uniqueEntries()}},
		},
		finalAt: 1900 * time.Millisecond,
		result: &price.Result{
			Headline: ex(42), Confidence: price.ConfidenceHigh, HeadlineSource: price.SourceNinja, Basis: price.BasisMarket,
			Rates: demoRates, TradeURL: demoTradeURL, League: demoLeague,
			Diagnostics: []string{"Corrupted: compared with corrupted listings only."},
		},
	},
	"currency": {
		item: &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Divine Orb", StackSize: 3, MaxStackSize: 20},
		steps: []step{
			{at: 400 * time.Millisecond, src: price.SourceResult{Source: price.SourceNinja, Estimate: ex(195.8), Confidence: price.ConfidenceHigh}},
			{at: 900 * time.Millisecond, src: price.SourceResult{Source: price.SourceExchange, Estimate: ex(196), Listings: 10, Total: 40,
				Confidence: price.ConfidenceHigh, URL: demoExchangeURL, Entries: offers(196)}},
		},
		finalAt: 1300 * time.Millisecond,
		result: &price.Result{
			Headline: ex(196), Confidence: price.ConfidenceHigh, HeadlineSource: price.SourceExchange, Basis: price.BasisMarket,
			Rates: demoRates, TradeURL: demoExchangeURL, League: demoLeague, Listings: 10,
		},
	},
	"cheap": { // cheap stack priced by poe.ninja; bulk sellers ask far more
		item: &parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Scroll of Wisdom", StackSize: 8, MaxStackSize: 40},
		steps: []step{
			{at: 500 * time.Millisecond, src: price.SourceResult{Source: price.SourceNinja, Estimate: ex(0.00438), Confidence: price.ConfidenceMedium}},
			{at: 1200 * time.Millisecond, src: price.SourceResult{Source: price.SourceExchange, Estimate: ex(1), Listings: 10, Total: 25,
				Confidence: price.ConfidenceHigh, URL: demoExchangeURL, Entries: offers(1)}},
			{at: 1600 * time.Millisecond, src: price.SourceResult{Source: price.SourceScout, Err: errors.New("poe2scout: 503 Service Unavailable")}},
		},
		finalAt: 1900 * time.Millisecond,
		result: &price.Result{
			Headline: ex(0.00438), Confidence: price.ConfidenceMedium, ConfidenceReason: "one market source",
			HeadlineSource: price.SourceNinja, Basis: price.BasisMarket,
			TradeURL: demoExchangeURL, Rates: demoRates, League: demoLeague,
		},
	},
	"waystone": {
		item: &parser.Item{Class: "Waystones", Rarity: parser.RarityMagic, BaseType: "Shattering Waystone (Tier 6) of Shocking",
			WaystoneTier: 6, ItemLevel: 80},
		steps: []step{
			{at: 900 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Estimate: ex(4.24), Low: ex(3), High: ex(6),
				Listings: 10, Total: 866, Confidence: price.ConfidenceHigh, URL: demoTradeURL,
				Tried:   []string{"exact: 0 listings", "weaker rolls: 866 listings (3 excluded), ~4.24 exalted (used)"},
				Entries: waystoneEntries()}},
		},
		finalAt: 1300 * time.Millisecond,
		result: &price.Result{
			Headline: ex(4.24), Confidence: price.ConfidenceHigh, Listings: 10, HeadlineSource: price.SourceTrade,
			Basis: price.BasisAsks, TradeURL: demoTradeURL, Rates: demoRates, League: demoLeague,
			Cautions:    []string{"Priced from waystones with weaker rolls: treat it as a floor."},
			Diagnostics: []string{"2 bait listings ignored."},
		},
	},
	"noprice": {
		item: &parser.Item{Class: "Rings", Rarity: parser.RarityMagic, BaseType: "Sapphire Ring of the Penguin", ItemLevel: 12},
		steps: []step{
			{at: 800 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, URL: demoTradeURL, Note: "no instant-buyout listings",
				Tried: []string{"exact: 0 listings", "any base: 0 listings", "weaker rolls: 0 listings"}}},
		},
		finalAt: 1200 * time.Millisecond,
		// A result without a price has no Basis; its cautions still show and
		// its diagnostics are listed in Details (spec §9).
		result: &price.Result{TradeURL: demoTradeURL, Rates: demoRates, League: demoLeague,
			Cautions:    []string{`1 mod is not in the price: "+2 to Level of all Penguin Skills".`},
			Diagnostics: []string{"no source could price this item"}},
	},
	// noprice-unidentified: an unidentified rare without a price (live pass).
	"noprice-unidentified": {
		item: &parser.Item{Class: "Quarterstaves", Rarity: parser.RarityRare, BaseType: "Wrapped Quarterstaff", ItemLevel: 68,
			Unidentified: true},
		steps: []step{
			{at: 800 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, URL: demoTradeURL, Note: "no instant-buyout listings",
				Tried: []string{"exact: 0 listings", "any base: 0 listings"}}},
		},
		finalAt: 1200 * time.Millisecond,
		result:  &price.Result{TradeURL: demoTradeURL, Rates: demoRates, League: demoLeague},
	},
	// quest: a quest item cannot be traded; the trade search (still run
	// today) finds nothing.
	"quest": {
		item: &parser.Item{Class: "Quest Items", Rarity: parser.Rarity("Quest"), BaseType: "Kabala Clan Relic"},
		steps: []step{
			{at: 800 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, URL: demoTradeURL, Note: "no instant-buyout listings",
				Tried: []string{"exact: 0 listings"}}},
		},
		finalAt: 1200 * time.Millisecond,
		result:  &price.Result{TradeURL: demoTradeURL, Rates: demoRates, League: demoLeague},
	},
	// maintenance: the trade site is down for maintenance and nothing else
	// prices the item.
	"maintenance": {
		item: ring(false),
		steps: []step{
			{at: 600 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, URL: demoTradeURL,
				Err: fmt.Errorf("search: %w", errMaintenance("search", 405))}},
		},
		finalAt: 900 * time.Millisecond,
		result:  &price.Result{TradeURL: demoTradeURL, Rates: demoRates, League: demoLeague},
	},
	// maintenance-unique: poe.ninja still prices the unique; the trade
	// search is down for maintenance (Details, Sources).
	"maintenance-unique": {
		item: &parser.Item{Class: "Body Armours", Rarity: parser.RarityUnique, Name: "Kingsguard", BaseType: "Conqueror Plate",
			ItemLevel: 79, Corrupted: true},
		steps: []step{
			{at: 500 * time.Millisecond, src: price.SourceResult{Source: price.SourceNinja, Estimate: ex(42), Listings: 88,
				Confidence: price.ConfidenceHigh, URL: "https://poe.ninja/poe2/economy/conquerors-of-wraeclast/unique-armours"}},
			{at: 800 * time.Millisecond, src: price.SourceResult{Source: price.SourceScout, Estimate: ex(40), Listings: 31,
				Confidence: price.ConfidenceMedium}},
			{at: 1100 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, URL: demoTradeURL,
				Err: fmt.Errorf("search: %w", errMaintenance("search", 503))}},
		},
		finalAt: 1400 * time.Millisecond,
		result: &price.Result{
			Headline: ex(42), Confidence: price.ConfidenceHigh, HeadlineSource: price.SourceNinja, Basis: price.BasisMarket,
			Rates: demoRates, TradeURL: demoTradeURL, League: demoLeague,
		},
	},
	"ratelimit": {
		item: ring(false),
		steps: []step{
			{at: 600 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, URL: demoTradeURL,
				Err:  fmt.Errorf("search: %w", &trade.RateLimitError{Policy: "trade-search-request-limit", Wait: 40 * time.Second}),
				Note: "rate limited, retry in 40s"}},
		},
		finalAt: 900 * time.Millisecond,
		result:  &price.Result{TradeURL: demoTradeURL, Rates: demoRates, League: demoLeague},
	},
	"nofinal": {
		item: &parser.Item{Class: "Waystones", Rarity: parser.RarityNormal, BaseType: "Waystone (Tier 15)", WaystoneTier: 15, ItemLevel: 79},
		steps: []step{
			{at: 700 * time.Millisecond, src: price.SourceResult{Source: price.SourceTrade, Err: errors.New("400 Invalid query")}},
		},
		finalAt: 1 * time.Second,
	},
	// legacy: what the pricing code produced before Basis, Compared, Cautions
	// and Diagnostics existed. The overlay falls back (overlay spec §9).
	"legacy": {
		item: &parser.Item{Class: "Helmets", Rarity: parser.RarityRare, Name: "Doom Visor", BaseType: "Archon Crown",
			ItemLevel: 82, Quality: 20, Advanced: true},
		steps: []step{
			{at: 600 * time.Millisecond, src: price.SourceResult{
				Source: price.SourceTrade, Estimate: div(1.5), Low: div(0.8), High: div(2.1),
				Listings: 14, Total: 63, Confidence: price.ConfidenceHigh, URL: demoTradeURL,
				Note:    "closest listings lack 20% increased Critical Hit Chance; exact match: 1 at ~2.40 divine; 3 bait listings ignored",
				Entries: legacyEntries(),
			}},
			{at: 1300 * time.Millisecond, src: price.SourceResult{Source: price.SourceScout, Err: errors.New("poe2scout: 503 Service Unavailable")}},
		},
		finalAt: 2 * time.Second,
		result: &price.Result{
			Headline: div(1.5), Low: div(0.8), High: div(2.1), Confidence: price.ConfidenceHigh, Listings: 14,
			HeadlineSource: price.SourceTrade, TradeURL: demoTradeURL, Rates: demoRates, Mine: demoMine(),
			Warnings: []string{"2 mods could not be matched: \"Grants 1 additional Skill Slot\"", "league auto-detected: Conquerors of Wraeclast"},
		},
	},
}

// legacyEntries are trade entries with items but no comparison fields.
func legacyEntries() []price.Listing {
	out := uniqueEntries()
	for i := range out {
		out[i].Divine = out[i].Amount / 40 // cheaper: a 1.5 divine helmet
		out[i].Amount, out[i].Currency, out[i].CurrencyName = out[i].Divine, "divine", "Divine Orb"
		out[i].Item = theirs(i, []float64{0.95, 1.1, 1.0, 0.8, 1.3, 0.5, 0.7, 1.2}[i%8], nil, i%3 == 0)
		out[i].Item.BaseType = "Archon Crown"
	}
	return out
}

// demoCompare is price.Compare, with the role effects the overlay shows made
// sure of (incomparable when theirs lacks a key mod of yours, trash extras
// counted apart).
func demoCompare(mine, theirs *price.ItemSummary) price.Comparison {
	c := price.Compare(mine, theirs)
	if !c.Incomparable {
		for _, m := range mine.Mods {
			if m.Role != modvalue.Key {
				continue
			}
			found := false
			for _, t := range theirs.Mods {
				found = found || t.StatID == m.StatID
			}
			if !found {
				c.Incomparable, c.Reason = true, m.Text
				break
			}
		}
	}
	return c
}

func sketchPlan() []ui.CraftLine {
	return renderSketch(&craft.Advice{Final: true, Verdict: craft.Verdict{ID: craft.VPlan}, BudgetDivine: .2,
		Plan: &craft.Plan{First: "Orb of Annulment", Cost: .05, MaxCost: .06, Net: .12, Ahead: .67, Behind: .28, Guarded: .02, Branches: []craft.Branch{
			{Removed: "+74 to maximum Life", P: .5, Next: "Exalted Orb"}, {Removed: "+25% to Cold Resistance", P: .5}}},
		Market: &craft.OutcomeCheck{Title: "Orb of Annulment → Exalted Orb", Change: "+32% to Fire Resistance in place of +74 to maximum Life", Predicted: .7, Median: .68, Count: 5}})
}
func sketchBase() []ui.CraftLine {
	return renderSketch(&craft.Advice{Final: true, Patch: "1.0.0", Verdict: craft.Verdict{ID: craft.VBase}, BaseOptions: []craft.BaseOption{
		{Action: "Upgrade to magic", Name: "Orb of Transmutation", Cost: .001, CostKnown: true, Priority: .055, Outcomes: []string{"3% · +(6–10)% to Cold Resistance", "3% · +(5–8) to Dexterity"}},
	}})
}

func renderSketch(a *craft.Advice) []ui.CraftLine {
	var out []ui.CraftLine
	kinds := map[craft.LineKind]ui.CraftLineKind{craft.LineFact: ui.CraftFact, craft.LineDetail: ui.CraftDetail, craft.LineHeading: ui.CraftHeading, craft.LineVerdict: ui.CraftVerdict, craft.LineStep: ui.CraftStep, craft.LineNote: ui.CraftNote}
	for _, l := range craft.Render(a, nil) {
		out = append(out, ui.CraftLine{Page: l.Page, Hint: l.Hint, Kind: kinds[l.Kind], Summary: l.SummaryFact(), Text: l.Text, Indent: l.Indent, Cost: l.Right, Gain: l.Gain, Details: l.Details})
	}
	return out
}
