# Mod value: key mods, trash mods and open slots — design

**Date:** 2026-12-13 · **Status:** decided by Claude in autonomous mode (user: "You are the
designer, stakeholder, tester and implementer"); rulings marked **Call** with their cost.

## Intent

User: "free slots can be more valuable than what would be considered trash mods... e.g.
light radius... Also some would be considered mandatory when comparing e.g. +level to
gems... Can you add this to statistical model and searching for price suggestions?"

Today every mod counts the same. A listing that fills your two open slots with Light Radius
and Life per kill reads as "better" (two extra mods), and in the relaxed search a
`+1 to Level of all Projectile Skills` can fall out of the required group when two other
mods have better tiers — so listings without the gem level price your item.

## Goals

1. **Key mods** (mandatory for comparison): when your item has one, every search requires
   it, and a listing without it (or with a lower roll) is *not comparable* — shown, but
   excluded from the price and the verdict.
2. **Trash mods**: worth less than an empty slot. Never searched; ignored by match %; never
   make a listing "better".
3. **Open slots**: an empty prefix/suffix is worth something (it can still be crafted);
   the comparison weighs open slots on both items.
4. Rules are built in, transparent, and extendable in `config.json`.

Non-goals: per-build valuation, mod-value pricing of individual stats, an ML model, crawling
the trade site for weights.

## Approaches considered

- **A. Curated rules (chosen):** a short built-in list of key and trash mod patterns
  (verified against the 1.0 stat texts), plus config overrides; open slots from affix data
  both sides already carry. Transparent and testable; cost: lists need upkeep, and taste
  differs per build (hence config).
- B. Weights learned from listings: would need mass trade data (forbidden by rate limits/ToS).
- C. Tier-only heuristics (low tier = trash): already used (tier ≥ 6 skipped); misses
  high-tier trash such as T1 Light Radius.

## Rules (package `internal/modvalue`)

Patterns are mod texts with numbers written `#`, matched case-insensitively after
normalising the mod text (numbers, including decimals and signs, → `#`; a leading `+`
dropped from both; whitespace collapsed). `*` matches any run of characters. An optional
`Class: ` prefix limits a pattern to one "Item Class:" value (e.g. `Boots: …`).

Built-in **key** patterns:
- `# to Level of all * Skills`  (every gem-level mod: Spell, Projectile, Melee, Minion,
  Fire/Cold/Lightning/Chaos/Physical Spell, …)
- `Boots: #% increased Movement Speed`

Built-in **trash** patterns:
- `#% increased Light Radius`
- `Gain # Life per enemy killed`, `Gain # Mana per enemy killed`
- `# to Stun Threshold`, `#% increased Stun Threshold`
- `#% * Attribute Requirements` (increased or reduced)
- `# to # Physical Thorns damage`

Config (`~/.config/pricerth/config.json`), all optional:
```json
"mods": {
  "key":    ["#% increased Spirit"],
  "trash":  ["#% increased Elemental Ailment Threshold"],
  "normal": ["Gain # Life per enemy killed"],
  "open_slot_value": 0.5
}
```
`key` and `trash` extend the built-ins; `normal` removes a mod from both (overrides a
built-in). Invalid entries are reported as config warnings and skipped.

Roles: `normal` (weight 1), `key` (weight **2**), `trash` (weight **0**). **Call** — cost:
unit weights ignore roll size and build taste.

**Open slots:** max affixes per item — rare 3 prefixes + 3 suffixes, magic 1 + 1, rare
jewels 2 + 2; other rarities/unknown classes: unknown (no slot logic). **Call** — cost:
wrong caps on exotic classes only affect the slot term.
- Yours: from the advanced copy's `Prefix`/`Suffix` headers (explicit-group mods:
  explicit, fractured, desecrated, crafted). No advanced headers → unknown.
- Theirs: from each listed mod's tier (`P…` prefix, `S…` suffix). Any explicit-group mod
  without a tier side → unknown.
- `open_slot_value` default **0.5** (half a normal mod; trash is 0, so an open slot beats
  trash). **Call** — cost: a heuristic constant.

## Searching

In `trade` stat filter selection (strict search and the relaxed retry):
- A **key** mod always goes to the "and" group, never counts against `MaxRequired` /
  `RelaxedMaxRequired`, and always uses the strict factor (`StatMinFactor` 0.9, rounded:
  exact for gem levels 1–5) — also in the relaxed retry.
- A **trash** mod is never a filter (recorded in `StatSummary.Skipped` with reason
  `trash`), so the count group's ⌈2n/3⌉ is over valuable mods only.
- A key mod that matches no trade stat cannot be required: warning
  `could not require "<text>" in the search` (comparison still enforces it).

## Comparison (the statistical model)

`price.Compare(mine, theirs)` gains, using each `ItemMod.Role` and the slot counts:
- **Match** = weighted mean closeness over non-trash ModDiffs (key 2, normal 1); trash on
  either side is ignored. 1 when nothing remains.
- **Score** (theirs vs yours, positive = theirs better): for each non-trash ModDiff, pair
  better +w, worse −w, same 0; extra +w; missing −w. Plus slots:
  `open_slot_value × (theirOpen − yourOpen)` when both are known.
- **Incomparable**: you have a key mod and theirs lacks it, or theirs rolls it below
  0.9 × yours (the search's factor). `Reason` = your key mod's text.
- **Direction()**: −1 when Incomparable; else +1 when Score > 0.25, −1 when Score < −0.25,
  else 0. **Call** — cost: a dead-band constant.
- Counts (`Better/Worse/Missing/Extra`) exclude trash; `Trash` counts theirs' trash mods.

## Estimate

Before the median, a listing whose comparison with your item is Incomparable gets status
`incomparable` and is excluded like bait (needs `Result.Mine` and the listing's item;
otherwise unchanged). If every listing is incomparable, the source has no estimate and
notes `no listings with <key mod text>`. The verdict line/summary count only comparable
listings (they already use `Direction()`).

## Overlay (UX)

- Listing rows: incomparable → dim, match cell `✗` (red), no arrow, tag `no key mod`.
- Tooltip: a red first line `✗ lacks <key mod text> — not comparable` when Incomparable;
  mod tags `key` (amber) and `trash` (dim, struck through); a slots line
  `open slots: yours 1P 1S · theirs 0P 0S` when both are known; the summary counts trash:
  `44% match · vs yours: 1 better · 2 missing · 3 extra · 1 trash`.
- Verdict/summary lines unchanged in copy; they use the new Direction.

## Left to the builders

Pattern normalisation details, where the rules are threaded (Deps), test fixtures, layout.
