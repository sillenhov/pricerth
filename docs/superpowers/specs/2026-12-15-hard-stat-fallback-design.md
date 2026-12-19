# Hard-stat fallback search — design

**Date:** 2026-12-15 · decided by Claude in autonomous mode; rulings marked **Call** with
their cost if wrong.

## The bug (reported by the user)

A rare Topaz Ring — T1 "Adds 3 to 66 Lightning damage to Attacks", T2 "+158 to maximum
Mana", 14% + 13% (desecrated) Rarity of Items found, +24% / +36% resistances on a +23%
lightning implicit — was priced at **33 exalted**. The user expects several divine, and on
the trade site saw rarity and resistance in a "count" group instead of hard filters.

## Evidence (live, 2026-12-15, through the pricerth binary)

| Search (≥ 90 % of the ring's values) | Listings | Cheapest … |
|---|---|---|
| exact: lightning + mana + rarity + total res, Topaz Ring | **0** | — |
| old fallback: and(lightning ≥ 80 %, mana ≥ 80 %) + count 1 of (rarity, res), any ring | **618** | 3 chaos … 10 chaos (0.1–0.3 div) |
| rarity + res, Topaz | 132 | 1, 1, 1 … 2, 3 div |
| rarity + res + mana, Topaz | 13 | 1.9, 2, 3, 4, 5, 5, 5, 5, 6, 20, 125 div |
| rarity + res + lightning, Topaz | 10 | 12, 13, 17, 23, 30, 30, 40, 125, 190, 200 div |

## Root cause

When the exact search finds fewer than 3 listings, the single "relaxed" retry
(`trade.Plan.Relaxed`) loosens four things at once: it keeps only the two best-*tier* mods
as hard filters (tier, then item order — nothing about what the market pays for), turns the
other strong mods into a count group that needs one fewer, lowers every threshold to 80 %
and drops the base type. For this ring that jumps from 0 matches to 618, the cheapest of
which have no rarity at all, and the estimator prices from the cheapest listings of that
pool.

The principle it breaks: **an item is worth at least what the cheapest listings sharing its
stats cost; the more of its stats a listing must share, the truer that floor.** So the
fallback must give up *as little as possible* and give up the *least valuable* stat — and
since no table knows which stat that is (here the T1 lightning damage multiplies the price
by 12, mana by 2–5), the market has to decide between candidates.

## User direction (2026-12-15, while this was being built)

"First results should always try to match stats 1:1, then pseudo where applicable, and so
on... It should lessen granularity over time when it fails... it would be good if it
properly takes valuable stats and trash stats into account... This tool has to be
accurate!"

So the order of searches is: **stat for stat → totals → fewer stats → weaker rolls**, and
the overlay may keep refining while it is open.

## Goals

0. The first search matches the item stat for stat; pseudo totals come second; only then
   are stats given up.
1. Fallback searches use hard ("and") stat filters only for what they keep; a stat is either
   required at its normal threshold or dropped, never demoted to "1 of N".
2. The ring above is priced from the rarity + resistance + lightning listings.
3. The trade-site link opens the search that priced the item.
4. The user is told which of their stats the comparison listings lack.

Non-goals: client-side regression / ML; changing the exact search's structure; weapon DPS
filters; pseudo-aware comparison (resistance lines are still compared line by line).
Anti-goal: more than 5 trade searches for one item (rate limits: 5 per 10 s, 15 per 60 s).

## Approaches considered

1. **Curated value table decides the hard stats** (rarity > res > …). Rejected: the probes
   show a table would have picked rarity + res (1 div) and missed lightning (12 div).
2. **One "union" search with a count group over the two least valuable stats, families
   split client-side.** One search fewer, but needs every listing's stats re-evaluated
   locally to tell the families apart, and the link would still show a count group.
3. **Ladder of pure hard-stat searches; at the first rung two alternatives (drop either of
   the two lowest-priority stats), the market picks the higher-priced one.** Chosen:
   families are exact by construction, every search is explainable, the link shows hard
   stats. Costs one more search than (2) on hard items.

## Design

### 1. Priority of a stat filter (which stat is dropped first)

> Superseded in part by section 7.3 (2026-12-16): the order is role → tier → item order,
> with a new *minor* role and no fractured boost.

`statGroups` already orders candidates: key mods (always required), then fractured, then
by tier (1 = best), then item order. Two changes:

- New mod role **valuable** (`modvalue.Valuable`): stats the market pays for well beyond
  their tier. Built-in: `#% increased Rarity of Items found`, `# to Spirit`. User list:
  `mods.valuable` in config.json (same pattern syntax). Precedence: normal > key >
  valuable > trash. Comparison weight 1.5.
- A candidate's **effective tier** = `max(1, tier − modvalue.ValuableTierBonus)` (bonus 2)
  when the mod is valuable, else its tier (a pseudo total takes the best effective tier of
  its parts and is valuable when any part is; an unknown tier, 0, stays unknown).
  Everywhere `statGroups` used the tier it uses the effective tier: weak (≥ 6, skipped),
  sort order.
- Priority order of the non-key candidates: fractured first, then effective tier (best
  first; unknown tier after every known one), then valuable before not, then item order.

**Call** — the built-in valuable list is two entries. Cost: a valuable stat missing from it
is treated like any other of its tier; the two alternatives at the first rung hedge that.

### 1b. Granularity: stat for stat first, totals second

> Revision 4 (2026-12-16): the totals search described here is replaced by the **near**
> search of section 3, step 2 (the same selection at 80 % of each roll, on any base type).
> The selection rules below still say which stats are searched and how they are totalled.

- The **exact search** (`Plan.Search`) filters every searched mod by its own stat: no
  pseudo totals. Everything else is as before — keys, valuable, tiers, trash and weak
  mods left out, fractured / desecrated / crafted mods by their explicit stat, lines of
  one stat summed, armour by its defence totals, base type kept.
- The **totals search** is the same selection with pseudo totals replacing their parts (the
  exact search of the previous version), base type kept. When its query differs from the
  exact search it is the ladder's first rung, kind `totals`, nothing dropped.
- The rungs of section 2 follow, built from the totals selection (K, A, R, m are the
  totals search's).

For the ring: exact = rarity ≥ 24, lightning damage ≥ 31.1, mana ≥ 142, cold resistance
≥ 32, lightning resistance ≥ 22; totals = rarity, lightning damage, total mana ≥ 142,
total elemental resistance ≥ 75; then the table of section 2.

**Call** — one more search than before on items with no stat-for-stat match. Cost: such
an item takes up to 5 searches; the ladder waits for the rate limit instead of giving up
(section 3).

### 2. Hard stats only, and the ladder (`trade.Plan.Ladder`, replaces `Plan.Relaxed`)

**No count groups.** The user's complaint was a stat demoted to "1 of N", and the first
stat-for-stat build still put minor mods in an "any 2 of 3" group. So every searched
candidate is a hard ("and") filter, in every search. `MaxRequired`, `StrongTier`,
`countMin` and the count-group merge rule go away. Mods that are not searched at all stay
as they are: trash, weak (effective tier ≥ 6, unless key or fractured) and unmatched mods.
If keys + other filters exceed `MaxStatFilters`, the lowest-priority non-key filters are
left out and listed in `Summary.Skipped`.

**Evidence that fixed "drop one at a time" rungs are not enough** (trade site,
2026-12-16, a Stellar Amulet listed at 14 div: +3 to Level of all Spell Skills [key],
+43 Spirit, +420 Accuracy T1, +114 Mana, +21 % Fire Resistance, 16 % Recoup):

| Hard stats (90 %) | Listings | Cheapest asks (div) |
|---|---|---|
| key | 3935 | 3, 3, 3 … |
| key + spirit | 480 | 10, 15, 18, 18, 18, 18, 19, 20 |
| key + spirit + accuracy | 2 | 10, 35 |
| key + spirit + total mana | 74 | 10, 15, 22, 25, 25, 25, 27, 30 |
| key + spirit + total res | 240 | 10, 18, 18, 18, 20, 20 |
| key + spirit + total mana + total res | 34 | 10, 22, 25, 25, 27, 35 |

One irrelevant high-tier mod (accuracy on a caster amulet) empties every search that
keeps it, and tier alone cannot tell it is irrelevant. A ladder that starts from all stats
and drops the lowest one or two spends its whole budget on empty searches. So after the
two searches the user asked for first, the search starts from the top of the priority
order and adds stats back while listings remain.

The ladder exists for rare / magic gear whose exact search has a stat or defence filter
and a known category. It is a description the `price` package drives, not a fixed list:

```go
// trade
type LadderStat struct { Label string; Valuable bool; Tier int; Minor bool; Units float64 } // Tier: best tier, 0 unknown; Units: see section 3, step 3
type FallbackKind string // "near" | "drop" | "base" | "loose"  ("totals" until revision 4)
type FallbackSearch struct { Search *SearchRequest; Kind FallbackKind; Kept, Dropped []string; DroppedMinor []string } // DroppedMinor: round 10

func (l *Ladder) Stats() []LadderStat             // the non-key stats of the totals selection, priority order
func (l *Ladder) Near() *FallbackSearch            // every stat at NearStatMinFactor (0.8), no base type; kind "near"; replaces Totals (revision 4)
func (l *Ladder) Subset(keep []int) *FallbackSearch // keys + those stats; nil when it would have no stat and no defence filter
func (l *Ladder) Loose() *FallbackSearch           // keys + the first stat (with a property total: only if it is not minor; round 10), non-key values and defence totals at 80 %; nil when empty
func (l *Ladder) HasTotals() bool                  // the searches carry a defence or DPS total (round 10)
```

**Minor stats and property totals** (round 10, 2026-12-16). When the searches carry a defence or DPS
total (`HasTotals`), `Loose()` keeps its first stat only if that stat is not minor (else: keys and
totals alone). `DroppedMinor` lists the labels of the minor stats when a search drops every one of
them (nil when it keeps one or the item has none), so the overlay can say "minor stats" instead of
naming each (when they are two or more; one is named by its label, round 11). Reason (the live floor run of round 9): a weapon's ladder stats are often all minor
(Accuracy, leech, stun buildup); the core kept one and so did the loose search (`accuracy ≥ 35` in
the Maelström Weaver's loosest search), so the DPS market itself, which prices a weapon, was never
searched.

`Subset` and `Loose` searches have **no base type**; category, state filters and defence totals are
as in the exact search; no item level (7.5); key mods are always required at 90 %. Round 12 (9.11):
a tablet's searches keep its base type, and the socket minimum (sockets above the class maximum)
and a crafting base's quality minimum are on every search.
`fractured_item` follows the rule below (round 11).

**Fractured items** (round 11, 2026-12-16; replaces the call of 7.5 that kept `fractured_item`
on every search of a fractured item). **A search asks for `fractured_item=true` only while it
asks for a stat that comes from a fractured modifier of the item.** A stat is fractured when a
fractured modifier of the item feeds it: its own stat, or a pseudo total it adds to
(`statCandidate.fractured`). A fractured line that is not searched at all (trash, weak filler, a
line already in a property total: flat or % defences on armour, added damage, % physical damage
and attack speed on weapons) makes no stat fractured; a part of a pseudo total counts only when
it would be searched on its own (not weak, or a key: round 12, review I1); of a fractured hybrid modifier only its
searched line counts. Each search — exact, near and its 90 % follow-up, one and two stats short,
core, loose, tightening, the advisor's widening searches — carries the filter iff a key or a stat
it keeps is fractured (`Ladder.search`; the exact search by its own keys and stats). An item that
is not fractured plans the same searches as before; a unique never carried it. Why not drop the
filter everywhere: a fractured item whose fractured modifier is the stat a buyer wants is a
crafting base, and non-fractured items with the same stat are not its market. Why not keep it
everywhere: a finished item is worth what its stats are worth. The live floor run of round 10
(9.10): five of the ten targets were fractured, four on a line no search asked for (a flat
damage line in the DPS, a trash "Gain # Life per enemy killed") and Pandemonium Strike on a minor
leech that only the exact and near searches ask for, and each was priced from fractured weapons
only; Bramble Cry (ask 1 chaos) from five fractured quarterstaves
at 1–55 div, where non-fractured listings of the same DPS read 0.97× its ask. `Subset` of every stat has kind `base`, any other `drop`.
`Kept` / `Dropped` are the labels of the stats of `Stats()` the search requires / does not
require, in priority order. Label of a stat: a pseudo total → its trade text with the
total filled in (`+83% total Elemental Resistance`, `+158 total maximum Mana`); one mod →
the mod's text; several mods summed → the trade stat text with the sum when it has exactly
one `#` (`27% increased Rarity of Items found`), else the first mod's text.

### 3. Running it (`price` package)

A result **prices** when its estimate uses ≥ 3 listings (`MediumConfidenceListings`; one
per seller, bait and incomparable listings excluded). Since round 12 the exact, near and short
searches also need the pool found so far to resemble the item before they end the climb (support
≥ 0.5, 9.11 A1); the core, the tightening and the loose search decide on the count alone (9.12,
I-1). Each search below asks for fractured
items only while it keeps a fractured stat (section 2, "Fractured items"; round 11), and
`check --dry-run` prints them in this order as they are sent (`price.PlannedLadder`: near,
near at 90 %, the searches one stat short, core, loose, the first tightening search; round 11).
Searches, in order (n = number of ladder stats; S = the accepted stats):

1. **Exact** (stat for stat, 90 %, base type). Prices → the near search (step 2) under the
   no-wait rule of 8.4, done.
2. **Near** (revision 4, 2026-12-16; replaces the totals search): `Ladder.Near()` — every
   stat of the totals selection, pseudo totals where they apply, each at **80 %** of the
   user's roll (`NearStatMinFactor = 0.8`; key mods stay at 90 %), **no base type**; defence
   totals at 80 % too, a weapon's DPS totals at 95 % (`WeaponDPSFactor`; 90 % in round 9,
   9.9; round 10). Prices → when it found more listings than were fetched, the
   same search at 90 % (`Subset(all)`) follows under the no-wait rule; done.
3. **One stat short** (revision 3, amended by 4 and round 10; a weapon's DPS totals at 95 %):
   like Near but **without every minor stat at once** (one search, `NearWithout(every minor
   stat)`, round 10), then also without the remaining stat with the **fewest value units**
   (`LadderStat.Units`: the units of 8.2 — role weight × tier factor — summed over the mods
   the stat totals; ties: the one later in priority order). An item without minor stats
   runs as before: without the stat with the fewest units, then without the two with the
   fewest. Each only while it keeps more stats than the core of step 4 would. The first one
   that prices sets S and **ends the ladder**. Its tried line names two or more dropped minor
   stats as "minor stats" (`without minor stats: 14 listings`, `without +30 total to
   Intelligence and minor stats`; round 11: "and", not a comma), and one dropped minor stat by
   its label (`without 17.9 Life Regeneration per second`).
4. **Core** (at 90 %): `Subset(top k)` with k = `min(2, non-minor stats)` (7.3; the empty
   subset when n = 0). Without a property total k is at least 1; with a defence or DPS
   total (`HasTotals`, round 10) k may be 0: the core is then the keys and the totals
   alone, for a weapon the DPS market at 95 %. If it does not price: `Loose()` (the
   `Subset(top 1)` search of earlier revisions is gone: `Loose()` finds everything it
   found; with a property total it keeps its first stat only if it is not minor). The
   first of these that prices sets S; if none does, see "nothing priced".
5. **Tighten**: for each remaining stat in priority order (the one a failed top-2 search
   rejected is not retried; a search that already ran is not sent again): search
   `Subset(S + that stat)`; if it prices, the stat joins S. Stops when the stats run out,
   when the budget is spent, or when the last accepted search found fewer than
   `MinTightenListings = 8` listings in total.

**Budget and the deep path.** `MaxFallbackSearches = 5` covers near, the two short
searches, the core and one more (Loose, or one tightening step); an item with four stats
has no second short search and gets two tightening steps. A search that cannot price is
never sent: when an earlier ladder search X found fewer than 3 listings in total, a later
search Y is skipped, and not counted, when every listing matching Y would also match X
(both without a base type, Y requires every stat X requires at the same or a higher
minimum, other filters equal). In tightening this skips the stat that emptied the short
searches and tries the next one.

**Why Near** (revision 4). Requiring 90 % of every roll at once is a narrow box: a ring
that is as good as the user's but has 72 % total resistance against 83 % falls outside it,
and the old ladder then went on to drop whole stats. Measured on the live site
(2026-12-16), all stats on any base, listings at 90 / 80 / 70 % of the rolls: the user's
ring 1 / 9 / 26, Agony Salvation 7 / 13 / 22, Bramble Collar 2 / 3 / 4, Dusk Circle
0 / 1 / 7, Agony Spiral 1 / 2 / 12, Brood Locket and Hate Locket 0 at every level. The nine
listings the ring gets at 80 % each have all four of its stats and ask 6, 6, 8, 11, 15, 20,
25, 30 and 45 divine: the comparables an appraiser would pick by hand. The strict totals
search of revision 2 found 3 or more listings on one of the eight hard recorded items, and
everything it finds is inside Near, so Near takes its place: the first three searches
(exact, near, one stat short) fit the trade site's "3 searches in 5 seconds" without a
wait. 80 % rather than 70 %: the tighter level first; one stat short at 80 % contains it
and is the next step.

**Why step 3** (revision 3). The first build went from "all stats" straight to the core
and tightened only when the search limiter had room, which it never had (below). Live, the
user's ring ran exact (0 listings), totals (1), then "rarity + lightning damage" (272, from
1 chaos) and stopped: 1.61 divine at low confidence, where the recorded pool with the
in-between searches gives 7.8. The 14 recorded ladders (`tune/calib`, each with its whole
priority chain) say where the closest listings are: of the 8 items whose exact and totals
searches found fewer than 3 listings, the top n−1 search had 3 or more in 6, the top n−2
search in 1 more, and one needed the core. Listings one stat short are the closest
comparables the estimator of section 8 can get (D is that one stat's units), and with the
limiter change below they arrive in the first three searches, without a wait. The amulet
of section 2 (a stat nobody has together with the rest) costs two empty searches before
the core; the core and tightening then run as before.

The answer is the last search that priced (the tightest). Budget:
`MaxFallbackSearches = 5` searches that actually go out after the exact one (a cached
result is free). Every step, the exact search included, may wait for the search limiter up to
`MaxLadderWait = 10 s` per search (ended at once when the check is cancelled, i.e. the overlay
closed). A wait is refused when it is longer than that, or longer than the time left before the
check's deadline minus `ladderRequestMargin = 2 s`: a refused wait stops the ladder with the note
`closer search skipped (rate limit)`; for the exact search it is the rate-limit error as before.
While waiting, the trade source's pending update reads `waiting {s} s for the trade rate limit…`.

- **Progress.** After every search that does not end the ladder the trade source emits an
  interim update `SourceResult{Source: trade, Pending: true, …}`: while the pool of 8.4 has
  no estimate, with the note `<tried lines joined by "; "> — searching…` (while sleeping for
  the limiter: `… — waiting <n> s for the trade rate limit…`); once it has one, with **the
  pool estimate so far** (the estimator of 8.5 over every listing found until then: value,
  range, listings, confidence and its reason, basis) and the note `refining…`, except while
  sleeping for the limiter: then the note is `waiting <n> s for the trade rate limit…` beside
  the estimate, so the overlay can say why nothing is happening. The interim
  number and the final one therefore come from one estimator and differ only by the
  listings added in between. The overlay shows an interim number only at medium or high
  confidence (overlay spec section 8). The final result replaces it.
- **Nothing priced**: the attempt (exact included) whose estimate uses the most listings
  is used (ties: the earliest); none with a listing → `no instant-buyout listings`.

**Call** — the tightest priced search wins, not the highest-priced. Reason: each accepted
search's listings are a subset of the previous one's. Cost: the answer is still a floor
for the stats left out; the warning names them.

**Call** — `MaxFallbackSearches = 5`. Cost: a hard item uses up to 6 of the 15 searches
the trade site allows per minute, so the third hard item inside a minute waits (up to
`MaxLadderWait`) or ends with `Closer searches were skipped (rate limit).`

**Limiter headroom** (revision 3). `trade.Limiter` kept one request of headroom in every
window. With the signed-in rule `Account 3:5:60` that is two searches per five seconds, so
the third search of every hard item waited five seconds and tightening, which never
waited, never ran. (Measured 2026-12-16: without the session cookie the rules are
`Ip 5:10:60,15:60:300,30:300:1800`; signed in, `Account 3:5:60` and
`Ip 8:10:60,15:60:120,60:300:1800`. The session stays: its five-minute allowance is twice
as large.) New rule, for every policy:

- A window is used to its **full count** when the newest observation of that rule is at
  most 60 s old and showed no hits that were not ours (`observation.Extra` is 0 for that
  window). Otherwise one request of headroom stays, as before (no observation yet, an old
  one, or somebody else — the browser — is using the same account or address).
- Every wait the limiter computes from a window is lengthened by `LimiterPad = 400 ms`:
  our clock stamps a request when it is sent, the server counts it when it arrives.

**Call** — full count. Cost if wrong: one 60 s lock-out of the trade search (the account
rule's penalty), which the limiter already honours through `Retry-After`.

### 4. What the user sees

- **Link** (`SourceResult.URL`): the search whose listings are used (the exact search
  when no search found a listing).
- **Source note**, by kind of the search used (labels: at most 3, then `+<n> more`):
  - `totals`: `matched on totals, not stat for stat`
  - `drop`: `closest listings lack <dropped labels joined by ", ">`
  - `base`: `same stats on other bases`
  - `loose`: `closest listings have weaker rolls`
  followed by the existing exact-match note (`exact match: 1 at ~…`) when the exact search
  had listings, then the existing notes.
- **Warning** (`Result.Warnings`):
  - `drop`: `no listing has all your stats: priced from ones without <labels> — treat it as a floor`
  - `loose`: `priced from similar items — treat it as a floor`
  - when trade supplies the headline and a clearly better listing bounds it (§9.11 A2), either
    warning ends before ` — treat it as a floor` (round 14, W4).
  - `totals`, `base`: none.
  - thin (the plan has a ladder, nothing priced, 1–2 listings used):
    `only <n> comparable listing(s) found`
- **Confidence**: from the listings as today; `totals` and `base` are not capped; `drop`
  is at most medium, and at most low when more than half of the ladder stats are dropped
  or a dropped stat is valuable; `loose` and thin results are at most low.
- **Tried lines** (`SourceResult.Tried`, printed by `--debug`; the overlay shows them in
  the interim note): one line per search that ran,
  `<what>: <n> listings[ (<k> excluded)][, ~<estimate>][ (used)]`, where `<what>` is
  `exact`, `near` (revision 4; `totals` before it), `any base`, `weaker rolls`, `without <dropped labels>` when the
  search drops no more stats than it keeps, else `only <kept labels>`; e.g.
  `exact: 0 listings`, `totals: 0 listings`,
  `without +158 total maximum Mana, +83% total Elemental Resistance: 256 listings, ~161 exalted`,
  `without +83% total Elemental Resistance: 11 listings, ~10.0 divine (used)` (the ring,
  live on 2026-12-16). **When the pool of section 8 prices the item** the per-search
  estimate and `(used)` are left out (`without +83% total Elemental Resistance: 11
  listings`): the number is the pool's, no single search is "used", and the old
  per-search price beside a different headline misleads (review M7). The source note and
  the thin warning then count the pool's listings, not one search's.

The constants `MaxRequired`, `StrongTier`, `RelaxedMaxRequired`, `RelaxedCountSlack`,
`relaxedNote`, `relaxedWarning` and `relaxedSkippedNote` go away with the count group and
the old retry.

### 5. Thin-market estimate window

Today the estimate is the median of the cheapest ≤ 10 listings kept after the bait rule.
With 20+ listings that is a low quantile of the market (what the item sells for); with 10
it is the median of *every* ask, fantasy prices included (the lightning family: 30 div from
12 … 200).

New window: the cheaper half, at least 3, at most 10:
`min(EstimateWindow, max(MinEstimateWindow, ⌈kept / 2⌉))`, never more than `kept`
(`MinEstimateWindow = 3`). 20+ kept → 10 as before; 10 kept → 5 (12, 13, 17, 23, 30 →
17 div); 3–6 kept → 3. Range, spread rule, `Used` and confidence follow the window as
today.

**Call** — applies to every estimate (item searches, bulk-exchange offers, rate fallback).
Cost: thin markets read lower than before (and one confidence level lower between 6 and
15 listings); thick markets are unchanged.

### 6. Comparison fixes that this ring exposes

- **Same stat on several lines.** The ring's rarity is two lines (explicit + desecrated); a
  listing shows one merged line. `Compare` pairs line by line, so it reported
  "14 → 31 (+17)" and "13% rarity not on theirs". Before pairing, each side's mods with the
  same pairing key (`modKey`) are merged into one: values summed; text with the numbers
  summed position by position when the lines differ only in their numbers (else the first
  line's text); role: key if any is key, else the highest weight; tier kept only when all
  agree. Slots are counted before merging (unchanged).
- **Score by how much, not just whether.** A paired line adds
  `weight × clamp((theirs − yours) / max(|theirs|, |yours|), −1, 1)` to `Score` instead of
  ± weight (missing and extra lines stay ∓ weight). `Better` / `Worse` still count lines.
  Without this, listings that lack one of your mods but roll 1 % higher on four others
  read as "▲ better", which contradicts "treat it as a floor".

### 7. Tuning from real gear (2026-12-16)

530 real listings were converted to clipboard text and run through the parser and the
search planner offline: 250 from 13 stat searches (cheapest 10 and ranks 45–54 of each,
1 chaos to 190 divine) and 280 from 14 categories at a price floor of 1–5 divine (wands,
foci, boots, gloves, helmets, belts, body armours, crossbows, quivers, sceptres, rings,
staves, spears, two-hand maces). All 530 parse, 0 unmatched mods. What they showed, and
what changes:

**7.1 Quality.** The trade site filters defences and physical DPS *at 20 % quality*
(listing JSON `extended`, flag `*_aug`):

| Quality | Item shows | Site value |
|---|---|---|
| 0 | Energy Shield 612 | `es` 735 |
| +17 % | Energy Shield 695 | `es` 712 |
| +5 % | Evasion 1090 | `ev` 1246 |
| +20 % | Energy Shield 714 | `es` 714 |
| 0 | physical DPS 365.8, chaos DPS 62.6 | `pdps` 439.28, `dps` 501.84 |
| +8 % | physical DPS 372.0 | `pdps` 413.44 |

pricerth sent the shown value, so a 0 %-quality item was compared with items 17 % weaker.
Rule: `QualityNorm(v, q) = v × 120 / (100 + q)` when `q < 20`, else `v`. It applies to
Armour, Evasion Rating, Energy Shield and physical damage / physical DPS — in the defence
and DPS filters and in `ItemSummary` props on both sides of `Compare` (same function for
both, so a listing's props equal its `extended` values within ±1). Elemental and chaos
damage, Block chance, Spirit and Runic Ward are not scaled. When either compared item is
below 20 % quality `Comparison.Note` is `defences and physical DPS compared at 20% quality`
and the tooltip shows it.

**7.2 Weapon DPS.** For an item with "Attacks per Second" and a damage property:

- `pdps = QualityNorm(Physical Damage × aps)`; `edps = (Elemental + Fire + Cold +
  Lightning Damage) × aps` (the game prints one element as "Fire Damage: …", several as
  "Elemental Damage: …"); `cdps = Chaos Damage × aps`; `dps = pdps + edps + cdps`
  (matches the site: 439.28 + 0 + 62.56 = 501.84).
- Searches of rare / magic weapons get equipment filters `dps ≥ bound(dps)`, plus
  `pdps ≥ bound(pdps)` when `pdps ≥ dps / 2` and `edps ≥ bound(edps)` when
  `edps ≥ dps / 2` (`bound` as for the defence totals). Factors (round 9, 9.9, and round 10; 0.9 and
  0.8, those of the defence totals, until round 9): `WeaponDPSFactor = 0.95` for every search but the
  loose one (exact, near, the searches one stat short, core, tightening, near's 90 % follow-up);
  `WeaponLooseDPSFactor = 0.90` (named `WeaponNearDPSFactor` in round 9, when near used it too) for
  loose. A ladder search always applies the DPS factor it is given, whatever its stat factor.
- The local mods that only feed those numbers are then left to the totals, like local
  defence mods (`Summary.Damage`, by text): on such a weapon `Adds # to # Physical / Fire /
  Cold / Lightning / Chaos Damage`, `#% increased Physical Damage` and
  `#% increased Attack Speed`. Critical hit, leech, skill levels and the rest stay stats.
- `ItemSummary`: `Physical DPS`, `Elemental DPS`, `Total DPS` by the same formulas
  (today a single-element weapon gets no elemental DPS).

**7.2b Attacks per second is matched too (2026-12-16, from the fate evaluation).** DPS does
not carry attack speed, and buyers of weapons filter on it. Evidence (live, sellers not
kept): a Dreaming Quarterstaff with 540 physical DPS at 1.74 attacks per second (24 %
attack speed, two open slots) sold at 8 chaos within two hours of being listed. The search
`dps ≥ 546.8, pdps ≥ 485.8` on that base found 413 listings from 1 chaos; the ten cheapest
were almost all at the base's 1.40 attacks per second, three of them unsold for 13–37 hours,
and the estimate was 1 chaos (0.03 divine, medium confidence). With `aps ≥ 1.65` added, 91
listings remain and the ten cheapest ask 2, 5, 6, 8, 8, 10, 10, 10, 10 and 10 chaos.

- Every search that sets a DPS filter (7.2) also sets the equipment filter
  `aps ≥ floor2(aps × apsFactor)`, where `aps` is the item's "Attacks per Second",
  `apsFactor = 1 − (1 − factor) / 2` for the search's stat factor, not its DPS factor (9.9):
  0.95 for the 90 % searches, 0.90 for near, the searches one stat short and loose. `floor2`
  rounds down to two decimals. No upper bound: a faster weapon is still a comparable.
- `aps` travels with the DPS filters through the whole ladder (exact, near, one stat short,
  core, tighten, loose); it is never dropped on its own and is not a ladder stat.
- The plan line prints it with the other totals: `dps ≥ 546.8, pdps ≥ 485.8, aps ≥ 1.65` (the
  exact search of the quarterstaff before round 9; since then `dps ≥ 577.2, pdps ≥ 512.8,
  aps ≥ 1.65`, 9.9).
- The value model gets no new key: the pool is already within 5–10 % of the item's attack
  speed, and the comparison rows show "Attacks per Second" for both sides as they do today.
- Not done here: reload time on crossbows, and damage per hit for slow weapons (a slower
  weapon with the same DPS hits harder, which some builds pay for).

**7.3 Priority.** Tier says how well a mod rolled, not whether anyone pays for it. With
"fractured first, then tier" the top of the order on real items was: `+128 to Evasion
Rating` (fractured, T4) before 27 % Rarity on a 13-divine ring; `58% reduced Duration of
Bleeding on You` (T1) before Spirit on an Energy Shield chest; `Grants 5 Life per Enemy
Hit` first on bows; `45% increased Evasion Rating` before Spirit on a caster amulet. In
1.0 the league reforge makes fractured mods common and random (8 of 10 listings in the
high-end ring set are fractured), so "fractured" is not a value signal.

- New role **minor** (`modvalue.Minor`, weight `MinorWeight = 0.5`, config
  `mods.minor`): a real stat with little demand. Precedence: a pattern from the user's
  config always beats a built-in one. Among the user's patterns: normal > key > trash >
  valuable > minor (so `mods.normal` can carve an exception out of the user's own wider
  pattern, as before); among the built-in ones: key > trash > valuable > minor. A pseudo
  total is minor when every one of its parts is.
- Class prefixes on patterns: `Boots: ` (that class), `Rings, Amulets: ` (several), and
  `!Life Flasks, Mana Flasks: ` (every other class). The built-in flask patterns below
  carry `!Life Flasks, Mana Flasks: ` and the charm ones `!Charms: `: on a flask or charm
  they are the item's own mods and stay normal.
- Built-in minor patterns: `# to Accuracy Rating`, `# Life Regeneration per second`,
  `Leeches #% of Physical Damage as *`, `Leech #% of Physical Attack Damage as *`,
  `Grants # * per Enemy Hit`, `Gain # * per Enemy Hit with Attacks`,
  `#% * Duration of Bleeding on You`, `#% * Poison Duration on you`,
  `#% * Ignite Duration on you`, `#% * Freeze Duration on you`,
  `#% * Chill Duration on you`, `#% * Shock duration on you`, `# to Strength`,
  `# to Dexterity`, `# to Intelligence`, `Companions have *`, `#% increased Flask *`,
  `Flasks gain # charges per Second`, `#% * Flask Charges used`, `#% increased Charm *`,
  `#% * Charm Charges used`, `#% of * taken Recouped as *`, `#% increased Mana Regeneration Rate`,
  `Recover #% of maximum * on Kill`, `Causes #% increased Stun Buildup`,
  `Rings: # to Evasion Rating`, `Amulets: # to Evasion Rating`, `Belts: # to Armour`,
  `Belts: # to Evasion Rating`.
- Built-in valuable patterns gain `Gain #% of Damage as Extra * Damage` and
  `#% increased Spirit` (seen on the 280 divine-priced items of the second set: wands,
  staves, sceptres).
- Order of the non-key stats: role (valuable, normal, minor) → tier (best first, unknown
  last) → item order. No fractured boost; `ValuableTierBonus` stays only for the weak
  rule. Weak = effective tier ≥ 6 unless key (fractured mods are no longer exempt).
- `LadderStat.Minor`. The core uses the first `min(2, number of non-minor stats)` stats,
  at least one unless the searches carry a defence or DPS total (then none is possible:
  round 10, section 3 step 4); tightening goes on in the same order, minors last. The
  searches one stat short drop every minor stat at once first (section 3, step 3).
- Exact and totals searches still require every searched stat, minor ones included.

**7.4 Placeholders.** A pending league mark (`Forgemark`, `Greater Forgemark`,
`Perfect Forgemark`, `Upgrading Forgemark` as a mod line of its own) is not a stat: never
searched, listed in `Summary.Skipped`.

**Call** — the minor list is hand-made from the 73 stat families seen on those 250 items
and general game knowledge. Cost if wrong: a wanted stat is tested late (the tightening
still tests it) or a junk stat early (one wasted search); the user can move any stat with
`mods.valuable` / `mods.minor` / `mods.normal`.

**7.5 Smaller rules from the first live run.**

- `Subset` and `Loose` searches carry no item-level filter (the exact and totals searches
  keep the band): a finished rare is worth the same at item level 80 and 82, and the band
  threw such listings away.
- A pending trade row without an estimate shows price `…` and its note on the wrapped
  note line, not in the 24-character detail column.
- `Options.Timeout` defaults to 25 s (was 15 s): one 5–10 s rate-limit wait plus a few
  searches no longer ends the check early.

**Call** — `fractured_item` stays on every search of a fractured item for now. Cost: a
cheap fractured item is compared only with other fractured items; revisit with data.
*Revisited in round 11 (section 2, "Fractured items"): only while a search keeps a fractured stat.*

## Left to the builder

File layout inside the three packages, helper names, test table shapes.

## 8. The estimate: priced from compared listings (2026-12-16)

### 8.1 Why

Sections 1–7 fixed *which* listings are found. The price was still the median of the cheapest ones, whatever
they were. Measured on real listings (leave-one-out, the listing's own ask as the target):

- 13 cheapest-of-their-kind rares: the estimate was a median **5.1×** the ask (range 0.01×–392×), 8 % within ×2.
- In the game, a ring showed **3.00 divine, medium confidence** directly above the tool's own line
  "most listings beat yours — likely under 1.00 divine": three comps, all far better, had set the price.

Two facts about the market, measured on 1,230 listings re-fetched 30–90 minutes after they were collected
(the fetch endpoint marks a sold or removed listing with `"gone": true`):

| Listing's age when collected | Gone 80 minutes later (cheapest-per-search set, n = 250) |
|---|---|
| under 1 h | 42 % |
| 1–6 h | 21 % |
| 6–24 h | 5 % |
| over 24 h | 0 % |

- Listings that survive six hours are, with few exceptions, priced above what anyone pays. The asks on
  screen at any moment are mostly these leftovers, so a median of asks is too high.
- Across a pool of listings found for one item, log price follows a value score of the mods closely
  (correlation 0.85–0.88 in four ring pools, about ×10 per tier-1 mod). So a listing that differs from the
  user's item can be *adjusted* instead of ignored or taken at face value.

Hence: compare every listing with the user's item in value units, adjust each ask for what the listing has
more or less, weight by similarity, and take a low quantile. Calibrated on 779 pool members with a known
fate (41 sold, 305 unsold after 6 h or more): the estimate is at or above the price in 73 % of the sold
cases and at or below the ask in 70 % of the unsold ones, and is wrong by more than ×2 in 6 % of cases with
close comparables (support ≥ 1.5, below) and 16 % without. The previous estimator's typical miss was ×10.

### 8.2 Value units

`internal/price/value.go` (new). An item's **profile** maps a *stat key* to an amount and a number of
*units* (1 unit = one tier-1 normal mod).

**Keys.** A mod contributes to keys by the same table the search uses for pseudo totals
(`stats` package, section 1b); all other mods use their stat id without the domain prefix, so explicit,
fractured, desecrated, crafted, implicit, rune and enchant lines of one stat share a key.

| Mod | Key(s): amount | Units go to |
|---|---|---|
| `+N% to Fire|Cold|Lightning Resistance` | eleres: N | eleres |
| `+N% to all Elemental Resistances` | eleres: 3N | eleres |
| `+N% to X and Chaos Resistances` | eleres: N, chaosres: N | half to each |
| `+N% to Chaos Resistance` | chaosres: N | chaosres |
| `+N to maximum Life` / `Mana` | life / mana: N | life / mana |
| `+N to Strength` | str: N, life: 2N | str |
| `+N to Intelligence` | int: N, mana: 2N | int |
| `+N to Dexterity` | dex: N | dex |
| `+N to all Attributes` | str, dex, int: N; life, mana: 2N | one third each to str, dex and int |
| anything else | its stat id: its value | that key |

Split a hybrid modifier’s units equally across its direct totals. Derived totals such as mana from intelligence receive the amount only. The search’s pseudo table (section 1b) determines which totals are direct.

**Units of a mod** = `Role.Weight()` × tier factor. Trash, pending Forgemark placeholders (7.4) and mods
with no stat id contribute nothing. A key's units are the sum over its mods; its role is the strongest
role among them (key > valuable > normal > minor).

**Socketed rune effects count nothing** (round 10, 9.10). A rune-domain line (`(rune)`, "Bonded:" lines
included) whose effect is neither in a compared property (`InProps`, 9.7) nor part of a pseudo total the
model compares (section 1b) gets the **trash** role in the item summary (`markLines`), on the user's item
and on every listing: 0 units in the profile, in comparisons and in `Revaluer.Value`, never a key, not
searched, not counted in Better/Worse/Missing/Extra, and shown as ignored. Runes are what is in the
sockets today and a buyer can overwrite them; on the calibration sets and five weapon pools, counting
them changed no result for the better (the table below; round 11, review m5 of round 10). Whether
sellers price them in is not measured. Rune lines that feed a
property (a weapon's added damage, a defence) or a pseudo total (resistances, attributes) are unchanged.
Decided by the leave-one-out of 8.5 on both calibration sets (`TestCalibration`), rune effects at 0.4
units (the unknown-tier factor, until round 10), 0.1 and 0:

| Rune effects | set 1: gross misses | set 1: sold within 2× | set 2: gross misses | set 2: sold within 2× |
|---|---|---|---|---|
| 0.4 | 15 (4.3 %) | 33 of 41 (80.5 %) | 29 (6.6 %) | 146 of 185 (78.9 %) |
| 0.1 | 14 (4.1 %) | 33 of 41 (80.5 %) | 28 (6.3 %) | 146 of 185 (78.9 %) |
| **0** | **14 (4.1 %)** | **33 of 41 (80.5 %)** | **28 (6.3 %)** | **147 of 185 (79.5 %)** |

A "Bonded:" line never joins a pseudo total (its prefix keeps it out of the table of 1b), so a bonded
life or resistance effect ("Bonded: +40 to maximum Life") counts nothing either, as does a rune effect a
buyer may want ("Bow Attacks fire an additional Arrow"): the rule reads every socketed effect as gone.

| Tier | 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8+ | unknown (implicit, rune, enchant, no tier) |
|---|---|---|---|---|---|---|---|---|---|
| Factor | 1.0 | 0.85 | 0.7 | 0.55 | 0.45 | 0.35 | 0.25 | 0.15 | 0.4 |

**Properties.**
- Armour pieces: each of Armour, Evasion Rating and Energy Shield the item has is a key (`def:<name>`),
  amount = the value at 20 % quality (7.1). They share `DefenceUnits = 2.0` equally
  except for the rare chest pairing below. Their local mods
  (flat and increased Armour/Evasion/Energy Shield, explicit and the like) are left out of the profile.
- Rare body armour with evasion and energy shield and no armour rating uses
  `2 + 12 × clamp(2 × min(evasion / 1000, shield / 300) − 1, 0, 1)` units
  shared equally. Keep full sensitivity in the listing comparison. For a hypothetical
  craft, clamp the net change contributed by these two properties to ±2 units before
  applying the model slope. [Sample and limits](../../pricing.md#how-accurate-it-is).
- Weapons: `dps` (total DPS, physical part at 20 % quality) is a key with `DPSUnits = 16.0` (3.0 until
  round 9; 9.9), compared by log ratio (8.3) and priced at the fixed `DPSSlope` (8.5, round 10). A
  unique weapon's key keeps `UniqueDPSUnits = 3.0`, by the same log ratio, priced at the fitted slope
  like any other key (9.9, round 10). Mods that add
  local damage, local physical damage % and local attack speed are left out of the profile.
- Open slots (when `SlotsKnown`): not a key; see below.

### 8.3 Comparing a listing with the user's item

`Compare` (section 6) keeps producing the per-mod rows for the tooltip. It gains the value comparison:

For every key *k* of the **user's** item with units *u* > 0 and amount *x* > 0, and the listing's amount *l*
(0 when absent): `c = u × clamp(l / x − 1, −1, +1)`. The DPS key compares by log ratio instead
(round 9, 9.9): `c = u × ln(l / x)`, and `c = −u` when the listing has no DPS. On a non-unique weapon
that *c* is also kept apart as `Comparison.DPSTerm` (`FixedDPS`; `NoDPS` when the listing has no DPS),
so that 8.5 and 9.6 price it at `DPSSlope` (round 10). A user's weapon without any DPS (no damage
property) has no DPS key: every listing with a DPS has it as a key only the listing has (`+u′`, 16
units), so no listing is close and the pool gives no estimate (round 10, review m3).
For every key only the **listing** has (the key is not in the user's profile at all), with units *u′*:
`c = +u′`.
A key the user's item has with an amount *x* > 0 but **no units** (it is only derived there: life or mana
from Strength or Intelligence, an attribute from "+# to all Attributes", chaos resistance from an "X and
Chaos" line) while the listing has units *u′* on it and the amount *l*: `c = +u′ × max(0, 1 − x / l)` —
the listing's own mod counts by how far it exceeds what the user's item already has (review I3,
2026-12-16: without this a listing with an extra tier-1 mana mod read "same stats" against a ring that
only has Intelligence).
**Amounts of lines without a number** (review C1, 2026-12-16). A stat line with no number, or whose only
number is fixed in the stat's text (`Grants 1 additional Skill Slot`, `Loads an additional bolt`,
`Cannot be Blinded`, a charm's `Used when you become Frozen`), has the amount **1** on both sides: it is
there or it is not. A key of the user's item is never treated as "only the listing has it".
Open slots, when both are known: `c = slot × (theirs − mine)` with `slot` = the user's `OpenSlotValue`
(default 0.3: the calibration of 8.5 has the fewest gross misses there, against 0.4 and 0.5).

- **Deficit** `D` = −Σ of the negative *c*. **Surplus** `P` = Σ of the positive *c*.
- `Comparison.Deficit`, `Comparison.Surplus` (new fields), `Comparison.Score = P − D`,
  `Comparison.Match = Σ u × min(1, l / x) / Σ u` over the user's keys (1 when the user's item has no units).
  On a weapon the DPS key's 16 units are most of Σ u, so Match there says mostly how much of the DPS
  a listing has (round 10, review m2; the rule is unchanged).
- **"Reduced" lines.** A mod whose text says "reduced" or "less" is compared by magnitude: on a rare or
  magic item the larger reduction is the stronger roll and counts as better; on a unique the sign is kept
  as today. Two lines of one stat with opposite words ("increased" and "reduced") merge to their net
  value and the text of the larger.
- A pending Forgemark placeholder is not a mod: it is in neither profile and in no row.

**Standing** of a listing:

| Standing | Rule |
|---|---|
| `better` | D ≤ 0.5 and P − D ≥ 0.5 |
| `same` | D ≤ 0.5 otherwise |
| `close` | 0.5 < D ≤ 1.25 |
| `worse` | D > 1.25 |

Constants: `SameDeficit = 0.5`, `CloseDeficit = 1.25`, `BetterSurplus = 0.5`.

**Gap** (`Listing.Gap`, at most 28 characters): the key with the largest |c|, as
- absent on the listing: `no {name}` · lower: `−{delta} {name}` · higher: `+{delta} {name}` ·
  only on the listing: `+{amount} {name}` (a line without a number: `has {name}`; absent on the listing:
  `no {name}` as above) · open slots: `{n} more open slot(s)` / `{n} fewer open slot(s)` · a tablet
  with other uses than the user's, before any stat: `{n} more use(s)` / `{n} fewer use(s)` (its ask is
  compared at the user's uses, outside the units; round 14, W3)
- |c| < 0.1 everywhere: `same stats`.
- `{name}`: eleres `resistances`, chaosres `chaos res`, life `life`, mana `mana`, str/dex/int
  `strength`/`dexterity`/`intelligence`, `def:*` the lower-cased property, dps `DPS`; any other key: the
  mod's text with its numbers and a leading `to ` removed, lower-cased, cut to fit.
- Percent amounts keep their `%` (`−11% resistances`, `+15% rarity of items found`).

### 8.4 The pool

All listings of all searches of one check (exact, near, every ladder search), once each by id, in the
order found. Left out of the estimate, kept for the Listings panel with their status: listings in a
currency with no rate (`unpriced`), listings that lack a key mod (`incomparable`). No bait rule and no
seller de-duplication here: an instant-buyout listing can be bought at its price, and rares are single
items. Listings the fetch marks `gone` never reach the pool.

When the exact search prices (≥ 3 listings, and since round 12 a pool support of at least 0.5:
9.11 A1), one more search runs if the limiter needs no wait and the
budget allows: the near search of section 3 (every stat at 80 %, no base type; before revision 4 the
all-stats search at 90 %, `Subset(all)`), so cheaper equivalents on other bases are in the pool. It is
never waited for.

### 8.5 The number

For the pooled listings *i* with price *pᵢ* (divine), deficit *Dᵢ*, surplus *Pᵢ*:

- **Surplus** `Pᵢ` here is 8.3's surplus with the part from keys only the listing has (`Comparison.ListingOnly`,
  the `+u′` terms) multiplied by `SurplusWeight` (1.0: the table at 0.7 and 0.5 makes unsold items look
  too valuable and gives gross misses at high confidence).
- **Slope** `b`: least-squares slope of log₁₀ *pᵢ* on the listing's own total units, over the pool; clamped
  to [0, 1.5]; `SlopeThin = 0.25` when the pool has fewer than 8 listings or no spread in units (1.0
  until revision 5; section 9.5). (A floor of 0 lets a
  market that does not pay for the units say so; the floor 0.5 of the first calibration forced a price
  per unit on such pools.)
- **Adjusted ask** `aᵢ = log₁₀ pᵢ − clamp(b × (Pᵢ − Dᵢ), −0.3, +0.3)`: what the listing asks, in terms of
  the user's item. The correction is bounded at a factor of two either way (`MaxCorrection = 0.3`): a
  listing far from the user's item has little weight, but unbounded its ask was moved by 10^(b × units) —
  a listing lacking 1.4 units read as 25 times its price.
- **Two slopes on a non-unique weapon's pool** (round 10, review I2 of round 9; 9.10). The DPS key's
  term `tᵢ = DPSUnits × ln(dpsᵢ / dps_mine)` (8.3, `Comparison.DPSTerm`) is priced at the fixed
  **`DPSSlope = 0.25`** per unit (16 × 0.25 × ln 10 = 9.2, the measured power of 9.9): not fitted, not
  shrunk, not clamped. The fitted slope `b` prices the other units: it is fitted on the asks net of the
  DPS term, `log₁₀ pᵢ − DPSSlope × tᵢ`, against the listing's units (the DPS key's constant 16 does not
  matter); a listing without DPS is left out of that fit. The correction is
  `DPSSlope × tᵢ + clamp(b × (Pᵢ − Dᵢ − tᵢ), −0.3, +0.3)`: the bound applies to the non-DPS part only.
  Weights are unchanged. Every other pool (no DPS term) is priced exactly as before: both calibration
  sets are byte-identical.
- **Weight** `wᵢ = exp(−(Dᵢ + Pᵢ)²)`. **Support** `S = Σ wᵢ`.
- **Fresh outlier**: the cheapest *cap candidate* (a listing with `Dᵢ ≤ 0.25`) is left out — weight 0,
  and it caps nothing — while it was listed less than `FreshAge` (1 h) ago, another cap candidate exists,
  and its price is below `FreshFactor` (0.5) × the next cap candidate's price; then the next one is
  checked the same way. Such a listing is likely to sell within minutes (the live case: 0.026 divine
  6 minutes old against 0.091–0.152 for hours; the estimate was 0.026 at high confidence). A listing with
  no index time is never left out. The result's diagnostics say so:
  `1 cheaper listing was listed {n} min ago and is likely to sell at once; it is not in the price.`
  (several: `{n} cheaper listings were listed in the last hour and are likely to sell at once; they are
  not in the price.`).
- **Estimate** = the weighted `q`-quantile of the `aᵢ`, with `q = 0.20` for S < 3, `0.30` for
  3 ≤ S < 6 and `0.40` for S ≥ 6; then capped at the cheapest cap candidate that is not left out (an
  equal listing that is cheaper will sell first).
- **Low** = the weighted 0.10-quantile, **High** = the weighted 0.60-quantile (both of the `aᵢ`).
- A weighted quantile: sort by `aᵢ`, take the first value at which the running weight reaches `q × S`.

Constants: `QuantileThin = 0.20`, `QuantileMid = 0.30`, `QuantileDense = 0.40`,
`QuantileSupportMid = 3.0`, `QuantileSupportDense = 6.0` (the quantile schedule); `SupportMid = 1.5`,
`SupportDense = 6.0` (the confidence levels of 8.6); `EqualDeficit = 0.25`, `SlopeMin = 0`,
`SlopeMax = 1.5`, `SlopeMinListings = 8`, `SlopeThin = 0.25`, `MaxCorrection = 0.3`, `FreshAge = 1 h`, `FreshFactor = 0.5`,
`SurplusWeight = 1.0`. They live in one parameter value (`estParams`), so a calibration run can score
variants without touching the arithmetic; `pricerth check --json` prints the tuned ones (`params`), the
pool's slope (`slope`) and per compared listing its listing-only surplus before the weight (`extra`) and
its units (`units`).

**Calibration** (2026-12-16, `TestCalibration`, run only when `PRICERTH_CALIB_DIR` is set): 14 recorded
pools, 345 members with a known fate (41 sold within 30–90 minutes, 304 unsold after at least 6 hours);
each member is priced from the other members of its pool, through the real code. Sold counts as right
when the estimate is at least the price it sold at; unsold when the estimate is at most its ask; a gross
miss is off by more than a factor of two on the wrong side. Result for these constants: sold right 66 %,
unsold right 70 %, gross misses about 10 % overall — 15 % at support below 1.5, 7 % at 1.5–3, 3 % at 3–6,
none at 6 and above. Most gross misses are listings at the one-exalted floor that have not sold: nothing
in a pool says that an item will not sell at any price, except a similar unsold listing, which is what
the stuck rule reports.

**Calibration 4** (2026-12-16, same 345 members, after the value-unit fixes of the second review; tables
in the round-2 report): the first constants (correction unbounded, slope floor 0.5, no fresh rule) gave
sold right 65.9 %, unsold right 72.4 %, 38 gross misses (11.0 %), none at medium or high confidence.

| Variant | Sold right | Unsold right | Gross |
|---|---|---|---|
| first constants | 65.9 % | 72.4 % | 38 |
| fresh rule alone | 65.9 % | 72.0 % | 38 |
| correction bounded at 0.2 / 0.3 / 0.5 / 0.7 | 68.3 / 68.3 / 65.9 / 68.3 % | 76.6 / 79.3 / 74.3 / 73.0 % | 16 / 17 / 30 / 35 |
| slope floor 0 alone | 73.2 % | 72.7 % | 32 |
| bound 0.3 + floor 0 | 75.6 % | 78.3 % | 15 |
| **bound 0.3 + floor 0 + fresh rule (the constants above)** | **75.6 %** | **78.0 %** | **15 (4.3 %)** |
| the same with SurplusWeight 0.7 / 0.5 | 85.4 / 87.8 % | 69.7 / 63.2 % | 15 / 17, of them 1 / 4 at medium or high |

None of the adopted constants gives a gross miss at medium or high confidence **in these 345 members**;
on the larger set of section 9.4 that no longer holds (10 of 157). The fresh rule adds no gross
miss in this data and changes one verdict (one unsold member is now above its ask); it is kept because
the live case it fixes is not in these pools. A bound of 0.2 has one gross miss less than 0.3 but 8
unsold members fewer right. A replay of the 38 live pools of the evaluation run agrees: gross misses 9 → 6 with
the bound at 0.3, no gain below it, and fewer unsold items right below 0.3.

This estimator is used whenever the trade source has a pool with at least one comparable listing and the
user's item is one that is searched by its stats and has a profile with units (rares, magic items,
uniques with rolls). Otherwise the previous estimator stays (section 5): items that are not searched by
their stats (section 9.1), items with no comparable details, and everything that is not a trade item
search (bulk exchange, aggregators).

### 8.6 What the result says

| Field | Value |
|---|---|
| `Basis` | `similar` when at least one listing has `D + P ≤ 1.0` ("like yours"); otherwise, over the five listings with the largest weight: `below` when all have `P > D`, `above` when all have `D > P`, else `similar`. Previous estimator: `asks`. Aggregators and the bulk exchange: `market`. |
| `Like` (new `Result.Like int`) | the number of listings with `D + P ≤ 1.0` |
| `Listings` | `Like` when above 0, else the number of listings with weight ≥ 0.05 (at least 1) |
| `Confidence` | `high` S ≥ 6 · `medium` 1.5 ≤ S < 6 · `low` S < 1.5; a stuck listing (below) lowers medium to low and leaves high as it is |
| `ConfidenceReason` | high/medium with Like > 0: `{Like} listings like yours` (`1 listing like yours`) · high/medium with Like = 0: `{Listings} similar listings` (`1 similar listing`) · lowered by the stuck rule: `a similar item is not selling` · low with Like > 0: `few listings like yours` · low with Like = 0: `no listing close to yours` |
| `Drivers` (new `Result.Drivers []Driver{Label, Amount string; Units float64; Role string}`) | what the price rests on: one line per key of the user's value profile, heaviest first, then the open slots when the item has any |
| `Compared` | the pool, cheapest first, each with `Standing`, `Gap`, `Cmp`, and `Sets` on the one listing with `D ≤ 0.25` that capped the estimate, the clearly better listing that bounds it (9.11 A2) or, when neither applies, the listing whose `aᵢ` is the quantile |
| `Stuck` | on every listing with `D ≤ 1.25`, age ≥ 12 h and price ≤ half the headline |
| `Low`, `High`, `Headline` | from 8.5, in the unit the pricing picks today |
| `BoundKind`, `BoundReason` | Optional reason for an upper or lower limit, with its display sentence. Both are also on `Update`. See §9.14 B1. |
| `OwnListing` | One identified listing for the copied item, kept separately from `Compared` and all source entries. See §9.15. |

**Cautions** (`Result.Cautions`, full sentences, in this order). A price inside a caution or a
confidence reason has two significant digits, trailing zeros dropped, and the unit's word
(`numfmt.Num(v, 2)`: `3 divine`, `64 exalted`, `0.32 divine`; round 14, W2):
1. A cached quote supplies the headline after that source failed. For example,
   `poe.ninja could not be reached: this price is 5 h old.` An unknown age uses the cache's
   maximum age with “up to”.
2. When both a search limit and a stronger listing limit the trade headline, the search explains
   the headline and the stronger listing gets a separate caution.
3. A stuck listing exists: `A similar item has sat unsold for {age} at {price}.` (the cheapest stuck one;
   age as `26 h` / `3 d`; price in the headline's unit). A medium confidence becomes low (calibration:
   17.6 % gross misses at medium when the rule fired, 1.6 % when it did not; at high none either way).
4. Mods without a stat: `{n} mods are not in the price: {texts}.` (`1 mod is not in the price: {text}.`;
   texts quoted, at most three named, then `and {k} more`).
   When the stat data itself could not be loaded, this caution reads
   `Mod data could not be loaded: no mod is in the price.` and replaces the list of mods.
5. A closer search was skipped: `Closer searches were skipped (rate limit). Try again in a minute.`
6. The check timed out before the trade search finished: `The trade search did not finish in time.`
7. The user's config or mod lists have a mistake: `config.json has a mistake; see Details.` (once, whatever
   the number of mistakes; the messages themselves are diagnostics).

**Diagnostics** (`Result.Diagnostics`): everything else that is in `Warnings` today (config and mod-list
messages, league detection,
`corrupted: compared with corrupted listings only`, the thin and "priced from … treat it as a floor"
warnings of section 4, which the basis now expresses). `Result.Warnings` keeps being filled with
cautions followed by diagnostics, for the command line.

`Result.League` is the league id the check used.

The old confidence rules (listing counts, the spread rule) and the section 4 confidence caps apply only to
the previous estimator.

### 8.7 Checked against real pools

`internal/price/testdata/pools/*.json`: six pools recorded from the live trade site (the user's item and
every listing found for it, with price, age and item details; no seller data). The estimator must give:

| Pool | Bounds (divine) | What is known about the item |
|---|---|---|
| `skull_whorl` (the user's ring, section "Why") | 3–15 | low confidence; the owner expects several divine |
| `ring_phoenix_eye` | 0.02–0.2 | its ask was 0.032 and it had not sold after 90 minutes |
| `ring_dusk_circle` | 0.2–3 | its ask was 0.26 |
| `belt_ghoul_harness` | 0.09–0.45 | high confidence; it sold at 0.097 |
| `amulet_oblivion_collar` | 9–45 | it sold at 14 |
| `chest_pandemonium_carapace` | 1.5–12 | high confidence; asked 12 and did not sell |

The bounds are sanity limits from what happened to the items; they are not tuning targets. (The first
version of this table held narrow ranges taken from a prototype that used other constants than 8.5 —
the implementation stopped on the mismatch, and the constants were then settled by the calibration above.)

The exact values the implementation produces are frozen in a golden file next to the pools, so later
changes to weights show up as diffs.

### 8.8 What is not done

- Listing age is used for the stuck caution and in the calibration, not as a weight: age-weighted variants
  did not separate sold from unsold better on this data.
- No history of sold listings is kept. (The fetch endpoint would allow re-checking earlier results.)
- Weights per stat beyond role and tier (for example, that movement speed matters more on boots) are the
  roles of section 7.3; the amulet pools show the weakest fit and are the first place to add roles.
- Neither change of review M10 is made: on the calibration members (leave-one-out, 351 members)
  counting a better tier than the user's at the listing's units made the estimate worse (sold right
  76 % → 66 %), and bounding the extrapolation over D at 1.5 or 2.0 units changed nothing.

## 9. Revision 5 (2026-12-16): found by using it in the game, and the larger accuracy check

### 9.1 Items that are not searched by their stats are not compared stat by stat

A magic Waystone (Tier 15) read "over 9.5 exalted" at low confidence, "no listing close to yours", with
its two modifiers as the price's drivers. Its search has no stat filter (type and tier only), so every
listing differed from it in every modifier: the comparison measured noise. Rule: when the item is not
searched by its stats (`needsStats(item)` is false: waystones, gems, currency and other stackables
through the trade source), the trade source does not compare (`Result.Compared` stays empty, listings
carry no standing or match), and the price is the estimator of section 5 over the listings found (cheapest
kept listings, bait rule; every listing of a seller counts, see below). `Basis` is `asks`. Live: 3.00 exalted from the cheapest of
10,000 listings.

**Call** — a waystone with a valuable modifier is priced as a plain one of its tier and rarity. Cost: such
a waystone is under-priced; the Listings panel still shows what similar ones ask.

**A seller's further listings count** for these items (not for uniques): each is an instant-buyout listing
that can be bought at its price (the reasoning of 8.4), and they are stackable goods of which one seller
holds many, so section 5 does not keep only a seller's cheapest listing for them (no `duplicate` status).
The rest of section 5 is unchanged: bait rule, window, confidence by the listings used. Rares and uniques
priced by section 5, the bulk exchange and the aggregators keep one listing per seller. Live: the T15
waystone read "3 listings", medium, from 19 fetched at 3 exalted of 10,000 found (12 dropped as the same
sellers' duplicates); with the rule it reads 10 listings, high.

### 9.2 Quest items

An item whose rarity line is `Quest` (or whose class is `Quest Items`) cannot be traded. No search is
sent, no league is detected and no stat data is loaded for it: `Result.Untradeable = true`, no headline,
and the one line `Quest items cannot be traded.` The overlay shows that sentence and offers no Trade site
action.

### 9.3 One comparison row per stat

The user's item had rarity on two lines (a prefix and a desecrated suffix); the comparison showed two
rows for it. `Comparison.Lines` now has one row per stat whatever its source (explicit, fractured,
desecrated, crafted, implicit, rune): amounts summed on each side, the row's role is the strongest of its
parts. The value model was already keyed by stat, so match,
deficit and surplus (the estimator's inputs) do not change; only rows merge. Whether a listing lacks a key
(`Incomparable`, `Reason`) is still judged on the lines the search filters (the explicit group and enchant,
each summed per side), not on the merged row: a key that is partly an implicit or rune line on the user's
item does not make a listing with the searched roll incomparable, and a key the listing has only as an
implicit or rune line is missing.

### 9.4 Checked on more outcomes

A second pass over the recorded listings (2026-12-16 04:25) gave 441 members with a known fate in the 14
pools: 185 gone, 256 still listed unchanged after six hours or more. Each is priced from the other members
of its pool with the constants of 8.5 (`TestCalibration`, tables in the round-3 report):

| | Sold (185) | Unsold (256) | Gross misses |
|---|---|---|---|
| all | estimate ≥ sale price 65 %; median estimate 1.0× the sale price | estimate ≤ ask 80 % | 29 (6.6 %) |
| high confidence | 59 % | 89 % | 3 of 58 |
| medium | 59 % | 94 % | 7 of 99 |
| low | 69 % | 74 % | 19 of 284 |

- The sale price is within 1.5× of the estimate for 54 % of the sold members and within 2× for 79 %; that
  share is about four in five at every confidence level. Confidence says how likely the estimate is to be
  *above an ask that does not sell* (only at low confidence in this data: 9 of 172), not how close it is.
- Gross under-estimates grow with the time a listing sat before it vanished: 2.5 % of those gone within
  an hour, 22 % of those listed 8–24 h. A listing that vanishes after a day is as likely withdrawn or
  re-priced elsewhere as sold, so part of that share is not error; it cannot be told apart.
- Scored by what the result claims (a result that says "over X" or "under X" is right when the price is
  on that side), gross misses are 25 (5.7 %).
- Variants tried on this set and rejected (each removes some gross under-estimates and adds more gross
  over-estimates): an upward correction bound of 0.5, 0.7 or 1.0 with the downward one at 0.3; quantiles of
  0.30–0.50 for thin support; slope floors of 0.3 and 0.5; a floor at a share of the cheapest listing that
  is as good. The constants of 8.5 stay.
- The width of the shown range predicts the error better than the confidence label does (range within
  1.5×: 92 % of estimates within 2× of the price; wider than 5×: 71 %). Not used yet: too few cases per
  cell to set a rule.

**Live evaluation.** 39 recorded listings with a known fate (21 sold, 18 unsold), each priced by the real
binary against the live site, one check every 40 s: gross misses 6 of 38 before the near search and the
bounded correction, **3 of 39** after (estimate at or above the sale price for 14 of 21 sold; at or below
the ask for 9 of 18 unsold). The three: boots sold at 0.49 divine, estimated 0.24 at high confidence (a
cheaper, better listing had appeared since); a bow sold at 8, estimated 4.0 from three comparables; a
quarterstaff unsold at 0.26, estimated 4.0 from six comparables asking 0.15–2 divine, none like it. Eight
sold items were estimated at more than three times their sale price: bargains, which nothing in a pool
of asks can tell from the rest.

Run again on the build with the fitted slope's shrinkage, the widened ladder and the recomputed
properties (2026-12-16 07:04–07:30, same 39 targets, same pacing): **3 of 39** again (sold: at or above the
sale price 15 of 21; unsold: at or below the ask 9 of 18). The three: the same boots (sold at 0.49,
estimated 0.23, high confidence) and two quarterstaves unsold at 0.26 and 0.28 divine, estimated 1.2 and
0.84 at low confidence from pools with nothing like them. By confidence: high 1 of 11, medium 0 of 7, low
2 of 21. The targets' listings are a day old by now, so the two runs differ in the market as well as in
the build; the count says the later changes did not make pricing worse, not more.

**Acceptance on listed items** (15 real listings across classes, priced for the craft advisor's check,
2026-12-16 07:31–07:40). Five estimates were far below the seller's ask (a belt at 7 exalted against
2 divine, a helmet, a focus, a 183-DPS spear at 0.94 exalted against 2 divine, a quiver). Reading the
compared listings of three of them: instant-buyout listings with the same stats, or better, at 1–20
exalted in every case. Those asks are hopes; an ask is not a price until it sells, which is why the
fate of a listing, not its ask, is what the checks above score against.

### 9.5 Thin pools: the typical slope instead of 1

With fewer than `SlopeMinListings = 8` compared listings (or no spread in their units) no slope can be
fitted. Until revision 5 the slope was then 1.0: four times what thicker pools fit (31 live pools: median
0.25, quartiles 0.12 and 0.44, weapon pools 0.12 and 0.34), so every correction in a thin pool reached
its bound (× 2 or ÷ 2). Eight of the 39 live checks were priced from such pools, among them two of the
three gross misses.

**Rule:** a pool too thin to fit a slope uses `SlopeThin = 0.25`, the median fitted slope.

Evidence. (1) The 441 members of 9.4, each priced from only 3, 5 or 7 other members of its pool, chosen
three ways (the nearest in value distance; at random; the nearest among those not like it): nine cells,
3,951 estimates (`TestCalibration`, section "thin pools"). Gross misses, plain and scored by what the
result claims (9.4):

| Thin slope | Under | Over | Together | By claim |
|---|---|---|---|---|
| 1.0 (until revision 5) | 235 | 235 | 470 (11.9 %) | 360 (9.1 %) |
| 0.5 | 206 | 239 | 445 | 328 |
| **0.25** | **199** | **241** | **440 (11.1 %)** | **315 (8.0 %)** |
| 0.1 | 228 | 234 | 462 | 312 |

The gain is in under-estimates; over-estimates stay. A scratch run of the same experiment with another
random draw and the by-claim score gave 377 → 342 (and 0.2: 328, 0: 406; a thin quantile of 0.30 or 0.40
and a correction bound of 0.15 were no better than the constants of 8.5). (2) Replayed on the live pools
(`proto/livepool2.py`, reproduces 38 of 39 within 3 %), six estimates change: two sold items move from
just below to above their sale price, one unsold item moves closer to its ask, a staff unsold at 0.28
divine moves from 0.50 to 0.84 (a new gross miss), a bow sold at 8 moves from 4.0 to 2.5 and the
quarterstaff of 9.4 from 4.0 to 2.5. So on live thin pools the change is a wash; the rule is adopted for
the sub-pool evidence and because nothing supports a slope of 1.

**Call** — `SlopeThin = 0.25`. Cost: a thin pool's estimate stays closer to the asks it found; where the
few comparables are much better or much worse than the user's item, it corrects less than before. Thin
pools read low confidence either way, and a weapon with a handful of comparables can still be several
times off; the README says so. `TestCalibration` prints the nine thin cells from now on.

### 9.6 Valuing a changed item

The craft advisor needs the value of the checked item after a craft, a hypothetical item h. It is not
priced from the pool again. Re-running the estimator on listings gathered to look like the checked item
is noise for a changed item: the weights collapse and the cap rule no longer applies. Instead
`price.Revaluer` scales the check's own value by the value units h has more or fewer than the item
(craft advisor spec, revision 5):

    V(h) = V0 × 10^(b × Δu)

On a non-unique weapon (round 10, 9.10) the DPS key's share of Δu is priced at the fixed `DPSSlope`:

    V(h) = V0 × 10^(DPSSlope × Δu_dps + b × Δu_other)

with `Δu_dps = DPSUnits × ln(dps_h / dps_item)` and `Δu_other = Δu − Δu_dps`. +10 % DPS reads ×2.41 and
+30 % ×11.2 (the market: ×2.4 and ×11 at the power 9.2), whatever the pool's b.

- **V0**: the check's pool estimate of the item. It comes from the Revaluer's pool compared with the
  item, as the check compared it, at the time the check made its estimate (`Result.EstimatedAt`; a
  `Result` without it: when the Revaluer is made). It is made with the Revaluer and pinned: a search
  that adds listings (`Search`, `Widen`, 9.8) changes n and the fitted slope, never V0. Every model of
  every generation is made at that one time, once per generation, so the fresh and stuck rules (8.5,
  8.6) cannot move V0 when the advice comes later (round 7, review m1: on the phoenix ring V0 fell
  from 0.163 to 0.065 when the model was first made 36 min after the check).
- **Δu**: `Surplus − Deficit` of h compared with the item, exactly as a listing is compared with it
  (8.3). h's summary is made as a listing's is.
  - A higher roll, or a modifier only h has, raises the value.
  - A removed modifier lowers it, unless it was worth less than the open slot it frees.
  - A tier change at the same roll is no change.
- **b**:
  - The fitted slope is first shrunk toward the typical one:
    `(n × b_fit + SlopePriorWeight × SlopeThin) / (n + SlopePriorWeight)`, with `SlopePriorWeight = 8`.
    Here n is the pool's compared listings and `b_fit` its fitted slope (8.5).
  - The result is then clamped to `[HypSlopeMin, HypSlopeMax] = [0.15, 0.75]`.
  - `b = SlopeThin` when the pool cannot fit a slope.
- **Low, High**: the value at `b / HypSlopeSpread` and at `b × HypSlopeSpread` (`HypSlopeSpread = 2`),
  the smaller one as Low. The slope is the uncertain part. On a non-unique weapon only the non-DPS
  part moves (`DPSSlope × Δu_dps` stays): an outcome that changes only the DPS has Low = High = V.
- **Confidence**: the check's, at most medium; Support and Listings are the check's.
- **The item itself** is V0 exactly.
- **Unpriced** (`Valuation.Unpriced`):
  - `dps`: a changed weapon line priced by its DPS, when the item's lines do not explain its printed
    damage or attack speed (below);
  - `defences`: a changed local defence of an armour, when the item's lines do not explain its printed
    defences, or h would gain or lose a defence (below);
  - `no stat`: a line without a trade stat (also when a local line changes with it);
  - `no support`: the pool gives the item no estimate;
  - `slots`: h's open slots are not known (an explicit line without its prefix or suffix side) while
    the item's are. Δu would then leave out the open-slot term (review m6); the craft advisor's
    outcomes always carry their side, so this guards other callers.

**A changed local line** (round 6). Total DPS and each defence already carry value units, so a craft that
changes a weapon's local damage or attack speed, or an armour's local defence, is valued by the
properties h would print. `recomputeProps(item, h)` backs the base values out of the checked item's
printed properties, quality q and local lines, and rebuilds the properties with h's local lines. Every
line counts, whatever its domain (explicit, fractured, desecrated, crafted, rune, implicit, enchant);
"reduced" lines count with the sign turned.

- Armour, per defence D: `printed = (base + flat) × (1 + inc / 100) × (1 + q / 100)`, rounded. A line
  that names several defences ("Armour and Evasion") counts for each. A defence the item does not print
  is created by a flat line only.
- Weapon: physical average `(base + flat) × (1 + inc / 100) × (1 + q / 100)`; each element and chaos
  `base + flat` (the sum when the item prints "Elemental Damage"); attacks per second
  `base × (1 + inc / 100)`, to two decimals. Quality multiplies physical damage only.
- A base below −0.5 means the lines do not explain the property: h stays unpriced (`dps`, `defences`).
- A defence h would print that the item does not (flat Evasion on an Energy-Shield-only chest) leaves
  h unpriced (`defences`; round 7). Each defence is a value key of its own, which would count whole,
  whatever the amount: +50 Evasion read +41 % on the recorded chest. Losing the only source of a
  defence (82 Evasion from a flat line beside 747 Energy Shield, base 0) is unpriced too (round 8,
  review m2: it read −29 %); it cannot happen on normal bases.
- A weapon has one value key, Total DPS. A first elemental or chaos line is valued through it, like any
  other DPS change, whether the item prints "Elemental Damage" or one element (round 8, review m1:
  lightning 10–20 on the Agony Mark is Δu 0.119; 0.623 since round 9, 9.9).
- **"Reduced" local lines** (round 8, review I1). "15% reduced Attack Speed" on a weapon is the local
  attack-speed line with a negative value, and the same holds for reduced local physical damage and
  reduced local defences. One locality test (`localDefenceLine`, `localDamageLine`) serves the rebuild,
  `Value`, `InProps` (9.7) and the value profile (8.2): trade's local stat texts and their reduced
  forms. Such a line is part of its property, never a value key of its own. Before, the profile counted
  the Kraken Breaker's reduced speed as a stat worth 1 unit: removing its hybrid read Δu −1.642 and then
  −0.642 (DPS −0.942, freed prefix +0.300); since round 9 it reads −5.733 (DPS 16 × ln 0.686 = −6.033,
  freed prefix +0.300; 9.9). The check's comparisons change for such items. No
  recorded pool, golden or calibration pool has such a line.

**Weapons: recorded pools** (restated in round 10, review m5). Weapon values rest on Total DPS at
`DPSUnits` (3 units by the ratio clamp until round 9, 16 by log ratio since: 9.9), priced at the fixed
`DPSSlope` since round 10; the fitted slope b of a weapon's pool now prices only its other units (the
mods), so it says how much the market pays for the mods beside the DPS, not for the DPS. Five weapon
pools recorded live on floor listings (`internal/price/testdata/weapon_pools/`, ids hashed;
`TestWeaponPools` pins each estimate's order of magnitude and confidence) fit b 0 (Gale Thunder,
Bramble Song), 0.050 (Pandemonium Strike) and 0.229 (Maelström Weaver); Bramble Cry has too little
support to fit and uses `SlopeThin`. Round 9's one slope, fitted on the same pools with the DPS spread
in the asks, read Gale Thunder 0.445, Pandemonium Strike 0.202, Bramble Song 0, Maelström Weaver 0.165
(9.10).
`PRICERTH_DUMP_POOL=<file>` writes a check's pool in the recorded format (`price.DumpPool`): no seller
data, and each listing's id as the first 16 hex characters of its SHA-256 (round 10, review m4), so a
dump can become a fixture. Defences are not changed by rounds 9 and 10: `DefenceUnits` has no
measurement like 9.9's yet.

h's summary is then made from the rebuilt properties and the ratio rule goes on as above. Evidence: 252
armours and 117 weapons (the converted live listings, the recorded chest pool, the game captures and the
third-party fixtures) give their printed properties back; the 264 items of the 66 bases with more than
one current item back out one set of base values each (defences within 1.5, physical and elemental
within 1, attacks per second within 0.011); 27 of those bases mix items of different quality (0 to 20). The Dread Pelt (Armour 517, Energy Shield 145) has base Armour 273 and Energy
Shield 76; without its 38 % line it reads 401 and 112, and +50 to Armour on it reads 602. Some bases
changed between game versions: Obliterator Bow, Siege, Elegant and Gemini Crossbow, Cinched Boots and
Soldier Cuirass back out other values on the third-party fixtures than on today's listings.

Evidence. The 27 live pools with 12 or more compared listings were each split in random halves, and a
listing's log₁₀ price was predicted from the other half. How: each pool (the priced compared listings of
the 39-check live evaluation, units = Surplus − Deficit) was split 40 times (seed 7, 17,560 test points);
the mean and the least-squares slope of log₁₀ price on units were fitted on one half (the fit clamped to
[0, 1.5] as the estimator's, n = the half's listings) and every listing of the other half predicted. This
re-run replaces the figures first quoted in the craft spec's Revision 5 (0.248 shrunk, 0.265 for 0.25
everywhere), whose script was not kept. Mean squared error:

| Slope | Error |
|---|---|
| shrunk | 0.2005 |
| **shrunk and clamped to [0.15, 0.75]** | **0.2010** |
| shrunk and clamped to [0.15, 0.5] | 0.2072 |
| 0.25 for every pool | 0.2408 |

So the clamp costs nothing measurable. It bounds what a changed item can claim on a steep pool: there,
freeing the slot of a 0.07-unit modifier read +62 % unclamped.

The six recorded pools (8.7), from `TestRevaluerRatioMonotoneOnRecordedPools`:

| Pool | V0 (divine) | n | b_fit | shrunk | b |
|---|---|---|---|---|---|
| amulet_oblivion_collar | 23.26 | 43 | 0.354 | 0.337 | 0.337 |
| belt_ghoul_harness | 0.324 | 75 | 0.998 | 0.926 | **0.75** |
| chest_pandemonium_carapace | 5.00 | 26 | 0.053 | 0.099 | **0.15** |
| ring_dusk_circle | 1.82 | 71 | 0.768 | 0.715 | 0.715 |
| ring_phoenix_eye | 0.163 | 82 | 0.668 | 0.631 | 0.631 |
| skull_whorl | 7.82 | 51 | 0.668 | 0.611 | 0.611 |

On skull_whorl, the six outcomes of an Orb of Annulment read 1.85–5.97 divine (mean 3.45, against 7.82).

**Call:** the rule above. Cost: a modifier the market pays far more (or far less) for than its role and
tier say is mis-valued by the same factor in every outcome that has it; the role lists are the user's
lever.

### 9.7 Lines already in a property

The live comparison tooltip of a body armour read "Armour 620 → 545" (the property). Further down it
read "Armour 31 → 51" (the modifier "+31 to Armour") and "Armour and Energy Shield 70% → 40%". The
modifier rows only repeat what the property total already says, under the same name.

**Rule:** a line is `ItemMod.InProps` when its effect is already in a compared property:
- a local defence line of an armour piece (`localDefenceLine`: trade's local defence stat texts and
  their "reduced" forms, round 8);
- a local damage or attack-speed line of a weapon priced by its DPS (`localDamageLine`: trade's local
  damage stat texts and their "reduced" forms).

The test is the value model's own (`itemKind`), which already leaves these lines out of the units (8.2).
- The summaries set the flag on both sides, and refresh it on cached listings.
- A merged line has it when every part does.
- `ModDiff.InProps()` is the row's flag: the user's line's, or for an extra row the listed line's.

**Counts.** `Better`, `Worse`, `Missing` and `Extra` skip InProps rows. Each property the value model
prices counts once instead, by its `PropDiff.Kind` (better, worse, or missing on the listing):
- the armour defences the user's item has;
- a weapon's Total DPS.

Item Level, Quality and the other properties are not counted. So an armour pair that differs only in
Armour reads 1 worse, not 0; with its Armour line lower too, still 1, not 2. Units, D and P, match,
standing and the difference text are unchanged: the difference text already names the property, since
it comes from the value profile.

The overlay hides InProps rows and shows the property rows first (overlay spec). The JSON field is
`in_props`, left out when false.

### 9.8 Widening a thin pool for craft values

Found live (2026-12-16): the owner's ring was priced from 10 listings of the near search, all with every
stat of the item. That prices the item, so the ladder stopped. But ten such listings say nothing about
what one stat is worth: the slope fell to the floor (0.15, fitted 0.08), and every craft outcome was
squeezed towards the price. The ratio rule (9.6) was checked on pools of 12 or more.

**Rule:** `Revaluer.Widen(ctx, wait) (added, tried, err)` adds listings to the Revaluer's pool when its
model has no fitted slope or fewer than `WidenBelow = 12` compared listings. It does nothing when the
item's plan has no ladder or the pool gives the item no V0. `Revaluer.CanWiden()` says, without a
request or a wait, whether Widen would send a search now (round 8): a ladder, a V0, a thin pool, a
search left that was neither sent nor tried, the bound not used up, and the search cached or the
budget not spent. It does not look at the rate limit or a deadline. The advisor shows "Looking at more
listings…" only then.
- **What.** The ladder's searches the check did not send, in the ladder's order: near, then near without
  the stat that adds least, then without the two that add least (each while more than the core stays).
  These are the same `FallbackSearch`es the trade source would send next. `Result.LadderSent` holds the
  Tried labels of the ladder searches whose listings the check has. It is empty, not nil, when the
  trade source sent none. A `Result` without it counts the labels its trade Tried lines name; failed
  lines are left out.
- **How much.** At most `MaxWidenSearches = 2` searches sent over the Revaluer's life (failed ones
  count); a search Widen tried is not tried again. It stops as soon as the pool has a fitted slope and
  12 listings. Each search goes the way `Search`'s does: the result cache, the limiter, the advice
  budget (`MaxAdviceSearches`), `Options.ExcludeItems`, each listing once by id.
- **Rate limit and time.** A wait over `MaxLadderWait`, or one past the context's deadline less the
  request margin, is not made. A spent budget sends nothing either. The search is then listed as not
  sent and Widen returns what it has with a nil error. After a failed search Widen goes on to the next
  (round 8, review m3: a deterministic rejection, such as the check's own failed near search, must not
  end the widening). The error is returned only when, at the end, nothing was added.
- **V0 does not move.** Only n and the fitted slope come from the wider pool. The `Result` is not
  changed. Values computed on the older pool are not memoised.
- **tried.** One line per search tried, like the debug output's ladder lines, e.g.
  `without +158 total maximum Mana: 37 listings, 9 added` or `…: failed: …`. A search Widen wanted but
  did not send is listed as `{what}: not sent: {reason}`, the reason in plain words: `rate limit, 14 s`,
  `search budget spent` or `out of time`.

Evidence. The recorded ring (skull_whorl) was checked as 15 min before its recording: 9 listings of
its tightest recorded search, the near search sent. Before widening: b 0.268 (fitted 0.284), V0 7.92,
and without its mana line 5.64. One widening search (the recorded search without the mana stands in
for the ladder's) added 18 listings: b 0.362 (fitted 0.395, n 27), V0 7.92, and without the mana 5.01.
The whole recorded pool (51 listings) gives b 0.611.

**Call:** widen before advising on a thin pool. Cost: up to two more searches (rate limit) on the
items with rare stat combinations, which are the ones craft advice matters most for.

### 9.9 Weapons: what DPS is worth (round 9, 2026-12-16)

**The measurement** (live trade site, 2026-12-16 08:38–08:46, instant-buyout, non-unique, not
corrupted). Third-cheapest ask among weapons with at least X total DPS (the site's `dps` filter, at
20 % quality), with the number of listings:

| Bows, DPS ≥ | 300 | 350 | 400 | 450 | 500 | 550 | 600 |
|---|---|---|---|---|---|---|---|
| ask (divine) | 0.005 | 0.029 | 0.35 | 1.45 | 7 | 15 | 30 |
| listings | 10000+ | 6971 | 3355 | 1675 | 833 | 410 | 242 |

| Quarterstaves, DPS ≥ | 450 | 500 | 550 | 600 | 650 |
|---|---|---|---|---|---|
| ask (divine) | 0.005 | 0.010 | 0.029 | 0.029 | 0.116 |
| listings | 5963 | 3343 | 1837 | 960 | 506 |

(0.005 divine is 1 exalted, the smallest ask people make: the curve is flat below it.) Above that
floor the price follows about the **tenth power** of DPS: bows ×86 from 400 to 600 DPS (k = 11.0),
quarterstaves ×11.3 from 500 to 650 (k = 9.2); +10 % DPS is ×2.1 to ×4.8 at each step.

Until round 9 the DPS key carried `DPSUnits = 3.0`, linear in the ratio, so at the default slope (0.25
per unit) +10 % DPS was worth ×1.19 (k = 1.7), and ×1.68 at the clamp's top. A listing with 8 % less DPS
had a deficit of 0.24 units and counted as "as good" (D ≤ 0.25) where the market asks about a third for
it, and listings 10 % down weighed 0.91: a strong weapon was priced from weaker ones. Craft values
understated what DPS is worth by the same amount.

**Rulings.**
1. `DPSUnits = 16.0`. At the default slope this is the tenth power (k = 2.303 × 0.25 × 16 = 9.2). Cost if
   wrong: a class whose price follows DPS less steeply gets too few comparables (wider ranges, lower
   confidence), never a cheaper weapon counted as equal.
2. **The DPS key compares by log ratio**: `DPSUnits × ln(theirs / mine)`, a deficit when negative, a
   surplus when positive (8.3), and the same in `Revaluer.Value` for an outcome's DPS against the item's
   (9.6). A power law is then exact in both directions, and a large gain is not overstated (+60 % DPS:
   7.5 units, ×76 at 0.25; the linear form would say 9.6 units, ×251). A listing without a DPS lacks the
   key whole (−16), as before; every other key keeps its rule.
3. **Weapon searches ask for DPS closer to the item's** (7.2): `trade.WeaponDPSFactor = 0.95` for the
   exact search, the searches one stat short and the other 90 % searches (core, tightening, near's 90 %
   follow-up), `trade.WeaponNearDPSFactor = 0.90` for near and loose, each of the DPS and of the pDPS or
   eDPS it filters (until round 9: 0.9 and 0.8, the stats' factors). Round 10: near asks 0.95 too; the
   loose search alone keeps 0.90 (`WeaponLooseDPSFactor`, 7.2). Attacks per second keeps its bound
   (7.2b, from the search's stat factor). Reason: results come cheapest first, so a search at 0.8 fills
   the pool with weapons worth a tenth.
4. Defences are not changed: `DefenceUnits` has no such measurement yet (9.6).

**What a listing is worth against a 500-DPS weapon** (computed with the code; weight `exp(−(D+P)²)`;
"as good" is D ≤ `EqualDeficit` = 0.25; the shift multiplies the listing's ask, `10^(−clamp(b × (P − D),
±0.3))`):

| Listing DPS | D | P | weight | as good | shift at b 0.25 | shift at b 0.5 | until round 9: D / P, weight, as good |
|---|---|---|---|---|---|---|---|
| 400 | 3.570 | 0 | 0.000 | no | ×1.995 (unbounded ×7.81) | ×1.995 (×61) | 0.600 / 0, 0.698, no |
| 450 | 1.686 | 0 | 0.058 | no | ×1.995 (unbounded ×2.64) | ×1.995 (×6.96) | 0.300 / 0, 0.914, no |
| 475 | 0.821 | 0 | 0.510 | no | ×1.604 | ×1.995 (×2.57) | 0.150 / 0, 0.978, yes |
| 490 | 0.323 | 0 | 0.901 | no | ×1.205 | ×1.451 | 0.060 / 0, 0.996, yes |
| 500 | 0 | 0 | 1.000 | yes | ×1 | ×1 | 0 / 0, 1.000, yes |
| 510 | 0 | 0.317 | 0.904 | yes | ×0.833 | ×0.694 | 0 / 0.060, 0.996, yes |
| 525 | 0 | 0.781 | 0.544 | yes | ×0.638 | ×0.501 (×0.407) | 0 / 0.150, 0.978, yes |
| 550 | 0 | 1.525 | 0.098 | yes | ×0.501 (unbounded ×0.416) | ×0.501 (×0.173) | 0 / 0.300, 0.914, yes |
| 600 | 0 | 2.917 | 0.000 | yes | ×0.501 (unbounded ×0.187) | ×0.501 (×0.035) | 0 / 0.600, 0.698, yes |

A listing 1.5 % down is as good (D 0.242), 2 % down is not (0.323). Since round 10 (two slopes, 8.5)
a listing that differs from the item only in DPS is shifted by the unbounded factor at 0.25 (the
`DPSSlope`; the bracketed numbers of the b 0.25 column): the ±0.3 bound applies to the other units only.

**Restated** (old → new Δu): the Kraken Breaker without its hybrid −0.642 → −5.733 (DPS 416.36 →
285.58, 16 × ln 0.686 = −6.033, freed prefix +0.300); the hand maul without its lower hybrid +0.374 →
+0.690, with it added −0.372 → −0.690; lightning 10–20 on the Agony Mark 0.119 → 0.623 (cold 30–60
0.357 → 1.800, chaos 5–9 0.056 → 0.294), on the Kraken Breaker 0.110 → 0.577 (1.673, 0.272). An
outcome with +10 % DPS is `V0 × 10^(b × 1.525)`, one with −45 % `V0 × 10^(b × 16 × ln 0.55)` =
`V0 × 10^(−9.565 b)`; since round 10 b is `DPSSlope` = 0.25 for the DPS part of a non-unique weapon
(×2.41 and ×0.0041), whatever the pool fits.

**What moved.** Weapon comparisons, values and searches only. The pool goldens and the trade goldens are
byte-identical (no weapon among them); both calibration sets (the 14 recorded pools, no weapon) are
byte-identical. Over the sample items of the price and trade test data (229 non-weapons, 119
weapons), every non-weapon search (2949 lines: exact, ladder, stats) and every non-weapon profile,
pairwise comparison, pool estimate and value (14 228 lines) is unchanged; the 1095 weapon searches
that moved differ only in their `dps`, `pdps` and `edps` minimums.

**Limits.** Two classes measured on one day; asks, not sales. Other attack weapons are assumed alike.
Caster weapons (wands, staves, sceptres) have no DPS key and are not touched. Until round 10 the fitted
slope b regressed the asks on the listings' total units, in which every weapon's DPS key counts 16
whatever its amount, so the fit saw the mods, not the DPS, and the correction bound (±0.3, a factor 2)
bound for a listing more than about 7.5 % away in DPS. Since round 10 (8.5) the DPS part is priced at
`DPSSlope` outside the bound and the fit sees the asks net of it: a listing 10 % weaker in DPS and equal
otherwise is moved by the full ×2.64 (0.9^−9.2; the review measured the estimate 36 % low with the
bound), and such listings still weigh little (weight 0.058 at 10 % down). The measurement excluded uniques: a **unique weapon's DPS key
keeps `UniqueDPSUnits = 3.0`** (the size before round 9), by the log ratio, priced at the fitted slope
like any other key; the two slopes are for non-unique weapons only (round 10, review I1). Against a
500-DPS unique, 475 DPS is D 0.154 and 450 is D 0.316 (0.15 and 0.30 by round 8's linear rule).

### 9.10 Weapons on the floor (round 10, 2026-12-16)

**The live run.** Round 9 went live on ten floor listings (the cheapest and third-cheapest
instant-buyout bows and quarterstaves at a DPS level, each excluded from its own check). The confident
under-pricing was gone (a 30-div bow priced 12.3 at high confidence read 24.7), but two quarterstaves
read ×12 and ×69 their ask. Three causes, each measured on saved results and five pools recorded with
`PRICERTH_DUMP_POOL` (now `internal/price/testdata/weapon_pools/`):

1. **Socketed rune effects counted as value keys** (0.4 units each, the unknown-tier factor). The
   Maelström Weaver has three; no listing of its pool has any, so all 26 sat 1.4–1.7 units away.
   Ruling: 8.2, "Socketed rune effects count nothing".
2. **One slope cannot price both the DPS and the mods** (review I2 of round 9): real weapon pools fit
   b between 0 and 0.445, which priced the 16 DPS units at a power between 0 and 16 where the market
   shows about 9.2. Ruling: two slopes (8.5, 9.6); unique weapons keep 3 units and one slope (9.9).
3. **The searches kept requiring minor stats on weapons**, and near asked DPS at 0.90, so its
   listings sat at the low DPS edge. Ruling: section 2 ("Minor stats and property totals"), section 3
   steps 2–4, 7.2.

**Matching the item's own lines by its class** (review I3 of round 9). The checked item's summary
matched its lines without the item class, so a weapon's "+44 to Accuracy Rating" took the global
accuracy stat while every listing carries the local one: every listing then lacked the item's accuracy
(−0.5) and had an accuracy of its own. The summary now matches with the item's class, as the search
does. The Weaver's implicit ("50% increased Broken Stance Magnitude") was not a cause: it matches the
same stat with the same value on both sides; the review's "every listing lacks the implicit" was the
rune keys and the accuracy.

**The five pools** (estimate ÷ ask; like = listings within `LikeDistance`; S = support; b = the fitted
slope, of the non-DPS units since round 10; the item rebuilt from its text and matched as the live
check matches it now):

| Pool (ask) | round 9 | rune effects at 0 | two slopes | both + class matching (round 10) |
|---|---|---|---|---|
| Gale Thunder, bow (7 div) | 2.84, like 1, low, b 0.445 | 3.35, b 0.340 | 2.76, b 0 | **2.99**, like 1, S 0.79, low, b 0 |
| Pandemonium Strike, bow (30 div) | 0.82, like 2, low, b 0.202 | 0.83 | 1.06, b 0.044 | **1.05**, like 2, S 1.45, low, b 0.050 |
| Bramble Cry, quarterstaff (1 chaos) | 68.6, like 0, low | 61.8 | 98.0 | **61.8**, like 0, S 0.07, low (thin b) |
| Bramble Song, quarterstaff (3 chaos) | 2.14, like 4, low, b 0 | 2.14, like 5 | 2.14 | **2.14**, like 5, S 4.66, low, b 0 |
| Maelström Weaver, quarterstaff (4 chaos) | 12.2, like 0, low, b 0.165 | 1.72 | 13.4 | **1.31**, like 4, S 3.07, medium, b 0.229 |

Bramble Cry stays far off: five listings, none within reach of its DPS and mods (support 0.07), so its
number is a far-listing guess at low confidence; the new searches (the DPS market at 95 % as the core)
are meant to find it closer listings live.

**What moved.** Rune effects: both calibration sets change only through them (table in 8.2); the pool
golden is unchanged. Two slopes: every pool without a DPS term is byte-identical (both calibration sets,
the pool golden). Searches: over the sample items of the price and trade test data, every item without a
minor stat and without a DPS total plans exactly the same searches (armour without minors 912 lines,
others 492, unchanged); items with minor stats lose or gain searches one stat short and core searches,
and their tried labels say "minor stats"; weapons without minor stats change only in near's DPS
minimum (0.90 → 0.95). The trade goldens: the
searches are unchanged; two ladder files gain `DroppedMinor`; two weapon plans are new
(`warstaff_maelstrom_weaver`, `bow_gale_thunder`, each with its ladder).

**Limits.** Five pools, one day, asks not sales. Every socketed effect is read as gone, including the
ones a buyer may pay for. `DPSSlope` is the two measured classes' power; a class whose price follows DPS
less steeply is over-corrected for DPS differences (the weights still favour close DPS).

**The live after-run of round 10** (the same ten floor listings, 2026-12-16; estimate ÷ ask;
confidence and listings from the saved results; chaos asks at the coordinator's rate — at each result's
own rate, 32.87 chaos per divine, the three quarterstaves in chaos read 29.6, 3.60 and 1.00):

| Item (ask) | round 9 | round 10 | confidence | listings | fractured on |
|---|---|---|---|---|---|
| Rune Horn, bow (2 div) | 0.73 | 0.81 | medium | 3 | — |
| Beast Blast, bow (7 div) | 1.14 | 1.14 | high | 10 | — |
| Gale Thunder, bow (7 div) | 2.84 | 2.08 | medium | 1 | — |
| Blood Thunder, bow (14 div) | 1.30 | 1.30 | low | 1 | a flat damage line (DPS) |
| Dire Breeze, bow (15 div) | 0.58 | 0.53 | medium | 2 | a flat damage line (DPS) |
| Pandemonium Strike, bow (30 div) | 0.82 | 1.14 | low | 2 | trash "Gain # Life per enemy killed" and a minor leech |
| Fate Twine, bow (35 div) | 1.57 | 2.14 | low | 1 | trash "Gain # Life per enemy killed" |
| Bramble Cry, quarterstaff (1 chaos) | 69 | 31 | low | 1 | a flat damage line (DPS) |
| Bramble Song, quarterstaff (3 chaos) | 2.14 | 3.77 | medium | 4 | — |
| Maelström Weaver, quarterstaff (4 chaos) | 12.2 | 1.05 | medium | 4 | — |

Six of ten are within 2× and no confident under-pricing is left. **Five of the ten targets are
fractured**, four on a line no search asked for and Pandemonium Strike on a minor leech that only the
exact and near searches ask for, so until round 11 each was priced from fractured weapons only (Bramble Cry from five fractured quarterstaves at 1–55 div; against non-fractured listings
of the same DPS the review's probe reads 0.97× its ask). Under the rule of section 2 ("Fractured
items") no search of Blood Thunder, Dire Breeze, Fate Twine or Bramble Cry asks for fractured items;
Pandemonium Strike keeps the filter on the exact search, near and near at 90 % (they keep its leech) and
loses it on the core (the DPS market), loose and every search without the leech. The rule changes no
recorded pool (a pool is listings; the rule changes which listings a live search returns): the five
pools read as in the table above, pinned within 10 % (`TestWeaponPools`). Its effect on live numbers
is not measured yet.

**Two rulings of the coordinator's** (round 11), with their cost:

1. **The cap stays at `EqualDeficit` 0.25.** Measured on the 39 fate targets' saved results
   (`tune/eval_t13pre.jsonl`): capping by the cheapest listing with D ≤ 0.5 and P ≥ D changes 14 of
   39 estimates, most downward by 2–5×; of the sold items one improves and two get worse (gross
   under-estimates 1 → 2). Cost: an estimate can sit above cheaper listings the overlay calls as good
   or better when they lack more than 0.25 units (an open slot alone is 0.3) — Bramble Song reads 0.33
   div next to better listings from 0.12.
2. **No merge of the pure DPS market into a weapon's pool:** asks are not sales, and the model's own
   prior prices 1.05 units of extras at ×1.8 where Fate Twine's pool says ×2.1. Cost: a weapon its
   seller priced by DPS alone can read about 2× above its ask.

**The fit net of the DPS term, tested** (review I1 of round 10). `TestTwoSlopesCorrelatedPool`: a
pool whose DPS and other units rise together, its asks on the model's own DPS law (power 16 ×
`DPSSlope` × ln 10 = 9.21), is priced within 3 % with the item in its middle and at both edges; fitted
on the raw asks it read ×0.93, ×0.50 and ×1.94. On a true 10th-power market with DPS and the other
units rising together the estimate is −9.7 % at the dear edge (+6.7 % at the cheap edge, −0.7 % in the
middle; −2.4 % at the dear edge when they vary independently), because the power mismatch leaks into
the fitted slope of the other units (about 0.06): within the one-fixed-slope limit below.

**Limits** (round 11). Whether buyers pay for a fractured stat on a finished item — not measured: the
rule keeps the filter while a fractured stat is searched, which may still price a finished item from
crafting bases. `DPSSlope` is one fixed power: a market whose power differs leaks the difference into
the other units' slope, most when DPS and the other stats rise together (above).

### 9.11 Round 12 (2026-12-16): a pool must resemble the item; items that cannot be changed; tablets

**Evidence.** The live evaluation of round 10's build and the signed-in probes of 2026-12-16
(`tune/eval_t15pre.jsonl`, `tune/floor/after_r11.jsonl`, `probe/out/*.json`):
- Rapture Roar (quarterstaff, sold for 0.065 div): exact and near found nothing; "without minor
  stats" found 11 listings, all far better. That search "priced" (its asking-price estimate used 3 or
  more listings), so the climb ended there with a pool of support 0.006 in which one 301-div listing
  held 87 % of the weight: 264 div.
- Apocalypse Spell (quarterstaff, listed at 0.28 div and unsold): the same stop on 4 listings,
  support 0.08: 4.7 div.
- Bramble Cry on round 11's build (ask 1 chaos, 0.031 div): near found 14 non-fractured listings; the
  only one like it asks 13 div and sat unsold for a day; six better staves ask 0.47–1 div, four of
  which qualify under A2's rule (P − D 2.34, 2.29, 2.39 and 1.65; the other two 1.10 and 0.86). It
  read 14.6 div.
- On the 49 saved checks, 10 have a pooled support below 0.5.

**A1. A search prices only on a pool that resembles the item.** Besides the old conditions (no
error, an estimate from at least `MediumConfidenceListings` listings), a search ends the climb only
when the pool of every listing found so far has a support of at least `MinPricedSupport` = 0.5
(`ladderRun.prices`, `runner.poolSupport`). Below it the climb goes on inside the same budget
(`MaxFallbackSearches`, `MaxLadderWait`, the deadline); when no search prices, the answer is the
pool of everything found, as before. Cost: about one check in five has a pool below 0.5 and may send
more searches. Round 13 (9.12, I-1): the rule decides only whether the exact, near and short
searches end the climb; at the core the count decides tighten or loose again.

**A2. A clearly better listing bounds the estimate** (`BetterMargin` = 1.5; `cheapestBetter`). The
cheapest listing that is not fresh (listed at least `FreshAge` ago, or of unknown age, on the clock
of the fresh and stuck rules), lacks at most `CloseDeficit` units and is better by Surplus − Deficit
≥ 1.5 bounds the estimate and High. When it binds, that listing sets the price, the basis is
"below", the confidence at most low, and the bound explains "A clearly better item is
listed at {price}." (the price in the headline's unit). A tablet's ask is compared as at the user's
uses (below).

**A3 (a long-unsold close listing bounds the estimate at 2× its adjusted ask) and A4 (weights
exp(−((D+P)/h)²) with h = max(1, the smallest D + P), the support at h = 1) were measured and left
out**: each makes a calibration set worse. They stay as calibration variants (`estParams.StuckCapFactor`,
`AdaptiveBandwidth`), not in `defaultParams`.

| Rules on the estimator of round 11 | set 1 (41 sold, 304 stuck): gross, sold within 2× | set 2 (185 sold): gross, sold within 2× | five weapon pools (est ÷ ask) |
|---|---|---|---|
| none (round 11) | 14, 33 | 28, 147 | 2.99 1.05 61.8 2.14 1.31 |
| A2 (kept) | 14, 33 | 28, 147 | 2.99 1.05 61.8 **1.74** 1.31 |
| A3 | 13, **31** | **30**, **142** | unchanged |
| A4 | 10, 33 | 28, **146** | unchanged |
| A2 + A3 | 13, 31 | 30, 142 | as A2 |
| A2 + A4 | 10, 33 | 28, **146** | as A2 |
| A3 + A4 | 10, 31 | 31, 141 | unchanged |
| A2 + A3 + A4 | 10, 31 | 31, 141 | as A2 |

The weapon pools in the order Gale Thunder, Pandemonium Strike, Bramble Cry, Bramble Song, Maelström
Weaver. The recorded pools of three live checks (`testdata/compared_pools`, rebuilt from their saved
"compared" lists, ids dropped): Rapture Roar 284 → 10 div (the live check read 264; A2: a listing
lacking 0.5 units and having 6.6 more, at 10 div), Bramble Cry 13 → 0.47 div (A2), Apocalypse Spell unchanged at 4.7 div: none of A2–A4
binds on its four listings; with A1 its pool (support 0.08) no longer ends the climb. Of the six
recorded pools of 8.7 one moves: Oblivion Collar 23.3 → 18 div (A2; inside its bounds 9–45).

**A6. A dead local crit line.** `#% increased Critical Hit Chance` as a local weapon modifier on a
weapon whose Critical Hit Chance property is 0 multiplies nothing: it counts 0 units, is not a ladder
stat and has the trash role, on the user's item and on a listing (`trade.DeadCrit`,
`IsLocalCritText`). A flat `+#% to Critical Hit Chance` is not affected. Rapture Roar's ladder then
reaches a search with the DPS totals alone.

**B1. A corrupted item's quality is its own.** For a corrupted or twice-corrupted item nothing is
normalised to 20 % quality: not the search thresholds (`defenceFilters`, `weaponDPS`), not the user's
summary, not a listing's; `Comparison.Note` is empty when the user's item is corrupted. Probe
`cq_bow_q0`: on corrupted 0 %-quality bows the site's `extended.pdps` is the shown physical DPS (326.0
against 326.03); `cq_bow_q20` is the control.

**B2. A socket nobody can add.** `ClassMaxSockets`: 2 for Body Armours, Bows, Crossbows, Quarterstaves,
Staves, Talismans and the two-handed maces, swords and axes; 1 for every other weapon and armour class;
0 for the rest. `extra = max(0, sockets − maximum)`, on any item. Evidence (832 saved listings and the
probes of 2026-12-16): uncorrupted, body armours and two-handed weapons have 0–2 sockets and the rest
0–1; one above is rare (3 of 100 bows); corrupted body armours go to 3 (18 of 27) and 4 (2). Corrupted
Alpha's Howl (a helmet): 8 listed with 0 sockets from 100 chaos, 173 with 1 from 95 chaos, 58 with 2 from
6 div; corrupted Hyrri's Ire (body armour): 139 with 2 sockets from 1–4 chaos, 65 with 3 from 10 chaos;
uncorrupted with one above the maximum: Hyrri's Ire with 3 from **14 div** (ordinary 2 chaos), Alpha's
Howl with 2 from **11 div** (ordinary 3 div). Below the maximum there is hardly a listing and no
discount. Rules:
- An item with `extra > 0` carries `equipment_filters.total_augment_sockets.min = sockets` on every
  search, like a key: exact, every ladder rung, the unique search, the advisor's widening. It is not a
  value filter (an item level band or a ladder do not follow from it). No filter at `extra = 0`.
- A unique whose search finds nothing gets one more search with one socket fewer (no filter once that
  is the class maximum): tried as "with one socket fewer", note "closest listings have one socket
  fewer", warning "none is listed with {n} sockets: priced from ones with fewer — treat it as a floor".
- Comparison: `SocketUnits` = 1.5 value units per extra socket of difference (surplus when theirs has
  more, deficit when fewer), a `Sockets` row (the plain counts) when either side has an extra socket;
  the units and drivers of the user's item and of a listing include `SocketUnits × extra` ("Sockets").

**B3. Unchanged.** Corruption enchants are searched as enchant stats, as before. Sanctified items are
priced as before; their quality on the trade site is not measured, nor that of mirrored items.

**B4. Quality above 20 % on a crafting base.** A Normal or Magic item with quality above 20 % (an
"Exceptional" drop, up to 30 %; currency stops at 20 %) carries `type_filters.quality.min` = its
quality on every search, and its drivers name "Quality above 20%". Probe `chest_q21_p05`: 3,608
non-unique body armours above 20 % ask half a divine or more; the cheapest ten are eight Normal
"Exceptional" bases (21–29 %) and two rares. Rares and uniques get no such filter (their defences and
damage carry the quality).

**B5.** When the trade site rejects a search with "Unknown item base type", the trade source's note
is `the trade site does not know the base type "{type}"`; the error is kept for `--debug`.

**B6. A corrupted skill gem.** A corrupted gem can gain neither sockets nor levels: its search asks
for `misc_filters.gem_sockets.min` = its support sockets and `gem_level` min = max = its level; an
uncorrupted gem keeps `gem_level ≥ level` and no socket filter. Evidence (probe of 2026-12-16):
corrupted Herald of Ice at level 20 or more, 9 listed: level 20 with 2 sockets 2 div, level 20 with 4
sockets 1 div, level 20 with 5 sockets 8 div, level 21 with 4 sockets 6 and 20 div, level 21 with 5
sockets 13, 14, 15 and 20 div; no
uncorrupted level-20 Herald of Ice is listed. On round 11's build a corrupted level-20 five-socket
Herald of Ice (ask 8 div) read 13 div, because `gem_level ≥ 20` pulled in the level-21 gems. Limit:
one gem, one day.

**C. Tablets.** Live: an Irradiated Tablet has 10 uses from one Orb of Chance; 10,000 and more are
listed. The trade site has `pseudo.pseudo_number_of_uses_remaining`. Uses are the number of the
implicit whose text says "uses remaining", on both sides (a listing's implicit reads "Adds … to a
Map \n10 uses remaining"; the parser folds the user's two lines into one).
- Search: every tablet search keeps the base type (near, short, core and loose too) and asks for
  ceil(uses × the search's factor), at least 1, uses remaining; no item level filter.
- Price: a listing with u′ uses against the user's u is compared at ask × u/u′
  (`Comparison.UsesTerm` = log10(u/u′)), applied to the ask before anything else, outside the units,
  D and P (the uses implicit has the trash role); a `Uses remaining` row.
- Waystones are unchanged (probe `ws15_*`: tier-15 rares from 2 exalted, corrupted ones 2–3 exalted).

**Round 11's review** (0 critical, 1 important, 8 minor), fixed: a weak fractured part of a pseudo
total no longer makes it fractured (I1); the unused gamedata copy of the exchange fixture is deleted
and the id guard scans every `internal/*/testdata` (M1); the lenient `parseFlags` is gone (M2); the
sentences of M3 and M4 above; the climb and the dry run share one plan (`planClimb`, M5); a fractured
mod merged into a stat is tested (M6); labels are joined with "and" before the last ("A, B and minor
stats", "A, B, C and 2 more"; m-G1); the dry run marks a search that repeats an earlier one and the
help says `--file PATH` (m-G2).

**Limits** (round 12). `SocketUnits` rests on two unique items. Sockets on rare items, Talismans, the
quality of mirrored and sanctified items on the trade site, and tablets beyond one type are not
measured. About one check in five has a pool below 0.5 (the support rule, A1). A tablet's uses enter
the pool estimate; the per-search asking-price estimate (used only when the pool cannot price) reads
raw asks. A search that keeps a base type (a tablet's) is never skipped as narrower than an earlier
one (`trade.Narrower` compares searches on any base only).

### 9.12 Round 13 (2026-12-16): what the live run of round 12 showed, and its review

**Live run of round 12** (21 real listings, `tune/eval3_t17pre*.jsonl`, `tune/eval4_t17pre.jsonl`;
estimate on round 11's build → round 12's, the ask in brackets):
- Alpha's Howl, corrupted, 2 sockets: 3.1 → 6 div [8]; 4.0 → 7 div [7]. 1 socket: 3.1 → 3.15 [4].
- Hyrri's Ire, corrupted, 3 sockets: 0.13 → 1 div [1]; 0.12 → 0.32 div [0.79]. 2 sockets: 0.13 → 0.13
  div [0.16].
- Corrupted bows at 0 % quality, all unsold: 3.53 → 3.06 [3]; 1.46 → 0.73 [1]; 2.35 → 0.29 [1].
  Control bow at 20 % quality: 0.75 → 0.76 [0.31].
- Exceptional Warlord Cuirass (Normal, corrupted, 3 sockets): no price → 1.2 div [1].
- Victory Suit (rare, corrupted, 3 sockets, unsold 38 h): 0.37 → over 0.16 div [1].
- Magic Irradiated Tablet, 10 uses: 2 ex → 18 ex (14 like it at 18–25 ex) [1 Orb of Chance].
- Unique tablet Mastered Domain: 4.8 → 3 ex (three identical ones listed at 3 ex) [8 ex].
- Corrupted Herald of Ice, level 21, 5 sockets: 13 → 14 div [15]. Level 20, 5 sockets: 13 div → no
  price [8] (F2).

The three Hyrri's Ire and the Mastered Domain numbers are from a re-run with corrected test texts.

**F1. An aggregator prices the ordinary item.** An uncorrupted Hyrri's Ire with 3 sockets (class
maximum 2) is listed at 14, 14, 19 and 74 div; poe.ninja's line for the unique reads 12 ex (0.06 div).
Round 12 let poe.ninja or poe2scout lead whenever the trade source had fewer than
`MediumConfidenceListings` used listings. Rule, for an item search whose item has
`trade.ExtraSockets(class, sockets) > 0`:
- order: the trade source with at least `MediumConfidenceListings`, the trade source with any
  estimate, poe.ninja, poe2scout (`combine`);
- an aggregator picked all the same (the trade source has no estimate) is a floor: basis `above`,
  confidence at most low, reason `priced without its extra socket`, bound kind `aggregator` and reason
  `{Source} prices this item without its extra socket: treat it as a floor.` ("poe.ninja",
  "poe2scout");
- an aggregator's update while the check runs says the same for such an item: basis `above`, that
  reason, confidence at most low (round 14, B), so a first paint never reads "about".

Every other item is unchanged. In the live run the trade source read this Hyrri's Ire at 10.5–16.9 div
from its asks (14, 14, 19); with fewer than three used listings poe.ninja's 12 ex would have been the
headline.

**F2. A corrupted gem not listed at its exact level.** The corrupted level-20 Herald of Ice with 5
sockets (ask 8 div) got no price on round 12: with `gem_level` 20–20 and `gem_sockets ≥ 5` the only
listing was the target itself. Round 11 read 13 div from the level-21 gems; a level-20 gem with 4
sockets is listed at 1 div. Rule, for a corrupted gem whose exact search finds nothing
(`Plan.HigherLevel`, `Plan.FewerSockets`, `trade.gemFallbacks`):
1. one search with `gem_level` ≥ its level (no maximum), sockets as in the exact search
   (`FallbackGemLevel`). It is a ceiling: tried as `at a higher level`, note `closest listings are a
   higher level`, basis `below`, confidence at most low, bound kind `search` and reason
   `None is listed at level {L}: priced from higher-level gems.` (round 13 ended it with ` — treat it
   as a ceiling`; round 14, W1: the headline's "under" and the overlay's meaning line say that)
2. if that finds nothing either and the gem has support sockets: one search at its exact level with
   the socket minimum lowered by one (no socket filter at 0), the `FallbackSockets` search and texts
   of F3, a floor.

At most three searches for a gem. An uncorrupted gem is unchanged.

**F3. A price from listings with one socket fewer is a floor.** Round 12 gave the warning
`none is listed with {n} sockets: …` as a diagnostic while the headline read "about". Now the
answer has basis `above` (the overlay writes "over"), confidence at most low, bound kind `search` and reason
`None is listed with {n} sockets: priced from ones with fewer.` (round 13 ended it with ` — treat it
as a floor`; round 14, W1: the headline's "over" and the overlay's meaning line say that). It is not
also a diagnostic. This covers uniques (round 12, B2) and gems (F2.2).

**F4. Contract items.**
1. `Result.BetterBound` (`--json` `betterBound`) is true when the better-listing bound (9.11 A2)
   binds.
2. A tablet's uses implicit is `InProps`: its number is the `Uses remaining` row.
3. A gem's `ItemSummary.Sockets` on the user's side is its gem sockets, as a gem listing's are.

**Round 12's review** (0 critical, 2 important, 10 minor, 5 nits), fixed:
- **I-1:** A1 sent the climb looser, never tighter, after a core that found many unlike listings.
  The reviewer's five-stat helmet read 3.99 div instead of 12. At the core the count decides tighten
  or loose again: a core whose own estimate uses ≥ 3 listings and found ≥ `MinTightenListings`
  tightens, whatever the pool's support. The support decides only whether the exact, near, near at
  90 % and short searches end the climb.
  - A pooled answer priced from a fallback keeps that search's warning.
  - The thin warning names both counts: `only {k} listing(s) resemble your item ({n} found)`
    (m-7).
- **I-2:** a unique tablet's search carries its uses (at `StatMinFactor`), before the search with
  fewer sockets copies it. Evidence (signed-in probes of 2026-12-16): the trade site accepts
  `pseudo.pseudo_number_of_uses_remaining` together with a unique's name, and a unique tablet's
  uses carry most of its price. Mastered Domain (Irradiated Tablet): uses ≥ 1, 2,287 listed, the ten
  cheapest all 1 use at 1 chaos; uses ≥ 2, 3 listed, at 15 chaos, 15 chaos and 40 exalted. Freedom of
  Faith (Ritual Tablet): uses ≥ 1, 2,869 listed, the ten cheapest with 1, 2 or 5 uses at 2–5 Orbs of
  Chance; uses ≥ 6, 1 listed, at 3 divine. Without the filter a tablet with more uses than usual
  finds the 1-chaos ones, and scaling their asks by u/u′ is far too low (2 uses ask 15×, not 2×);
  with it the pool holds only tablets with at least the user's uses.
- **m-1:** five test gaps closed; the review's surviving mutants a1-exact-count, a1-own-entries,
  b2-row-mine, b2-value-filter and c-fit-raw now die.
- **m-2:** A2's bound explanation for a tablet listing with other uses names them and its own ask:
  `A clearly better item with {u′} uses is listed at {price}.`
- **m-3:** the pool dump and the recorded pools' reload leave a corrupted item's quality as it is.
- **m-4:** result cache version 3.
- **m-5, m-6:** §3, 9.11 and the README corrected (the support rule's scope; four of the six better
  staves qualify under A2; the nine Herald of Ice listings; "lacking only a little in all"; "about one
  check in five has a pool below 0.5").
- **m-8 to m-10:** comment references; the socket classes left at 0; the note
  `closest listings have fewer sockets`.
- **Nits:** `stuckCapFactor` unexported; README wording; the dry run prints `= n` for a range with
  equal ends; the unmatched-mods caution joins with `labelList`; a comment on gem sockets.

**Part Q. An estimate interpolated between two listings (measured, kept by the stated rule, then
turned off after review).** A ring that sold at 0.28 div
(Morbid Hold, live runs `eval_t15pre` and `eval_t17pre`) read 0.63 div, then 1.73 div, although its
pool changed by three listings (one new at 8 div like it, two gone); confidence medium both times.
The weighted quantile returned one listing, the first whose cumulative weight reaches q × W: the
cheapest (0.37 div) held 0.45 of a total weight of 2.3–2.55 and the next (0.78 div) 0.011, so with
q = 0.20 the target stepped from the 0.78-div listing over to the 2-div ones. Rule
(`estParams.InterpolatedQuantile`, `interpolatedQuantile`): sorted by adjusted ask (log10), listing
i sits at p_i = (C_{i−1} + w_i/2) / W; the quantile is the first listing's ask for q ≤ p_1, the
last's for q ≥ p_n, else the log-linear interpolation between the two neighbours by position.
`Sets` is the lower neighbour (the listing itself when q falls on its position). A listing without
weight (a fresh outlier set aside) has no position. Low and High use the same function; the
cheapest-equal cap and the better-listing bound apply after it, unchanged. With it the ring reads
0.66 div, then 0.88 div (single listing: 0.63 and 1.73).

Measured as A5 was (leave one out over every sold and stuck member; set 1 `tune/calib`, set 2
`tune/calib2`):

| | gross | sold within 2× | within 1.5× | sold right, median | stuck right |
|---|---|---|---|---|---|
| set 1, single listing | 14 | 33 of 41 | 25 of 41 | 75.6 %, 1.12× | 78.6 % |
| set 1, interpolated | 14 | 33 of 41 | 25 of 41 | 73.2 %, 1.19× | 78.0 % |
| set 2, single listing | 28 | 147 of 185 | 101 of 185 | 64.9 %, 1.03× | 80.9 % |
| set 2, interpolated | 28 | 147 of 185 | 101 of 185 | 64.9 %, 1.03× | 79.7 % |

Stability, the one-listing spread: for every pool with at least 4 pooled listings, each listing is
removed in turn and the pool re-estimated; the spread is the largest ratio between two of those
estimates. Median and 90th percentile (linear), single listing → interpolated, by the full pool's
confidence:

| pools | n | all | high | medium | low |
|---|---|---|---|---|---|
| set 1 cases | 345 | 1.33/3.07 → 1.34/3.01 | 1.17/1.77 → 1.17/1.78 | 1.25/2.23 → 1.28/2.10 | 1.46/3.54 → 1.46/3.51 |
| set 2 cases | 441 | 1.31/3.00 → 1.33/2.83 | 1.16/1.74 → 1.17/1.76 | 1.25/2.14 → 1.27/2.07 | 1.42/3.33 → 1.46/3.31 |
| testdata pools | 14 | 1.32/4.58 → 1.33/4.29 | 1.13/1.23 → 1.09/1.17 | 1.00/1.00 → 1.00/1.00 | 1.83/4.81 → 1.62/4.61 |
| live runs | 94 | 1.33/3.38 → 1.35/3.26 | 1.11/2.07 → 1.13/2.07 | 1.39/4.98 → 1.36/4.09 | 1.55/3.62 → 1.58/3.49 |

(The live runs: the "compared" lists of `eval_t15pre`, `eval_t17pre`, `eval3_t17pre`,
`eval3_t17pre_fix` and `eval4_t17pre` as of 2026-12-16 13:13; no item details, so one slope; now =
the newest listing's index time + 1 h.)

Decision: measured, kept by the stated rule in round 13 (no calibration set got worse in gross misses
or sold within 2×, and the spread's 90th percentile dropped on every group), then turned off after
review in round 14. The review showed that the midpoint rule gives a listing of negligible weight full
power as an anchor: the cheapest listing sits near position 0 however small its weight, so the
quantile is interpolated from it.
- One listing like the item at 10 div plus a far listing at 0.1 div (D = 3, weight ≈ 1.2·10⁻⁴; the
  same with D = 2.5 or 4) reads 0.95 div instead of 10, `Sets` on the far listing; two like listings
  at 10 plus that far one read 4.57 (medium confidence) (`TestInterpolatedQuantileWeightlessAnchor`).
- On the live pools 3 of 101 estimates drop to ×0.50 (at medium confidence), ×0.62 and ×0.56,
  because of a listing holding 0.016–0.42 % of the pool's weight.

The stability it bought was small (spread p90 −2 to −6 %), and so was the rest of the gain: the
medians rose by 0.01–0.04, the high-confidence 90th percentile by 0.01–0.02 on the calibration sets,
stuck right fell by 0.6 and 1.2 points (2 and 3 cases) and set 1's sold median moved from 1.12× to
1.19×. A threshold on the weight share would re-create the jump the rule was meant to remove, and a
windowed average smooths only as far as its window, which is narrower than one listing's share in the
thin pools this was for. The shipped estimator is the single-listing (step) quantile of 8.5 again, as
in round 12; `estParams.InterpolatedQuantile` stays as a variant that is off, and `TestPoolSpread`
and the calibration variants stay as measurements. The goldens and pins Part Q had moved are back at
their round-12 values. A price from few listings can still move a lot when one listing appears or
disappears (the README's Limitations); the range and the confidence say so.

**Part D. A line the parser set aside is named.** `parser.Item.Dropped` (the lines of an advanced
copy's modifier section without a header or a "(rune)"-style mark, such as `Unrevealed Desecrated
Modifier`) joins the unmatched mods, so the caution names it: `1 mod is not in the price:
"Unrevealed Desecrated Modifier".` No search and no units change.

**Round 12's build on the live targets** (for the record). The ten weapon targets read within 2× of
their ask in 8 of 10 (6 of 10 on round 10): Rune Horn 0.74, Beast Blast 0.86, Gale Thunder 1.71,
Blood Thunder 1.12, Dire Breeze 1.00, Pandemonium Strike 1.00, Fate Twine 1.84 (under), Bramble Cry
17 (under; it asks 1 chaos), Bramble Song 3.77, Maelström Weaver 1.04. The 39 fate targets: gross misses 3 of 39 as before (now a belt under by 3×, a
quarterstaff under by 3×, Apocalypse Spell over by 18× at low confidence); Rapture Roar went from
264 div to 0.075 div (sold at 0.062).

**Limits** (round 13). F1 rests on one unique (Hyrri's Ire) and F2 on one gem (Herald of Ice).

### 9.13 Round 14 (2026-12-16): round 13's review, the last fix wave

**A.** Part Q's interpolated quantile is off again (9.12): the step rule of 8.5 ships, and every
golden and pin it had moved is back at its round-12 value. `TestInterpolatedQuantileWeightlessAnchor`
pins why: a like listing at 10 div and a far one at 0.1 div (D = 3) price 10 by the step rule and
below 1 with the variant. `TestPoolSpread` and the calibration variants stay as measurements; the
calibration baselines `r11` and `round1` turn the variant and A2 off explicitly.

**B.** For an item with a socket above its class's maximum, an aggregator's update during the check
carries the floor of F1 (basis `above`, `priced without its extra socket`, at most low), not only
the final answer.

**C.** The seven mutants that survived round 13's review each have a test that kills them
(a unique's pooled answer from fewer sockets is a floor; the aggregator's floor has a dedicated explanation;
`BetterBound` only for a trade headline; a tablet run whose better listing has other uses; `Sets`
when q falls between two listings; the loose search decides on its count; a gem's higher-level
search that finds one listing ends the gem's searches).

**W1–W4. Texts.**
- The floor and ceiling explanations of F2 and F3 lose their "treat it as …" tail:
  `None is listed with {n} sockets: priced from ones with fewer.` and
  `None is listed at level {L}: priced from higher-level gems.` The aggregator's
  `{Source} prices this item without its extra socket: treat it as a floor.` stays.
- A price inside a bound, caution or confidence reason is `numfmt.Num(v, 2)` and the unit's word:
  `A clearly better item is listed at 3 divine.`, `… sat unsold for 22 h at 1 exalted.`
  (`Amount.String()` and the dry run's numbers do not change). The pool golden's bound and cautions read
  `18 divine`, `0.0051 divine` and `0.015 divine` (round 12: `18.0`, `0.00511`, `0.0153`); no value
  moved.
- A tablet listing's gap names its uses first: `7 fewer uses`, `1 more use`.
- Only when trade supplies the headline and the stronger listing binds, the drop or loose warning
  keeps what was given up and drops
  ` — treat it as a floor`: the live Victory Suit read `no listing has all your stats: priced from ones
  without +27 total to Intelligence — treat it as a floor` under a headline its better listing had
  capped.
- The dry run's fewer-sockets line for a gem reads `(when neither finds one)`.

### 9.14 Round 15 (2026-12-16)

- **B1. Limits.** `Basis` gives the direction. On the chosen trade estimate, `BoundKind` is
  `search` for fewer sockets or a higher gem level, then `better` for a binding stronger listing.
  An aggregator pricing the ordinary version of an extra-socket item gets `aggregator`. The
  explanation in `BoundReason` is shown once alongside the headline. If both trade rules apply,
  the stronger listing still merits a caution. A trade limit cannot change an aggregator's
  warning text. The same rules apply to provisional prices. JSON omits `boundKind` and
  `boundReason` when absent. Debug output prints `bound: <kind>: <sentence>` when present.
- **B2. Fixtures.** Recorded exchange rows use their anonymised listing IDs as keys. Query IDs are
  placeholders. A guard checks the trade fixtures for live identifiers.
- **B3. Command line.** Choose one of `--debug`, `--json` and `--dry-run`. Only `--debug`
  accepts `--crafts`. Incompatible flags print usage and exit with status 2.
- **B4. League.** A cached league list answers immediately. After six hours a background request
  refreshes it with a 20-second timeout and atomic replacement. Only a missing cache requires a wait.
- **B5. Search budget.** Five uncached follow-up searches are allowed per check. If another
  uncached search would be needed, Details explains that a repeat check can continue using the cache.
- **B6. Rate limits.** A failed write of shared rate-limit state falls back to in-memory tracking.
  Report the first error once per check in Details.
- **B7. Cached quotes.** Keep the age of stale data through to the chosen quote. Only the source
  providing the headline can trigger the stale-price caution in §8.6.
- **B8. Unreadable listings.** Decode positions independently, preserving empty positions.
  Count unreadable entries and keep the readable ones. Keep that count alongside any partial-fetch
  note in the query cache and Details, even if a different search supplies the price.
- **B9. Time.** Recalculate fit and ages at `Result.EstimatedAt` so freshness agrees with the
  original check. Use the current time when that timestamp is missing.
- **B10. Searches.** Exact, fallback and ladder requests all require instant buyout. Old cache
  entries with status `available` remain ineligible.
- **B11. Updates and precision.** An error or empty update carries no basis, confidence reason
  or bound. Prices in the search history and exact-match note use two significant digits.
- **B12. Tablet comparisons.** With both remaining-use counts known, scale the displayed match
  by the smaller count divided by the larger. Keep the estimator's use adjustment independent.
- **B13. Calibration.** On the recorded second sample, 441 listings had an estimate and one
  had none. The median estimate divided by the last ask was 1.03. Of 185 listings that disappeared,
  147 (79.5%) fell within a factor of two. Of 256 unchanged listings, ten had an estimate
  exceeding twice the ask. These figures describe this sample only.

| Confidence before seller and spread adjustments | Disappeared within a factor of two | Unchanged with estimate over twice the ask |
| --- | ---: | ---: |
| High | 18 of 22 | 0 of 37 |
| Medium | 41 of 50 | 0 of 46 |
| Low | 88 of 113 | 10 of 173 |

### 9.15 Listed items (2026-12-16)

A copied price note can identify at most one listing in a check. Apply explicit exclusions first.
Before seller selection, search counts or pooling, look for the original amount and currency plus
matching rarity, name, base, positive item level, quality, corruption, sockets and remaining uses.
A rare requires its name. For normal, magic and unique items, compare all visible modifier lines
as well. Ignore line order and differences in whitespace or grouping, keeping duplicate lines.
A plain magic item can match its full type line. Skip stacks and gems.

Without a note, only a fully parsed advanced rare with at least two matching
properties and five distinct numeric explicit or desecrated stat IDs qualifies.
Check every property and every roll, merging by full stat ID and ignoring conditional
Bonded rune lines. Reject unknown IDs and placeholders. Label the exclusion
**exact copy** and set `ownListing.inferred` in JSON. A note takes precedence.

Keep the selected ID out of every later search and craft revaluation for this check, including
cache hits. Leave shared cached listings intact. Expose the listing separately as `OwnListing`.
The overlay shows its original ask and age, and puts it under **Left out** as **this item**.
The optional JSON object `ownListing` gives the price, currency, divine equivalent, timestamp
when known and unsold flag. It omits identifiers. An excluded listing alone yields no trade estimate.

If the listing is at least 12 hours old and its price is at most half the estimate in comparable
units, cap confidence at low and explain why. Recheck against the source chosen for the headline.
The identifier is inferred. A listing outside the fetched sample can be missed, and otherwise
identical copies at the same price can be indistinguishable.

### 9.16 Confidence, local history and listing prices

A fresh outlier is absent from the slope fit and effective model sample count
as well as the price quantiles. The Phoenix Eye fixture has 81 contributing
listings, a slope of 0.668000 and an unchanged headline of 0.162565 divine.

Use each known seller's strongest comparison for confidence. For at least
four units of support, reduce effective support when the ratio of adjusted
price quartiles exceeds two. Divide by one plus the base-two logarithm of
the ratio divided by two. This adjustment can only decrease confidence.
[Pricing](../../pricing.md#how-accurate-it-is) gives the updated measurements,
the sample limitations and the held-out model comparison.

A suggested price range needs at least three independent known sellers
in the comparison or asking-price window, medium or high confidence, no
cautions or bounds and an upper to lower ratio no greater than two. The
headline remains the fair price. Use the existing range endpoints and
floor the low end at one exalted when the rate is known. Omit a flat range.

[History](../../pricing.md#local-estimate-history) stores only a 128-bit
fingerprint, timestamp and unit estimate in divine. The fingerprint uses
the league and parsed item without raw clipboard text, stack sizes or price
note. Serialize updates with a file lock and atomic replacement. History
is descriptive and cannot affect either the estimator or the craft model.
