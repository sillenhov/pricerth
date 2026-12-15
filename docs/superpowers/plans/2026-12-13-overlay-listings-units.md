# Overlay listings, units and model fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the overlay inspectable with the mouse, show prices in exalted/chaos/divine, show the listings behind an estimate, and fix the model (one listing per seller, spread-aware confidence).

**Architecture:** The backend (`internal/price`) returns every fetched listing as `price.Listing` with its status on `SourceResult.Entries`, and applies seller dedup and a spread rule in the estimate. The overlay (`internal/ui`) keeps its pure `viewModel` + GTK split: new pure functions for closing, unit conversion and listing rows, rendered by `overlay.go`.

**Tech Stack:** Go 1.x, gotk4 (GTK4), Hyprland 0.57 (`hyprctl`), no new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-13-overlay-listings-units-design.md`

## Global Constraints

- The contract in `internal/price/result.go` (`ListingStatus`, `Listing`, `SourceResult.Entries`, `Rates.ToDivine/FromDivine/Convert`) is frozen: add, never rename or remove.
- No new trade API requests. Tests never hit the network (use the existing fakes).
- Not a git repository: skip every commit step; the controller snapshots and diffs the tree.
- `gofmt -l .` empty, `go vet ./...` clean, `go test -count=1 ./...` passes.
- Close distance default stays `ui.DefaultCloseDistance = 50`.
- Overlay width at most 420 px; listings list scrolls above 260 px; at most 20 listing rows.
- Copy (exact): `prices vary widely`, `Listings (N) ▸` / `Listings (N) ▾`, tags `bait`, `dup`, `?`, equivalents line `≈ <amount> · <amount>`.
- Keys: `e` exalted, `c` chaos, `d` divine, `l` listings, Esc/`q` close, `o` trade site. Right-click closes; left/middle click never closes.
- Never send input to the game from tests or demos.

## Review Focus

1. Cursor starts at the overlay's corner and moves diagonally into it: must stay open (rect check must use the window's current position, which the placer may still be moving).
2. Final result without rates (`Result.Rates` zero): unit keys do nothing, equivalents line hidden, no panic, values shown as computed.
3. Listings without seller names (fake fetch, old cache entries): no dedup, nothing marked `duplicate`.
4. Stale pid file pointing at a recycled pid of a non-pricerth process: must not be signalled.
5. Exalted Orb (inverted exchange, values in divine) and stacks (per-unit prices): entries and their Divine values stay per unit.

---

### Task 1: Backend — entries, one-per-seller, spread confidence

**Files:**
- Modify: `internal/price/estimate.go`, `internal/price/listednote.go`, `internal/price/source_trade.go`, `internal/price/resultcache.go`
- Test: `internal/price/estimate_test.go`, `internal/price/run_test.go`

**Interfaces:**
- Consumes: `price.Listing`, `price.ListingStatus` constants, `SourceResult.Entries` (contract).
- Produces: `SourceResult.Entries` filled for `SourceTrade` and `SourceExchange`; constants `WideSpreadRatio = 2.0`, `MinSpreadListings = 4`; note text `prices vary widely`.

- [ ] **Step 1: Failing estimate tests** in `estimate_test.go`:
  - `TestEstimateOnePerSeller`: listings (value, seller) `(1,"A") (2,"a") (3,"B") (4,"C") (5,"D") (6,"")  (6,"")` → `a`'s 2 is `duplicate` (case-insensitive), both seller-less 6s kept; `Kept == 6`.
  - `TestEstimateWideSpread`: window `0.88,1,2,3,4,7,9` → `Wide == true` (Q1 = 1.5, Q3 = 5.5); window `1,1.2,1.5,2,2,2.5,3,3,4,5` → `Wide == false`; 3 listings → never wide.
  - Statuses: for 12 values where the cheapest is bait, assert one `bait`, 10 `used`, 1 `above`.
- [ ] **Step 2: Run** `go test ./internal/price -run 'TestEstimate' -count=1` → FAIL (undefined).
- [ ] **Step 3: Implement.** Estimate over structured listings (value + seller), returning per-listing status; dedup by `strings.ToLower(seller)` keeping the cheapest before the bait rule; quartiles by linear interpolation `h = (n−1)·p`; `estimate.Wide = used ≥ MinSpreadListings && q3/q1 > WideSpreadRatio`. `present()` lowers confidence one level when `Wide` and the note gets `prices vary widely`.
- [ ] **Step 4: Failing run tests** in `run_test.go` (extend the fake fetch/exchange to send `account.name`, `indexed`, `stackSize`, `stock`):
  - `TestRunTradeEntries`: Entries cheapest first by Divine, statuses as computed, `Seller`, `Indexed` (parsed RFC 3339), `Stack`, `Currency`, `CurrencyName` (via `GameLookup.CurrencyName`), `Divine` = per-unit value; a listing in an unknown currency is `unpriced` with `Divine == 0` and sorts last.
  - `TestRunExchangeEntries`: offers carry `Seller`, `Stock`, `Amount` = pay/get, `Currency` = have id.
  - `TestRunExaltedOrbEntries`: inverted exchange (offers of X exalted per divine) gives entries priced per Exalted Orb: `Amount == 1/X`, `Currency == "divine"`, `Divine == 1/X`, `Stock == 0` (the seller's stock is divines, not the item).
  - `TestRunEntriesSurviveCache`: second run served from the result cache has identical Entries.
  - `TestRunWideSpreadLowersConfidence`: 8 trade listings spanning 1–9 divine → confidence `medium` (not `high`), note contains `prices vary widely`.
- [ ] **Step 5: Implement** carrying seller/indexed/stack/stock through `listing` (new JSON fields in the cache struct), building `Entries` in `tradeSource`/`exchangeSource`. Without any rates (the dominant-unit fallback), every `Divine` is 0: statuses come from the dominant-unit estimate, listings in other currencies are `unpriced`, and entries sort by `Amount` within the dominant unit with the rest last. Update existing test expectations only where dedup or the spread rule legitimately changes them; list each in the report.
- [ ] **Step 6: Verify** `go test -count=1 ./internal/...` PASS, `go vet ./...`, `gofmt -l .` empty.

### Task 2: UX — inspectable overlay (closing, clicks, one overlay at a time)

**Files:**
- Create: `internal/ui/single.go`, `internal/ui/single_test.go`
- Modify: `internal/ui/overlay.go`, `internal/ui/model.go` (`footerHint`), `internal/ui/api.go` (Show/ShowError call the claim)
- Test: `internal/ui/model_test.go`, `internal/ui/hyprland_test.go`

**Interfaces:**
- Produces: `func shouldClose(cx, cy, startX, startY int, win rect, haveWin bool, dist int) bool`; `func claimOverlay(dir string, self int, isPricerth func(pid int) bool, kill func(pid int) error) (release func(), err error)`; `func overlayPidDir() string`.

- [ ] **Step 1: Failing tests:**
  - `TestShouldClose`: start (100,100), win {100,100,360,200}, dist 50 → (130,130) false; (300,250) false (inside); (480,320) false (within margin: x ≤ 510); (520,120) true; (40,40) true (outside the grown rect, and hypot(60,60)=84.9 > 50); with `haveWin=false` only the start radius counts: (130,130) false, (300,250) true.
  - `TestClaimOverlay`: no file → writes self; file with live pricerth pid → kill called once with it, file now self; file with pid where `isPricerth` false → no kill; garbage file → overwritten; `release()` removes the file only while it still holds self.
  - `TestFooterHint` updated for the new close hints.
- [ ] **Step 2: Run** `go test ./internal/ui -run 'TestShouldClose|TestClaimOverlay|TestFooterHint' -count=1` → FAIL.
- [ ] **Step 3: Implement.** Placer stores the window rect (mutex) on every reconcile; `watchMouse` uses `shouldClose`. Click gesture: button 3 closes, other buttons only reach widgets. `claimOverlay` in `$XDG_RUNTIME_DIR/pricerth` (fallback `os.TempDir()/pricerth-<uid>`), `isPricerth` reads `/proc/<pid>/comm`, kill = SIGTERM; Show/ShowError claim before building and release on exit.
- [ ] **Step 4: Verify** tests PASS; `go vet ./internal/ui`.

### Task 3: UX — exalted / chaos / divine

**Files:**
- Modify: `internal/ui/model.go`, `internal/ui/overlay.go`, `internal/ui/styles.go`
- Test: `internal/ui/model_test.go`

**Interfaces:**
- Consumes: `price.Rates.Convert/FromDivine/ToDivine`, `Result.Rates`.
- Produces: `func (vm *viewModel) setUnit(u price.Unit) bool` (false = no rates/unchanged); `func equivalents(a price.Amount, r price.Rates) []price.Amount` (the other two units, order exalted, chaos, divine).

- [ ] **Step 1: Failing tests:** `TestEquivalents` (3 divine at 68.14/16.55 → exalted 204.42 then chaos 49.65, compared with `near`; 204.42 exalted → chaos then divine; zero rates → nil); `TestSetUnit` (after applyFinal with rates, `setUnit(UnitChaos)` converts Headline, Summary range, each row Price; before final or without rates returns false and changes nothing); `TestSetUnitKeepsUnconvertible` (row priced in an unknown unit stays as is).
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Implement.** viewModel keeps the original amounts and the display unit; rendering converts. Equivalents line under the headline, each amount a flat clickable button calling `setUnit` then re-render. Keys e/c/d.
- [ ] **Step 4: Verify** PASS.

### Task 4: UX — listings view, demo, README

**Files:**
- Modify: `internal/ui/model.go`, `internal/ui/overlay.go`, `internal/ui/styles.go`, `cmd/uidemo/main.go`, `README.md` (overlay section)
- Test: `internal/ui/model_test.go`

**Interfaces:**
- Consumes: `SourceResult.Entries`, `price.ListingStatus` constants.
- Produces: `type listingRow struct{ Value, Listed, Age, Seller, Tag string; Dim, Strike bool }`; `func listingRows(entries []price.Listing, unit price.Unit, rates price.Rates, now time.Time) []listingRow`; `func ageText(d time.Duration) string`.

- [ ] **Step 1: Failing tests:** `TestAgeText` (30s→`now`, 12m→`12m`, 3h→`3h`, 50h→`2d`); `TestListingRows` (used row normal; above Dim; bait Dim+Strike+Tag `bait`; duplicate Tag `dup`; unpriced Tag `?`, Value `—`; listed in alch shows `Listed == "1 Orb of Alchemy"`; listed in the display unit has `Listed == ""`; exchange entry Seller `name · 200 in stock`; seller truncated to 16 runes; max 20 rows); `TestPrimaryEntries` (trade preferred over exchange; none → toggle hidden).
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Implement** toggle button + key `l`, scrolled list (max 260 px), widths ≤ 420. Add Entries + Rates to every uidemo scenario that has trade/exchange sources; README documents keys, closing and the listings view.
- [ ] **Step 4: Verify** `go test -count=1 ./...` PASS; run `go run ./cmd/uidemo -scenario rare -x 2700 -y 200` on the DP-3 monitor and screenshot collapsed + expanded + chaos-unit states (no game input).

### Task 5: Integration and in-game check (controller)

- [ ] Full gates; rebuild `pricerth`.
- [ ] In game (hover only; keys only to the focused overlay after checking `hyprctl activewindow` is `com.pricerth.overlay`): Super+F on a rare, move the cursor into the overlay (stays open), press `l`, `c`, `d`, `e`, screenshot each; move away (closes); Super+F twice (first overlay replaced).
