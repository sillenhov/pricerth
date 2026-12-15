# Instant-buyout items and listing comparison Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Item searches use instant-buyout listings only, and hovering a listing shows that item compared line by line with the user's item.

**Architecture:** The backend drops the `available` fallback, turns each trade fetch result into a `price.ItemSummary` on `Listing.Item`, summarises the user's item into `Result.Mine`, and implements the pure `price.Compare`. The overlay renders `Compare(Result.Mine, entry.Item)` as a custom GTK tooltip on each listing row.

**Tech Stack:** Go, gotk4 (GTK4), no new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-13-instant-buyout-compare-design.md`

## Global Constraints

- Contract in `internal/price/result.go` and the `Compare` signature in `internal/price/compare.go` are frozen: add, never rename or remove.
- Currency pricing (bulk exchange, poe.ninja, poe2scout) is unchanged.
- No new trade API requests; tests never hit the network.
- Not a git repository: skip commit steps.
- `gofmt -l .` empty, `go vet ./...` clean, `go test -count=1 ./...` passes.
- Copy (exact): `no instant-buyout listings`, `vs yours: `, `better`, `worse`, `missing`, `extra`, `same as yours`, `only theirs`, `not on theirs`, arrow form `74 → 81 (+7)` / `(−5)`.
- Tooltip at most 480 px wide. Never send input to the game.

## Review Focus

1. Listed mod whose text says "reduced" for an "increased" stat: Value negated like the user's side, so the colour is right.
2. Fetch result with mods as plain strings (no objects): stat ids from `extended.hashes` by index, no panic.
3. Two mods with the same key on one item (e.g. explicit + crafted life): pair first with first, the second is missing/extra — no double pairing.
4. User's item with no matched stat ids (stats not loaded): text keys still pair identical lines.
5. Old cached result without `Item` or with status `available`: no tooltip / not used.

---

### Task 1: Backend — instant-buyout only

**Files:** Modify `internal/price/source_trade.go`; Test `internal/price/run_test.go`

- [ ] **Step 1: Failing tests:** `TestRunNoAvailableFallback` (securable search returns 0 → no second search with status `available`; trade row Estimate zero, note `no instant-buyout listings`; `api.searches` has no `/available` entry); `TestRunRelaxedSecurableOnly` (relaxed retry never searches `available`); `TestRunIgnoresCachedAvailable` (a cached result with Status `available` is not used: a fresh securable search goes out). Remove or rewrite `TestRunSecurableThenAvailable` and any test asserting the fallback, listing each in the report.
- [ ] **Step 2: Run** `go test ./internal/price -run 'TestRunNoAvailableFallback|TestRunRelaxedSecurableOnly|TestRunIgnoresCachedAvailable' -count=1` → FAIL.
- [ ] **Step 3: Implement** (remove the fallback parameter/branch, `fallbackNote`; add the note; skip cached `available` results).
- [ ] **Step 4: Verify** `go test -count=1 ./internal/price/...` PASS.

### Task 2: Backend — item summaries and Compare

**Files:** Create `internal/price/itemsummary.go`, `internal/price/itemsummary_test.go`, `internal/price/compare_test.go`; Modify `internal/price/compare.go`, `internal/price/source_trade.go`, `internal/price/resultcache.go`, `internal/price/run.go`, `internal/trade/types.go` (fetch item properties, mods, extended); Test `internal/price/run_test.go`

**Interfaces:** Produces `Listing.Item`, `Result.Mine`, `Compare` per spec.

- [ ] **Step 1: Failing tests:**
  - `TestListedItemSummary` from `internal/trade/testdata/fetch_helmets.json` result 0: BaseType, ItemLevel, Props has `Energy Shield` 37 (markup removed), Mods[0] = {Text `26% increased Energy Shield`, Domain `explicit`, StatID `explicit.stat_4015621042`, Tier `P6`, Value 26}.
  - `TestListedItemStringMods`: same item with mods as plain strings → StatIDs from `extended.hashes` by index.
  - `TestListedItemReducedNegated`: a listed `10% reduced X` on an increased stat → Value −10 (use the fake matcher in tests).
  - `TestListedItemDPS`: weapon with Physical Damage `39-72`, APS 1.2 → `Physical DPS` 66.6.
  - `TestMineSummary`: parsed advanced-copy item → mods with matcher ids/values, Tier `P<n>`/`S<n>`, props from `Properties`, derived DPS.
  - `TestCompareProps`, `TestCompareModsPairing` (explicit pairs with fractured of the same stat; implicit does not pair with explicit; duplicate keys pair first-with-first; text keys for mods without ids; counts), `TestCompareNil`.
  - `TestRunListingsCarryItems` (fake fetch with item details → Entries[i].Item non-nil, `Result.Mine` non-nil) and `TestRunItemsSurviveCache`.
- [ ] **Step 2: Run** → FAIL.
- [ ] **Step 3: Implement** per spec (markup strip: `[A|B]` → `B`, `[A]` → `A`).
- [ ] **Step 4: Verify** `go test -count=1 ./internal/price/... ./internal/trade/...` PASS, vet, gofmt.

### Task 3: UX — hover tooltip with comparison

**Files:** Create `internal/ui/compare.go` (pure rows for the tooltip), `internal/ui/compare_test.go`; Modify `internal/ui/overlay.go`, `internal/ui/model.go`, `internal/ui/styles.go`, `cmd/uidemo/main.go`, `README.md`

**Interfaces:** Consumes `price.Compare`, `Result.Mine`, `Listing.Item`. Produces `func tooltipModel(e price.Listing, mine *price.ItemSummary, unit price.Unit, rates price.Rates, now time.Time) tooltipView` (fields as needed to render; pure).

- [ ] **Step 1: Failing tests:** `TestCompareSummaryText` (counts → `vs yours: 3 better · 1 worse · 2 missing · 1 extra`; zero parts omitted; all zero → `same as yours`); `TestDeltaText` (74→81 → `74 → 81 (+7)`; 81→74 → `81 → 74 (−7)`; fractional values formatted without trailing zeros); `TestTooltipModel` (header lines, prop rows with classes better/worse/same/absent `—`, mod rows with tags `only theirs` / `not on theirs` / domain / tier, missing rows use the user's text; without mine: no comparison classes); `TestTooltipNoItem` (entry without Item → no tooltip).
- [ ] **Step 2: Run** → FAIL. (Until the backend's `Compare` lands, tests build Comparison values directly; `tooltipModel` calls `price.Compare`.)
- [ ] **Step 3: Implement** the GTK tooltip (`SetHasTooltip` + query-tooltip with custom widget) on listing rows; uidemo scenarios get `Item` on entries and `Result.Mine`, plus a flag to render a chosen entry's tooltip content inline for screenshots without hovering; README documents hovering.
- [ ] **Step 4: Verify** `go test -count=1 ./internal/ui/... ./cmd/...` PASS; screenshots via uidemo on DP-3 only (≤ 6 launches, `-close-after` ≤ 8s, no input).

### Task 4: Integration (controller)

- [ ] Full gates, rebuild; in-game check only when the user is idle in the hideout (hover a listing row with the cursor, screenshot the tooltip).
