package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"pricerth/config"
	"pricerth/internal/auth"
	"pricerth/internal/clipboard"
	"pricerth/internal/gamedata"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/stats"
	"pricerth/internal/ui"
)

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}
	switch os.Args[1] {
	case "check":
		runCheck(os.Args[2:])
	case "help", "-h", "--help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", os.Args[1])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Printf(`pricerth - Path of Exile 2 price checker for Hyprland

Usage:
  pricerth check [--debug] [--ui-debug] [--file item.txt]

  Hover an item in PoE2 and press your hotkey (e.g. Super+F): pricerth sends
  Ctrl+C, reads the item text and shows a price overlay at the cursor.

Flags:
  --debug       print the parsed item, stat matches and every source's answer
                instead of opening the overlay
  --ui-debug    log the Hyprland positioning commands to stderr
  --file PATH   price item text from a file instead of the clipboard

Config: %s
Cache:  %s

See README.md for setup (Hyprland binds and window rules).
`, config.Path(), config.CacheDir())
}

type checkFlags struct {
	debug   bool
	uiDebug bool
	file    string
	png     string // hidden: render the overlay to this PNG and exit (run under GTK broadway)
	tooltip int    // hidden, with png: show this listing's tooltip inline (1-based)
}

func parseFlags(args []string) checkFlags {
	var f checkFlags
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--debug":
			f.debug = true
		case "--ui-debug":
			f.uiDebug = true
		case "--file":
			if i+1 < len(args) {
				f.file = args[i+1]
				i++
			}
		case "--png":
			if i+1 < len(args) {
				f.png = args[i+1]
				i++
			}
		case "--tooltip":
			if i+1 < len(args) {
				f.tooltip, _ = strconv.Atoi(args[i+1])
				i++
			}
		}
	}
	return f
}

func runCheck(args []string) {
	flags := parseFlags(args)

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: config %s: %v (using defaults)\n", config.Path(), err)
	}
	printConfigWarnings(os.Stderr, cfg.Warnings)
	uiOpts := ui.Options{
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

	text, err := readItemText(flags.file)
	if err != nil {
		fail(flags.debug, uiOpts, err)
		return
	}
	item, err := parser.Parse(text)
	if err != nil || item == nil {
		fail(flags.debug, uiOpts, fmt.Errorf("could not read item data: hover an item in game, then press the hotkey"))
		return
	}

	cacheDir := config.CacheDir()
	stats.UserAgent = cfg.UserAgent()
	game := newGameData(cacheDir, cfg.UserAgent())
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	// The league is cached for 6h, so this is normally instant; it is needed
	// before the overlay opens because the footer shows it.
	league := cfg.League
	if league == "" {
		l, err := game.DefaultLeague(ctx)
		if err != nil {
			fail(flags.debug, uiOpts, fmt.Errorf("could not detect the current league (set \"league\" in %s): %w", config.Path(), err))
			return
		}
		league = l
	}
	uiOpts.League = league

	opts := price.Options{
		League:       league,
		PreferUnit:   price.Unit(cfg.Unit),
		DisableNinja: !config.Enabled(cfg.Sources.PoeNinja),
		DisableScout: !config.Enabled(cfg.Sources.Poe2Scout),
	}

	// prepare loads the stat index and static game data (both disk-cached) and
	// the optional session cookie. It runs after the overlay is already open.
	prepare := func() (price.Deps, []string) {
		var (
			wg       sync.WaitGroup
			idx      *stats.Index
			idxErr   error
			poesess  string
			warnings []string
		)
		wg.Add(3)
		go func() { defer wg.Done(); idx, idxErr = stats.LoadContext(ctx, cacheDir) }()
		go func() { defer wg.Done(); _ = game.LoadStatic(ctx) }()
		go func() {
			defer wg.Done()
			if s, err := auth.GetPOESESSID(); err == nil {
				poesess = s
			}
		}()
		wg.Wait()
		if idxErr != nil {
			warnings = append(warnings, "stat data unavailable: mods were not matched ("+idxErr.Error()+")")
		}
		if idx == nil {
			idx = &stats.Index{}
		}
		// After a failed load idx is empty and matches nothing: price.Run then
		// does not load the stat data a second time (the warning above says
		// why mods were not matched).
		rules, ruleWarnings := modvalue.New(cfg.Mods.Key, cfg.Mods.Trash, cfg.Mods.Normal, cfg.Mods.OpenSlotValue)
		warnings = append(warnings, ruleWarnings...)
		deps := price.Deps{Game: game, Stats: idx, CacheDir: cacheDir, UserAgent: cfg.UserAgent(), POESESSID: poesess, Mods: rules}
		return deps, append(warnings, cfg.Warnings...)
	}

	if flags.debug {
		runDebug(ctx, item, opts, prepare)
		return
	}

	updates := make(chan price.Update, 8)
	final := make(chan *price.Result, 1)
	go func() {
		deps, warnings := prepare()
		res := price.Run(ctx, item, opts, deps, updates)
		close(updates)
		if res != nil {
			res.Warnings = append(res.Warnings, warnings...)
		}
		final <- res
		close(final)
	}()
	ui.Show(item, updates, final, uiOpts)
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

func runDebug(ctx context.Context, item *parser.Item, opts price.Options, prepare func() (price.Deps, []string)) {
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
	start := time.Now()
	deps, warnings := prepare()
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

	updates := make(chan price.Update, 8)
	done := make(chan struct{})
	go func() {
		for u := range updates {
			s := u.Source
			if s.Err != nil {
				fmt.Printf("\n=== source %s: ERROR %v (%s)\n", s.Source, s.Err, s.Elapsed.Round(time.Millisecond))
				continue
			}
			fmt.Printf("\n=== source %s: %s [%s .. %s] listings=%d total=%d confidence=%s (%s)\n    note: %s\n    url: %s\n",
				s.Source, s.Estimate, s.Low, s.High, s.Listings, s.Total, s.Confidence, s.Elapsed.Round(time.Millisecond), s.Note, s.URL)
		}
		close(done)
	}()
	res := price.Run(ctx, item, opts, deps, updates)
	close(updates)
	<-done
	if res == nil {
		fmt.Println("\n=== result: none ===")
		return
	}
	res.Warnings = append(res.Warnings, warnings...)
	out := struct {
		Headline, Low, High string
		Listings            int
		Confidence          price.Confidence
		Rates               price.Rates
		TradeURL            string
		Warnings            []string
	}{res.Headline.String(), res.Low.String(), res.High.String(), res.Listings, res.Confidence, res.Rates, res.TradeURL, res.Warnings}
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Printf("\n=== result ===\n%s\n", b)
	printListings(res)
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
			fmt.Printf("  %-9s %8.4g %-10s div=%-8.4g %-8s %-16.16s %s\n", e.Status, e.Amount, e.Currency, e.Divine, age, e.Seller, name)
		}
		if first == nil || res.Mine == nil {
			continue
		}
		c := price.Compare(res.Mine, first.Item)
		fmt.Printf("\n=== compare: yours vs %s (%g %s): %d better, %d worse, %d missing, %d extra, %d trash ===\n",
			first.Seller, first.Amount, first.Currency, c.Better, c.Worse, c.Missing, c.Extra, c.Trash)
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
