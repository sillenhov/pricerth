package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"pricerth/config"
	"pricerth/internal/auth"
	"pricerth/internal/clipboard"
	"pricerth/internal/gamedata"
	"pricerth/internal/launcher"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
	"pricerth/internal/ui"
)

func main() {
	if code, handled := platformCommand(os.Args[1:]); handled {
		os.Exit(code)
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, runCheck))
}

// usageLine is the check's synopsis, printed after a bad argument.
const usageLine = "usage: pricerth check [--debug [--crafts] | --json | --dry-run] [--ui-debug] [--no-history] [--file PATH] [--exclude-item ID[,ID...]]"

// run dispatches the command line (without the program name) and returns the exit code. Help
// (`help`, `-h`, `--help`, and either flag anywhere after `check`) goes to stdout with 0; a bad
// argument of the check (an unknown one, a flag without its value, a value that does not parse,
// flags that do not go together) is one line on stderr naming it and the usage line, with 2. In
// both cases check is not called: it reads the config and the clipboard and may open a window.
func run(args []string, stdout, stderr io.Writer, check func(checkFlags)) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 1
	}
	switch args[0] {
	case "practice":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: pricerth practice")
			return 2
		}
		c := practiceCheck()
		if c.Err != nil {
			fmt.Fprintln(stderr, c.Err)
			return 1
		}
		ui.Show(c.Item, c.Updates, c.Final, c.Options)
		return 0
	case "startup":
		if len(args) != 2 || !slices.Contains([]string{"on", "off", "status"}, args[1]) {
			fmt.Fprintln(stderr, "usage: pricerth startup on | off | status")
			return 2
		}
		if args[1] != "status" {
			if err := launcher.SetStartup(args[1] == "on"); err != nil {
				fmt.Fprintln(stderr, "pricerth startup:", err)
				return 1
			}
		}
		on, err := launcher.Startup()
		if err != nil {
			fmt.Fprintln(stderr, "pricerth startup:", err)
			return 1
		}
		if on {
			fmt.Fprintln(stdout, "on")
		} else {
			fmt.Fprintln(stdout, "off")
		}
		return 0
	case "plan":
		if err := planCLI(args[1:], stdout); err != nil {
			fmt.Fprintln(stderr, "pricerth plan:", err)
			return 1
		}
		return 0
	case "check":
		if slices.Contains(args[1:], "-h") || slices.Contains(args[1:], "--help") {
			printUsage(stdout)
			return 0
		}
		flags, err := parseCheckFlags(args[1:])
		if err == nil {
			err = flagError(flags)
		}
		if err != nil {
			fmt.Fprintf(stderr, "pricerth check: %v\n%s\n", err, usageLine)
			return 2
		}
		check(flags)
		return 0
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "Unknown command: %s\n", args[0])
		printUsage(stdout)
		return 1
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `pricerth - Path of Exile 2 price checker for %s

Usage:
  pricerth practice       try an offline price check and craft
  pricerth startup on | off | status   manage launch at sign-in
  pricerth plan ITEM.txt [REQUEST.json]
  pricerth check [--debug [--crafts] | --json | --dry-run] [--ui-debug] [--no-history] [--file PATH]
                 [--exclude-item ID[,ID...]]

%s

Flags:
  --debug       print the parsed item, stat matches and every source's answer
                instead of opening the overlay
  --crafts      with --debug: print the craft advice and its odds
  --json        print the result as JSON (no overlay); for scripts
  --dry-run     show the searches that would run, without pricing
  --exclude-item ID[,ID...]
                ignore these listed items (by trade item id) when pricing; for testing
  --no-history  skip reading and recording local price history for this check
  --ui-debug    log overlay diagnostics to stderr
  --file PATH   read an item from a file or use - for standard input
  -h, --help    print this help

Config: %s
Cache:  %s

See %s for setup.
`, platformName, platformGuide, config.Path(), config.CacheDir(), setupDoc)
}

type checkFlags struct {
	stored       *project.WorkItem
	noHistory    bool
	debug        bool
	crafts       bool     // with debug: print the craft advice (craft spec §10)
	json         bool     // print the result as one JSON object (no overlay)
	dryRun       bool     // print the searches, price nothing
	excludeItems []string // trade item ids to ignore when pricing
	uiDebug      bool
	file         string
	png          string // hidden: render the overlay to this PNG and exit (run under GTK broadway)
	tooltip      int    // hidden, with png: show this listing's tooltip inline (1-based)
}

// parseCheckFlags parses the check's arguments. The error names the first argument it cannot
// take: an unknown one, a flag without its value (none, empty, or the next flag), or a --tooltip
// that is not a listing number; or two of --debug, --json and --dry-run.
func parseCheckFlags(args []string) (checkFlags, error) {
	var f checkFlags
	for i := 0; i < len(args); i++ {
		arg := args[i]
		value := func() (string, error) {
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" || strings.HasPrefix(args[i+1], "--") {
				return "", fmt.Errorf("%s needs a value", arg)
			}
			i++
			return args[i], nil
		}
		switch arg {
		case "--debug":
			f.debug = true
		case "--no-history":
			f.noHistory = true
		case "--crafts":
			f.crafts = true
		case "--json":
			f.json = true
		case "--dry-run":
			f.dryRun = true
		case "--exclude-item":
			v, err := value()
			n := len(f.excludeItems)
			for _, id := range strings.Split(v, ",") {
				if id = strings.TrimSpace(id); id != "" {
					f.excludeItems = append(f.excludeItems, id)
				}
			}
			if err == nil && len(f.excludeItems) == n {
				err = fmt.Errorf("%s needs a value", arg)
			}
			if err != nil {
				return f, err
			}
		case "--ui-debug":
			f.uiDebug = true
		case "--file", "--png":
			v, err := value()
			if err != nil {
				return f, err
			}
			if arg == "--file" {
				f.file = v
			} else {
				f.png = v
			}
		case "--tooltip":
			v, err := value()
			if err != nil {
				return f, err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return f, fmt.Errorf("%s: %q is not a listing number", arg, v)
			}
			f.tooltip = n
		default:
			return f, fmt.Errorf("unknown argument %q", arg)
		}
	}
	// One output at a time: the first two of --debug, --json and --dry-run given are named.
	var outputs []string
	for _, o := range []struct {
		on   bool
		name string
	}{{f.debug, "--debug"}, {f.json, "--json"}, {f.dryRun, "--dry-run"}} {
		if o.on {
			outputs = append(outputs, o.name)
		}
	}
	if len(outputs) > 1 {
		return f, fmt.Errorf("%s and %s exclude each other", outputs[0], outputs[1])
	}
	return f, nil
}

// runCheck runs a check with flags (run has parsed and checked them).
func runCheck(flags checkFlags) {
	if flags.file == "" && !flags.dryRun {
		ui.EndPrevious()
	}
	text, err := readItemText(flags.file)
	if err != nil {
		fail(flags.debug || flags.json || flags.dryRun, ui.Options{}, err)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	newCheckRuntime().start(ctx, flags, text, func(c ui.Check) {
		if c.Err != nil {
			fail(flags.debug || flags.json || flags.dryRun, c.Options, c.Err)
			return
		}
		ui.Show(c.Item, c.Updates, c.Final, c.Options)
	})
}

func (r *checkRuntime) start(parent context.Context, flags checkFlags, text string, show func(ui.Check)) {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: config %s: %v (using defaults)\n", config.Path(), err)
	}
	printConfigWarnings(os.Stderr, cfg.Warnings)
	uiOpts := ui.Options{
		ProjectDir:       filepath.Join(filepath.Dir(config.Path()), "projects"),
		NoHistory:        flags.noHistory,
		CloseOnMouseMove: config.Enabled(cfg.UI.CloseOnMouseMove),
		CloseDistance:    cfg.UI.CloseDistance,
		Position:         cfg.UI.Position,
		FixedX:           cfg.UI.FixedX,
		FixedY:           cfg.UI.FixedY,
		Debug:            flags.uiDebug,
		DemoPNG:          flags.png,
		StartListings:    flags.png != "",
		DemoTooltip:      flags.tooltip,
	}

	var item *parser.Item
	uiOpts.Remember = !flags.noHistory && config.Enabled(cfg.History) && config.Enabled(cfg.RememberItems)
	if w := flags.stored; w != nil {
		item, err = w.Item, nil
		uiOpts.Stored = true
		uiOpts.Workspace = w.Page
		if uiOpts.Workspace == "" {
			uiOpts.Workspace = "Plan"
		}
		text = w.ID
	} else {
		item, err = parser.Parse(text)
	}
	if err != nil || item == nil {
		show(ui.Check{Options: uiOpts, Err: fmt.Errorf("could not read item data: hover an item in game, then press the hotkey")})
		return
	}

	cacheDir := config.CacheDir()
	data := r.dataFor(cacheDir, cfg.UserAgent())
	game := data.game
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)

	// detected is the league when it was auto-detected (below).
	detected := ""
	// loadDeps loads the stat index and static game data (both disk-cached)
	// and, with session, the optional session cookie.
	loadDeps := func(session bool) (price.Deps, notes) {
		var (
			wg      sync.WaitGroup
			idx     *stats.Index
			idxErr  error
			poesess string
		)
		wg.Add(2)
		go func() { defer wg.Done(); idx, idxErr = data.stats(ctx) }()
		go func() { defer wg.Done(); _ = game.LoadStatic(ctx) }()
		if session {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if s, err := auth.GetPOESESSID(); err == nil {
					poesess = s
				}
			}()
		}
		wg.Wait()
		if idx == nil {
			idx = &stats.Index{}
		}
		// After a failed load idx is empty and matches nothing: price.Run then
		// does not load the stat data a second time (the warning above says
		// why mods were not matched).
		rules, ruleWarnings := modvalue.NewFromLists(modvalue.Lists{Key: cfg.Mods.Key, Valuable: cfg.Mods.Valuable, Minor: cfg.Mods.Minor, Trash: cfg.Mods.Trash, Normal: cfg.Mods.Normal, OpenSlotValue: cfg.Mods.OpenSlotValue})
		deps := price.Deps{Game: game, Stats: idx, CacheDir: cacheDir, UserAgent: cfg.UserAgent(), POESESSID: poesess, Mods: rules}
		return deps, ownNotes(cfg.Warnings, ruleWarnings, idxErr, detected)
	}

	// A dry run prices nothing: no league, no session, no price request.
	if flags.dryRun {
		defer cancel()
		runDryRun(item, loadDeps)
		return
	}

	// A cached league list answers at once whatever its age (one older than 6 h is refreshed in
	// the background for the next check); only a first check without one waits for it. It is
	// needed before the overlay opens because the footer shows it.
	league := cfg.League
	if flags.stored != nil {
		league = flags.stored.League
	}
	if league == "" && !price.IsQuestItem(item) { // a quest item is not searched: no league needed

		l, err := game.DefaultLeague(ctx)
		if err != nil {
			cancel()
			show(ui.Check{Options: uiOpts, Err: fmt.Errorf("could not detect the current league (set \"league\" in %s): %w", config.Path(), err)})
			return
		}
		league, detected = l, l
	}
	uiOpts.League = league
	uiOpts.Icons = gamedata.NewIcons(cacheDir)

	opts := price.Options{
		RecordHistory:  !flags.noHistory && config.Enabled(cfg.History),
		RecordSearches: config.Enabled(cfg.SearchHistory), HistoryDays: cfg.HistoryDays,
		League:       league,
		PreferUnit:   price.Unit(cfg.Unit),
		DisableNinja: !config.Enabled(cfg.Sources.PoeNinja),
		DisableScout: !config.Enabled(cfg.Sources.Poe2Scout),
		ExcludeItems: flags.excludeItems,
	}

	// prepare loads what pricing needs. It runs after the overlay is already open.
	// The craft advisor reuses what it loaded: checkDeps is set before the
	// final result is sent, and the advisor runs only after it (on S).
	var (
		depsMu     sync.Mutex
		checkDeps  price.Deps
		checkNotes notes
	)
	loaded := prepareFor(item, cfg.Warnings, func() (price.Deps, notes) { return loadDeps(true) })
	prepare := func() (price.Deps, notes) {
		deps, own := loaded()
		depsMu.Lock()
		checkDeps, checkNotes = deps, own
		depsMu.Unlock()
		return deps, own
	}
	// The crafting engine is built on the first S (or with --crafts), never here.
	crafts := newCrafter(opts, func() price.Deps {
		depsMu.Lock()
		defer depsMu.Unlock()
		return checkDeps
	}, r.engine)
	crafts.budget = cfg.Crafts.BudgetDivine
	crafts.market = config.Enabled(cfg.Crafts.CheckMarket)

	switch {
	case flags.json:
		defer cancel()
		runJSON(ctx, item, opts, prepare)
		return
	case flags.debug:
		defer cancel()
		var c *crafter
		if flags.crafts {
			c = crafts
		}
		runDebug(ctx, item, opts, prepare, c)
		return
	}
	reprice := func(ctx context.Context, choices []price.FilterChoice, fresh bool) *price.Result {
		depsMu.Lock()
		deps, own := checkDeps, checkNotes
		depsMu.Unlock()
		custom := opts
		custom.Filters = choices
		custom.FreshOffers = fresh
		// Respect privacy changes made in another open workspace.
		custom.RecordHistory = false
		if latest, err := config.Load(); err == nil && !flags.noHistory {
			custom.RecordHistory = config.Enabled(latest.History)
			custom.RecordSearches = config.Enabled(latest.SearchHistory)
			custom.HistoryDays = latest.HistoryDays
		}
		if fresh {
			custom.RecordHistory = false
			custom.RecordSearches = false
		}
		res := price.Run(ctx, item, custom, deps, nil)
		own.addTo(res)
		return res
	}
	uiOpts.Reprice = func(ctx context.Context, choices []price.FilterChoice) *price.Result {
		return reprice(ctx, choices, false)
	}
	uiOpts.RefreshOffers = func(ctx context.Context, choices []price.FilterChoice) *price.Result {
		return reprice(ctx, choices, true)
	}
	uiOpts.Crafts = craftsFor(item, crafts)
	uiOpts.Summarize = func(it *parser.Item) *price.ItemSummary { return price.CandidateSummary(it, crafts.deps()) }
	uiOpts.Valuer = crafts.revaluer
	uiOpts.Targets = targetsFor(item, crafts)
	uiOpts.TargetBudget = crafts.budget

	key := recentKey(text, cfg, opts)
	uiOpts.Recent = r.recall(key)
	updates := make(chan price.Update, 32)
	final := make(chan *price.Result, 1)
	go func() {
		defer cancel()
		deps, own := prepare()
		res := price.Run(ctx, item, opts, deps, updates)
		close(updates)
		if res != nil {
			own.addTo(res)
		}
		if ctx.Err() == nil {
			r.remember(key, res)
		}
		final <- res
		close(final)
	}()
	show(ui.Check{Item: item, Updates: updates, Final: final, Options: uiOpts})
}

// prepareFor is prepare, except for an item that is never searched (a quest
// item, R3-2): nothing is loaded and nothing is sent; only the config's
// warnings are kept.
func prepareFor(item *parser.Item, cfgWarnings []string, prepare func() (price.Deps, notes)) func() (price.Deps, notes) {
	if price.IsQuestItem(item) {
		return func() (price.Deps, notes) { return price.Deps{}, ownNotes(cfgWarnings, nil, nil, "") }
	}
	return prepare
}

// notes are main's own messages for a result, as price.Result sorts its own.
type notes struct{ cautions, diagnostics []string }

// configCaution is the one caution for any number of mistakes in the
// user's config or mod lists (estimator spec 8.6, caution 5).
const configCaution = "config.json has a mistake; see Details."

// ownNotes sorts main's own messages (estimator spec 8.6): the mod lists'
// ruleWarnings and the config's cfgWarnings are diagnostics, with
// configCaution once when there is any; a failed stat data load (statErr;
// price.Run gives its caution, as main passes it the empty index) and the
// auto-detected league (detected; "" = set in the config) are diagnostics.
func ownNotes(cfgWarnings, ruleWarnings []string, statErr error, detected string) notes {
	var n notes
	if len(cfgWarnings)+len(ruleWarnings) > 0 {
		n.cautions = append(n.cautions, configCaution)
	}
	n.diagnostics = append(n.diagnostics, ruleWarnings...)
	n.diagnostics = append(n.diagnostics, cfgWarnings...)
	if statErr != nil {
		n.diagnostics = append(n.diagnostics, "stat data unavailable: mods were not matched ("+statErr.Error()+")")
	}
	if detected != "" {
		n.diagnostics = append(n.diagnostics, "league auto-detected: "+detected)
	}
	return n
}

// all is the cautions, then the diagnostics.
func (n notes) all() []string { return append(slices.Clone(n.cautions), n.diagnostics...) }

// addTo adds n to res; res.Warnings stays its cautions followed by its
// diagnostics.
func (n notes) addTo(res *price.Result) {
	price.DumpPoolFromEnv(res, os.Stderr) // every check path passes here: PRICERTH_DUMP_POOL records the pool for tests
	res.Cautions = append(res.Cautions, n.cautions...)
	res.Diagnostics = append(res.Diagnostics, n.diagnostics...)
	res.Warnings = append(slices.Clone(res.Cautions), res.Diagnostics...)
}

// printConfigWarnings prints config.Validate's warnings, which already start
// with "config: ".
func printConfigWarnings(w io.Writer, warnings []string) {
	for _, msg := range warnings {
		fmt.Fprintf(w, "Warning: %s\n", msg)
	}
}

// newGameData returns the game data client for cacheDir; its
// /api/trade2/data requests send userAgent (the configured User-Agent).
func newGameData(cacheDir, userAgent string) *gamedata.Data {
	game := gamedata.New(cacheDir)
	game.UserAgent = userAgent
	return game
}

func readItemText(file string) (string, error) {
	if file == "-" {
		const maxSize = 1 << 20
		b, err := io.ReadAll(io.LimitReader(os.Stdin, maxSize+1))
		if len(b) > maxSize {
			return "", fmt.Errorf("item text from standard input exceeds 1 MiB")
		}
		if err == nil && len(b) == 0 {
			return "", clipboard.ErrNoText
		}
		return string(b), err
	}
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	text, err := clipboard.CopyAndRead()
	if err != nil {
		return "", fmt.Errorf("failed to read the item from the clipboard: %w", err)
	}
	return text, nil
}

// printItem prints the item's header line and flags.
func printItem(item *parser.Item) {
	fmt.Printf("=== item ===\n%s | %s | %s | %s | ilvl %d | advanced=%v\n", item.Class, item.Rarity, item.Name, item.BaseType, item.ItemLevel, item.Advanced)
	flags := []string{}
	for name, on := range map[string]bool{"corrupted": item.Corrupted, "twice corrupted": item.TwiceCorrupted, "sanctified": item.Sanctified, "mirrored": item.Mirrored, "unidentified": item.Unidentified, "fractured item": item.FracturedItem} {
		if on {
			flags = append(flags, name)
		}
	}
	if len(flags) > 0 {
		fmt.Printf("flags: %v\n", flags)
	}
}

// prepareAndPrintMods runs prepare and prints the item's mods with their trade
// stat ids.
func prepareAndPrintMods(item *parser.Item, prepare func() (price.Deps, notes)) (price.Deps, notes) {
	start := time.Now()
	deps, own := prepare()
	statsLoaded := false
	if ix, ok := deps.Stats.(*stats.Index); ok {
		statsLoaded = ix.Len() > 0
	}
	fmt.Printf("prepared in %s (stats loaded: %v)\n", time.Since(start).Round(time.Millisecond), statsLoaded)

	fmt.Printf("\n=== mods (%d) ===\n", len(item.Mods))
	for _, m := range item.Mods {
		line := fmt.Sprintf("  [%-10s] %-55q", m.Type, m.Text)
		if statsLoaded {
			if match, ok := deps.Stats.Match(m); ok {
				line += fmt.Sprintf(" -> %s (value %g)", match.ID, match.Value)
			} else {
				line += " -> NO MATCH"
			}
		}
		fmt.Println(line)
	}
	return deps, own
}

// runDryRun prints the item, its mods and the searches a check would run,
// without contacting any price source.
func runDryRun(item *parser.Item, loadDeps func(session bool) (price.Deps, notes)) {
	printItem(item)
	if price.IsQuestItem(item) {
		printDryRunPlan(os.Stdout, item, nil)
		return
	}
	deps, own := prepareAndPrintMods(item, func() (price.Deps, notes) { return loadDeps(false) })
	var matcher stats.Matcher
	if ix, ok := deps.Stats.(*stats.Index); ok && ix.Len() > 0 {
		matcher = ix
	}
	printDryRunPlan(os.Stdout, item, func() *trade.Plan { return trade.BuildQueryWith(item, matcher, deps.Game, deps.Mods) })
	for _, w := range own.all() {
		fmt.Printf("warning: %s\n", w)
	}
}

// runJSON prices the item without the overlay and prints the result as one
// JSON object on stdout (see jsonResult); progress and errors go to stderr.
func runJSON(ctx context.Context, item *parser.Item, opts price.Options, prepare func() (price.Deps, notes)) {
	deps, own := prepare()
	updates := make(chan price.Update, 8)
	done := make(chan struct{})
	go func() {
		for u := range updates {
			s := u.Source
			switch {
			case s.Err != nil:
				fmt.Fprintf(os.Stderr, "%s: error: %v\n", s.Source, s.Err)
			case s.Pending:
				fmt.Fprintf(os.Stderr, "%s: %s\n", s.Source, s.Note)
			default:
				fmt.Fprintf(os.Stderr, "%s: %s (%d listings)\n", s.Source, s.Estimate, s.Listings)
			}
		}
		close(done)
	}()
	res := price.Run(ctx, item, opts, deps, updates)
	close(updates)
	<-done
	if res == nil {
		fmt.Fprintln(os.Stderr, "error: the price check ended without a result")
		os.Exit(1)
	}
	own.addTo(res)
	b, err := json.MarshalIndent(jsonResult(res), "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Printf("%s\n", b)
}

// runDebug prints the debug output; with c (--crafts) the craft advice after it.
func runDebug(ctx context.Context, item *parser.Item, opts price.Options, prepare func() (price.Deps, notes), c *crafter) {
	printItem(item)
	deps, own := prepareAndPrintMods(item, prepare)

	updates := make(chan price.Update, 8)
	done := make(chan struct{})
	go func() {
		for u := range updates {
			s := u.Source
			switch {
			case s.Err != nil:
				fmt.Printf("\n=== source %s: ERROR %v (%s)\n", s.Source, s.Err, s.Elapsed.Round(time.Millisecond))
			case s.Pending:
				fmt.Printf("--- %s (searching): %s %s\n", s.Source, s.Estimate, s.Note)
				continue
			default:
				fmt.Printf("\n=== source %s: %s [%s .. %s] listings=%d total=%d confidence=%s (%s)\n    note: %s\n    url: %s\n",
					s.Source, s.Estimate, s.Low, s.High, s.Listings, s.Total, s.Confidence, s.Elapsed.Round(time.Millisecond), s.Note, s.URL)
			}
			for _, t := range s.Tried {
				fmt.Printf("    tried: %s\n", t)
			}
		}
		close(done)
	}()
	res := price.Run(ctx, item, opts, deps, updates)
	close(updates)
	<-done
	if res == nil {
		fmt.Println("\n=== result: none ===")
		if c != nil {
			printCrafts(os.Stdout, ctx, c, nil) // says there is no result to value with
		}
		return
	}
	own.addTo(res)
	out := struct {
		Headline, Low, High string
		Listings            int
		Confidence          price.Confidence
		Rates               price.Rates
		TradeURL            string
		Warnings            []string
		Untradeable         bool `json:",omitempty"`
	}{res.Headline.String(), res.Low.String(), res.High.String(), res.Listings, res.Confidence, res.Rates, res.TradeURL, res.Warnings, res.Untradeable}
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Printf("\n=== result ===\n%s\n", b)
	support, slope := price.PoolFit(res)
	printOutcome(os.Stdout, res, support, slope, time.Now())
	printListings(res)
	if c != nil {
		// The check's own context may be spent: the advice gets its own.
		ctx2, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		printCrafts(os.Stdout, ctx2, c, res)
	}
}

// printListings prints every source's listings and, for the cheapest listing
// the estimate used, how it compares with the user's item.
func printListings(res *price.Result) {
	for _, s := range res.Sources {
		if len(s.Entries) == 0 {
			continue
		}
		fmt.Printf("\n=== listings %s (%d) ===\n", s.Source, len(s.Entries))
		var first *price.Listing
		for i := range s.Entries {
			e := &s.Entries[i]
			name := ""
			if e.Item != nil {
				name = strings.TrimSpace(e.Item.Name + " " + e.Item.BaseType)
				if first == nil && e.Status == price.ListingUsed {
					first = e
				}
			}
			age := ""
			if !e.Indexed.IsZero() {
				age = time.Since(e.Indexed).Round(time.Minute).String()
			}
			fmt.Printf("  %-9s %8.4g %-10s div=%-8.4g %-8s %-8s %s\n", e.Status, e.Amount, e.Currency, e.Divine, age, shortItemID(e.ID), name)
		}
		if first == nil || res.Mine == nil {
			continue
		}
		c := price.Compare(res.Mine, first.Item)
		fmt.Printf("\n=== compare: yours vs %s (%g %s): %d better, %d worse, %d missing, %d extra, %d trash ===\n",
			shortItemID(first.ID), first.Amount, first.Currency, c.Better, c.Worse, c.Missing, c.Extra, c.Trash)
		fmt.Printf("  match %.0f%%  score %+.2f  direction %+d  incomparable %v %s\n", c.Match*100, c.Score, c.Direction(), c.Incomparable, c.Reason)
		if res.Mine.SlotsKnown && first.Item.SlotsKnown {
			fmt.Printf("  open slots: yours %dP %dS · theirs %dP %dS\n", res.Mine.OpenPrefixes, res.Mine.OpenSuffixes, first.Item.OpenPrefixes, first.Item.OpenSuffixes)
		} else {
			fmt.Printf("  open slots: unknown (yours known=%v, theirs known=%v)\n", res.Mine.SlotsKnown, first.Item.SlotsKnown)
		}
		for _, p := range c.Props {
			fmt.Printf("  %-8s %-22s %g -> %g\n", p.Kind, p.Name, p.Mine, p.Theirs)
		}
		for _, m := range c.Mods {
			switch {
			case m.Mine != nil && m.Theirs != nil:
				fmt.Printf("  %-8s %-6s %s -> %s (%+g)\n", m.Kind, m.Mine.Role, m.Mine.Text, m.Theirs.Text, m.Delta)
			case m.Mine != nil:
				fmt.Printf("  %-8s %-6s %s (not on theirs)\n", m.Kind, m.Mine.Role, m.Mine.Text)
			default:
				fmt.Printf("  %-8s %-6s %s (only theirs)\n", m.Kind, m.Theirs.Role, m.Theirs.Text)
			}
		}
	}
}

func fail(debug bool, opts ui.Options, err error) {
	if debug {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	ui.ShowError(err, opts)
}
