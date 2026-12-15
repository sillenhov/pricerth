# Overlay: inspectable, listings, all currencies; model fixes — design

Date: 2026-12-13. Follows `2026-12-13-poe2-1.0-update-design.md`.
Decided by Claude (the user asked Claude to act as designer and stakeholder); rulings
are marked **Call:** with what they cost if wrong.

## Why

User, after using the 1.0 build in game: "I want to be able to show listings... I can't
inspect the overlay with the mouse since it instantly closes on movement... I would like
to be able to see more and price ex, chaos, div... Also is the statistical model
complete?"

Today the overlay closes as soon as the cursor moves 50 px from where it opened — even
onto the overlay — and any click closes it. Prices show in one unit only. The listings
behind an estimate are never shown. The model ignores who listed what and how spread
out the prices are.

## Goals

1. **Inspectable overlay.** Moving the mouse onto the overlay keeps it open; it closes
   when the cursor leaves both the spot where it opened and the overlay.
2. **All three currencies.** The headline is always also shown in the other two of
   exalted / chaos / divine, and the user can switch every number in the overlay to
   one of them.
3. **Listings view.** The listings or exchange offers behind the estimate can be shown:
   price, what it was listed in, age, seller, and whether the estimate used it.
4. **Model fixes.** One listing per seller; lower confidence when prices spread widely;
   listing age carried through (shown, not yet used in the estimate).

## Non-goals

- An ML price model (none exists for PoE2 1.0; building one needs mass crawling the
  trade API, which its rate limits and terms forbid).
- Per-mod value model for rares, weapon DPS filters (unchanged limitation).
- Weighting the estimate by listing age (shown only; revisit with real data).
- Showing the search filters used (possible next step).

## Anti-goals

- No click may ever reach the game because of the overlay (the overlay must not close
  under a click the user aimed at it).
- No extra trade API requests: everything shown comes from data already fetched.

## Behaviour

### Closing (UX)

- Keep open while the cursor is within `CloseDistance` (50 px) of where the overlay
  opened, **or** inside the overlay's window rectangle grown by `CloseDistance` on every
  side. Close as soon as it is outside both. **Call:** margin = CloseDistance — cost if
  wrong: overlay lingers slightly or closes when the user overshoots its edge.
- Esc and `q` close. Right-click anywhere on the overlay closes. Left/middle clicks no
  longer close (they operate buttons). **Call** — cost: one more key to close by click.
- A new `pricerth check` closes the previous overlay (pid file in
  `$XDG_RUNTIME_DIR/pricerth/overlay.pid`; only a process whose `/proc/<pid>/comm` is
  `pricerth` is signalled, with SIGTERM). **Call** — cost: none expected.
- `close_on_mouse_move: false` keeps today's meaning (never close on movement).

### Units (UX, using `price.Rates`)

- Under the headline: `≈ 205 exalted · 49.6 chaos` — the headline in the two units it is
  not shown in (order exalted, chaos, divine). Each is clickable and switches the
  display unit. Keys: `e` exalted, `c` chaos, `d` divine.
- Switching converts the headline, its range, every source row price and every listing
  value. Amounts with no rate (rates unknown) stay as they are.
- Only available once the final result (with rates) has arrived.

### Listings view (UX, data from backend)

- A toggle `Listings (N) ▸` / `▾` under the source rows when the primary source (trade,
  else exchange) has entries; key `l` toggles. Collapsed by default. **Call** — cost: one
  key press to see them.
- One row per entry, cheapest first, at most 20: value in display unit · as listed (when
  listed in another currency, e.g. `1 Orb of Alchemy`) · age (`now`, `12m`, `3h`, `2d`) ·
  seller (≤16 chars; exchange offers add `· 200 in stock`).
- Entries the estimate used look normal; more expensive kept entries are dimmed; bait,
  duplicate-seller and unpriced entries are dimmed and tagged `bait` / `dup` / `?`.
- The list scrolls inside the overlay when taller than 260 px. Overlay width may grow
  to at most 420 px.

### Model (backend)

- **One per seller:** before the bait rule, keep only each seller's cheapest listing
  (sellers compared case-insensitively; listings without a seller are all kept). The
  dropped ones are `duplicate`. Applies to trade listings and exchange offers.
- **Spread:** with ≥ 4 listings in the estimate window, compute the 25th and 75th
  percentiles (linear interpolation between closest ranks, h = (n−1)·p). If
  Q3 / Q1 > 2, the source's confidence drops one level (high→medium, medium→low) and its
  note gets `prices vary widely`. **Call:** ratio 2 — cost: confidence shown one level
  too low or too high on borderline items.
- **Entries:** every listing/offer the source fetched is returned as a `price.Listing`
  with its status (`used`, `above`, `bait`, `duplicate`, `unpriced`), cheapest first by
  divine value (unpriced last), seller, indexed time, stack size (trade) or stock
  (exchange). Cached results keep these fields.

## Contract (written by the controller before the workers start)

In `internal/price/result.go`: `ListingStatus` + constants, `Listing`,
`SourceResult.Entries []Listing`, and `Rates.ToDivine`, `Rates.FromDivine`,
`Rates.Convert`. Workers may add, never rename or remove.
