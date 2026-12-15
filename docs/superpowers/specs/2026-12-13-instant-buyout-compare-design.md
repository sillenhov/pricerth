# Instant-buyout items only; hover a listing to compare it with yours — design

Date: 2026-12-13. Follows `2026-12-13-overlay-listings-units-design.md`.
Decided by Claude (the user asked Claude to act as designer); **Call:** marks rulings.

## Why

User: "only go in search items that can be bought out instantly in their hideout... no
old style listings... also I would like to be able to see the item in the listing by
hovering it... and a comparison with mine with the differences clear". Clarified: "for
currency fine... but i meant items" — the bulk currency exchange stays as it is.

## Goals

1. Item searches use only instant-buyout listings (trade status `securable`): no
   fallback to `available` (old-style, whisper-to-buy) listings, also not for the relaxed
   retry. Currency (bulk exchange, poe.ninja, poe2scout) is unchanged.
2. Hovering a listing in the listings view shows that item and how it differs from the
   user's item: properties and every mod, yours → theirs, higher in green, lower in red,
   mods only on one side marked.

## Non-goals

- Value judgement beyond "higher is better" per line (no mod weights). **Call** — cost:
  a line where lower is better (rare on gear) shows the wrong colour.
- Comparing bulk-exchange offers (they have no item).
- Fetching anything extra: the trade fetch already returns the full item.

## Behaviour

### Instant buyout only (backend)

- `search()` no longer repeats a securable search with `available`; the relaxed retry is
  securable only. With no securable listings the trade row has no price and its note is
  `no instant-buyout listings`. Cached results whose status is `available` (from the
  previous version) are ignored. Uniques still fall back to poe.ninja / poe2scout.

### Item details (backend)

- Every trade `Listing` carries `Item *ItemSummary` built from the fetch result: name,
  base type, rarity, item level, quality, corrupted, numeric properties (labels with the
  trade markup removed: `[EnergyShield|Energy Shield]` → `Energy Shield`; ranges
  averaged; several elemental ranges summed), derived DPS (`Physical DPS` = Physical
  Damage × APS, `Elemental DPS` = Elemental Damage × APS, `Total DPS` = sum) when the
  item has `Attacks per Second`, and mods from every `*Mods` array (entries are objects
  `{description, domain, hash, mods:[{tier,...}]}`; accept plain strings too, taking the
  stat id from `extended.hashes` by index). `StatID` = the hash without its `stat.`
  prefix. `Value` comes from the stats matcher run on the markup-free text (same
  semantics as the user's mods); when the matcher's id differs from the hash, the
  average of the numbers in the text. `Tier` from the first `mods[].tier`.
- `Result.Mine` summarises the user's item the same way from the parsed item: mods with
  the matcher's id and value, tier `P<n>` / `S<n>` from the advanced copy's
  prefix/suffix tier, properties from `parser.Item.Properties` plus the same derived DPS.
- Cached results keep `Item`.

### Comparison (backend, `price.Compare`)

- Props: `Item Level` and `Quality` (each when either item has it), then every property
  either item has (the user's order, then the listed item's). Both → `same` (equal
  within 1e-9) / `better` (theirs higher) / `worse`; only the user's → `missing`; only
  theirs → `extra`.
- Mods pair by key: domain group + stat id without its domain prefix. Group `explicit`
  covers explicit, fractured, desecrated and crafted; implicit, rune, enchant and skill
  are their own groups. A mod without a stat id keys on its text with every number
  replaced by `#`, lower-cased. Each of the user's mods, in order, takes the first unused
  listed mod with its key (`same`/`better`/`worse` by Value, Delta = theirs − mine) or is
  `missing`; leftover listed mods follow in order as `extra`. Counts over mods.
- `Compare(nil, x)` or `Compare(x, nil)` returns an empty Comparison.

### Hover tooltip (UX)

- A listing row whose entry has an `Item` shows a tooltip on hover (GTK tooltip with
  custom content, ≤ 480 px wide):
  1. Their item: name in rarity colour and base; `ilvl 82 · 20% quality · Corrupted`;
     `<price> · <age> · <seller>`.
  2. With `Result.Mine`: `vs yours: 3 better · 1 worse · 2 missing · 1 extra` (zero
     parts left out; all zero → `same as yours`).
  3. Properties: label · yours · theirs; theirs green when better, red when worse,
     `—` when a side lacks it.
  4. Mods, one per line: the text (theirs; the user's own for `missing`, dimmed) with
     tags for non-explicit domains and tiers, and on the right `74 → 81 (+7)`; `extra`
     tagged `only theirs`, `missing` tagged `not on theirs`.
  Without `Result.Mine`: their properties and mods, no comparison colours.
- Rows without an `Item` (bulk exchange, old cache) have no tooltip.

## Contract (written by the controller; frozen)

`internal/price/result.go`: `Listing.Item`, `ItemSummary`, `ItemProp`, `ItemMod`,
`PropPhysicalDPS/PropElementalDPS/PropTotalDPS`, `DiffKind` + constants, `PropDiff`,
`ModDiff`, `Comparison`, `Result.Mine`; `internal/price/compare.go`:
`func Compare(mine, theirs *ItemSummary) Comparison` (stub until the backend task).

## Iteration 2 (same day): listings readable at a glance, match %

User: "It should be easier at a glance... to tell... now it is one row with all that slop...
add match % for the list".

### Listing row (UX)

- Columns, in order: price in the display unit (bold, right-aligned) · match % · arrow ·
  age (dim). A small dim header row above the list: `price  match  age`.
- Match % = `Comparison.Match` rounded to a whole percent, coloured: ≥ 80 % green,
  50–79 % amber, < 50 % red. Arrow from `Comparison.Direction()`: `▲` better than yours,
  `▼` worse than yours, `=` about even (plain text colour).
- Seller and "listed as" text leave the row; the hover tooltip header shows them
  (`listed as 100 Exalted Orb` only when listed in another currency than shown).
- Bait / dup / unpriced rows keep their dimming and tags. Without `Result.Mine` or an
  entry `Item`: no match or arrow (blank cells). Bulk-exchange offers: price · `1,200 in
  stock` · age.
- Tooltip summary line starts with the match: `92% match · vs yours: 3 better · 1 worse`.

### Match and direction (backend, `price.Compare`)

- `Comparison.Match` (0..1): mean over every ModDiff of its closeness — a pair:
  min(|a|,|b|)/max(|a|,|b|) of the two Values, 1 when both are 0, 0 when their signs
  differ; `missing` and `extra`: 0. 1 when neither item has mods. **Call:** mods only,
  equal weights — cost: a listing with the same mods but far better defences/DPS reads
  as a high match.
- `Comparison.Direction()`: +1 when Better+Extra > Worse+Missing, −1 when less, else 0.
  **Call** — cost: counts ignore how big each difference is.

### Visual checks without the desktop

uidemo gets `-png PATH`: once the final result is shown (with `-listings` / `-tooltip`),
it renders its window content to PNG and exits. Run it only under GTK's broadway backend
with Hyprland unreachable (`scratchpad/scripts/bwpng.sh`), so nothing appears on or
takes focus from the user's desktop.

### Iteration 2b (controller test on live data)

Live render of the user's Dire Nail ring (4 explicit mods): all 9 listings ▲ with 38–59 %
match — correct (every cheap listing carries 6 explicits), but the overlay never says what
that means. Changes:

- **Verdict line** under `Listings (N) ▾`, when `Result.Mine` is set and at least 3 used
  (non-bait, non-dup) listings have an item: `vs yours: 7 ▲ better · 0 ▼ worse · 0 = even`
  (zero groups kept, so the line has a fixed shape). When ≥ 75 % of those are better,
  append ` — yours likely under <cheapest used price>`; when ≥ 75 % are worse, append
  ` — yours likely over <dearest used price>` (prices in the display unit). **Call** —
  cost: a heuristic, not a model; mods are unweighted.
- **Same mods** in the tooltip show their values neutrally (`18 → 18`), so "same" is
  distinguishable from a line without a counterpart.
- **Exchange header** reads `price  stock  age` when the rows are bulk-exchange offers.
- **`-png` guard**: refuse (stderr message, exit/close without rendering) unless
  `GDK_BACKEND=broadway`, so a stray run can never open a window on the desktop.
  `pricerth check` gets hidden `--png PATH` / `--tooltip N` flags (controller, main.go)
  for rendering a real price check off-screen.
- **Verdict visible without expanding** (controller, after the live render): when the verdict
  has a suffix (≥ 75 % one way), show it also in the summary under the headline/range line,
  amber, as `most listings beat yours — likely under 2.00 divine` /
  `yours beats most listings — likely over 10.0 divine`, so it is seen at a glance with the
  listings collapsed (the default) and explains why the headline may be too high or low.
  **Call** — the headline itself stays the listing median; cost: two numbers on screen.

## Bug (user, in game): "can't open listings" on an inventory item

Reproduced live (Doom Brand quiver in the inventory, cursor 2383,869 on DP-1 2560×1440):
the overlay opens at (1950,869) 433×373 with `Listings (20) ▸`. Pressing **L** works (the
overlay keeps keyboard focus even after a real mouse move off it). **Clicking** the toggle
cannot work: the window grows to 437×671, `placeAtCursor` no longer fits it below the
cursor and flips it above (y = 869 − 671 = 198), so the cursor that clicked (≈2000,1130)
ends ~260 px below the window and `watchMouse` closes it on the next tick. Affects every
item in the lower half of the screen — the whole inventory.

Fix (UX):
- **Sticky placement after the result:** once the final result has been placed, later size
  changes (listings toggle, unit switch) keep the window's current top-left and only clamp
  it into the monitor (`clampInto`), never re-flip around the cursor. Growing then moves
  the window up only as much as the screen needs, so the old rectangle stays inside the
  new one and the clicked toggle stays under the cursor. Before the final result the
  window still follows `placeAtCursor`.
- **Never close because the window moved:** `watchMouse` closes only when the cursor itself
  moved since the previous tick (a window moving away from a still cursor is not "moving
  away"), and for 1.5 s after a placer move the previous rectangle also counts as inside.
- **Hidden rows hint:** when the scrolled listings have rows below the fold, show a dim
  last line `scroll for N more` (or equivalent) so the 8 "above" rows are discoverable.
- Regression test with the live numbers: area 2560×1440, cursor (2383,869), collapsed
  433×373 → expanded 437×671: the expanded window contains (2000,1130) and
  `shouldClose` is false for a still cursor.
