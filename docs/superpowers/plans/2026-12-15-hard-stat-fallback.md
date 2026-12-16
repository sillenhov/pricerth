# Hard-stat fallback search — implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development
> to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** when the exact search finds too few listings, price from the closest listings
found by a ladder of hard-stat searches instead of one loose "relaxed" search.

**Architecture:** `trade` describes the ladder (`Plan.Ladder`): the item's stats in a
priority order that knows a new *valuable* mod role, and the search for any subset of
them — hard filters only. `price` drives it: stat for stat → totals → the top stats → add
stats back while listings remain, within a search budget, and reports what the comparison
listings lack. Two small model fixes ride along: the thin-market estimate window and line
merging / magnitude scoring in `Compare`.

**Tech stack:** Go, standard library only. No network in tests (fake trade API in
`internal/price/run_test.go`, recorded snapshots in `internal/gamedata/testdata`).

**Spec:** `docs/superpowers/specs/2026-12-15-hard-stat-fallback-design.md` — binding; read
it with each task.

## Global constraints

- No commits, no branches: work in the working tree. No live trade requests, no subagents.
- TDD: write the failing test, see it fail, then implement. Keep the RED output.
- Every query sent in tests must use only stat ids present in
  `internal/gamedata/testdata/stats.json` (the snapshot tests enforce it).
- Thresholds: `StatMinFactor = 0.9` for every rung except the `loose` one
  (`RelaxedStatMinFactor = 0.8`); key mods always 0.9.
- Budget: `MaxFallbackSearches = 5`, `MaxLadderWait = 10 s`, `MinTightenListings = 8`; a
  result prices with ≥ `MediumConfidenceListings` (3) listings used by its estimate.
- Order of searches (user direction): stat for stat → totals → fewer stats → weaker rolls.
- User-visible strings are exactly the ones in spec section 4.
- Gate for every task: `gofmt -l .` empty, `go vet ./...` clean (the gotk4 cgo `free`
  warning is known), `go test -count=1 ./...` green.

## Review focus

1. A high-tier stat the market does not pay for sits in the top two (prior wrong): the core
   must fall back to the top stat alone and tightening must not retry the rejected one —
   Task 2 test `TestRunCoreSkipsJunkStat`.
2. An item whose only searchable property is a key mod or a defence total: no search
   without any stat or defence filter may go out — Task 2 tests `TestLadderSubsetEmpty`,
   `TestLadderNoCountNoBase`.
3. Rate limit hit mid-ladder: the result must come from what was already found, with the
   skip note, never an error; tightening never waits — Task 2 tests
   `TestRunLadderWaitsForLimiter`, `TestRunTightenNeverWaits`.
4. Key mods (and `fractured_item`, defence totals) must survive every search — Task 2 test
   `TestLadderKeepsKeysAndFilters`.
5. Same stat on two lines on *both* sides, and a two-number line ("Adds # to #") — Task 3
   test `TestCompareMergesSameStat`.

---

### Task 1: valuable role, priority order and the ladder plan (`modvalue`, `config`, `trade`)

**Files:** modify `internal/modvalue/modvalue.go`, `config/config.go`, `main.go` (the
`modvalue.New` call only), `internal/trade/stats.go`, `internal/trade/query.go`; tests in
`internal/modvalue/modvalue_test.go`, `config/config_test.go`,
`internal/trade/stats_test.go`, `internal/trade/query_test.go`,
`internal/trade/snapshot_test.go`; new golden files
`internal/trade/testdata/golden/<name>.fallback.json`.

**Interfaces — produces:**

```go
// modvalue
const (
	Normal Role = iota
	Key
	Trash
	Valuable // the market pays for it well beyond its tier; weight ValuableWeight
)
const ValuableWeight = 1.5
const ValuableTierBonus = 2
// Lists are the user's pattern lists (config "mods").
type Lists struct {
	Key, Valuable, Trash, Normal []string
	OpenSlotValue                float64
}
func NewFromLists(l Lists) (r *Rules, warnings []string) // New(...) keeps its signature and calls it

// config
type ModsConfig struct { ...; Valuable []string `json:"valuable"` }

// trade
type FallbackKind string
const (
	FallbackCount FallbackKind = "count"
	FallbackDrop  FallbackKind = "drop"
	FallbackBase  FallbackKind = "base"
	FallbackLoose FallbackKind = "loose"
)
type FallbackSearch struct {
	Search  *SearchRequest
	Kind    FallbackKind
	Dropped []string // labels of the user's stats no longer required, priority order
}
// in Plan:
Fallbacks [][]FallbackSearch // the ladder: rungs in order, 1 or 2 searches each
```

`Plan.Relaxed` and everything that uses it stay untouched in this task (Task 2 removes
them), so `internal/price` keeps compiling and behaving as before.

- [ ] **Step 1 — modvalue tests (RED):** `Role("Rings", "14% increased Rarity of Items found") == Valuable`;
  `Role("Amulets", "+30 to Spirit") == Valuable`; `Valuable.Weight() == 1.5`;
  `Valuable.String() == "valuable"`; precedence normal > key > valuable > trash (a text in
  the user's `Normal` list is Normal; in `Key` and `Valuable` → Key; in `Valuable` and
  `Trash` → Valuable); `NewFromLists(Lists{Valuable: []string{"# to maximum Life"}})`
  makes life valuable and keeps the built-ins; an invalid valuable pattern gives the
  warning `config: mods.valuable: ignoring invalid pattern "…"`. Config: `"mods": {"valuable": ["x"]}`
  loads into `Mods.Valuable`.
- [ ] **Step 2 — implement** the role, the built-in list
  (`#% increased Rarity of Items found`, `# to Spirit`), `NewFromLists`, the config field,
  and switch `main.go` to `NewFromLists` passing `cfg.Mods.Valuable`.
- [ ] **Step 3 — priority tests (RED), `internal/trade/stats_test.go`:** with the ring below
  (parse the text with `parser.Parse`, real snapshot index) the exact search's single
  "and" group is, in order: `explicit.stat_3917489142` min 24, `explicit.stat_1754445556`
  min 31.1, `pseudo.pseudo_total_mana` min 142,
  `pseudo.pseudo_total_elemental_resistance` min 75. Table tests on synthetic items: a
  valuable T4 mod is strong (effective tier 2); a valuable T7 mod is searched (effective
  5) while a normal T7 is skipped; at equal effective tier the valuable candidate comes
  first; a mod with unknown tier is unchanged by the bonus; count-group members come out
  in priority order.

  ```
  Item Class: Rings
  Rarity: Rare
  Skull Whorl
  Topaz Ring
  --------
  Requires: Level 60
  --------
  Item Level: 75
  --------
  { Implicit Modifier — Elemental, Lightning, Resistance }
  +23(20-30)% to Lightning Resistance
  --------
  { Prefix Modifier "Electrocuting" (Tier: 1) — Damage, Elemental, Lightning, Attack }
  Adds 3(1-4) to 66(60-71) Lightning damage to Attacks
  { Prefix Modifier "Blue" (Tier: 2) — Mana }
  +158(150-164) to maximum Mana
  { Prefix Modifier "Collector's" (Tier: 2) }
  14(12-15)% increased Rarity of Items found
  { Suffix Modifier "of the Thunderhead" (Tier: 5) — Elemental, Lightning, Resistance }
  +24(21-25)% to Lightning Resistance
  { Suffix Modifier "of the Ice" (Tier: 2) — Elemental, Cold, Resistance }
  +36(36-40)% to Cold Resistance
  { Desecrated Suffix Modifier "of Raiding" (Tier: 2) }
  13(11-14)% increased Rarity of Items found
  ```

- [ ] **Step 4 — implement** the effective tier and priority order in `statGroups` (spec
  section 1). Existing golden files may change only where a valuable mod is involved or
  count-group members are reordered; list every changed golden in the report.
- [ ] **Step 5 — ladder tests (RED), `internal/trade/query_test.go`:**
  - `TestFallbacksRing` (the ring): 3 rungs.
    Rung 0, two searches, kind `drop`: [0] "and" = rarity 24, lightning 31.1, mana 142,
    `Dropped == ["+83% total Elemental Resistance"]`; [1] "and" = rarity 24, lightning
    31.1, total res 75, `Dropped == ["+158 total maximum Mana"]`.
    Rung 1, one search, kind `drop`: "and" = rarity 24, lightning 31.1,
    `Dropped == ["+158 total maximum Mana", "+83% total Elemental Resistance"]`.
    Rung 2, one search, kind `loose`: "and" = rarity min 22,
    `Dropped == ["Adds 3 to 66 Lightning damage to Attacks", "+158 total maximum Mana", "+83% total Elemental Resistance"]`.
    Every search: `Query.Type == ""`, category `accessory.ring`, the exact search's ilvl,
    rarity and misc filters, status securable, sort price asc.
  - `TestFallbacksShapes` (synthetic items, fake matcher), by exact-search shape:
    | exact search | rungs (kinds; "and" sizes without keys / count min) |
    |---|---|
    | and 2 + count 2 of 3 | count(min 1) · count(group gone, and 2) · drop[and 1, and 1] · loose(and 1 @0.8) |
    | and 3, no count | drop[and 2 (a1,a2), and 2 (a1,a3)] · drop(and 1: a1) · loose(a1 @0.8) |
    | and 5, no count | drop[a1–a4, a1–a3+a5] · drop(a1,a2) · loose(a1 @0.8) |
    | and 1, no count | base(a1 @0.9) · loose(a1 @0.8) |
    | no and, count 3 of 4 (tier-less copy) | count(min 2) · count(min 1) · loose(count min 1 @0.8) |
    | key + and 2 | drop[key+a1, key+a2] · loose(key @0.9 + a1 @0.8) |
    | armour, defence totals only | base(totals @0.9) · loose(totals @0.8) |
  - `TestFallbacksKeepKeysAndFilters`: a fractured rare with a key mod: every search of
    every rung has the key filter at `StatBound(value)`, `fractured_item` true, the
    defence totals, the category.
  - `TestFallbacksNeverEmpty`: for every clipboard fixture, no fallback search lacks both
    stat groups and defence filters, no two searches of a plan are equal, and none equals
    the exact search with only its type removed unless its kind is `base`.
  - `TestFallbacksOnlyForGear`: nil for currency, uniques, gems, waystones, normal bases,
    unidentified items and gear without a known category (where `Relaxed` is nil today).
  - Labels: one mod → its text; pseudo → trade text with the total (`+83% total Elemental
    Resistance`); two mods of one stat → `27% increased Rarity of Items found`.
  - Extend `TestFixtureQueriesUseListedStats` (snapshot_test.go) to validate every fallback
    search like it validates `Relaxed`.
  - Golden files: write `<name>.fallback.json` (the `Fallbacks` value as indented JSON) for
    every item that has a `.relaxed.json`, compared by the existing golden test helper;
    read each one before accepting it.
- [ ] **Step 6 — implement** `Plan.Fallbacks` (spec section 2).
- [ ] **Step 7 — gate**, then write the report.

### Task 1b: stat for stat first, totals second (`trade`)

Spec section 1b. Task 1 is done and reviewed: `selectStats` / `statSelection` /
`statGroupsOf` in `internal/trade/stats.go`, the ladder in `internal/trade/fallback.go`.

**Files:** modify `internal/trade/stats.go`, `query.go`, `fallback.go`; tests in
`stats_test.go`, `query_test.go`; golden files in `internal/trade/testdata/golden/`.

**Interfaces — produces** (Task 2 relies on them):

```go
const FallbackTotals FallbackKind = "totals" // same stats as totals; base type kept; Dropped nil
```

**Behaviour:**
- `Plan.Search` (the exact search) is built from a selection made **without** pseudo
  totals: every searched mod is a candidate by its own stat (fractured / desecrated /
  crafted by the explicit stat, lines of one stat summed — as non-pseudo candidates are
  today). Keys, valuable, effective tiers, weak / trash skipping, the count group and its
  merge rule, `MaxStatFilters` are unchanged.
- The totals selection is today's (`selectStats` as it is). When the query it gives
  (base type kept) differs from the exact search's, `Plan.Fallbacks[0]` is one rung with
  one search of kind `FallbackTotals`: **base type kept**, `Dropped == nil`.
- The other rungs are built from the totals selection exactly as today (no base type).
  `Dropped` stays relative to the totals selection. De-duplication covers the exact
  search, the totals search and "equal on any base" as today.
- Uniques (`keysOnly`), `Plan.Summary`, `Plan.Skipped` / unmatched reporting: unchanged in
  meaning. The summary describes the exact (stat-for-stat) search.
- `Plan.Relaxed` still exists in this task (Task 2 deletes it): keep it built from the
  totals selection so `internal/price` and the relaxed tests keep passing; its `.relaxed`
  goldens must not change.

- [ ] **Step 1 — tests (RED):**
  - `TestExactIsStatForStat` (the ring): the exact search's stats are one "and" group, in
    this order: `explicit.stat_3917489142` min 24 (rarity), `explicit.stat_1754445556` min
    31.1 (lightning damage), mana by its explicit stat id min 142, cold resistance by its
    explicit id min `StatBound(36)`, lightning resistance by its explicit id min
    `StatBound(24)`; no `pseudo.` id anywhere; type `Topaz Ring`. (Take the three ids
    from the snapshot index in the test, do not hard-code a guess.)
  - `TestFallbacksRing` (update): rung 0 is one `totals` search — type `Topaz Ring`,
    "and" = rarity 24, lightning 31.1, `pseudo.pseudo_total_mana` 142,
    `pseudo.pseudo_total_elemental_resistance` 75, `Dropped == nil`; the three rungs of
    Task 1 follow unchanged.
  - `TestTotalsRungOnlyWhenDifferent`: an item with no pseudo-capable mod (e.g. only
    `Adds # to # Lightning damage to Attacks` and `#% increased Rarity of Items found`)
    has no `totals` rung, and its ladder is what Task 1 built.
  - `TestExactNoPseudoAnywhere`: for every clipboard fixture and query-test case, no
    filter of `Plan.Search` has an id starting `pseudo.`; every `totals` search keeps the
    exact search's `Type`; no other fallback search has a `Type`.
  - Extend `TestFallbacksNeverEmpty` / `TestFixtureQueriesUseListedStats`: they already
    walk every fallback search; they must pass with the new rung.
- [ ] **Step 2 — implement.**
- [ ] **Step 3 — golden files:** the exact goldens (`<name>.json`) of items with
  pseudo-capable mods change to stat-for-stat filters, and their `.fallback.json` gain the
  `totals` rung. Review every changed golden by hand: each exact filter must be the
  item's own stat at `StatBound(value)`, and the `totals` rung must equal the old exact
  golden. List each changed golden in the report with one line on why.
- [ ] **Step 4 — gate**, report.

### Task 1c: hard stats only — no count groups; reshape the ladder; delete the relaxed retry (`trade`, `price`)

Spec section 2 (rewritten) and section 1. Tasks 1 and 1b are done.

**Files:** modify `internal/trade/stats.go`, `query.go`, `fallback.go` and their tests and
golden files; `internal/price/source_trade.go` and `internal/price/run_test.go` (only to
remove the relaxed retry).

**Interfaces after this task** (Task 2 relies on them):

```go
type FallbackKind string // "totals" | "drop" | "base" | "loose"   (FallbackCount is gone)
// Plan.Relaxed is gone. Plan.Fallbacks [][]FallbackSearch as before.
```

**Behaviour:**
- Selection (exact and totals): every searched candidate is a hard filter. Keys first,
  then the others in priority order. No count group, no "strong" cap. Delete
  `MaxRequired`, `StrongTier`, `countMin`, the merge rule, `RelaxedMaxRequired`,
  `RelaxedCountSlack`, `relaxedStats`, `Plan.Relaxed`, the `.relaxed.json` goldens and
  their tests. `RelaxedStatMinFactor` stays (the `loose` rung uses it).
- `MaxStatFilters`: when keys + others exceed it, the lowest-priority others are left out
  of that search and appended to `Summary.Skipped`.
- Ladder (from the totals selection; n = number of non-key filters): `totals` (when
  different) → `drop` one (n ≥ 2; two searches) → `drop` core (n ≥ 4; top ⌈n/2⌉) →
  `base` (n ≤ 1) → `loose` (keys + the first non-key filter; non-key values and defence
  totals at `RelaxedStatMinFactor`). De-duplication, `Dropped` and labels as today.
- Uniques (`keysOnly`) unchanged.
- `internal/price`: remove the relaxed retry from the trade source (the exact search is
  the only item search until Task 2), with `relaxedNote`, `relaxedWarning`,
  `relaxedSkippedNote` and every `TestRunRelaxed*` test. List each deleted test in the
  report with one line on what it covered — Task 2 writes the ladder's tests from that
  list. Nothing else in `internal/price` changes.

- [ ] **Step 1 — tests (RED):**
  - `TestNoCountGroupAnywhere`: for every clipboard fixture and query-test case, no stat
    group of type `count` in `Plan.Search` or in any fallback search.
  - `TestExactIsStatForStat` (the ring) still passes: "and" = rarity 24, lightning 31.1,
    mana 142, cold resistance `StatBound(36)`, lightning resistance `StatBound(24)`.
  - `TestFallbacksRing`: `totals`; `drop` [(rarity, lightning, total mana) dropped
    `+83% total Elemental Resistance` | (rarity, lightning, total res) dropped
    `+158 total maximum Mana`]; `drop` core (rarity, lightning) dropped both; `loose`
    (rarity at `StatBoundFactor(27, 0.8)`), dropped lightning, mana, res.
  - `TestFallbacksShapes` (replace the table), by n of non-key filters, no key unless said:
    | Shape | Rungs (kinds) |
    |---|---|
    | n = 0, one key, no defence | `base` only |
    | n = 0, one key, with defence totals | `base`, `loose` (defence at 0.8) |
    | n = 1 | `base`, `loose` |
    | n = 2 | `drop` (two single-stat searches), `loose` |
    | n = 3 | `drop` (two searches of 2), `loose` |
    | n = 4 | `drop` (two of 3), `drop` core (2), `loose` |
    | n = 5 | `drop` (two of 4), `drop` core (3), `loose` |
    | n = 6 | `drop` (two of 5), `drop` core (3), `loose` |
    | n = 7 | `drop` (two of 6), `drop` core (4), `loose` |
    (each with its `Dropped` lists; add the `totals` rung where the shape has a
    pseudo-capable mod).
  - `TestTierlessCopyAllHard`: a plain copy (no tiers) with four mods → the exact search
    is one "and" group of four, valuable first, then item order.
  - `TestMaxStatFiltersDropsLowestPriority`: 12 searchable candidates → 10 filters, the
    two lowest-priority texts in `Summary.Skipped`.
  - Update `TestFallbacksNeverEmpty`, `TestFallbacksKeepKeysAndFilters`,
    `TestFixtureQueriesUseListedStats`, `TestStatPriority` (the count-group cases become
    order-of-"and" cases) and every other test that asserted a count group; none may be
    silently dropped.
- [ ] **Step 2 — implement.**
- [ ] **Step 3 — golden files:** regenerate; check each changed golden by hand (every
  exact filter is one of the item's own searched stats at `StatBound(value)`, in priority
  order; no `count` group; the ladder follows the table). List each in the report.
- [ ] **Step 4 — gate**, report.

### Task 2: the adaptive ladder — `trade.Ladder` and the runner (`trade`, `price`, `ui` row, `main.go`, README)

Spec sections 2 (the `Ladder` API), 3 and 4. Tasks 1, 1b, 1c are done: the selection has
no count groups, `Plan.Fallbacks` holds fixed rungs built in `internal/trade/fallback.go`,
the relaxed retry is gone and the trade source runs the exact search alone.

**Why the fixed rungs go:** see the amulet table in spec section 2.

**Files:** `internal/trade/fallback.go`, `query.go` + tests and goldens (replace
`Plan.Fallbacks` by `Plan.Ladder`); `internal/price/source_trade.go`, `result.go`,
`run.go`, tests in `run_test.go`; `internal/ui/model.go` (`rowFor` only) + its test;
`main.go` (debug print, two flags); `README.md`.

**Interfaces — produces:**

```go
// trade (spec section 2 has the semantics)
type LadderStat struct { Label string; Valuable bool; Tier int }
type FallbackSearch struct { Search *SearchRequest; Kind FallbackKind; Kept, Dropped []string }
func (l *Ladder) Stats() []LadderStat
func (l *Ladder) Totals() *FallbackSearch
func (l *Ladder) Subset(keep []int) *FallbackSearch
func (l *Ladder) Loose() *FallbackSearch
// Plan.Ladder *Ladder  (nil: no fallback).  Plan.Fallbacks and the .fallback.json goldens go.

// price
const MaxFallbackSearches = 5
const MaxLadderWait = 10 * time.Second
const MinTightenListings = 8
// SourceResult: Tried []string; Pending bool
// Options: ExcludeItems []string; DryRun bool
```

- [ ] **Step 1 — trade tests (RED), then the `Ladder`:**
  - `TestLadderRing`: `Stats()` labels in order `27% increased Rarity of Items found`,
    `Adds 3 to 66 Lightning damage to Attacks`, `+158 total maximum Mana`,
    `+83% total Elemental Resistance` (rarity `Valuable`); `Totals()` keeps type
    `Topaz Ring` with the four filters (24, 31.1, 142, 75); `Subset([0,1])` has no type,
    "and" = rarity 24, lightning 31.1, kind `drop`, `Kept` the first two labels, `Dropped`
    the last two; `Subset([0,1,2,3])` kind `base`, `Dropped` empty; `Loose()` = rarity at
    `StatBoundFactor(27, 0.8)`.
  - `TestLadderKeepsKeysAndFilters` (the fractured boots with a key mod): every `Subset`
    and `Loose` keeps the key at `StatBound`, `fractured_item`, the category and the
    defence totals (0.9; `Loose` 0.8).
  - `TestLadderNil`: uniques, currency, items without a category or without any stat or
    defence filter → `Plan.Ladder == nil`.
  - `TestLadderSubsetEmpty`: n = 0 and no key and no defence → `Subset(nil) == nil`,
    `Loose() == nil`.
  - `TestLadderTotalsNilWhenEqual`.
  - `TestLadderNoCountNoBase`: for every clipboard fixture with a ladder, `Totals()`,
    `Subset` of every prefix of `Stats()` and `Loose()` have no `count` group, only stat
    ids listed in the snapshot `stats.json`, and (except `Totals`) no base type.
  - Golden files `<name>.ladder.json` for the fixtures that had `.fallback.json`:
    `{stats, totals, top1, top2, all, loose}` (searches as JSON).
- [ ] **Step 2 — price tests (RED)** with the fake trade API (it answers by query content
  and counts searches; a fake limiter clock, no real sleeping):
  - `TestRunExactPricesNoFallback`: 1 search.
  - `TestRunTotalsPrices`: exact 0, totals 4 listings → note starts
    `matched on totals, not stat for stat`, no warning, confidence not capped, 2 searches.
  - `TestRunCoreThenTighten` (n = 4): exact 0, totals 0, top-2 → 20 listings at 5 divine;
    +stat 3 → 9 listings at 12 divine; +stat 4 → 1 listing → answer is the 3-stat search:
    `Low` ≥ 12 divine, `URL` its search, note starts
    `closest listings lack <label 4>`, warning
    `no listing has all your stats: priced from ones without <label 4> — treat it as a floor`,
    confidence medium at most, 5 searches, `Tried` = 5 lines, the 3-stat line ending
    `(used)`.
  - `TestRunCoreSkipsJunkStat` (the amulet shape): top-2 → 2 listings; top-1 → 12
    listings; +stat 3 → 8 listings; +stat 4 → 4 listings → answer keeps stats 1, 3, 4; the
    rejected stat 2 is never searched again; its label is in `Dropped` and in the warning.
  - `TestRunLooseWhenCoreFails`: top-2 and top-1 do not price, `Loose` does → note
    `closest listings have weaker rolls`, warning
    `priced from similar items — treat it as a floor`, confidence low.
  - `TestRunAllStatsAnyBase`: every addition prices → kind `base`, note
    `same stats on other bases`, no warning, confidence not capped.
  - `TestRunTightenStopsWhenThin`: top-2 prices with 6 listings in total → no tightening
    search goes out.
  - `TestRunTightenNeverWaits`: limiter needs 2 s before a tightening search → it is not
    sent; the answer is what was accepted; no rate-limit note.
  - `TestRunLadderWaitsForLimiter`: limiter needs 4 s before the totals search → the fake
    clock slept ≥ 4 s, the search ran, and an interim update with a note ending
    `waiting 4s for the trade rate limit…` was emitted. A wait above `MaxLadderWait` → no
    sleep, note `closer search skipped (rate limit)`, priced from what was found.
  - `TestRunLadderCancelledWhileWaiting`: context cancelled during the sleep → returns
    promptly, no further search.
  - `TestRunBudget`: every search returns 0 listings → exactly 1 + `MaxFallbackSearches`
    searches at most; a cached result costs no budget and needs no wait.
  - `TestRunThin` / `TestRunNothing`: nothing prices → the attempt with the most used
    listings, confidence low, warning `only 2 comparable listings found`
    (`only 1 comparable listing found`); none with a listing → note
    `no instant-buyout listings`, `URL` the exact search.
  - `TestRunFallbackSearchFails`: a ladder search errors → note
    `closer search: <errNote>`, priced from what was found.
  - `TestRunExactMatchesNote`: exact has 1 listing, the ladder prices → the note has
    `exact match: 1 at ~…`.
  - `TestRunInterimUpdates`: updates arrive in order: pending with note
    `exact: 0 listings — searching…`; pending with `exact: 0 listings; totals: 0 listings — searching…`;
    after the core priced, pending with its estimate and note `refining…`; then the final
    update with `Pending == false`.
  - `TestRunConfidenceCaps`: one of four dropped → medium at most; three of four → low; a
    dropped stat with `Valuable` → low.
  - `TestRunManyLabels`: 5 dropped → `a, b, c +2 more` in note and warning.
  - `TestRunExcludeItems`: exact returns 3 listings, one excluded → it does not price and
    the ladder runs; the `Tried` line reads `exact: 2 listings (1 excluded)`.
  - `TestRowForPending` (in `internal/ui`): a pending trade result without an estimate
    renders price `…` and its note as detail; with an estimate it renders the price and
    the note; the final result replaces the row.
  - For every relaxed test Task 1c deleted (see its report), say in your report which new
    test covers the same ground, or why none is needed.
- [ ] **Step 3 — implement** spec sections 2 (API), 3 and 4. The ladder needs "how long
  until a search is allowed" and a cancellable sleep: use the limiter the trade client
  already has (`Limiter.Wait(policy)`, its clock's `Sleep(ctx, d)`) through whatever small
  interface the runner's deps need. `runSources` passes each source an `emit`; the trade
  source sends its pending updates on the same `updates` channel (respect `ctx.Done()`
  like the existing emit; `updates == nil` → none).
- [ ] **Step 4 — `main.go`:**
  - `--debug` prints `Tried` under the trade source line, one per line, indented like the
    note (format in spec section 4).
  - `pricerth check --exclude-item <id>[,<id>…]` (evaluation aid: price an item that is
    itself listed as if it were not): a fetched listing whose item id is in the list is
    dropped right after the fetch, before de-duplication, estimates, comparison and
    counts, for every item search. `--help`:
    `ignore these listed items (by trade item id) when pricing; for testing`.
  - `pricerth check --dry-run` (with `--file` or the clipboard; implies `--debug`
    output): no network request for prices; prints the item, its mods with their stat
    ids, and the plan: the exact search, the ladder stats in priority order (label,
    tier, `valuable`), and the totals / top-1 / top-2 / all / loose searches, each as one
    line of `id ≥ min` filters plus type and category. Stat data comes from the cache as
    usual. `--help`: `show the searches that would run, without pricing`.
- [ ] **Step 5 — README:** replace the description of the relaxed search in "How it
  works" / "What the search asks for" with: stat for stat → totals → the most valuable
  stats, then stats are added back while listings remain (plain words, the ring as
  example); add `valuable` to the config example and to "Key mods, trash mods and open
  slots"; document `--dry-run`.
- [ ] **Step 6 — gate**, report.

### Task 3: `Compare` — merge same-stat lines, score by magnitude (`price`)

**Files:** modify `internal/price/compare.go`; tests `internal/price/compare_test.go`
(and `internal/ui` tests only if they call the real `Compare` and change).

- [ ] **Step 1 — tests (RED):**
  - `TestCompareMergesSameStat`: mine = explicit "14% increased Rarity of Items found"
    (value 14) + desecrated "13% increased Rarity of Items found" (13), same stat number;
    theirs = explicit "31% increased Rarity of Items found" → exactly one diff for the
    stat: `Mine.Text == "27% increased Rarity of Items found"`, `Mine.Value == 27`,
    kind better, `Delta == 4`; `Missing == 0`. Both sides two lines (14+13 vs 19+18) →
    one diff 27 → 37. "Adds 1 to 4 …" + "Adds 3 to 66 …" of one stat → text
    "Adds 4 to 70 …", value = the sum of the two values. Lines of one stat whose texts
    differ beyond numbers → first line's text, summed value. Implicit and explicit lines
    of the same stat number do not merge (different groups). Roles: key + normal → key;
    valuable + normal → valuable; trash + trash → trash. A key mod on two lines whose sum
    meets the bound is comparable.
  - `TestCompareScoreByMagnitude`: one pair 100 → 101 (normal): `Score == (101−100)/101`
    within 1e-9, `Better == 1`, direction 0; pair 100 → 50: −0.5,
    direction −1; pair 0 → 5: +1 (clamped: max is 5); missing normal −1; extra key +2;
    valuable pair 10 → 20: +0.75; open-slot term unchanged.
- [ ] **Step 2 — implement** spec section 6. `Match` (closeness) is computed on the merged
  lines. A diff's role (`roleOf`): key if either side is key, else trash if either is
  trash, else valuable if either is valuable, else normal. Update existing expectations that counted ±1 per better/worse line; list them in
  the report.
- [ ] **Step 3 — gate** (the `internal/ui` tests must stay green), report.

### Task 4: thin-market estimate window (`price`)

**Files:** modify `internal/price/estimate.go`; tests `internal/price/estimate_test.go`
and any test whose expected estimate moves.

- [ ] **Step 1 — tests (RED):** `MinEstimateWindow == 3`. Kept → used: 1→1, 2→2, 3→3, 4→3,
  5→3, 6→3, 7→4, 10→5, 15→8, 19→10, 20→10, 30→10. Prices
  12, 13, 17, 23, 30, 30, 40, 125, 190, 200 (ten sellers) → value 17, low 12, high 30,
  used 5, kept 10, not wide; the five dearer ones have status `above`. Prices 1, 2, 3
  → value 2. The bait rule still looks at the cheapest 20 and is unchanged.
- [ ] **Step 2 — implement** spec section 5; update the doc comment of `EstimateWindow`.
- [ ] **Step 3 — update** every other test whose numbers move because of the window; in
  the report list each one with old → new value and why.
- [ ] **Step 4 — gate**, report.

### Task 5: tuning from real gear — quality, weapon DPS, minor role, placeholders (`modvalue`, `config`, `trade`, `price`, `ui` tooltip line, README)

Spec section 7 (read it first: it has the evidence and every rule). Tasks 1–4 are done.

**Files:** `internal/modvalue/modvalue.go` + test; `config/config.go` + test; `main.go`
(the `NewFromLists` call); `internal/trade/stats.go`, `query.go`, `fallback.go` + tests and
goldens; `internal/price/itemsummary.go`, `compare.go`, `result.go`, `source_trade.go`
(the core rule) + tests; `internal/ui` (one tooltip line) + test; `README.md`.

**Interfaces — produces:**

```go
// modvalue
const Minor Role = …            // String() "minor"; Weight() MinorWeight
const MinorWeight = 0.5
// Lists gets Minor []string; config.ModsConfig gets Minor []string `json:"minor"`
func QualityNorm(v float64, quality int) float64 // v × 120 / (100 + quality) when quality < 20, else v

// trade
// StatSummary.Damage []string  — local damage mods left to the DPS totals, by text
// LadderStat.Minor bool
// price
// Comparison.Note string — "defences and physical DPS compared at 20% quality" or ""
```

- [ ] **Step 1 — tests (RED):**
  - `modvalue`: `TestQualityNorm` — (612, 0) → 734.4; (695, 17) → 712.82…; (1090, 5) →
    1245.71…; (714, 20) → 714; (700, 28) → 700. `TestMinorRole` — each built-in minor
    pattern of spec 7.3 classifies one example line as `Minor` (use real lines:
    `+420 to Accuracy Rating`, `32.6 Life Regeneration per second`,
    `Leeches 9.37% of Physical Damage as Life`, `Grants 5 Life per Enemy Hit`,
    `58% reduced Duration of Bleeding on You`, `47% reduced Poison Duration on you`,
    `+31 to Strength`, `Companions have 18% increased Attack Speed`,
    `20% increased Flask Life Recovery rate`, `27% increased Charm Charges gained`,
    `16% of Damage taken Recouped as Life`, `Causes 40% increased Stun Buildup`);
    `+128 to Evasion Rating` is minor on class `Rings` and normal on `Body Armours`;
    `+420 to Accuracy Rating` on a weapon is minor too;
    `Gain 28% of Damage as Extra Fire Damage` and `35% increased Spirit` are valuable;
    precedence: a line in both `Valuable` and `Minor` lists is valuable; in `Normal` it is
    normal; a pseudo candidate is minor only when all its parts are (trade test).
  - `config`: `mods.minor` is read; unknown-pattern warnings as for the other lists.
  - `trade`: `TestStatOrderRoles` — the 13-divine ring (fractured `+128 to Evasion
    Rating` T4, Rarity 27 % T1, `Adds 1 to 67 Lightning damage to Attacks` T1, total
    resistance 81 % T3) orders Rarity, lightning damage, resistance, evasion (minor on a
    ring); the chest (`58% reduced Duration of Bleeding on You` T1, `+44 to Spirit` T3,
    total resistance 33 % T3) orders Spirit, resistance, bleeding. A weak fractured mod
    (tier 7) is skipped. `LadderStat.Minor` is set.
  - `trade`: `TestDefenceQualityNorm` — a body armour showing Energy Shield 612 at
    quality 0 asks `es ≥ 661` (`statBound(734.4, 0.9)`), at quality 20 `es ≥ 550`
    … use the project's own bound function for the expected numbers; the loose search
    uses 0.8.
  - `trade`: `TestWeaponDPSFilters` — bow: Physical Damage 168-302, Fire Damage 68-124,
    Attacks per Second 1.20, quality 0 → pdps 338.4 (norm from 282), edps 115.2, dps
    453.6: filters `dps ≥ bound(453.6)`, `pdps ≥ bound(338.4)` (pdps ≥ dps/2), no `edps`.
    A weapon with Chaos Damage adds it to `dps` only. An elemental quarterstaff (pdps
    215.67, edps 423.44) gets `dps` and `edps`, no `pdps`. Local damage mods of that bow
    (`Adds 68 to 124 Fire Damage`, `Adds 17 to 28 Physical Damage`,
    `118% increased Physical Damage`, `16% increased Attack Speed`) are not stat filters
    and are listed in `Summary.Damage`; `+19% to Critical Damage Bonus` and
    `Grants 5 Life per Enemy Hit` still are stats. A wand or staff without "Attacks per
    Second" gets no DPS filter and keeps its stats. Uniques unchanged.
  - `trade`: `TestForgemarkPlaceholderSkipped` — a mod line `Greater Forgemark` is not a
    filter in any search and is in `Summary.Skipped`.
  - `trade`: update `TestNoCountGroupAnywhere` / `TestLadderNoCountNoBase` / snapshot
    tests so the new equipment filters are checked against `filters.json`.
  - `price`: `TestItemSummaryQualityNorm` — mine (ES 612, quality 0) and a listing (ES
    714, quality 20): props 734 / 714 (rounded as props are today), `Comparison.Note` set;
    both at 20 %: note empty. `TestWithDPSSingleElement` — "Lightning Damage" alone gives
    `Elemental DPS`. `TestListingPropsMatchExtended` — for the recorded listings in
    `internal/trade/testdata` that carry `extended` `ar/ev/es/dps/pdps/edps`, the summary
    props equal them within ±1 (skip when the snapshot has none; say so in the report).
  - `price`: `TestRunCoreSkipsMinors` — stats [valuable, minor, minor]: the core search
    holds only the valuable stat (plus keys); tightening then tries the minors in order.
    `TestCompareMinorWeight` — a minor mod only on theirs moves `Score` by 0.5.
  - `ui`: the listing tooltip shows `Comparison.Note` as its own dim line when set.
  - Spec 7.5: `TestLadderNoItemLevel` — `Subset` and `Loose` searches of an item-level-82
    rare have no `ilvl` filter, the exact and totals searches keep `ilvl ≥ 82`;
    `TestRowForPending` — a pending row without an estimate has price `…`, an empty
    detail and the note as its (wrapped) note; `TestDefaultTimeout` — 25 s.
- [ ] **Step 2 — implement** spec section 7. The order function loses `required`
  (fractured) as a key; keep `fractured_item` exactly as it is.
- [ ] **Step 3 — goldens:** regenerate, then check by hand that every changed golden
  changed only by (a) order of stats, (b) quality-normalised defence bounds, (c) DPS
  filters replacing local damage mods, and list each changed file with the reason in the
  report.
- [ ] **Step 4 — README:** "What the search asks for" gets the weapon DPS and 20 %-quality
  rules in plain words; the config section documents `minor` next to `valuable`.
- [ ] **Step 5 — gate**, report.

---

### Task 6: the estimate from compared listings (spec §8)

**Files:**
- Create: `internal/price/value.go` (profiles, value comparison, standing, gap), `internal/price/value_test.go`,
  `internal/price/pool.go` (pooling, slope, weighted quantile, the estimate, basis, confidence, cautions),
  `internal/price/pool_test.go`, `internal/price/testdata/pools/golden.json`.
- Modify: `internal/price/compare.go` (fill the new `Comparison` fields; "reduced" lines; Forgemark
  placeholders), `internal/price/result.go` (`Comparison.Deficit`, `Comparison.Surplus` only),
  `internal/price/ladder.go` (pool every attempt's listings; the extra any-base search after a priced exact
  search), `internal/price/source_trade.go`, `internal/price/run.go` (fill `Basis`, `Like`,
  `ConfidenceReason`, `Compared`, `Cautions`, `Diagnostics`, `League`; `Basis` for the other sources),
  `cliout.go` (print the basis line, cautions, and the compared listings with standing and gap in `--debug`;
  the new fields in `--json`).
- Not yours: `internal/ui`, `cmd/uidemo`, README.md.

**Interfaces:**
- Consumes: the frozen fields in `internal/price/result.go` (`Standing`, `Basis`, `Listing.Standing/Gap/Sets/
  Stuck/Cmp`, `Result.Basis/ConfidenceReason/Compared/Like/Cautions/Diagnostics/League`); `modvalue.Role.Weight()`;
  `QualityNorm` (7.1); the pseudo contribution table in `internal/stats`; `trade.Ladder.Subset`.
- Produces:
  - `func profileOf(s *ItemSummary, class string) profile` and `type profile map[string]keyValue`
    (`keyValue{Amount, Units float64; Role modvalue.Role; Label string}`), unexported.
  - `Comparison.Deficit`, `Comparison.Surplus float64`; `Comparison.Score = Surplus − Deficit`;
    `Comparison.Match` as spec 8.3.
  - `func standingOf(c Comparison) Standing`, `func gapOf(mine, theirs profile, c Comparison) string`.
  - `type poolEstimate struct { Value, Low, High float64 /* divine */; Support float64; Slope float64;
    Like, Used int; Basis Basis; Confidence Confidence; Reason string; Sets int /* index, −1 if none */ }`
    and `func estimatePool(listings []Listing) poolEstimate` over listings that already carry `Cmp`.
  - Constants exactly as named in spec 8.2–8.5 (`DefenceUnits`, `DPSUnits`, `SameDeficit`, `CloseDeficit`,
    `BetterSurplus`, `QuantileThin`, `QuantileMid`, `QuantileDense`, `SupportMid`, `SupportDense`,
    `EqualDeficit`, `SlopeMin`, `SlopeMax`, `SlopeMinListings`, `StuckAge = 12 * time.Hour`,
    `StuckFraction = 0.5`, `LikeDistance = 1.0`).

**Steps** (each: failing test, run it red, implement, run it green):

- [ ] **6.1 Profiles.** Tests, table-driven on small hand-made `ItemSummary` values:
  - the key table of spec 8.2 row by row (a ring with `+24% Lightning Resistance`, `+10% to all Elemental
    Resistances` and `+12% to Fire and Chaos Resistances` has eleres 66 and chaosres 12; `+17 to Strength` gives
    str 17 and life 34 with units only on str);
  - units = role weight × tier factor for tiers 1, 2, 5, 8, 11 and unknown; trash and a pending Forgemark
    line give no key;
  - explicit and desecrated lines of one stat share a key and add up;
  - an armour piece: `def:Energy Shield` at 20 % quality, 2.0 units; its local Energy Shield mods absent;
    two defences share the 2.0;
  - a weapon: `dps` with 3.0 units; local damage and attack speed mods absent.
- [ ] **6.2 Value comparison.** Tests:
  - theirs lacks a 1-unit key → D = 1, P = 0; theirs has 80 % of it → D = 0.2; 150 % → P = 0.5; 400 % → P = 1 (clamp);
  - a key only theirs has, 0.85 units → P = 0.85; open slots mine 1, theirs 0 with slot 0.5 → D = 0.5;
  - `Match` for a listing covering 61 % of the user's units is 0.61; no units → 1;
  - "reduced" lines: on a rare, `30% reduced X` vs `40% reduced X` → theirs better; on a unique → as today;
    `increased` + `reduced` lines of one stat merge to the net value with the larger line's text;
  - a pending Forgemark placeholder on the user's item produces no row and no deficit;
  - standing boundaries: D = 0.5 → same; D = 0.51 → close; D = 1.25 → close; D = 1.26 → worse;
    D = 0.2, P = 0.7 → better; D = 0.5, P = 0.9 → same;
  - gap strings: `no resistances`, `−38 life`, `+23 life`, `+31 spirit`, `1 fewer open slot`, `same stats`,
    and that none exceeds 28 characters (a long stat name is cut).
- [ ] **6.3 The estimate.** Tests on constructed listings (price, D, P, age):
  - weighted quantile: values 1..5 with equal weights, q = 0.3 → 2; with the weight on 5 tripled, q = 0.5 → 4;
  - slope: fewer than 8 listings → 1.0; a steeper pool is clamped to 1.5; a flat one to 0.5;
  - q by support: S = 1.4 → 0.20; S = 1.5 → 0.30; S = 6 → 0.40;
  - the cap: a listing with D = 0.2 at 3 div below a quantile of 5 div → 3 div and `Sets` is that listing;
    with D = 0.3 it does not cap;
  - basis: one listing with D + P = 0.9 → similar, Like 1; none within 1.0 and the five nearest all better →
    below; all worse → above; mixed → similar with Like 0;
  - confidence and reason strings for S = 7 (`7 listings like yours` with Like 7), S = 3, S = 1 with Like 1
    (`few listings like yours`), S = 0.3 with Like 0 (`no listing close to yours`);
  - stuck: D = 1.0, age 13 h, price 40 % of the estimate → `Stuck`, the caution
    `A similar item has sat unsold for 13 h at 0.65 divine.` and confidence one level lower; age 11 h → nothing;
  - cautions order and wording for unmatched mods (1, 2, 4 mods), the skipped search and the timeout.
- [ ] **6.4 The real pools.** `TestRealPools`: load each file in `internal/price/testdata/pools/` (fields:
  `Class`, `Mine`, `Listings[]{ID, Amount, Currency, Divine, AgeHours, Search, Item}`; item fields are
  `ItemSummary`'s Go names). On load: re-assign every mod's `Role` with `modvalue.Default()` and the pool's
  class, and bring properties to 20 % quality with the function the summary code uses (the files hold raw
  values). Compare, pool, estimate. Assert the ranges of spec 8.7 and: `belt_ghoul_harness` and
  `chest_pandemonium_carapace` high confidence; `skull_whorl` low confidence with the stuck caution.
  Write the exact numbers (value, low, high, support, slope, like, basis, confidence) to `golden.json`
  with an `-update` flag and compare against it otherwise.
  **If a pool lands outside its range, stop and report the numbers — do not tune constants or weights.**
- [ ] **6.5 Wiring.** The trade source pools every attempt's listings (by id, first occurrence), compares each
  with the user's item, and uses `estimatePool` when at least one listing is comparable and the user's
  profile has units; otherwise the previous estimator with `Basis = asks`. After a priced exact search it
  runs the any-base all-stats search when `Limiter.Wait` is 0 and the budget allows (never waiting).
  `Result` gets every field of spec 8.6; aggregators and the bulk exchange give `Basis = market`.
  Tests with the fake trade server already used by `ladder_test.go`: (a) exact prices → the extra search
  runs and its listings are in `Compared`; with a limiter wait pending it does not run; (b) a listing found
  by two searches appears once; (c) `Warnings` = cautions then diagnostics; the "treat it as a floor"
  warnings are gone from `Cautions`; (d) a unique with poe.ninja as the headline source has `Basis = market`;
  (e) a result with no comparable listing keeps today's numbers exactly (golden unchanged).
- [ ] **6.6 Command line.** `--debug` prints, after the sources: `basis: similar (3 like yours, support 2.4,
  slope 0.69)`, each caution on a line starting `caution: `, and the compared listings as
  `{price} {standing} {match}% {age} {gap}`; `--json` carries the new fields. Update `main_test.go` goldens.
- [ ] **6.7 Gate.** `gofmt -l .` empty; `go vet` clean for your packages; `go test -count=1` green for
  `./internal/price ./internal/trade ./internal/modvalue ./internal/stats ./config .` (the root package and
  `internal/ui` may be mid-rewrite by the other worker: if they do not build for that reason, say so and
  show the errors are in `internal/ui`).
