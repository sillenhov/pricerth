# Craft advisor — design

Date: 2026-12-16. Game: Path of Exile 2 1.0 ("Conquerors of Wraeclast").

## Reading a recommendation

The overlay leads with the verdict and restrictions. It then groups the expected net
profit, probability of profit and probability that the item's value drops. These are
different risks. Costs and before-and-after values follow. Hover a step for the
outcomes. On short screens, scroll the advice while the price and actions stay visible.
The renderer identifies summary facts for the overlay and keeps the command-line order.

## Inputs
- the brief (`design-brief.md`) and the user's additions;
- rulings 1 (`sdd7/craft-rulings.md`) and rulings 2 (`sdd8/craft-rulings-2.md`; it wins where they differ);
- the crafting reference `mechanics-1.0.md`. It is copied into the repo as `docs/reference/crafting-mechanics-1.0.md` with the corrections of §14. "§x.y" below means a section of it.
- the estimator (`2026-12-15-hard-stat-fallback-design.md` §8, now in `internal/price/{value,pool,compare}.go`);
- the overlay redesign (`2026-12-16-overlay-redesign-design.md` §5, §6.5, §7.2, §7.3, §8);
- the engine: POE2 How To Craft, commit `9ff1ada`, read-only clone in the scratchpad, and the wrapper brief `sdd8/htc-brief.md`.

## Revision 3 (2026-12-16): built on the POE2 How To Craft engine

1. **Engine.** Pools, weights, family exclusion, currency floors, omen constraints and exact odds come from the upstream engine. It runs unmodified inside goja, behind `internal/htc` (rulings 2).
   - Deleted from this design: our RePoE pool layer `internal/moddata` (download, cache, trim, pool building, tier ranking, exclusion groups, the minimum-level tables), the curated target list, the per-target comps searches, and the evidence prior.
2. **Expected value.** The advice is now an expected value over the engine's outcome distribution. Every outcome is valued by the price estimator on the item as it would be afterwards (§6). This supersedes Revision 1's "no odds" rule (rulings 2.4).
3. **Desecration.** It gets offer chances only: lower bounds, marked rough, never an expected value (§4.4).
4. **Steps.** Version 1 evaluates these (§4.3):
   - from the engine: Exalted, Chaos (with Whittling or Erasure), Annulment (with the side omens), Perfect and corrupted Essences and Alloys (with Crystallisation), and Desecration (with Necromancy);
   - our own rules: Omen of Light, Divine Orb (valued by sampled rerolls), Reforge (listed, not valued) and quality (a note).
5. **Scope.** Rare items only. Magic and normal items get a one-line verdict.
6. **Verdict.** The rules of rulings 1 §B, restated for expected value, are in §6.5.
7. **Overlay.** The tree already has the Crafts panel contract: `ui.CraftsFunc`, `ui.CraftAdvice` and `ui.CraftLine`. `craft.Line` mirrors `ui.CraftLine` and adds `Details` for the hover tooltip. A step row's right column now carries the expected result after cost, coloured; the cost becomes the first detail line (§9.2, §10). The `target` kind is gone.
8. **Licence.** AGPL-3.0 code and data stay in `internal/htc`, and the README gets a note (§12).
9. **Reference corrections** are in §14. Engine-versus-reference disagreements are in §4.7.
10. **Plan.** The plan is reduced to a note and two stubs. It is re-planned after `sdd8/htc-report.md` exists.
11. **Presentation (coordinator, after the overlay review).** The panel is an itemised slip (overlay §7.3): the
    verdict step's numbers are label/value facts, every other step is one row with one figure, and a step
    that cannot be used is a row with a short reason. §9 and §10 below are written for that layout. Two
    numbers were added for "what the potential value would be": the value after the most likely gain, and
    the value one result in twenty reaches (§6.3). The advisor hands over its first-pass advice before its
    searches, so the panel is not empty while they run (§6.2).

## Revision 4 (2026-12-16): aligned with the built `internal/htc` and the plan's package boundaries

Round 5 renamed `craft.MaxSearches` (item 14, the budget of 5 targeted searches) `craft.MaxTargetedSearches`.

The wrapper exists. Its API is `sdd8/htc-report.md` §2 as changed by fix round 1 (`sdd8/htc-fix-1-brief.md`). No rule changed. One string was added (item 16); item 15 settles where an existing string applies (`not confirmed here` for an R13 Divine with net > 0, the singular of line 10). These changed.

Forced by the `htc` API:
1. **Calls** (§4.1). `Engine.Read(*parser.Item)`. `Steps` evaluates every table in one batch (61 tables, 0.46 s on the ring) and caches them on the `htc.Item`; `Outcomes` reads that cache and refuses a step outside the item's catalogue (`ErrUnknownStep`). Engine calls take no context, so `craft` checks cancellation between calls. Budgets (fix round 1): 3 s for the batch (`DefaultBudget`); after a batch timeout, 500 ms per step up to 6 s in all.
2. **What stops advice** (§4.2) is read from the `htc.Item`: `Craftable()`'s `*htc.RefusalError`, `Advanced`, `Unresolved`, `Ambiguous`, `UnreadEffects`, `BaseID`, and the parser's new `Item.Dropped` lines. 28 of 250 real advanced rares (11%) are refused, all for gaps in the 1.0.0 data.
3. **Crafted modifiers** (§4.2, §6.1). A `Crafted` header is settled by its roll among the essence modifiers. Its `Placed.Tier` and `TierName` are the header's; the essence's name is `Placed.Essence`. An essence `Roll` carries the game's tier and name only when exactly one ordinary modifier has the same template and ranges; otherwise `Tier` 0 and `TierName` "" (not known), and `Roll.Essence` names the essence.
4. **Steps** (§4.3) are `htc.Step{Currency, Strength, Omen, Variant, Name, OmenName}`. `htc` also lists boss-omen bones, the Abyss and Breach essences and its own Omen of Light step; `craft` drops them.
5. **Withheld steps** (§4.3, §4.7 D8). The "outcomes sum to 1" gate is `htc`'s (N2): such a step is withheld as `ErrInconsistent`. Two more cases are withheld that way: a Perfect Chaos Orb whose floor leaves some freed items nothing to add (Dire Nail: ΣP = 0.5), and boss-omen bones below item level 65. A table that throws is `ErrInconsistent` too; a table that runs out of time is `ErrTimeout`. Only `ErrTimeout` becomes a row (`took too long`, §11); the others are listed by `--debug` only.
6. **Distributions** (§4.3, §4.4, §4.6): `Distribution.Exclusive`, `Offers` (3) and `Assumed` (the narrow rule, N4). The desecration bound uses `Offers`.
7. **Rules** (§5). R8's limit is `htc.Item.MaxCrafted` (Astrid's Creativity applied by `htc`). R14 reads `Placed.ItemLevel` and the flags over `Item.Mods`. R6 stays `craft`'s: `htc` applies Serle's Triumph (4 suffixes, `Item.Runes` has `serles-triumph`) and keeps `LimitsCertain` true, so `craft` tests `Item.Runes` itself.
8. **Removal** (§6.1). `Outcome.Removed` indexes `htc.Item.Mods`; the lines removed are the parser mods with that `Placed.Header`. Slices `htc` hands out are copies.
9. **Timeouts** (§11) are per step: a step `htc` withholds with `ErrTimeout` is a variant whose right text is `took too long`.
10. **`--crafts`** (§10) also prints the withheld steps and the refusal reasons.

Forced by the plan's package boundaries (`craft` does not import `price`; one number package):
11. **Types** (§7). `craft` defines `Valuer` (Value, Search, Cost, Replaceable), `Valuation`, `Confidence` and an `Engine` interface that `*htc.Engine` satisfies. `Inputs.Item` replaces `Inputs.Result`; `Advise` returns `(*Advice, error)`. `Step` and `Advice` carry codes and numbers, and `Render` builds every §9 string. `main` adapts `price.Revaluer` to `craft.Valuer`.
12. **Not-valued reasons** (§6.1) for local and unmatched lines come from `Valuation.Unpriced`: `price` compares the hypothetical with the checked item. The replaceable-modifier test (§5) runs in `price` (`Revaluer.Replaceable`).
13. **Money** (§6.3, §8, §9) is formatted by `internal/numfmt` (overlay §5): values and nets with 2 significant digits, costs with 3, trailing zeros dropped. Sketch 2's "1.10 div" and "0.90 div" become "1.1 div" and "0.9 div". Comparisons use that precision.
14. **Searches** (§6.2). `Search` takes a `wait` callback for the rate-limit status line. The budget of 5 is `craft.MaxSearches`; `price.MaxAdviceSearches` guards it again.

Clarifications:
15. The variant shown for a group (§6.5) is the group's best case (coordinator ruling after fix round 1, replacing the earlier "largest net among the variants valued well enough, even when negative"): (1) if a variant qualifies (§6.5 conditions 1–5, Revision 6 rule 2), the qualifying one with the largest net; (2) otherwise the largest net among all variants that have a value (valued, with a known cost), whatever their confidence, a tie going to the cheaper; the row is then placed and labelled by its own state (Revision 6 rule 3: a usable net under `Gains` or `Loses` by its sign, a rough gain with `{+net}, rough`, everything else under `Could not be valued` with its reason), so a certain small loss does not hide an uncertain gain; (2a) if no variant has a value and a known cost, a valued one whose price is unknown: the first in engine order, the plain step before its omen variants, since without a cost a larger expected value does not make a variant better (fix round 2, m2; micro-round 2); (3) if no variant has a value, the cheapest with a known cost. V13's `{n} modifier(s)` is written `1 modifier` or `{n} modifiers`. A Divine Orb under R13 is placed by its net like any valued step when the net is ≤ 0 (sketch 1); with `net − 2·SE > 0` it sits under `Could not be valued` with the right text `not confirmed here` (§9.2), so no row under `Also gains` (`Also profitable on average` since Revision 8) outranks the verdict; with a net above 0 but within 2·SE it is `too close to call` (round 7, I2). A Divine reroll rewrites each mod's numbers in order (§6.4). For a step that only removes (annulment, Light), `{n}` in `{k} outcomes from {n} modifiers.` counts the modifiers it can remove, and that line is written in the singular for 1 (`1 outcome from 1 modifier.`), like V13. `Advice.Class` (the item class, lower case) carries the class into `Render` for the Reforge title note of §5. The Divine Orb has no line 9: its 200 samples are not outcomes with a most likely one.

Coordinator rulings (fix round 1 and the overlay):
16. **Essence tier not known** (§6.1, §9.3). When the added essence roll has `Tier` 0, the hypothetical item gets a crafted header without name and tier, the estimator applies its unknown-tier factor (0.4), and the step's lines say so: `Tier not known: the game's tier for this essence modifier is not in the data, so it is valued as an unknown tier.`
17. **Overlay** (§10). The Crafts panel shows `{n} more below` when lines are hidden (the overlay's string), and every amount follows overlay §5 through `numfmt` (`1.1 div`, `0.9 div`).

## Revision 5 (2026-12-16): an outcome is valued as a ratio of the item's price

Round 5 renamed `craft.MaxSearches` (item 1) `craft.MaxTargetedSearches`, and this `Inputs.MaxSearches` `Inputs.TargetedSearches`.

**Found by the first live run** (the user's ring: 6.00 divine, medium confidence, 10 near listings).
§6.2 valued each outcome by comparing the check's listings again with the changed item and running the
pool estimator on them. On that ring: removing its most valuable modifier (rarity, 2.55 of its 6.1 value
units) read **7.9 divine**; an Orb of Annulment "ends worth more than now 50 %"; a Greater Chaos Orb
"+2.1 div on average". Every one of those is wrong in direction. All were labelled rough estimates and
none became a recommendation, but a panel that says removing the best modifier raises the price cannot
be trusted on anything.

Why it fails. The pool was gathered to resemble the item, so for a changed item (1) every listing is far
away and the weights collapse onto whichever asks happen to be nearest; (2) the pool's fitted slope is
flat (0.08: the listings are all alike) and a correction is bounded at a factor of two, so losing a
modifier costs almost nothing; (3) the cap at the cheapest equal listing no longer applies. The estimate
of the changed item is then independent noise of ± 30 %, larger than most effects it should measure. The
five targeted searches added one listing in all: a hypothetical item is a rare combination.

**Rule** (replaces §6.2's estimating and its targeted searches; `price.Revaluer.Value`):

    V(h) = V0 × 10^(b × Δu)

- **V0**: the check's pool estimate of the item, as before.
- **Δu**: the value units h has more (+) or fewer (−) than the checked item: `Surplus − Deficit` of h
  compared with the checked item exactly as a listing is compared with it (estimator spec 8.3: per stat
  `units × clamp(theirs / yours − 1, −1, 1)`; a stat only h has at its units; open slots at the slot
  value). So a higher roll or one more useful modifier always raises the value, and a removed modifier
  always lowers it unless it was worth less than the slot it frees. A tier change at the same roll is
  no change: buyers see the roll (the tier sets what a line's units are, estimator spec 8.2).
- **b**: what this market pays per value unit, in log₁₀ price:
  `b = (n × b_fit + SlopePriorWeight × SlopeThin) / (n + SlopePriorWeight)`, `SlopePriorWeight = 8`,
  where `b_fit` is the pool's fitted slope over its n compared listings (estimator spec 8.5, clamped as
  there) and `SlopeThin = 0.25` the typical one; `b = SlopeThin` when the pool cannot fit a slope.
  Since round 5b the result is clamped to `[HypSlopeMin 0.15, HypSlopeMax 0.75]`: on the steepest
  recorded pool (fitted 1.0) freeing a slot worth 0.07 units more than its line read +62 %; no market
  makes a changed item worth that much per unit (estimator spec 9.6).
- **Low, High**: `V0 × 10^((b / HypSlopeSpread) × Δu)` and `V0 × 10^((b × HypSlopeSpread) × Δu)`,
  the smaller one as Low (`HypSlopeSpread = 2`): the slope is the uncertain part, so the range is the
  value at half and at twice the slope.
- **Confidence**: the check's own, and at most medium: a ratio is a model, not a listing. Support and
  Listings are the check's.
- `V(checked item) = V0` exactly. What cannot be valued (§6.1, `Unpriced`) is unchanged.

Evidence that units predict prices, and which slope does it best: the 27 live pools with 12 or more
compared listings, each split in halves 40 times; a listing's log₁₀ price predicted from the other half's
mean and slope. Mean squared error: 0.325 without the units (b = 0); 0.264 with the fitted slope; 0.265
with 0.25 for every pool; **0.248 with the slope above** (0.249 with a prior weight of 20; 0.253 with
max(fit, 0.25)). Within a pool the units explain a median of 20 % of the variance of the asks: a rough
model, which is why the verdict needs the guard below.
These figures are from the first run, whose script was not kept. The re-run for round 5b
(`proto/heldout_slope.py` in the session's scratch files: the same 27 pools, 861 listings, random halves
40 times, x = surplus − deficit as the rule uses it) gives 0.319 without the units, 0.241 with 0.25 for
every pool, 0.205 with the fitted slope, **0.2005 with the slope above** and 0.2010 with the clamp: the
same order. Those are the figures of estimator spec 9.6.

**What follows from it.**
1. **No targeted searches.** `craft.Inputs.MaxSearches` (new; 0 = none, at most `craft.MaxSearches`)
   says how many the advisor may run; pricerth passes 0, so pressing S sends no trade search and the
   first-pass advice is the advice. V15 (`Best so far`) is then never shown. `Valuer.Search`,
   `price.Revaluer.Search` and the ranking of §6.2 stay for a later "check this outcome on the trade
   site" action.
2. **The guarded net** (§6.3, §6.5 condition 3) is the net with *every* valued outcome at its
   `Valuation.Low` (a gain at half the slope, a loss at twice the slope); low-confidence outcomes are
   additionally never above V0, and stand-ins are as before. A step is the best next step only if it
   still gains then.
3. **Step confidence** (§6.3) is computed as before; with ratio values every valued outcome carries the
   check's confidence capped at medium, so no step reads high.
4. **Strings.**
   - §9.4, the line under the rows: `Values are this item's price, scaled by what its modifiers are
     worth after the craft.` (was: "Values come from the listings found for this item, compared again
     as if the craft had happened.")
   - §9.3, the rough-estimate line: `Rough estimate: the price of the item itself is a rough guide.`
     when V0's confidence is low; `Rough estimate: the gain depends on what buyers pay for each
     modifier.` when the guarded net is not above 0. (Was: "Rough estimate: few listings are like some
     outcomes.")
   - `--debug`: the `--- searches ---` section prints `none` when no search ran, and a new line after
     the verdict block: `value model: {b} per unit ({n} listings, fitted {b_fit}); now {V0}`
     (`fitted none` when the pool cannot fit a slope).
5. README: the Craft advice section says that values are the item's price scaled by its modifiers'
   worth and that pressing S sends no trade search.

**Cost of this ruling.** A modifier the market pays far more for than its role and tier say (or far
less) is mis-valued by the same factor in every outcome that has it; the role lists in `config.json`
are the user's lever. What a listing-based value could show and this cannot — that a particular
combination sells for a premium — is given up until the "check this outcome" action exists.

## Revision 6 (2026-12-16): the verdict no longer hinges on the price's confidence

Revision 8 renames these texts; the names below are the ones in use before it.

**Why.** With Revision 5 every outcome carries the check's confidence, and most rare items are checked at
low confidence. The old condition 3 of §6.5 (V0 and the step at medium or high confidence) therefore
ended almost every advice at V9, although under the ratio model the *direction* of a step does not
depend on V0 at all: values scale with it, only the cost does not. Measured accuracy of the price is
also about the same at every level (the sale price is within 2× in about 4 of 5 cases at low, medium
and high confidence; estimator spec 9.4). So the guard is on the numbers, not on the label.

**Rules** (replace §6.3 "step confidence", §6.5 condition 3, the grouping of §9.4 and §9.3 line 13):

1. **Guarded net** of a step with a known cost: `PriceGuard × (EV_low − V0) − C`, `PriceGuard = 0.5`.
   `EV_low` is the expected value with every valued outcome at its `Valuation.Low` (a gain at half the
   slope, a loss at twice the slope) and every unvalued outcome at its stand-in (§6.3). It asks: does
   the step still pay if buyers pay half as much per modifier as estimated *and* the item is worth half
   the estimate? Confidence levels no longer enter (the clause "low-confidence outcomes at min(Low, V0)"
   is dropped).
2. **Best next step** (§6.5): exact odds; known cost; U ≤ 10 %; no unconfirmed rule; net > 0; guarded
   net > 0 (both compared as printed). V0's confidence and the step's are not conditions.
3. **Groups** (§9.4), by what is known about the step:
   - `Also gains on average, after cost` (`Gains on average, after cost` when there is no verdict step):
     every step with a value, a known cost, exact odds, U ≤ 10 % and net > 0, largest net first. Right
     text `{+net}` when the guarded net is above 0, else `{+net}, rough`. A Divine Orb under R13 stays
     `not confirmed here` under `Could not be valued`.
   - `Loses on average, after cost`: the same kind of step with net ≤ 0, smallest loss first; right
     text `{−net}`.
   - `Could not be valued`: steps without a usable net — an unknown cost (`price unknown`), rough odds
     (`rough odds`), U > 10 % (right text `{U} not valued`, e.g. `34% not valued`), not valued at all
     (the short reason), R13.
   - `Cannot be used on this item`: as before.
4. **Verdicts**: V6 as rule 2. Otherwise, when some step has net > 0 (a rough gain), or no step has a
   usable net at all: V9. Otherwise V7 when nothing is under `Could not be valued`, else V8.
5. **Lines.** §9.3 line 13 has one text, on steps with net > 0 whose guarded net is not above 0:
   `Rough estimate: the gain does not clearly cover the cost at what buyers may pay for each modifier.`
   The line about the item's own price is gone; instead, when V0's confidence is low, one note is added
   before the two notes of §9.4: `This item's price is a low-confidence estimate; gains and losses scale with it.`
6. `Step.Confidence` (by influence) is kept for `--debug` only.

**Unknown base.** `htc.Item` gains `ClassKnown` (the data has at least one base of the item's class).
With `BaseID == ""`: V12 when the class is not known; otherwise V13 with the new reason
`the crafting data has no base named {base}`.

**Cost of this ruling.** A step can be recommended on an item whose price estimate is wrong; the guard
(half the slope, half the price) bounds that, and what is risked is the step's cost, which is shown.

## Revision 7 (2026-12-16): a thin pool is widened before crafts are valued

**Found live** (the user's ring again, on the round-5b build): the exact search found nothing, the near
search found 10 listings and priced the item, so the check stopped there, as it should. Ten listings
that all have every stat of the item cannot say what one stat is worth: the pool fits 0.08, the shrunk
slope falls to the floor (0.15), and every outcome is squeezed towards the price (annulling a modifier
reads 6 → 4.8 div; on the recorded 51-listing pool of the same ring, fitted 0.67, it reads 6 → 2–4 div,
which is what the market showed by hand). The ratio rule was validated on pools of 12 listings or more;
8 of the 39 live checks of the evaluation ended below 8. Those are the items with rare stat
combinations, where advice matters most.

**Rule.** Before valuing, when the pool has no fitted slope or fewer than `price.WidenBelow = 12`
compared listings, the advisor asks the valuer to widen the pool: `price.Revaluer.Widen` sends the
ladder's next searches that the check did not send (near, then without the stat that adds least, then
without the two that add least; at most `price.MaxWidenSearches = 2`, under the same rate-limit rules
as a ladder search, stopping as soon as the pool is no longer thin). The added listings change only
the slope: **V0 stays the check's estimate**, so "Worth now" is always the price the overlay shows (with its `under` or `over` when that price is a bound, Revision 9).
A search that cannot be sent in time is skipped and the advice goes on with the thin model.

**What follows.**
1. Pressing S sends at most two trade searches, and only for a thin pool (about one check in four).
   `craft.Inputs.MaxSearches` now bounds these widening searches (pricerth passes 2); the targeted
   searches of §6.2 stay unused.
   Renamed `Inputs.Widen` in round 7; the bound is price's `MaxWidenSearches`.
2. Progress line `Looking at more listings to learn what each modifier is worth…`, shown only when the
   pool is thin and a search can be sent (round 7, m1).
3. `--debug`: the `--- searches ---` section lists each widening search with what it found and added;
   the `value model:` line is the model after widening.
4. README: the sentence "Pressing S sends no trade search" becomes the rule above.

**Cost.** One or two searches and one to two seconds on S for thin pools; a wider pool can also fit a
steeper slope than the item's own market has, which the clamp and the guard bound.

## Revision 8 (2026-12-16): rough odds are measured, and the panel says "profit"

**Rough odds.** A step's odds are rough when more than `RoughShare = 0.20` of its draw rests on
weights that are not published (`htc.Distribution.AssumedShare`), or when the engine's table is
not exclusive. At or below that share the odds count as exact for every rule of this document
(the best step, the groups, the right-hand texts), and the step's details say how much is
estimated: "About {n}% of these odds rest on estimated weights." — printed when the share
rounds to 1 % or more, n in whole percent.

Why 0.20: with a share s of the draw unknown, every printed chance can be off by about s of
itself, and the estimated profit by about s of the gain; the best step must already keep a
profit after `PriceGuard` halves the gain. Measured on 164 real items with an open slot: belts
carry 0.17–0.20 (one prefix of five to seven has no published weight), quarterstaves 0.15,
gloves, foci and sceptres under 0.07, and seven classes nothing; these count as exact. A
weapon's open suffix carries 0.25 and more (3 of 14 suffix modifiers have no published weight) and
stays rough; a wand's or staff's plain Exalted Orb carries 0.34–0.53 and stays rough; with a level
floor the share can fall under the limit (0.19 measured for a Greater Exalted Orb on one wand). A
desecration stays as it is.

Cost if wrong: a recommended step's chances and profit are off by up to a fifth.

**Profit.** The user's word: profit is the net (average worth after − worth now − cost), and "a
profit" is "ends worth more than now plus the cost". Nothing computed changes. The texts (left: before
Revision 8; right: now):

| Today | New |
|---|---|
| `Gain on average, after cost` (the line of the best-step block) | `Estimated profit` |
| `Ends worth more than now plus the cost` | `Chance of a profit` |
| `Ends worth more than now` (cost unknown) | `Chance it ends worth more` |
| `Ends worth less than now` | `Chance it ends worth less` |
| `Ends with a modifier buyers ignore` | `Chance of a modifier buyers ignore` |
| group `Also gains on average, after cost` | `Also profitable on average` |
| group `Gains on average, after cost` | `Profitable on average` |
| group `Loses on average, after cost` | `Loses on average` |
| `Leave it as it is: no step gains more than it costs on average.` | `Leave it as it is: no step makes a profit on average.` |
| `Leave it as it is: no step that could be valued gains more than it costs.` | `Leave it as it is: no step that could be valued makes a profit on average.` |
| `No outcome gains more than the cost.` | `No outcome makes a profit.` |
| `At least one offer gains more than the cost` | `At least one offer makes a profit` |
| `an offer gains more than the cost in at least ` (and its sentence) | `an offer makes a profit in at least ` |
| `No offer is known to gain more than the cost.` | `No offer is known to make a profit.` |
| `The cost is not known, so no gain after cost can be given.` | `The cost is not known, so no profit can be given.` |
| `Rough estimate: the gain does not clearly cover the cost at what buyers may pay for each modifier.` | `Rough estimate: the profit does not hold if buyers pay half as much for each modifier as estimated.` (round 8, m-8; `…pay less for each modifier than estimated.` before it) |
| `This item's price is a low-confidence estimate; gains and losses scale with it.` | `This item's price is a low-confidence estimate; profits and losses scale with it.` |

The first note under the rows becomes two sentences: `Profit is the average worth after a step, minus the worth now and the step's cost. Values are this item's price, scaled by what its modifiers are worth after the craft.`

## Revision 9 (2026-12-16): the price above the panel may be a bound; poe.ninja switched off

The whole-program review (I2) found that the advisor took a ceiling ("under 2 divine": every close
listing is better than the item, or a clearly better item is listed at 2) or a floor ("over X") for
the item's price. Nothing read the check's `Basis`. The coordinator's ruling R2:

- **The advisor is told.** `Inputs.PriceBound` is `BoundNone`, `BoundCeiling` or `BoundFloor`; pricerth sets it from `price.Result.Basis` (`BasisBelow` → ceiling, `BasisAbove` → floor, anything else none). `Advice.PriceBound` carries it to `Render`.
- **Ceiling.** No step is recommended. A step that would be under `Profitable on average` (a usable net above 0, a rough gain included) goes under `Could not be valued` with the right text `price is a ceiling` in the neutral tone (`Step.Ceiling`). When a step was moved so (a row or a variant behind it), the verdict is V16, `No step is recommended: the price above is a ceiling, so a profit cannot be valued.`; when none was (every valued step loses, or none could be valued for other reasons), the ordinary verdict stands, V7, V8 or V9, the stronger true statement (round 9b, the coordinator's ruling). A moved step's details keep the numbers and add `Worked out from a ceiling, not from the item's price.`, and have no §9.3 line 13. A step that loses stays under `Loses on average` (a loss worked out from a ceiling is still a loss: under the ratio model every value scales with V0). A desecration's offer bounds, when shown, carry the same line.
- **Floor.** Numbers and groups as without a bound (profits worked out from a floor are conservative). One line under the verdict, a detail: `The price above is a floor: profits may be larger.`
- **Worth now** reads `under {V0}` from a ceiling and `over {V0}` from a floor, in every row's details and in `--debug`'s value-model line.
- **poe.ninja switched off (C2).** Craft costs come from poe.ninja only. With `sources.poe_ninja: false` (`Inputs.CostSourceOff`, from `price.Options.DisableNinja`) and no price the advisor looked up known (the Divine Orb's fixed 1 divine aside), one line under the verdict, a detail: `Craft costs come from poe.ninja, which is switched off in config.json.` It does not show when poe.ninja merely failed (the source is on), when the item has no price (V14), or when there are no step rows. Under a floor it follows the floor's line.

## 1. Intent

The user asked: "suggest what crafts to do to raise an item in value … what the potential value would be and what currency to use", and "this tool has to be accurate".

After a price check, key **S** opens the Crafts panel. It holds:
- one verdict line: the single best next step, or "Leave it as it is" with the reason;
- the steps behind it. Each step shows what the item is worth after it on average, what it costs, the chance of coming out ahead, and the chance of coming out worse.

Players act on this by spending currency, so a wrong claim costs real money and trust. "Leave it as it is" is a valid and valuable answer.

## 2. Goals, non-goals, anti-goals

**Goals**
- G1. The verdict comes first, on one line, always.
- G2. For every step that applies (§4.3), the panel shows four things:
  - what the item is worth after the step on average;
  - the chance it ends worth more than now plus the cost;
  - the chance it ends worth less than now;
  - the most likely gain.
- G3. Odds come from the engine. Values come from the price check: the item's price (V0) scaled by what its modifiers are worth after the craft, by the slope of the check's listings (the ratio rule, Revision 5).
- G4. Costs come from the poe.ninja data pricerth already loads.
- G5. The advisor never slows the price check: it runs only on S or with `--crafts`. Its network use is the currency prices and, only when the check's pool is too thin to say what a modifier is worth, at most 2 trade searches that widen it (Revision 7).

**Non-goals (version 1)**
- Magic, normal and unique items, jewels, flasks and charms.
- Multi-step plans (see §13).
- Omen of Greater Exaltation, the boss omens, Omen of Abyssal Echoes, and Whittling stacked with Erasure.
- Essences on magic items, runes and sockets, catalysts, the Vaal Orb, the Fracturing Orb and Hinekora's Lock.
- A value for Forgemark results.
- Recomputing armour, evasion, energy shield or DPS that the item does not show: a changed item is valued by the properties it would print (price round 6, estimator spec 9.6) only when the checked item's lines explain its own; otherwise the outcome is not valued (§6.1).

**Anti-goals**
- **A1 (top): stating something about the game that is not confirmed.**
  - Every rule the advisor applies is in §5 with its status.
  - Engine assumptions are never presented as facts. These are the inferred weights, the desecration weight, offer independence and Whittling ties. They are shown as `rough odds` or the step is withheld (§4.6, §4.4, §5 R14).
- A2. A probability that is neither the engine's nor one of our deterministic rules.
- A3. An asking price presented as the value of a random craft. Values are the ratio rule's for hypothetical items: V0 × 10^(b × Δu) (Revision 5).
- A4. Valuing a modifier line we cannot render with certainty: such an outcome is "not valued" (§4.5).
- A5. Third-party code or data outside `internal/htc`, and nothing from Craft of Exile at all.

## 3. Approaches considered

| | Approach | Strength | Weakness |
|---|---|---|---|
| **A** | **Reuse the POE2 How To Craft engine, bundled and run in goja** (picked, rulings 2). | Real weights, with inferred ones marked. Exact single-step odds for every orb and omen we need. Family exclusion, floors and item-level gates are already validated upstream against a Java engine and Monte Carlo. Spike: load 3 ms, data 32 ms, one Exalted Orb table 50 ms. | AGPL-3.0 inside the binary. A JS interpreter is a new dependency. The engine carries assumptions (the 2,500 desecration weight, offer independence, uniform Whittling ties) and three gaps that bite this design (§4.2, §4.7 D2–D4), so the glue must guard them. Refreshing the bundle is our job. |
| B | Our own RePoE pool layer (Revisions 1–2) | MIT-wrapped data and no interpreter. | RePoE spawn weights are 0/1, so there are no odds and no expected value. Every rule would be re-implemented by us; the builder check found five such rule errors in one review. |
| C | Port the engine to Go | No interpreter. | About 3,400 lines to port and keep in step with upstream. Port bugs would be invisible. It would still be a derivative work under AGPL. |

A is the pick. Its weaknesses are handled in §4.2 (reading), §4.4 (desecration), §4.6 (inferred weights), §4.7 (gaps) and §12 (licence).

## 4. The engine and what was checked against it

### 4.1 Packages and flow

```
S pressed (or --crafts)
  craft.Advise(ctx, Inputs{Item, Engine, Value, Rules, Report, Widen})
    our gates on the parser item (V1–V5, V11, pending Forgemark)       (§4.2)
    htc.Engine.Read(item) → *htc.Item; Item.Craftable()                (§4.2)
    htc.Engine.Steps(item) (one call, every table) − our gates (§5)    (§4.3)
    htc.Engine.Outcomes(item, step) (cached)                           (§4.3)
    Valuer.Widen once, for a thin pool (at most 2 searches)            (§6.2, Revision 7)
    each outcome → hypothetical parser.Item                            (§6.1)
    Valuer.Value(hyp): V0 scaled by the ratio rule                     (§6.2, Revision 5)
    Valuer.Cost(name) from poe.ninja                                   (§8)
    expected value, chances, verdict → craft.Advice                    (§6.3–6.5)
  craft.Render(advice, money) → []craft.Line → ui.CraftLine            (§9, §10)
```

- `internal/htc` holds the AGPL bundle, its data and our glue (`sdd8/htc-report.md`).
- `internal/craft` holds our rules, the outcome-to-item mapping, the arithmetic and the strings. It imports `htc`, `parser`, `modvalue`, `numfmt` and `trade` (for `trade.IsPlaceholder` only), never `price` or `ui`.
- `internal/price` holds the re-valuation (`Revaluer`) and the currency cost lookup. `main` adapts it to `craft.Valuer`.
- `internal/numfmt` holds the overlay's number and money rules (overlay §5), shared by `ui` and `craft`.

**Engine calls** take no context. `craft` checks `ctx` between calls. The longest call is `Steps` (all tables at once: 0.46 s on the ring, 0.50 s on the Dire Nail, measured by the wrapper). It is bounded by `htc.DefaultBudget` (3 s); after a batch timeout `htc` runs the steps one by one (500 ms each, 6 s in all) and withholds the slow ones with `ErrTimeout`.

**Time budget.** On the six-modifier ring the advice must be ready in under 3 s, not counting a widening search (one to two seconds each, and only for a thin pool). It is measured in the plan:
- the engine: 61 tables in 0.46 s (measured);
- up to about 1,000 distinct hypothetical items, each compared with the checked item only (the ratio rule needs Δu, not a pool estimate; the pool's model is made once per widening).

The progress line keeps the user informed.

### 4.2 Reading the item

Upstream's reader cannot read 1.0 advanced copies correctly.
- Its header pattern `^\{\s*(\w+)\s+Modifier` (`parseItem.ts`) allows one word before "Modifier".
- 1.0 copies print two-word headers:
  - `{ Desecrated Suffix Modifier "of Raiding" (Tier: 2) }` on the user's ring;
  - `{ Fractured Prefix Modifier "Overseer's" (Tier: 2) — Minion, Gem }` in `gear_Hate_Star.txt`.
- Their lines carry no `(desecrated)` or `(fractured)` annotation.
- So upstream reads such a header as a modifier line of the group above it. It loses the side, the tier name and the flag.

**Decision.** `htc` takes its input from pricerth's parser, which already reads these headers (`parser.classifyHeader`). For every explicit header group (`parser.Mod.Header`) it passes:
- the printed lines (`Mod.Text`);
- the side (`Affix`);
- the tier name (`Name`) and tier (`Tier`);
- the fractured, desecrated and crafted flags (`Type`).

`htc` then resolves each group with upstream's `resolveMods`. It keeps the candidates on the stated side whose tiers include the stated tier name, and finds the base with `findBase`. A `Crafted` header is settled differently: `htc` keeps only Essence, Perfect Essence and Alloy candidates and takes the tier the roll allows, because the game names a crafted modifier after the ordinary tier with the same values. `Placed.Tier` and `TierName` stay the header's; the essence is `Placed.Essence` ("Greater Essence of Abrasion" on `bow_plague_thunder`).

**What stops step advice** (rare items). `craft` checks the parser item first, then reads it with `htc` and checks, in this order:

| Case | Read from | What happens |
|---|---|---|
| A pending Forgemark line (`trade.IsPlaceholder` on any mod line) | parser item, before `Read` | V13 with `it has a pending Forgemark`. |
| The engine could not be built (`htc.New` failed), or `Read` failed with an error other than `ErrNotItem` | `Inputs.Engine` nil; the `Read` error | V13 with `the crafting engine could not be loaded`. |
| The base is not in the engine's data (Sceptres; any unknown or ambiguous base; `ErrNotItem`) | `htc.Item.BaseID == ""` | V12 with the item class. |
| Plain copy (no headers): sides and ranges are unknown | `!htc.Item.Advanced` | No engine steps and no Divine Orb step. V13 with `the copy has no modifier headers`. |
| A group no pool modifier matches, several readings remain, a roll is above every tier, or an explicit line the parser dropped | n = `len(Unresolved) + len(Ambiguous)` + the `Placed.Sanctified` mods + `len(parser.Item.Dropped)` | No engine steps. V13 with `{n} modifier(s) could not be identified`. |
| A line that may change the limits or pools and that `htc` cannot apply (a pool rune; a non-rune "additional Crafted Modifier" line) | `htc.Item.UnreadEffects` (its first line) | V13 with `open slots are not certain for this item ({line})` (rulings 1 C.5). |
| Serle's Triumph, which `htc` applies (4 suffixes) while `LimitsCertain` stays true | `htc.Item.Runes` has `serles-triumph`; {line} is the parser's rune line that matches `(Prefix\|Suffix) Modifiers? allowed` | The same V13 (R6, `craft`'s own gate). |
| Any other reason `Craftable()` gives (more modifiers on a side than a rare holds; no item level) | `*htc.RefusalError` | V13 with `{n} modifier(s) could not be identified`, n = the number of modifiers read. The reasons go to `--debug`. |

`Craftable()`'s reasons (`RefusalError.Reasons`) always go to `--debug`.

**How often.** The wrapper's survey of 250 real advanced rares: 222 read cleanly, and the header tier equals the engine's tier for every modifier read. The 28 refused are real gaps in the 1.0.0 data, not reader errors:
- Dex body armour hybrids `+# to Evasion Rating` / `#% increased Evasion Rating`: the data stores the lines in the other order;
- Accuracy + Light Radius hybrids: the data bakes "5% increased Light Radius" where the game prints 15%;
- the Greater Essence of Enhancement on Dex body armour: the data has "Armour, Evasion and Energy Shield", the game prints "Evasion Rating";
- Two Hand Mace lightning tiers that differ from the copy;
- Sceptres, which are not a base in the data (V12).

An unrevealed desecration has no known text format. If it prints as an unknown line, it falls under the "could not be identified" case.

### 4.3 Steps and omens version 1 evaluates

One `htc.Outcome` exists per (removed modifier, added modifier, tier). The per-tier chance is the difference of the engine's `minTierIndex` results. All functions are in `packages/engine/src/probability.ts`, and the legality checks are in `plan.ts` `stepProbability`.

| Step (game names) | Engine function | Options | Our gates (§5) |
|---|---|---|---|
| Exalted Orb, Greater Exalted Orb, Perfect Exalted Orb | `exaltProbability` | `currencyTier` base, greater or perfect (floors 0, 35, 50) | open slot |
| + Omen of Sinistral Exaltation, Omen of Dextral Exaltation | `exaltProbability` | `constrainTo` prefix or suffix | both sides open (with one side open the omen changes nothing) |
| Chaos Orb, Greater Chaos Orb, Perfect Chaos Orb | `chaosProbability` = `chaosRemovalProbability` × an exalt on the freed item (the add is not tied to the removed side) | `currencyTier` | a removable modifier |
| + Omen of Whittling | `chaosProbability` with `omen: 'whittling'` (`lowestLevelMods`: level = the tier's level) | | R14: among all modifiers, fractured ones included, exactly one has the lowest level, and it is a plain modifier |
| + Omen of Sinistral Erasure, Omen of Dextral Erasure | `chaosProbability` with `omen: 'sinistral'` or `'dextral'` | | that side has a removable modifier |
| Orb of Annulment (+ Omen of Sinistral Annulment, Omen of Dextral Annulment) | `annulProbability` | `omen` none, sinistral or dextral | a removable modifier on that side |
| Orb of Annulment + Omen of Light | **ours** (R10). One outcome, P = 1: the item's desecrated modifier is removed | — | a desecrated modifier; see §4.7 D2 |
| Perfect Essence of …, Essence of Hysteria, Delirium, Horror or Insanity, … Alloy (+ Omen of Sinistral Crystallisation, Omen of Dextral Crystallisation) | `stepProbability` 'perfect-essence' (→ `perfectEssenceProbability` plus the item-level, family and side-room checks) | `omen` none, sinistral or dextral | R8: fewer crafted modifiers than `Item.MaxCrafted`. The variant without an omen whose outcomes do not sum to 1 is withheld by `htc` (§4.7 D8). Essence of the Abyss and Essence of the Breach are left out (their modifiers are not valued). |
| Gnawed, Preserved or Ancient Jawbone, Rib or Collarbone (+ Omen of Sinistral Necromancy, Omen of Dextral Necromancy) | `desecrationProbability` (one draw) with the bone from `desecrationBoneFor` | `floor` 0 for Gnawed and Preserved, `ANCIENT_BONE_FLOOR` (40) for Ancient; `constrainTo` | R7: no desecrated modifier. R9: Gnawed only at item level ≤ 64. Room on the drawn side. |

**How `craft` uses the `htc` API.**
- A step is an `htc.Step`: `Currency` ("exalt", "chaos", "annul", "perfect-essence", "desecrate"), `Strength` ("", "greater", "perfect"; for bones "gnawed", "preserved", "ancient"), `Omen` (upstream's id, e.g. "OmenofDextralExaltation", "OmenofWhittling"), `Variant` (the essence's modifier id or the bone), and the game's `Name` and `OmenName`.
- `Engine.Steps(item)` lists the steps whose table passed `htc`'s checks; `Engine.Withheld(item)` gives every other evaluated step as a `*htc.StepError` wrapping `ErrNoEffect`, `ErrInconsistent` or `ErrTimeout`. `Engine.Outcomes(item, step)` is called only for listed steps.
- `craft` drops from the listed steps: the boss omens (`OmenoftheBlackblooded`, `OmenoftheLiege`, `OmenoftheSovereign`), Essence of the Abyss and Essence of the Breach, `htc`'s Omen of Light step (replaced by R10), the Whittling steps R14 refuses, every bone under R7, Gnawed bones under R9, and every essence under R8. Version 1 does not use the magic and normal steps `htc` lists (transmute, augment, regal, essence), because only rares get step advice.
- Withheld with `ErrNoEffect`: never a row, except that a Greater or Perfect Exalted or Chaos Orb withheld this way while the same orb at the base strength (same omen) is listed is the `item level too low` row of §9.4. With `ErrInconsistent`: `--debug` only. With `ErrTimeout`: a variant whose right text is `took too long`.
- Withheld as `ErrInconsistent` on the test items: the 7 Perfect Essences without an omen on the full Skull Whorl (D8), the Perfect Chaos Orb on the Dire Nail (some removals leave its 50 floor nothing to add, ΣP = 0.5), and the 6 boss-omen bones on the level-51 Dire Nail (`desecrationBossAnySideProbability` ignores the item level; desecrated modifiers need 65).

**What P means.**
- Exalt, chaos, annul, essence (`Distribution.Exclusive` true): the chance the step ends in exactly this outcome. ΣP = 1.
- Desecration (`Exclusive` false, `Offers` 3): the chance that **one draw** is this modifier and tier (§4.4).

**Upstream has these; version 1 leaves them out:**
- `greaterExaltProbability`;
- `alchemyProbability`;
- transmute, augment, regal and `essenceForcedProbability` (magic and normal items);
- the boss omens (`desecrationBossProbability`, `…AnySideProbability`; `htc` lists them at item level 65 and up, `craft` drops them);
- the Abyssal Echoes rerolls of `desecrationOffered`;
- `whittling-sinistral` and `whittling-dextral`;
- runes (`withRunes`);
- `plan.ts` sequences and the optimizer.

**Outcome counts** on the in-game `gear_Dire_Nail.txt` (Topaz Ring, item level 51, two prefixes and two suffixes):

| Orb | Outcomes | Modifiers |
|---|---|---|
| Exalted Orb | 121 | 27 (13 + 18 in the pool, minus the 4 families on the ring) |
| Greater Exalted Orb | 30 | 25 |
| Perfect Exalted Orb | none | — |

A Chaos Orb on a six-modifier item has up to six times as many outcomes.

### 4.4 Desecration: what the engine's number means, and what we show

**The engine's model.**
- A bone offers three modifiers (`DESECRATION_OFFER_COUNT`) and the player keeps one.
- Each offer is a weighted draw from the normal ∪ desecrated pools of the side(s) with room. `desecrationProbability` is the chance that one draw is a given modifier.
- Every desecrated modifier weighs 2,500. That weight was measured upstream from the offers of 40 bones; it is not published. The data does not tag it: 723 of the 739 desecrated tiers carry no `weightSource`.
- `desecrationOffered` = 1 − (1 − p)³ treats the three offers as independent. Upstream justifies this with "no single mod carries a meaningful share" of the pool.

**Checked.** The largest single-modifier share of a draw pool, by base:

| Base (item level) | Prefix side | Suffix side |
|---|---|---|
| Rings (75) | 13.8% (mana) | 6.6% (Strength) |
| Amulets (80) | 12.2% | 7.0% |
| Bows (82) | 13.6% | — |
| Quivers (82) | 19.2% (physical damage) | 18.9% (Dexterity) |

If the three offers are always distinct, a modifier with p = 0.19 is offered in up to 57% of bones, not 47%. The error is not small, and whether offers can repeat is not known.

**Decision: no expected value for desecration in version 1.** For a set G of outcomes with single-draw share q = Σ p over G:

P(at least one of the `Offers` offers is in G) ≥ 1 − (1 − q)^Offers, with `Distribution.Offers` = 3

This holds whether the draws are independent (then it is exact) or made without replacement. A draw outside G removes weight outside G, so every later draw's share of G can only rise.

The panel shows two such lower bounds, as "at least":
- for G = the outcomes worth more than now plus the cost;
- for up to three modifiers of that G with the largest q.

A desecration is always `rough odds`, sits under `Could not be valued`, and is never the verdict.

**Edge cases.**
- **Full side.** The engine adds nothing there (no outcome). Reference §2.23.3 says a bone replaces a modifier (one source, UNCONFIRMED). We follow the engine, so there is no desecration on a full side.
- **One side full, no Necromancy omen.** The engine draws only from the open side, as for an Exalted Orb. A detail line says this is not confirmed for bones.

### 4.5 Turning an outcome into the printed line

`htc.Roll.Text` is upstream's template, and `Ranges` holds the tier's ranges. The wrapper brief's "one range per `#`" is false for 76 modifiers. Upstream bakes the first tier's fixed number into the text, for example:
- `Adds 1 to # Lightning damage to Attacks`, with ranges `[[1,4],[60,71]]` for "Electrocuting" on the user's own ring;
- `Adds # to 3 Physical Damage to Attacks`;
- `5% increased Light Radius` / `+# to Accuracy Rating`.

Upstream's own reader treats every number in a template as a value (`resolveMods.ts`, `TOKEN`).

**Rule.** It was checked on all 9,905 tiers of the 3,140 modifiers, with no failure. Apply the first case that fits:
1. One `#` per range: fill each `#` in order.
2. The numeric slots (`[+-]?(#|\d+(\.\d+)?)`) number exactly as many as the ranges: fill each slot in order, so a baked number is replaced too.
3. No `#` and every range fixed: print the text as it is.
4. Anything else: the outcome is `not valued (modifier text not known)`.

**Value.** Use the middle of the range, (min + max) / 2, rounded down to the precision of the range ends:
- integers for integer ranges;
- one decimal for the 315 tiers with decimal ends, such as Life Regeneration per second.

**Negative ranges.** 318 tiers have them, all on "reduced" or "faster" texts, e.g. `#% reduced Charm Charges used` `[-10,-8]` → `9% reduced Charm Charges used`. Print the absolute value. After a written `+` or `-`, the sign follows the value.

**Hybrids.** `\n` separates the lines. They all go under one header.

### 4.6 Inferred weights

The data marks inferred weights per tier (`weightSource`) and per modifier (`weightsAssumed`).

| Source | Tiers |
|---|---|
| `inferred:other-weapons` | 438 |
| `inferred:0.5.0-shield` | 425 |
| `inferred:0.5.0-same-base` | 71 |
| `inferred:0.5.0-other-side` | 56 |
| `inferred:other-weapons-inferred` | 18 |
| `placeholder:no-counterpart` (weight 1; the real weight is unknown) | 124 |

How the test bases are affected:
- Rings, Quivers, body armours, helmets and boots: no inferred weights.
- Amulets: three placeholder suffix tiers (+# to Level of all Trap Skills).
- Bows: 7.1% of the suffix weight is inferred.
- Gloves: placeholder suffix tiers (critical hit chance).

**Rule.** A distribution is `Assumed` when the denominator of any of its draws contains such a tier or modifier. The denominator means the tiers eligible after side, floor, item level and family exclusion. Every desecration is `Assumed`.
- Upstream's `assumedWeightsFor` answers per base, across all pools, which is wider.
- With our rule, an amulet suffix Exalted Orb is rough odds, while a prefix-only one (Omen of Sinistral Exaltation) on the same amulet is exact.
- `htc` reports the narrow answer as `Distribution.Assumed` (N4, delivered); the per-tier flag is `Roll.Assumed` with `Roll.WeightSource`, and the base-wide answer is `htc.Item.WeightsAssumed`, which the verdict does not use.

**Display.** An assumed step shows `rough odds` and is never the verdict (rulings 2.5). Since Revision 8 the rule is measured: a step's odds are rough when more than `RoughShare` (0.20) of its draw rests on weights that are not published (`Distribution.AssumedShare`; a share within 1e-9 of 0.20 counts as 0.20, and a share that is not a number is rough, round 8 m-5), or when its table is not exclusive; a smaller share counts as exact and is stated in the step's details (§9.3 line 11). A desecration stays as it is.

### 4.7 Engine versus reference

| # | Point | Engine | Reference | Advisor follows |
|---|---|---|---|---|
| D1 | Greater and Perfect Transmutation and Augmentation floors | 55 and 70 (`CURRENCY_FLOOR`) | 44 and 70 (§1.2, 1.0 currency text) | The reference, when these steps arrive (not in version 1). |
| D2 | Omen of Light | P = 1 only for a modifier whose *source* is desecrated (`annulProbability` 'light'). "of Raiding" on the user's ring is the ordinary `Rings/ItemFoundRarityIncrease`, which the game marks `Desecrated Suffix Modifier`, so the engine gives 0. | "removes only Desecrated modifiers" (§2.7, §3, item text) | The reference: R10, our own deterministic step. |
| D3 | One desecrated modifier per item | Not checked by `desecrationProbability` or by `plan.ts` | §1.1 [OFFICIAL 0.5] | The reference: R7 gate. |
| D4 | One crafted modifier per item | Not checked by `perfectEssenceProbability` or by `plan.ts` | §1.1 [OFFICIAL 0.5] | The reference: R8 gate. |
| D5 | A bone on a full side | No outcome | Replaces a modifier (§2.23.3, UNCONFIRMED) | The engine: not offered. |
| D6 | Whittling ties | Uniform 1/k (an upstream ruling, untraced) | Silent | Rulings 1 C.4: not offered (R14). |
| D7 | Whittling when the lowest level is a desecrated, crafted or fractured modifier | Removes a desecrated or crafted one by its tier level; skips a fractured one and takes the next lowest | Silent | Not offered (R14). |
| D8 | Perfect Essence without an omen when the removal can hit the other side | Those outcomes get P = 0, so ΣP < 1 (`plan.ts` lines 199–206) | Needs room on its side after the removal; use a Crystallisation omen (§4) | Not offered without the omen in that case: `htc` withholds the step (`ErrInconsistent`, N2). |
| D9 | Desecration offers | Independent draws | "one of three options" | Lower bounds only (§4.4). |
| D10 | Gnawed bones | No Gnawed/Preserved distinction | Maximum item level 64 (§1.2) | The reference: R9 gate. |
| D11 | A rolled and a crafted modifier of one family | Both allowed (`familiesOf` namespaces crafted modifiers; upstream cites poe.ninja items) | Silent | The engine. |
| D12 | Removal by Chaos, Annulment and the Erasure omens | Uniform among the removable modifiers (of the side) | "a random modifier" (§2.6, §2.7) | The engine; the same reading as the reference. |

## 5. Rules the advisor applies itself

Status **C** = confirmed in the reference ([1.0-OFFICIAL], [OFFICIAL 0.x] not reversed, [1.0-GUIDE], or first-hand item text in the repo). **U** = unconfirmed: never asserted. A U rule is used only to withhold, or printed with "not confirmed". Where the engine models a mechanic (§4.3), the engine is the authority (rulings 2.6), within the gates below.

| # | Rule | Source | St. | Use |
|---|---|---|---|---|
| R1 | Corrupted items cannot be modified | §1.3 (Vaal Orb text) | C | V1 |
| R2 | Mirrored copies cannot be modified | §1.3 | C | V2 |
| R3 | Sanctified items cannot be modified with crafting items | §1.3 (wiki snippet) | **U** | V3 with "(not confirmed)" |
| R4 | "Unmodifiable" items | item text | C | V4 |
| R5 | Crafting currency needs a Rare (all steps in §4.3) | §2.5–2.7, §2.19, §2.23 | C | V11 for others |
| R6 | Affix limits 3 + 3; Serle's Triumph, Loathsome Mire and Liquid Contempt change them | §1.1 | C | engine steps withheld (§4.2); Serle's Triumph is detected by `htc.Item.Runes` |
| R7 | One desecrated modifier per item | §1.1 | C | no desecration |
| R8 | One crafted modifier per item (Astrid's Creativity adds one) | §1.1 | C | no essence or alloy when the `Placed.Crafted` mods number `htc.Item.MaxCrafted` |
| R9 | Gnawed bones: maximum item level 64. Ancient: minimum modifier level 40 | §1.2, §2.23 | C | bone choice |
| R10 | Omen of Light: annulment removes only desecrated modifiers | §2.7, §3 | C | one outcome |
| R11 | Fractured modifiers cannot be removed or altered | §1.1 | C | engine; Divine keeps them |
| R12 | Divine Orb rerolls values uniformly within each range | §2.8.3, .6 | C | §6.4 |
| R13 | Divine Orb on fractured or desecrated values | §2.8.5, §6 | **U** | Divine never the verdict on such items; note |
| R14 | Whittling when the lowest level is tied, or held by a desecrated, crafted or fractured modifier | — | **U** | not offered (lowest `Placed.ItemLevel` over all of `htc.Item.Mods`) |
| R15 | Forgemark materials by slot: Iron for weapon or quiver, Hide for armour or belt, Gold for amulet or ring. Rare, unequipped. Each mark becomes a new **fractured** modifier at the reforge | §2.25.1–.3 | C | Reforge step |
| R16 | Crimson Iron: maximum item level 64 | `cur_Crimson_Iron.txt` (first-hand) | C | Reforge material |
| R17 | Item-level limits of Hide and Gold; Greater (35) and Perfect (50) Forgemark floors | §2.25.6, §6.4 | **U** | Hide and Gold not suggested above 64; floors "(not confirmed)" |
| R18 | Forgemarks on an item that has a fractured modifier | §2.25.2, contradicted by listings (§14) | **U** | not suggested, with the reason |
| R19 | Desecrated modifiers cannot be fractured | §1.1 | C | Reforge marks only plain modifiers |

**Slot classes** (bones, Forgemark materials) come from the engine's category (`htc.Item.Category`): the bone is `htc.Step.Variant`, and materials follow the same groups (Iron: Bows, Crossbows, Daggers, OneHand_Maces, OneHand_Swords, Quarterstaves, Quivers, Sceptres, Spears, Staves, TwoHand_Maces, TwoHand_Swords, Wands; Gold: Amulets, Rings; Hide: every other category but Tablets). Belts take Hide (rulings 1 C.7). For wands, staves, sceptres and foci, Reforge titles end in ` (not confirmed for {class})`.

**Replaceable modifier** (for Reforge marks, rulings 1 C.2). `price` decides it (`Revaluer.Replaceable`, because the value profile is the estimator's), and `craft` keeps only plain modifiers (R19). It is a plain explicit modifier whose key has at most `ReplaceableUnits = 0.2` units in the item's value profile (estimator §8.2), and that:
- is not a local defence modifier on armour;
- is not local damage or attack speed on a weapon;
- does not feed a pseudo total the price search filters on.

## 6. Valuation

### 6.1 The item after an outcome

For an `htc.Outcome` o on the `htc.Item` it, the craft package builds `hyp *parser.Item` from the checked parser item:
1. Copy the parser item (its `Mods` slice copied). When `o.Removed ≥ 0`, drop every mod whose `Header` equals `it.Mods[o.Removed].Header` (all lines of a hybrid). Those mods' `Text` lines are the outcome's removed text.
2. When `o.Added` is not nil, render its lines (§4.5) with each value written as the game's advanced copy writes it, `{mid}({min}-{max})` (a fixed range as its number alone), and parse them with `parser.Parse` from a minimal advanced item text. It carries the item's class, base and item level, so the matcher picks the class-specific stat variants ("(Local)"):
   ```
   Item Class: {class}
   Rarity: Rare
   Hypothetical
   {base}
   --------
   Item Level: {level}
   --------
   { {Kind}{Side} Modifier "{TierName}" (Tier: {Tier}) }
   {line}
   ```
   - `{Kind}` comes from the step: empty for orbs, `Desecrated ` for bones (a bone's ordinary modifier is shown as desecrated too, like "of Raiding"), `Crafted ` for essences and alloys. `{Side}` is `Prefix` or `Suffix` from `Roll.Side`.
   - `{TierName}` and `{Tier}` are `Roll.TierName` and `Roll.Tier`, the game's (1 = best).
   - An essence roll with `Roll.Tier` 0 (no single ordinary twin, so the game's tier is not known) gets the header `{ Crafted {Side} Modifier }`: no name and no tier, so the estimator applies its unknown-tier factor (0.4). The step's lines say so (§9.3).
3. Append the parsed mods with a header number one above the item's highest.

`price.Revaluer` builds the summary with the same `mineSummaryWith`, matcher and rules as the check. Open slots, tier factors and roles therefore follow exactly as for a real item. The ranges are kept on the added mod (`parser.Mod.Ranges`), as on a real advanced copy.

**Not valued** (the reason in brackets, then the row's short reason of §9.2):
- the text is not known (§4.5): `modifier text not known` (`craft`);
- a weapon's local damage or attack speed line, added or removed (`trade.IsLocalDamageText`; rulings 1 A.6), when the changed weapon's damage cannot be worked out from its lines: `the weapon's damage after the craft cannot be worked out from its lines` (`damage not known`);
- an armour's local defence line, added or removed (`trade.IsLocalDefenceText`), when the changed item's armour, evasion and energy shield cannot be worked out from its lines: `the item's armour, evasion and energy shield after the craft cannot be worked out from its lines` (`defences not known`);
- a line the matcher cannot match: `no trade stat`.

The last three are `price`'s: `Revaluer.Value(hyp)` compares the explicit lines of `hyp` with those of the checked item and returns `Valuation.Unpriced` for the first changed line it cannot price. Since price round 6 (estimator spec 9.6) a changed local defence or damage line is valued through the properties the changed item would print, recomputed from its lines; it stays unvalued (`Unpriced` "defences" or "dps") only when the checked item's lines do not explain its own properties, or when the item gains a defence or damage type it does not print (round 5, B.3).

### 6.2 Estimating, and the few searches

`craft` values through its `Valuer` interface (§7); `price.Revaluer` implements it through `main`'s adapter.
- **The ratio rule (Revision 5).** `Value(hyp)` is `V0 × 10^(b × Δu)`: Δu the value units hyp has more or fewer than the checked item, compared as a listing is; b the market's slope per unit (the pool's fit pulled towards `SlopeThin`); `Low` and `High` the values at half and at twice the slope; the confidence the check's own, at most medium. The checked item itself gets exactly V0. It returns `Valuation{Divine, Low, High, Confidence, Support, Listings, Unpriced}`. (Before Revision 5 each listing was compared again with the hypothetical item and the pool estimator rerun on them; the first live run showed that to be noise.)
- The adapter also says the model behind the values (`Modeler`, §7): b, the pool's n listings, its fitted slope or none, and V0, for the `--debug` line `value model: …` (§10).
- Results are memoised per hypothetical, keyed by its sorted explicit lines. The same item recurs across orb strengths.

**V0.** V0 = `Value(checked item)` on the same pool. It is not `Result.Headline`, which may come from another source (rulings 1 A.3). Widening does not move it (Revision 7).

**Widening a thin pool (Revision 7).** When `Inputs.Widen` is set (pricerth always sets it; in the tests it is false and `Widen` is not called; the only bound on the searches is price's `MaxWidenSearches = 2`; named `MaxSearches` before round 7, m2), the advisor calls `Valuer.Widen(ctx, wait)` once, after the engine's tables and before the first valuation. `Widen` decides itself whether the pool is thin (no fitted slope, or fewer than `price.WidenBelow = 12` compared listings) and sends at most 2 of the ladder's next searches the check did not send; it returns the listings added and one line per search it tried (`tried`): sent, failed, or not sent with the reason (§10).
- While it runs the status line is `Looking at more listings to learn what each modifier is worth…` (§9.4), shown only when the pool is thin and a search can be sent (round 7, m1): the valuer's model (`Modeler`) is thin, the test `Widen` applies (a valuer without a model counts as thin), and a valuer that is a `WidenChecker` says `CanWiden()` (price's `Revaluer.CanWiden`: a ladder search is left, V0 > 0, the pool is thin; a valuer without the method counts as one that can). Otherwise nothing shows, and `Widen`, still called, sends nothing; a pool that is not thin waits for nothing. Rate-limit waits show as for the targeted searches (`wait`).
- An error from `Widen` is not the advice's: the advice goes on with the pool as it was. `--debug`'s `--- searches ---` lists `tried` and then `widening stopped: {error}`, or `none` (§10).
- Cancelling the context (closing the overlay) cancels a running widening search; `Advise` returns the context's error. Leaving the Crafts view does not cancel it: the widening finishes, so coming back to the view shows the answer (round 7, m7).
- The `value model:` line of `--debug` is the model after widening.

**Targeted searches (rulings 1 A.2).** Only when `Inputs.TargetedSearches` is above 0 (at most `craft.MaxTargetedSearches = 5`). pricerth passes 0 (Revision 5): S sends no targeted search, the first pass is the advice, and V15 is never shown. The rest of this part describes the search phase as `craft` keeps it for a later "check this outcome on the trade site" action.
1. After the first pass, rank the hypotheticals valued with low confidence by their influence, Σ over steps of p × |v − V0|. Those of a step that could be the verdict (exact odds, a known cost, no unconfirmed rule) rank before all others, by influence inside each group (fix round 1).
2. Search for the top ones, at most `craft.MaxTargetedSearches = 5` (`price.MaxAdviceSearches`, also 5, refuses a sixth). `Revaluer.Search(ctx, hyp, wait)` runs the exact search that `trade.BuildQueryWith(hyp, …)` builds (the first rung of its ladder). It fetches like the ladder (same cache kind, `maxFetch` and TTL) and adds the new listings to the pool, de-duplicated by listing id.
3. Then V0 and every outcome are estimated again on the enlarged pool.

**First pass first** (with searches only). The advice built from the pool the check already has is handed over (`Inputs.Report`)
before any search starts, complete with verdict and rows; the searches then refine it and the final advice
replaces it. While a first-pass verdict may still change, its line is V15 (§9.1), not V6.

Limits:
- `Search` calls `wait(d)` before it waits d for the rate limit, so the status line can say so. A wait over `MaxLadderWait` (10 s) is not made: `Search` returns the rate-limit error, which ends the searching, and `--debug` shows `rate limit`.
- With no `Compared` listings (the No price state), there is no `Valuer` (`Inputs.Value` nil), and nothing is valued.

### 6.3 A step's numbers (exclusive steps)

For outcomes o with chance p_o, value v_o and confidence c_o, let C be the step's cost:

| Number | Definition |
|---|---|
| expected value EV | Σ p_o · v_o |
| gain | EV − V0 |
| net | gain − C |
| EV_low | Σ p_o · Low_o, with every valued outcome at its `Valuation.Low` (a gain at half the slope, a loss at twice it, never above its value) and every unvalued outcome at min(the lowest `Low` among the valued outcomes, V0) (review of rounds 3 and 4, M3) |
| guarded net | `PriceGuard × (EV_low − V0) − C`, `PriceGuard = 0.5` (Revision 6 rule 1): does the step still pay if buyers pay half as much per modifier *and* the item is worth half the estimate. Confidence does not enter. It decides only whether a gain qualifies (§6.5): for a loss it can read above the net, since the loss is halved too, and nothing uses it there |
| ahead | Σ p_o over outcomes with v_o > V0 + C, on the computed values (round 7, m4) |
| behind | Σ p_o over outcomes with v_o < V0, on the computed values (round 7, m4) |
| filler | Σ p_o over valued outcomes whose added modifier has the Trash role (0 units), part of "behind" |
| unvalued U | Σ p_o over outcomes that are not valued; compared with its 10% limit as printed (a whole percent: `10%` is within, `11%` is not; M1) |
| sampling error SE | Divine Orb only (§6.4): the standard error of its sampled EV, √(Σ p_o (v_o − EV)² / (n − 1)) over the n = 200 rerolls; 0 for every other step |
| top | the value one result in twenty reaches: the largest v with Σ p_o over outcomes with v_o ≥ v at least 5% |

Rules for these numbers:
- The comparisons that decide the best step, the groups and the right-hand texts use the values rounded as the panel prints them (`numfmt`, overlay §5): values, nets and the top value to 2 significant digits, costs to 3. A difference the panel cannot show does not count there.
- Every chance (ahead, "ends worth more" when the cost is not known, behind and its filler part, the most likely gain, the desecration bounds) and a loss before cost are worked out on the computed values, never on printed ones (round 7, I1 and m4), with one tolerance: a difference smaller than 1e-9 × V0 in size counts as 0. An outcome worth exactly V0 is neither ahead nor behind. So a best step never prints `Chance of a profit 0%`.
- An unvalued outcome takes the lowest valued v of the step, but never more than V0 (min(lowest, V0), a conservative stand-in; fix round 2, m3), in EV and behind; in EV_low, the lowest valued `Low` (above). So it never adds gain: it is in neither ahead, the most likely gain nor top (fix round 1), and it cannot raise EV above what the valued outcomes give.
- **Step confidence** (fix round 1: by influence, not by chance), for `--debug` and the search ranking only: since Revision 6 it decides no group and no verdict. Each valued outcome counts by its influence p_o × |v_o − V0|, the quantity the searches rank by; unvalued outcomes do not enter (U has its own limit):
  - *high* when outcomes valued with high confidence carry ≥ 90% of the total influence;
  - *medium* when outcomes with medium or high confidence carry ≥ 90%;
  - *low* otherwise;
  - when the total influence is 0 (no outcome changes the value), V0's confidence.
- **Unknown cost.** A price is known only when the valuer reports it, finite and above 0 (review M5); the Divine Orb is 1 divine without a lookup. `Step.Cost` is the sum of the known prices. When a price is unknown, net, ahead, top, the most likely gain and the desecration bounds are worked out with C = 0: they are upper bounds and are never shown as a profit (§9.3). A step that loses before its cost shows that loss with the words `before cost` (§9.2), never as a net (review r9).
- **A loss before cost** (round 5, B.1; round 7, I1). A step whose price is unknown but whose computed gain before cost, EV − V0, is not positive (a difference smaller than 1e-9 × V0 in size counts as 0) loses whatever it costs; one that gains before its cost, however little, stays `price unknown` under `Could not be valued`. When it is otherwise usable (valued, exact odds, U within the limit as printed, a finite EV) it goes under `Loses on average` with the right text `{min(EV − V0, 0)} before cost` (§9.2), sorted with the other losses by that loss; its cost lines stay as for any unknown price, and it counts as a usable step for the verdict (V7, not V8; §6.5).
- **Most likely gain.** Among the outcomes with v_o > V0 + C (computed, as ahead), sum p by (removed group, added modifier), so the tiers merge. The largest sum is shown:
  - text: the template with the merged range of those tiers, e.g. `+(16–25)% to Fire Resistance`;
  - `in place of "{removed}"` when the step removes something;
  - its chance;
  - its value: Σ p_o · v_o / Σ p_o over those outcomes.
- **Grouping.** The panel shows the shares *ahead*, *behind* (with its *filler* part) and the most likely gain. `--debug` lists every outcome under three headings: `raises the value` (v > V0), `same value` and `lowers the value` (v < V0), compared as the chances are (round 7, m4).

### 6.4 Divine Orb (our rule)

Rulings 1 B.5 moved only the low roll to the middle. That ignores that the good rolls reroll too, so it overstates the gain. Version 1 values the reroll itself:
- 200 rerolls, drawn with a fixed seed (`math/rand/v2` PCG, constant seed).
- Each implicit and explicit modifier with a range from the advanced copy (`parser.Range`) gets a uniform value in that range, at the range's precision (R12). A number printed without a range is a constant of the wording (`retain 40% of Glory`, `further than 6m`, `per 100 maximum Life`) that a Divine Orb does not change: it keeps its value. The parser trims trailing zero ranges, so a number past the end of `Ranges` has none (round 8b).
- Fractured modifiers keep their values (R11).
- A modifier under the game's `— N% Increased` header marker (a catalyst's quality, or a crafted modifier that raises others' magnitudes; `parser.Mod.Increased`, round 8) prints its roll and range before the increase. Its printed value is drawn uniformly in its printed range (`PrintedRanges`), at the printed precision, and becomes its `PrintedValues`; its effective value, for `Values` and `Text`, follows by the parser's rule: `v + v × N / 100`, truncated toward zero to an integer when the printed number is an integer and to two decimals otherwise, after the parser's epsilon (a value of a line `— Unscalable Value` stays as drawn). A number the copy prints without a range (a constant of the wording, `retain 40% of Glory`, or a single-value stat) is neither drawn nor increased: it keeps its printed value in `Values`, `PrintedValues` and `Text` (addendum to round 8, as the parser's narrowed rule), so `25(20-30)% chance for Skills to retain 40% of Glory on use` at 20 % rerolls to 24–36 % and keeps the 40. A modifier without the marker rerolls as in the bullet above. Two effects of the marker are display-only and not built (§13).
- Each reroll is valued with `Valuer.Value`; a rerolled mod's line is its `Text` with each number replaced, in order, by the new value (a mod with more `Ranges` than `Values`, or whose text holds another count of numbers than its `Values`, makes the step `modifier text not known`; before round 8b any difference in length did, so one line with a constant of the wording blocked the whole step). Then EV, ahead and behind follow as in §6.3, with p = 1/200 each.
- Cost: 1 divine (no lookup).
- **Sampling error** (review of rounds 3 and 4, M6). The 200 rerolls are a sample, so the step carries the standard error SE of its mean (§6.3; 0.13 div on the recorded ring). It is a gain only when `net − 2·SE > 0`. A net above 0 but not above 2·SE is **too close to call** (round 7, I2): the row goes under `Could not be valued` with the right text `too close to call` in the neutral tone, first in that group, and its details end with `The average is {±net} over 200 sample rerolls, give or take {2·SE}: too close to call.` in place of `Valued over 200 sample rerolls.`; for every verdict rule it is a row that could not be valued. A net ≤ 0 stays under `Loses on average` with its net, sorted by the number it prints. An SE below 1e-9 × |EV| (every sample the same) is rounding noise and counts as 0 (round 7, m6). `--debug` shows the error after the net: `net −1.5 div ±0.13 div` (§10).

The Divine step is not valued when the item has no ranges (plain copy). Since price round 6 (B.3) a rerolled local defence or damage line is valued like any other line; a reroll whose armour, evasion, energy shield or damage cannot be worked out is an outcome that is not valued (§6.1; review r4).

### 6.5 The verdict (rulings 1 §B, rulings 2.5, Revision 6)

A step is **the best next step** only if all of these hold (Revision 6 rule 2):
1. its odds are exact: `Exclusive`, with at most `RoughShare` (0.20) of its draw on weights that are not published (`AssumedShare`, Revision 8), and every rule it relies on is C;
2. its cost is known;
3. U ≤ 10%, as printed (§6.3, M1);
4. no unconfirmed rule applies to it: a Divine Orb on an item with fractured or desecrated modifiers (R13) never qualifies. Desecration and Reforge already fail condition 1;
5. net > 0 and guarded net > 0 (§6.3), both compared as printed; for the Divine Orb `net − 2·SE > 0` (§6.4; a net within 2·SE is too close to call);
6. the price above is not a ceiling (Revision 9: under a ceiling no step qualifies; the verdict is V16 when a step was moved for it to `Could not be valued`, else the ordinary V7–V9, round 9b).

V0's confidence and the step's are not conditions (Revision 6: under the ratio model the direction of a step does not depend on V0, and the price is about as accurate at every confidence level). A usable step (conditions 1–3 and a known cost: placed by the sign of its net, Revision 6 rule 3) whose net is above 0 and whose guarded net is not is a **rough gain**: it sits under `Profitable on average` with the right text `{+net}, rough` in the neutral tone (round 5) and §9.3 line 13 in its details, and is never the verdict; its `--debug` line reads `net {±m}, guarded {±m}`. A step with a positive net that is not usable (U above 10%, rough odds), is R13, or is a Divine Orb too close to call (§6.4) sits under `Could not be valued` with its own reason and has no line 13 (review M2). A step whose price is unknown but that loses before its cost is a usable loss (§6.3).

Among the qualifying steps the largest net wins; on a tie, the lower cost wins. Qualifying steps are ranked by their net (the average gain after cost); the guard decides only whether a step qualifies (review of fix round 2, B-m1). "Behind" is always stated next to it. Where the other steps go is §9.4. An unknown price never becomes "too expensive".

**Shown rows.** Per currency group, only the best variant (strength and omen) is a row in the panel. The best is the largest net among qualifying variants (conditions 1–5 above) when one of them qualifies; otherwise the largest net among all variants that have a value and a known cost (a tie goes to the cheaper; none of them qualifies here); if none has a value and a known cost, the first valued variant (in engine order) whose price is unknown; if none has a value, the cheapest variant with a known cost (Revision 4 item 15). `--debug` lists every variant. The groups are:
- Exalted Orb;
- Chaos Orb;
- Orb of Annulment (with Light);
- essences and alloys;
- bones;
- Divine Orb;
- Reforge.

## 7. `internal/craft` (types and signatures)

`craft` imports `htc`, `parser`, `modvalue`, `numfmt` and `trade` (`trade.IsPlaceholder` only); never `price` or `ui`. `Advise` decides (codes and numbers); `Render` writes every §9 string.

```go
package craft

// Engine is what craft uses of *htc.Engine, which satisfies it (tests wrap it).
type Engine interface {
	Read(p *parser.Item) (*htc.Item, error)
	Steps(it *htc.Item) ([]htc.Step, error)
	Withheld(it *htc.Item) ([]*htc.StepError, error)
	Outcomes(it *htc.Item, s htc.Step) (*htc.Distribution, error)
	Patch() string
}

// Valuer values hypothetical items and prices currency; main adapts *price.Revaluer to it.
type Valuer interface {
	Value(it *parser.Item) Valuation // the checked item's price scaled by the outcome's value units (Revision 5)
	// Widen sends the check's next searches when the pool is too thin to say what a modifier is worth
	// (Revision 7; nothing otherwise): the listings added, one line per search tried (sent, failed or not
	// sent). V0 does not move. wait is called before a rate-limit wait of d. A failed search does not
	// stop it; the error is returned only when nothing was added.
	Widen(ctx context.Context, wait func(d time.Duration)) (added int, tried []string, err error)
	// Search runs the exact trade search for it and adds the new listings to the pool (the targeted
	// searches of §6.2, unused by pricerth). wait is called before a rate-limit wait of d. An error
	// ends the searching.
	Search(ctx context.Context, it *parser.Item, wait func(d time.Duration)) (added int, err error)
	Cost(ctx context.Context, name string) (divine float64, ok bool) // one unit, by the game's name
	Replaceable(it *parser.Item) []int                               // headers a Forgemark may replace (§5)
}

type Confidence int // NoConfidence (not valued), Low, Medium, High
type Why int        // Valued, TextNotKnown, PricedByDPS, PricedByDefences, NoTradeStat, NoPrice, TookTooLong

type Valuation struct {
	Divine, Low, High float64
	Confidence        Confidence
	Support           float64
	Listings          int
	Unpriced          Why // Valued, or PricedByDPS, PricedByDefences, NoTradeStat (§6.1)
}

type Inputs struct {
	Item      *parser.Item // the checked item (price.Result.Item); only read
	Engine    Engine       // nil: the engine could not be built; EngineErr says why
	EngineErr error
	Value     Valuer          // nil: the check has no comparable listings (V14)
	Rules     *modvalue.Rules // nil = modvalue.Default()
	// Report is called with a status line while the advisor works, and with the
	// first-pass advice (Final false) before any search. nil = none.
	Report func(status string, sofar *Advice)
	// Widen lets the Valuer widen a thin pool (Revision 7; round 7, m2): false = Widen is not called
	// (in the tests). The bound is the Valuer's own (price.MaxWidenSearches, 2). pricerth passes true.
	Widen bool
	// TargetedSearches: targeted searches allowed (§6.2); 0 = none (what pricerth passes, Revision 5),
	// more than MaxTargetedSearches counts as MaxTargetedSearches. With 0 the advice returned is the
	// first pass, Final.
	TargetedSearches int
	PriceBound    PriceBound // what the check's headline is: BoundNone, BoundCeiling ("under X"), BoundFloor ("over X") (Revision 9)
	CostSourceOff bool       // poe.ninja is switched off in the config (price.Options.DisableNinja) (Revision 9)
}

type PriceBound int // BoundNone, BoundCeiling, BoundFloor (Revision 9)

// ValueModel is the model behind a Valuer's values (Revision 5), for --debug; a Valuer may say it.
type ValueModel struct {
	Slope    float64 // b, log₁₀ divine per value unit
	Listings int     // n
	Fitted   float64 // the pool's fitted slope (HasFit only)
	HasFit   bool
	Now      float64 // V0
}
type Modeler interface{ Model() ValueModel } // optional on a Valuer
type WidenChecker interface{ CanWiden() bool } // optional on a Valuer: would Widen send a search now (round 7, m1)

const (
	MaxTargetedSearches = 5   // targeted trade searches per advice (§6.2)
	DivineSamples       = 200 // Divine Orb rerolls (§6.4), drawn from math/rand/v2 PCG with a constant seed
	WidenBelow          = 12  // price.WidenBelow: a model this thin (or without a fit) shows the widening line
	PriceGuard          = 0.5 // the guarded net's share of the gain at the low values (Revision 6 rule 1)
	RoughShare          = 0.20 // the largest share of a draw on estimated weights whose odds count as exact (Revision 8)
)

func Advise(ctx context.Context, in Inputs) (*Advice, error) // the error is ctx.Err() only
func Offered(it *parser.Item) bool                           // the item kinds that get the S action (§10)
type Money func(divine float64, sig int) string              // sig: numfmt.SigEstimate or numfmt.SigQuoted
func Render(a *Advice, money Money) []Line
func WriteText(w io.Writer, lines []Line) error // the --crafts text form (§10)

type Advice struct {
	Final    bool    // false for the first-pass advice handed to Report
	Verdict  Verdict // §9.1
	Steps    []*Step // the shown rows: the verdict's step, then Gains, Unvalued, Loses (§9.4)
	Blocked  []Blocked
	Quality     int       // the item's quality (coordinator ruling 7)
	QualityNote bool      // armour and martial weapons below 20%: the Before-you-list line (§9.4)
	Class       string    // the item class, lower case: the Reforge title note (§5)
	Now         Valuation // V0
	Searches    []string  // --debug: one line per widening search sent, then a Widen error; or targeted searches
	Model    *ValueModel // --debug: the value model, when the Valuer is a Modeler
	Withheld []string  // --debug, htc.StepError texts
	Reasons  []string  // --debug, htc.RefusalError reasons and engine errors
	Patch    string    // the engine's game patch, "1.0.0"
	PriceBound    PriceBound // Inputs.PriceBound (Revision 9)
	CostSourceOff bool       // Inputs.CostSourceOff and no looked-up price known: the note under the verdict (Revision 9)
}

type VerdictID int // VCorrupted (V1) … VNoPrice (V14), in §9.1 order; VBest is V6, or V15 while !Final; VCeiling is V16, when a step was moved for a ceiling (Revision 9, round 9b)
type NoAdvice int  // V13 reasons: PlainCopy, Unidentified, PendingForgemark, SlotsUncertain, EngineMissing, Refused, EngineTimeout, NowNotValued, BaseNotKnown
type Verdict struct {
	ID     VerdictID
	Reason NoAdvice // VNoAdvice only
	N      int      // Unidentified: the count
	Text   string   // VRarity: the rarity; VClass: the class; SlotsUncertain: the line; BaseNotKnown: the base
}

type Kind string     // "exalt", "chaos", "annul", "light", "essence", "desecrate", "divine", "reforge"
type Odds string     // "exact", "rough", "offers" (desecration), "none" (Reforge)
type Standing int    // Best, Gains, Unvalued, Loses: the §9.4 section of a row
type Step struct {
	Kind      Kind
	Engine    htc.Step // the engine's step; Light: Currency "annul", Omen "OmenofLight"; Divine: Name only
	Material  string   // Reforge: the material named in the title
	Uses      []Use    // what is bought, in title order
	Cost      float64  // divine; CostKnown false when any Use is unknown
	CostKnown bool
	Odds      Odds
	AssumedShare float64 // htc.Distribution.AssumedShare: above RoughShare, or not Exclusive, the odds are rough (Revision 8)
	Standing  Standing
	EV, Gain, Net, Ahead, Behind, Filler, Unvalued, Top float64
	Guarded     float64 // PriceGuard × (EV_low − V0) − C (§6.3, Revision 6 rule 1): the verdict's guard
	SE          float64 // Divine Orb: the standard error of its sampled EV (§6.4); 0 otherwise
	Confidence  Confidence // by influence (§6.3): --debug only (Revision 6 rule 6)
	Likely      *Likely // the most likely gain; nil when none
	Count, Mods int     // outcomes and distinct added modifiers
	AtLeast     float64 // desecration: an offer makes a profit, at least this share of bones (with a cost of 0 when it is not known)
	Offers      []Offer // desecration: up to three modifiers
	Why         Why     // Valued, or why the step as a whole is not
	TierUnknown bool    // an added essence roll has no known game tier (§6.1)
	FullSide    string  // desecration without a Necromancy omen while one side is full: "prefix" or "suffix"
	Unconfirmed bool    // R13: Divine Orb on an item with fractured or desecrated modifiers
	Ceiling     bool    // would be profitable, worked out from a ceiling: under Could not be valued (Revision 9)
	Marks       []string   // Reforge: the replaceable modifiers' lines
	Materials   []Material // Reforge: the allowed materials
	Variants    []*Step    // the group's other strengths and omens (--debug)
	Outcomes    []Outcome
}
type Use struct{ Name string; Each float64; Known bool }
type Material struct{ Name string; Each float64; Known bool; Floor int } // Floor 0, 35 or 50
type Offer struct{ Text string; AtLeast float64 }
type Likely struct{ Added, Removed string; P, Value float64 } // Added: the template with the merged range
type Outcome struct {
	P              float64
	Removed, Added string    // printed lines, "\n" between them; "" for none
	Roll           *htc.Roll // the added roll; nil for none
	Value          Valuation
	Why            Why
}
type BlockID int // NoOpenSlot, LevelTooLow, AlreadyDesecrated, DesecrationNoSlot, AlreadyCrafted,
                 // WhittlingTied, WhittlingLowest, NothingToMark, ReforgeFractured, ReforgeLevel (§9.4)
type Blocked struct {
	ID           BlockID
	Name         string // the orb or material named in the row
	Floor, Level int    // LevelTooLow
	What         string // WhittlingLowest: "desecrated", "crafted" or "fractured"
}

// Line mirrors ui.CraftLine (internal/ui/crafts.go); main converts it.
type LineKind string // "verdict", "fact", "detail", "heading", "step", "note"
type Line struct {
	Kind    LineKind
	Text    string // fact: the label; step: the title
	Indent  int
	Right   string // fact: the value; step: the §9.2 right text
	Gain    int    // −1, 0, +1: colours Right (Rust, Ash, Verdigris)
	Details []string // step rows: shown on hover (§10); a "label\tvalue" entry is laid out as a fact
}
```

**Needed from `internal/price`** (`main` adapts them to `craft.Valuer`):

```go
type Valuation struct {
	Divine, Low, High float64
	Confidence        Confidence
	Support           float64
	Listings          int
	Unpriced          string // "", UnpricedDPS, UnpricedDefences or UnpricedNoStat
}
const (UnpricedDPS = "dps"; UnpricedDefences = "defences"; UnpricedNoStat = "no stat")
type Revaluer struct{ /* … */ }
// NewRevaluer fails when res has no comparable listing (the No price state).
func NewRevaluer(ctx context.Context, res *Result, opts Options, deps Deps) (*Revaluer, error)
func (v *Revaluer) Value(it *parser.Item) Valuation
// Widen: price spec 9.8; at most MaxWidenSearches, only while the pool has no fit or fewer than WidenBelow listings.
func (v *Revaluer) Widen(ctx context.Context, wait func(time.Duration)) (added int, tried []string, err error)
func (v *Revaluer) Model() (b float64, n int, fitted float64, hasFit bool, v0 float64)
const (WidenBelow = 12; MaxWidenSearches = 2)
// Search returns *trade.RateLimitError when the wait would exceed MaxLadderWait, ErrAdviceBudget after MaxAdviceSearches.
func (v *Revaluer) Search(ctx context.Context, it *parser.Item, wait func(time.Duration)) (added int, err error)
func (v *Revaluer) Cost(ctx context.Context, name string) (divine float64, ok bool) // CurrencyCost, memoised
func (v *Revaluer) Replaceable(it *parser.Item) []int
const MaxAdviceSearches = 5
var ErrAdviceBudget = errors.New("price: advice search budget spent")
func CurrencyCost(ctx context.Context, deps Deps, opts Options, name string) (divine float64, ok bool)
```

**Needed elsewhere:** `trade.IsLocalDamageText`, `trade.IsLocalDefenceText`, `trade.IsPlaceholder` and `trade.BuildQueryWith` (all exported today).

## 8. Costs

- `CurrencyCost(name)` works like this:
  - "Divine Orb" → 1;
  - otherwise `GameLookup.ExchangeID(name)` → `ExchangeCategory(id)` → `sources.Ninja.Currency(ctx, opts.League, id, name, "", category)` → `Quote.Divine`.
- The names asked for are `htc.Step.Name` and `OmenName` (the game's, N6 delivered), "Divine Orb", and the Forgemark material names.
- Prices are memoised per S press (`Revaluer.Cost`; one `Revaluer` per press).
- Any failure, or `DisableNinja`, makes the price unknown. The step then shows `price unknown` (or `{−m} before cost` when it leaves the item worth no more than now anyway, §6.3), cannot be the verdict, and is never called too expensive (review r8).
- Money is shown in the unit of the check's headline (divine when it has none), formatted by `internal/numfmt` as the overlay formats it (§5 there): short units ("div", "ex", "chaos"), no trailing zeros, values and nets with 2 significant digits (`numfmt.SigEstimate`), costs with 3 (`numfmt.SigQuoted`), and a value under 0.01 of its unit moved to the next smaller unit. `craft.Render` takes this as its `Money` function from `main`.

**Names, as the game prints them.** Every one has an exchange id in `internal/gamedata/testdata/static.json`:

| Group | Names |
|---|---|
| Currency | Exalted Orb, Greater Exalted Orb, Perfect Exalted Orb, Chaos Orb, Greater Chaos Orb, Perfect Chaos Orb, Orb of Annulment, Divine Orb |
| Ritual | Omen of Sinistral Exaltation, Omen of Dextral Exaltation, Omen of Whittling, Omen of Sinistral Erasure, Omen of Dextral Erasure, Omen of Sinistral Annulment, Omen of Dextral Annulment, Omen of Light, Omen of Sinistral Crystallisation, Omen of Dextral Crystallisation, Omen of Sinistral Necromancy, Omen of Dextral Necromancy |
| Abyss | Gnawed, Preserved and Ancient Jawbone, Rib and Collarbone |
| Essences | Perfect Essence of the Body … of Opulence (19); Essence of Hysteria, Delirium, Horror, Insanity |
| Verisium | Runic, Adaptive, Protective, Expansive, Swift, Cyclonic, Prismatic, Mystic, Sovereign, Celestial and Transcendent Alloy, The Runebinder's Alloy, The Runefather's Alloy |
| Forgemarks | Crimson Iron, Sanguine Iron, Sovereign Iron, Scarlet Hide, Incurable Hide, Undying Hide, Vermilion Gold, Auric Gold, Eternal Gold |

Upstream names the corrupted essences "Perfect Essence of Hysteria" (a tier name), and likewise Abyss and Breach. The game has no "Perfect" in these names; `htc` returns the game names (N6, delivered), and also restores the apostrophes of The Runebinder's and The Runefather's Alloy.

## 9. User-visible strings (exact)

`{m}` is money via `Money(divine, sig)` (§8), e.g. `0.35 div`, `1.1 div`: a cost with 3 significant digits, every other amount with 2. `{±m}` has its sign, a minus as "−". `{p}` is a percentage: whole numbers, with "under 1%" for 0 < p < 0.5; a share within 1e-9 of 1 prints `100%` and one within 1e-9 of 0 prints `0%` (round 7, m5: a sum of chances carries rounding). All strings follow overlay §5: sentence case, one fact per line, no "·", "≈" or "→".

### 9.1 Verdicts

| id | text |
|---|---|
| V1 | `Leave it as it is: corrupted items cannot be modified.` |
| V2 | `Leave it as it is: mirrored copies cannot be modified.` |
| V3 | `Leave it as it is: sanctified items are reported to be locked (not confirmed).` |
| V4 | `Leave it as it is: this item cannot be modified.` |
| V5 | `Identify the item first.` |
| V6 | `Best next step: {title}.` |
| V7 | `Leave it as it is: no step makes a profit on average.` (every step has a usable net and loses, a loss before cost included (§6.3, round 5 B.1); nothing is under `Could not be valued`) |
| V8 | `Leave it as it is: no step that could be valued makes a profit on average.` (every usable net loses; some rows are under `Could not be valued`, a Divine Orb too close to call included (§6.4, round 7 I2)) |
| V9 | `No step could be valued well enough to recommend; the possible ones are below.` (no qualifying step, and some step is a rough gain or no step has a usable net at all; Revision 6 rule 4) |
| V10 | `Leave it as it is: no craft the advisor knows applies to this item.` |
| V11 | `No craft advice for {rarity, lower case} items yet.` |
| V12 | `No craft advice for {class, lower case} yet.` (the crafting data has no base of the item's class: `htc.Item.ClassKnown` false) |
| V13 | `No craft advice: {reason}.` Reasons: `the copy has no modifier headers` · `{n} modifier(s) could not be identified` · `it has a pending Forgemark` · `open slots are not certain for this item ({line})` · `the crafting engine could not be loaded` · `the crafting data has no base named {base}` (the data knows the class but not the base, e.g. a base of a newer patch: `htc.Item.BaseID` "" with `ClassKnown`; Revision 6) · `no listing is close enough to this item to value a craft` (the checked item itself has no value although a Valuer exists: no rows; review of Task 5, A-m1). An engine time-out has its own line: `No craft advice: working out the odds took too long. Close this panel and press S to try again.` (the first S closes the open panel; review of Task 5, A-m4) |
| V14 | `No step can be valued: this item has no price.` (No price state; the steps are listed with the right text `no price for this item`) |
| V15 | `Best so far: {title}.` (first-pass advice while searches are still running, §6.2; the final advice has V6 or one of V7–V9) |
| V16 | `No step is recommended: the price above is a ceiling, so a profit cannot be valued.` (the check's headline is `under X` and a step that would be profitable was moved to `Could not be valued` for it, Revision 9; when no step was moved, V7–V9 stand, round 9b) |

Whether some step is a rough gain or has a usable net (V9 against V7 and V8) is decided over every variant of every group, not only the shown rows: a row can be a group's best case with another variant behind it (fix round 2, m1). Whether a row is under `Could not be valued` (V7 against V8) is decided by the rows.

### 9.2 Step rows

A row is the title and, on the right, one figure or a few words, coloured by `Gain`.

| Kind | Title | Right |
|---|---|---|
| exalt | `{orb}` · `{orb} with {omen}` | `{±net}` |
| chaos | `{orb}` · `{orb} with Omen of Whittling` · `{orb} with {Erasure omen}` | same |
| annul | `Orb of Annulment` · `Orb of Annulment with {omen}` | same |
| essence | `{essence or alloy}` · `{…} with {Crystallisation omen}` | same |
| desecrate | `{bone}` · `{bone} with {Necromancy omen}` | `rough odds` |
| divine | `Divine Orb` | `{±net}` |
| reforge | `Reforge with {material}` | `result is random` |

`{±net}` is the expected result after cost (the profit); the footer's definition of profit says so (§9.4, Revision 8), not the headings. Confidence never changes
the right text (Revision 6). It changes in these cases:
- a step that would be under `Profitable on average`, worked out from a ceiling (Revision 9): `price is a ceiling`, under `Could not be valued`, tone 0;
- a gain whose guarded net is not above 0 (a rough gain, §6.5): `{+net}, rough`;
- a Divine Orb whose net is above 0 but not above twice its sampling error (§6.4): `too close to call`, under `Could not be valued`, tone 0 (round 7, I2);
- U > 10% as printed: `{U} not valued`, e.g. `34% not valued`;
- rough odds (more than `RoughShare` of the draw on estimated weights, or a table that is not exclusive; Revision 8): `rough odds`;
- an unknown cost: `price unknown`; when the step loses before its cost (§6.3, round 5 B.1, round 7 I1): the computed
  `min(EV − V0, 0)` as a signed amount, then ` before cost`, e.g. `−4.6 div before cost` (0 when the step neither gains nor loses before its cost: `0 {unit} before cost`, never `−0`);
- not valued: the short reason of §6.1 — `text not known`, `damage not known`, `defences not known`,
  `no trade stat`, `no price for this item`, `took too long`;
- a Divine Orb under R13 with `net − 2·SE > 0`: `not confirmed here` (with net ≤ 0 it shows its net under `Loses`, as in sketch 1; within 2·SE, `too close to call`).

When several apply, the first in this order wins: worked out from a ceiling (Revision 9), not valued, unknown cost (a loss before cost first), Reforge's `result is random`, rough odds or desecration (`rough odds`), U > 10% as printed, a net that is not finite (`not valued`), R13, a sampled net within its error, a rough gain.

`Gain` is +1 for a net > 0 that is not a rough gain, −1 for a net < 0 and for a loss before cost below 0, and 0 otherwise: a rough gain and `too close to call` are in the neutral tone (round 5: the gain colour says "this holds"). Rows without a usable net have Gain 0.

A step that cannot be used on the item is a row too: the title is the step or group, the right text a short
reason, and `Details` holds the full sentence (§9.4).

### 9.3 The lines of a step

For the verdict's step these lines follow the verdict in the panel; for every other row they are its
`Details` (hover), facts written as `label<TAB>value`.

Exclusive steps and Divine, in this order, each only when it applies:

| # | Kind | Label or text | Value |
|---|---|---|---|
| 1 | fact | `Cost` | `{m}`, or `price unknown` |
| 2 | detail | with two or more things to buy: `{name} {m} and {name} {m}.` (three: `{name} {m}, {name} {m} and {name} {m}.`); an unknown one reads `{name} price unknown` | |
| 3 | fact | `Worth now` | `{V0}`; `under {V0}` when the price above is a ceiling, `over {V0}` when it is a floor (Revision 9). A step worked out from a ceiling has the detail `Worked out from a ceiling, not from the item's price.` after its chances |
| 4 | fact | `Worth after, on average` | `{EV}` (Gain +1 when EV > V0, −1 when below) |
| 4a | fact | `Estimated profit` (the verdict's step only; other rows show their net on the right) | `{±net}` (Gain ±1, as a row's right text) |
| 5 | fact | `Chance of a profit` | `{ahead}` |
| 6 | fact | `Chance it ends worth less` | `{behind}` |
| 7 | fact | `Chance of a modifier buyers ignore` | `{filler}` (filler > 0) |
| 8 | fact | `One result in twenty is worth at least` | `{top}` (top > V0 + C) |
| 9 | detail | `Most likely gain: {text}, {p}, then worth about {m}.` · with a removal: `Most likely gain: {added} in place of "{removed}", {p}, then worth about {m}.` · none: `No outcome makes a profit.` | |
| 10 | detail | `{k} outcomes from {n} modifiers.` (Divine: `Valued over 200 sample rerolls.`; a Divine Orb too close to call has instead, as its last detail, `The average is {±net} over 200 sample rerolls, give or take {2·SE}: too close to call.`, §6.4) | |
| 11 | detail | `Rough odds: some weights in this pool are estimates, not published.` (rough odds) · exact odds whose share of estimated weights rounds to 1% or more (Revision 8): `About {n}% of these odds rest on estimated weights.` (n in whole percent) | |
| 12 | detail | `{U} of outcomes cannot be valued ({reason}); they count as the lowest valued outcome, and never as more than the item is worth now.` (U > 0; fix round 2, m3; `{reason}` the sentence of §6.1, e.g. `the item's armour, evasion and energy shield after the craft cannot be worked out from its lines`) | |
| 13 | detail | `Rough estimate: the profit does not hold if buyers pay half as much for each modifier as estimated.` (what the guarded net tests, §6.5; round 8, m-8) on a row under `Gains` (a usable step, so a known cost) whose net is above 0 and whose guarded net is not (a rough gain, §6.5; Revision 6 rule 5; review M2: never on a row under `Could not be valued` or `Loses`). There is no line about the item's own price: a low V0 confidence is one note of §9.4 | |

Fix round 1:
- **Cost not known** (`CostKnown` false): line 5 keeps its value under the label `Chance it ends worth more`; lines 8 and 9 and a desecration's `At least …` facts are left out; after line 6 (for a desecration, in place of those facts) comes the detail `The cost is not known, so no profit can be given.`
- A number that is not finite is never printed: such a fact is left out, and a row whose net is not finite has no usable net: the right text `not valued` under `Could not be valued` (Revision 6).
- Line 10 is left out when the step has no outcomes.

Extra lines by step (details):
- **Annul with Light:** first `Removes "{text}", the item's desecrated modifier.`
- **Essence or alloy whose added roll has no known game tier** (`Step.TierUnknown`, §6.1), after line 10: `Tier not known: the game's tier for this essence modifier is not in the data, so it is valued as an unknown tier.` (coordinator ruling, Revision 4 item 16)
- **Divine:** first `Rerolls every modifier value on the item, the good rolls too.` On items with fractured or desecrated modifiers: `What it does to fractured and desecrated values is not confirmed.`
- **Desecrate:** `Cost` (lines 1–2), then in place of 3–13:
  - `It offers three modifiers and you keep one.`
  - `Rough odds: the weights of desecrated modifiers are not published.`
  - fact `At least one offer makes a profit` → `at least {q} of bones`; when the bound is 0, the detail `No offer is known to make a profit.` in its place (round 5, B.2)
  - up to three facts `{text}` → `at least {x} of bones` (none when the bound is 0)
  - then `Gnawed bones work up to item level 64.` (Gnawed) or `Ancient bones only offer modifiers of level 40 or more.` (Ancient)
  - and, when one side is full and no Necromancy omen is used: `With the {side} side full, which side a bone adds to without a Necromancy omen is not confirmed.`
- **Reforge** (the title names the slot's base material; the cost is one per mark):
  - `This cannot be undone.` (first, before the cost, rulings 1 B.2)
  - one `Mark: "{text}".` per replaceable modifier
  - `Each mark becomes a random fractured modifier at the bench.`
  - `The item must not be equipped.`
  - one fact per allowed material: `{material}` → `{m}`, or with a floor `{m}, modifier level {35|50} or more (not confirmed)`
  - `Crimson Iron works up to item level 64.` (weapons and quivers)

### 9.4 Headings and other lines

The panel runs in this order; a section with nothing in it is left out:
1. the verdict; then, as details, `The price above is a floor: profits may be larger.` under a floor and `Craft costs come from poe.ninja, which is switched off in config.json.` when the source is off and no price is known (Revision 9); then the verdict step's lines (§9.3);
2. `Also profitable on average` (`Profitable on average` when there is no verdict step): every other step with a usable net above 0 — a value, a known cost, exact odds, U ≤ 10% as printed — largest first, whatever its confidence; right text `{+net}`, or `{+net}, rough` when the guarded net is not above 0 (Revision 6 rule 3); a Divine Orb only when `net − 2·SE > 0` (§6.4);
3. `Could not be valued`: a Divine Orb too close to call first (`too close to call`, §6.4), then, in group order, steps without a usable net — an unknown cost (`price unknown`) unless the step loses before its cost, rough odds (`rough odds`), U > 10% (`{U} not valued`), not valued at all (the short reason), an R13 Divine Orb that gains (`not confirmed here`);
4. `Loses on average`: the steps with a usable net ≤ 0, and the steps whose price is unknown but that lose before their cost (round 5, B.1), smallest loss first by the amount they print (a loss before cost by that loss; round 7, I2), whatever their confidence; right text `{−net}` or `{−loss} before cost`, never a `+`;
5. `Cannot be used on this item`: one row per reason below;
6. `Before you list it`;
7. the notes: when V0's confidence is low and there are step rows, first `This item's price is a low-confidence estimate; profits and losses scale with it.` (Revision 6 rule 5); then the two notes below.

**Cannot be used** (row title · right text · the full sentence in `Details`):

| Title | Right | Details sentence |
|---|---|---|
| `Exalted Orb` | `no open slot` | `Exalted Orb: no open slot.` |
| `Perfect Exalted Orb` (`Greater …`, and the Chaos forms) | `item level too low` | `{orb}: no modifier of level {50\|35} or more can roll at item level {L}.` |
| `Desecration` | `already desecrated` | `Desecration: the item already has a desecrated modifier (one per item).` |
| `Desecration` | `no open slot` | `Desecration: no open slot.` |
| `Essences and alloys` | `already crafted` | `Essences and alloys: the item already has a crafted modifier (one per item).` |
| `Omen of Whittling` | `not confirmed here` | `Omen of Whittling: several modifiers share the lowest level; what Whittling does then is not confirmed.` |
| `Omen of Whittling` | `not confirmed here` | `Omen of Whittling: the lowest-level modifier is {desecrated\|crafted\|fractured}; what Whittling does then is not confirmed.` |
| `Reforge` | `nothing to mark` | `Reforge: no modifier to mark; every modifier counts for the price.` |
| `Reforge` | `not confirmed here` | `Reforge: the item has a fractured modifier; Forgemarks on such items are not confirmed.` |
| `Reforge` | `not confirmed here` | `Reforge: {Scarlet Hide\|Vermilion Gold} above item level 64 is not confirmed to work.` |

- Before you list it (detail): `Quality is {q}%: buyers see it as if it were 20%, so raising it does not change the price.` (armour and martial weapons, quality < 20)
- Notes (kind note, last, one line each):
  - `Profit is the average worth after a step, minus the worth now and the step's cost. Values are this item's price, scaled by what its modifiers are worth after the craft.` (Revision 5; was: listings compared again)
  - `Odds from POE2 How To Craft, patch {patch}.`
- Status lines (through `Inputs.Report`; the overlay shows the latest):
  - `Working out the crafts…`
  - `Looking at more listings to learn what each modifier is worth…` (while widening a thin pool when a search can be sent, §6.2, Revision 7, round 7 m1)
  - `Valuing outcomes ({i} of {n})…`
  - `Searching the trade site ({i} of {k})…` (targeted searches, unused by pricerth)
  - `Waiting {s} s for the trade site's rate limit…` (widening or targeted searches)

## 10. Overlay and `--crafts`

**When S is offered** (overlay §6.5; rulings 1 D.2).
- `craft.Offered(it)` is true for equipment of rarity normal, magic or rare, in any state.
- It is false for uniques, currency, gems, waystones and jewels.
- `main` sets `ui.Options.Crafts` only when `craft.Offered(item)` holds. The overlay's own `canCraft` (in the tree) then adds the state rule: Final or No price, never while running. Today's `craftsOffered` would also offer S for uniques, waystones and jewels; with this rule in `main`, `ui` needs no change for it.

**Wiring.**
- `ui.Options.Crafts` is `ui.CraftsFunc` (`func(ctx, res *price.Result, report func(ui.CraftStatus)) ui.CraftAdvice`, overlay §7.3). It is set before `ui.Show` (rulings 1 D.4).
- `main`'s closure builds the `price.Revaluer` (none in the No price state), wraps it in an adapter that implements `craft.Valuer` (price's `Valuation`, `Confidence` and `Unpriced` mapped to craft's), calls `craft.Advise` and `craft.Render`, and converts the `[]craft.Line` to `ui.CraftLine` (Kind by name, Right → `Cost`, Details → `Details`). `Inputs.Report` is forwarded as `ui.CraftStatus{Text, Advice}` with the advice so far rendered the same way. The engine (`htc.New`) is built once, lazily, on the first S; its error becomes `Inputs.EngineErr`.
- `CraftAdvice.Retry` is true when the run ended without advice because its context was cancelled, when the engine ran out of time (V13 `… Close this panel and press S to try again.`, which keeps its lines), and after a recovered panic: a panic anywhere under the advisor shows the one line `The craft advisor stopped with an internal error.` (kind detail) and prints `pricerth: craft advisor: {panic}` with the stack to stderr; the next S runs the advisor again (coordinator rulings after Task 5; review of Task 5, A-I1).
- The overlay already runs the callback in a goroutine, cancels it on close, and reuses the answer on the next S (`craftStart`).

**Layout.** Overlay §7.3 is the authority for how the lines look (verdict, facts, details, headings, step
rows with hover details, notes, results so far). When the panel cannot show every line it ends with the overlay's
`{n} more below`.

**Sketch 1: the user's ring** (`ring_skull_whorl.txt`).
- Facts: full, with the desecrated "of Raiding". Rings have no inferred weights, so the odds are exact.
- Money values are illustrative, from an assumed V0 of 1.2 div.
- The steps are the real ones for this item.

```
 Leave it as it is: no step makes a profit on average.
 Loses on average
   Divine Orb                                              −0.31 div
   Orb of Annulment with Omen of Light                     −0.35 div
   Perfect Essence of the Mind with Omen of Sinistral…     −0.48 div
   Chaos Orb with Omen of Dextral Erasure                  −0.62 div
 Cannot be used on this item
   Exalted Orb                                          no open slot
   Desecration                                    already desecrated
   Omen of Whittling                              not confirmed here
   Reforge                                           nothing to mark
 Profit is the average worth after a step, minus the worth now and the step's cost. Values are this item's price, scaled by what its modifiers are worth after the craft.
 Odds from POE2 How To Craft, patch 1.0.0.
```

Behind it:
- "of Raiding" (`Rings/ItemFoundRarityIncrease`, level 24) is the lowest level, and it is desecrated (R14).
- Light removes it with certainty (R10); the engine alone would have said 0 (D2).
- Essences need a Crystallisation omen because both sides are full (D8). The candidates are the Mind (level 72), Runic, Sovereign and Swift Alloys, and Hysteria (level ≤ 75).

**Sketch 2: an open prefix and an open suffix** (`gear_Dire_Nail.txt`: Topaz Ring, item level 51, two prefixes and two suffixes). The odds are real. The values are illustrative, from V0 = 0.35 div.

```
 Best next step: Exalted Orb with Omen of Dextral Exaltation.
   Cost                                                     0.07 div
   Exalted Orb 0.01 div and Omen of Dextral Exaltation 0.06 div.
   Worth now                                                0.35 div
   Worth after, on average                                  0.47 div
   Estimated profit                                        +0.05 div
   Chance of a profit                                            34%
   Chance it ends worth less                                     41%
   Chance of a modifier buyers ignore                            30%
   One result in twenty is worth at least                    1.1 div
   Most likely gain: +(16–30)% to Fire Resistance, 5%, then worth about 0.9 div.
   66 outcomes from 16 modifiers.
 Also profitable on average
   Chaos Orb with Omen of Whittling                        +0.02 div
 Could not be valued
   Preserved Collarbone                                   rough odds
 Loses on average
   Swift Alloy                                             −0.05 div
   Orb of Annulment                                        −0.08 div
   Divine Orb                                              −0.64 div
 Cannot be used on this item
   Perfect Exalted Orb                            item level too low
   Reforge                                           nothing to mark
 Profit is the average worth after a step, minus the worth now and the step's cost. Values are this item's price, scaled by what its modifiers are worth after the craft.
 Odds from POE2 How To Craft, patch 1.0.0.
```

Behind it:
- **Whittling** is offered: the lowest level is Collector's (29), which is unique and plain.
- **Ancient bone.** It is not shown as the best bone variant: at item level 51 no desecrated modifier can roll (all are level 65).
- **Perfect Exalted Orb.** `htc` withholds it with `ErrNoEffect` while the plain Exalted Orb is listed, hence `item level too low` (§4.3). The Perfect Chaos Orb is withheld with `ErrInconsistent` (ΣP = 0.5) and is not a row.
- **Exalted Orb.** The plain orb has 121 outcomes from 27 modifiers, and Fire Resistance carries 5.2% of the chance. With Omen of Dextral Exaltation there are 66 outcomes from 16 suffix modifiers, and Fire Resistance carries 8.6%. Its three tiers at levels 24–48 (16–30%) carry 5%. The panel shows only the best variant.

**Sketch 3: corrupted** (a Sol Curtain with `Corrupted`):

```
 Leave it as it is: corrupted items cannot be modified.
```

**`pricerth check --debug --crafts [--file F]`.**
- `--crafts` without `--debug` is an error: `--crafts needs --debug`.
- After the normal debug output, the command prints:
  - `=== crafts ===` and the `Render` lines as text: two spaces per indent, then Text and Right separated by two spaces, with every row's `Details` printed under it one indent deeper;
  - before the variants, when the Valuer says its model: `value model: {b} per unit ({n} listings, fitted {b_fit}); now {V0}` (`fitted none` without a fit; b and b_fit with two decimals, V0 as money, `under {V0}` or `over {V0}` when the price above is a bound, Revision 9; Revision 5);
  - `--- variants ---`: every evaluated variant as `{title}: net {±m}, ahead {p}, behind {p}, {odds}, {confidence}` (`{odds}` is `exact` or `rough`, with ` ({n}% estimated)` when the share of estimated weights rounds to 1% or more, Revision 8: `exact (17% estimated)`), with `net {±m}, guarded {±m}` when the guarded net prints differently (§6.5 condition 5); the Divine Orb's net is followed by its sampling error, `net −1.5 div ±0.13 div` (in divine when the panel's money would turn so small an amount round, §6.4; no `±` part when the error is below 1e-9 × |EV|, round 7 m6); an unknown price reads `net not known (price unknown)`, or `net {−m} before cost (price unknown)` for a loss before cost; a desecration reads `{title}: an offer makes a profit in at least {p} of bones, offers, {confidence}`, and `{title}: net not known (price unknown), offers, {confidence}` when its price is unknown (round 8, m-3: no line says "profit" where no cost was subtracted);
  - `--- outcomes: {title} ---` for the shown rows: one line per outcome under the three §6.3 headings, `{p}  {value}  {confidence}  {text}`;
  - `--- searches ---`: `Advice.Searches`: one line per widening search tried, as price's `tried` gives it (e.g. `without +158 total maximum Mana: 37 listings, 9 added`, or `near: not sent: {reason}` for a search the rate limit or the deadline kept back), then `widening stopped: {error}` when `Widen` returned an error (every search it sent failed); or `none` when `Widen` tried nothing (Revision 7);
  - `--- withheld ---`: `Advice.Withheld` (one `htc.StepError` per line), or `(none)`;
  - `--- reading ---`: `Advice.Reasons`, or `(none)`;
  - `--- engine ---`: `POE2 How To Craft {commit} ({date}), patch {patch}`.
- When the check ended without a result: `=== crafts ===` and `crafts: no result to value with` (review of Task 5, A-m3). A recovered panic prints `crafts: internal error: {panic}` (the stack to stderr).

## 11. Errors and offline

| Situation | Behaviour |
|---|---|
| Engine fails to load (embedded, so only a broken build), or `Read` fails | V13 `the crafting engine could not be loaded`. The error goes to `--debug` (`Advice.Reasons`); a verdict line has no hover details. |
| A table exceeds its time budget (`htc` withholds the step with `ErrTimeout`) | That variant has the right text `took too long`; when no variant of its group is valued, the group's row is under `Could not be valued` with that text. |
| The item had no trade search, or no `Compared` | V14. Steps listed unvalued. |
| A widening search fails | Widening goes on to the next search, within the bound of 2 (price's `Widen`, its round 8). Values come from the pool as it is then; `--debug` lists the failed search (`…: failed: {error}`), and `widening stopped: {error}` under `--- searches ---` only when no search added a listing. The advice is otherwise as without widening (Revision 7). |
| The rate limit is beyond 10 s, or the deadline is near | The search is not sent and widening stops; `--debug` lists the search as not sent, with the reason (`near: not sent: {reason}`, price's line). The advice is otherwise as without widening (round 7, m3). |
| Currency price unknown (offline, poe.ninja down, `DisableNinja`) | `price unknown` for that step, or `{−m} before cost` when it loses before its cost (§6.3). It is never the verdict and never "too expensive". With poe.ninja switched off in the config and no price known, one line under the verdict says so (Revision 9). |
| Overlay closed while working | Context cancelled. Nothing is shown and nothing is written except the trade result cache. |

The engine and its data are embedded, so the advisor works offline apart from the currency prices and, for a thin pool only, at most two widening searches (Revision 7). Without a network, a widening search fails and the advice uses the pool it has (in the tests `Inputs.Widen` is false and nothing is sent).

## 12. Licence

- `internal/htc` contains upstream's AGPL-3.0 bundle and data, with:
  - `LICENSE`;
  - `NOTICE.md` (upstream, commit, what is ours);
  - `UPSTREAM.json`;
  - the build script `tools/htc/build.sh`.
- No other package contains upstream code or data.
- The README states: "The craft advisor includes POE2 How To Craft (AGPL-3.0). A pricerth binary built with it falls under the AGPL-3.0: if you distribute it, you must offer its complete source under that licence."
- Nothing from Craft of Exile is used, in code, tests or data.

## 13. Not in version 1

The original scope below is historical. Section 17 covers the subsequent planner,
normal and magic equipment, boss omens and independent market comparison.

- **Two-step lines.** The engine evaluates single steps, and version 1 gives single-step advice. Two obvious cheap pairs are left out:
  - Orb of Annulment then Exalted Orb, to swap a weak modifier for a random one with a fresh slot;
  - Omen of Light + Annulment, then a bone.

  Chaos with Whittling is already one step. A later version could value a pair as the expected value over the first step's outcomes of the best second step. `plan.ts` `evaluatePlanFrom` gives the success odds of a fixed sequence, but not a value.
- **The upstream planner link.** An `Open in POE2 How To Craft` action would encode the item as upstream's `?s=` share payload (`src/lib/workspace.ts` `encodeWorkspace`: item tab with base id, level, rarity, prefixes, suffixes and runes). This needs our `htc.Item` in that shape and an external URL.
- **Not covered yet:**
  - magic and normal items (transmute, augment, regal, essences);
  - boss omens, Abyssal Echoes, Greater Exaltation;
  - runes (`withRunes`, Serle's Triumph);
  - Forgemark valuation;
  - catalysts, Vaal Orb, Fracturing Orb, Hinekora's Lock, Bloodmarks.
- **The `— N% Increased` marker beyond the Divine Orb** (parked in round 8, after the parser's review; both are display-only, since value units come from tiers):
  - a modifier a step adds to a marked item is shown with its roll before the increase, as the engine's template gives it, not as the game would print it after the catalyst's quality;
  - removing the crafted modifier that causes an increase leaves the other modifiers' values increased in the outcome's lines.

## 14. Corrections for `docs/reference/crafting-mechanics-1.0.md` (dated 2026-12-16)

1. **Crimson Iron** shows "Maximum Item Level: 64" (`cur_Crimson_Iron.txt`, first-hand). §1.2 says "none". Whether Scarlet Hide and Vermilion Gold have the same limit is not known.
2. **Forgemarks on fractured items.** Trade listings carry forgemarked fractured modifiers next to other fractured ones (the Plague Strike bow; the Hypnotic Collar with a pending Greater Forgemark). This contradicts "an item with any fractured mod cannot be Forgemarked" (§1.3, §2.25.5). The "cannot be Forgemarked again" sentence is removed.
3. **Quality effect.** poe2db's 1.0 text: "Armours gain 1% more Armour, Evasion, Energy Shield and Runic Ward per Quality; Martial Weapons gain 1% more Physical damage per Quality". Add it to §2.24.
4. **Engine disagreements** D1–D12 (§4.7) are recorded with the side the advisor follows. D1 (transmutation and augmentation floors 44 versus 55) and D2 (Omen of Light on bone-placed ordinary modifiers) are the ones a player would hit.
5. **Desecration offer weights.** The 2,500 weight per desecrated modifier is upstream's measurement from 40 bones, not published data. Add it to §2.23.6 as UNCONFIRMED.

## 15. What `craft` needs from `internal/htc` beyond its brief

All eleven are delivered (`sdd8/htc-report.md`, fix round 1). Where the delivery differs: N7 is an index into `htc.Item.Mods` plus `Placed.Header`; N8's Whittling step is dropped by `craft` (R14); N11 is per step since fix round 1 (`ErrTimeout` in `Withheld`); a crafted modifier keeps the header's tier and name (`Placed.Essence` holds the essence).

- N1. **Read from pricerth's parser.** The input is the header groups described in §4.2, not raw text, because upstream's reader misses two-word headers. Each group gives its lines, side, tier name, tier, and the fractured, desecrated and crafted flags.
- N2. **Exclusive steps must be exact or absent.** A step is listed only when its outcomes sum to 1, or it is a desecration. This covers D8 and the Erasure "no removable modifier" case.
- N3. **Desecration draws.** Give the single-draw p per outcome (not `desecrationOffered`), plus the offer count. `Exclusive` is false.
- N4. **`Assumed` per step**, by the narrow rule of §4.6, and always true for desecration (the data does not tag the 2,500 weight). Its measure, `AssumedShare` (htc round 4), is what the odds rule uses since Revision 8.
- N5. **`Roll.Tier` is the game's tier number** (1 = best), equal to the copy's `(Tier: N)` on read. The test is the user's ring.
- N6. **`Step.Name` and the omen and bone names as the game prints them** (§8), including the corrupted essences without "Perfect". Variant ids are kept for the engine.
- N7. **The removed modifier's header group**, so `craft` can drop the right lines: `Outcome.Removed` points back to the `Placed` index.
- N8. **Modifier levels.** For R14, `Item` exposes each `Placed.ItemLevel` (the brief has it). `craft` decides ties and the desecrated, crafted or fractured case itself, and drops the Whittling step that `htc` lists.
- N9. **No gate of ours inside `htc`**, so the rules stay visible in one place. R7, R8, R9, R10 and R14 are `craft`'s.
- N10. **Bone variants.** Gnawed and Preserved are the same draw (floor 0). Ancient is `ANCIENT_BONE_FLOOR`.
- N11. **A per-call time budget** (brief "Safety"), surfaced as a typed error so `craft` can say `took too long`.

## 16. Testing (shape; the plan gives the exact cases)

- **Engine.** `internal/htc` is tested by its own task (brief: golden goja = Node). The `craft` tests use the real embedded engine, offline.
- **Values.** The `craft` tests use a fake `Valuer`: a deterministic value per hypothetical, e.g. V0 plus a table keyed by added text. So expected values, chances and verdicts are exact numbers. `price.Revaluer` is tested with the fake trade API of `run_test.go`. The test asserts that `Value(res.Item)` equals the check's own estimate when the estimate came from the estimator.
- **Items**, copied into `internal/craft/testdata/items/` from `internal/htc/testdata/items/` (real advanced copies, 10–37 lines each): `ring_skull_whorl.txt` (the user's ring, byte-identical to the scratchpad copy), `ring_dire_nail.txt`, `ring_rift_eye.txt`, `bow_plague_strike.txt`, `bow_plague_thunder.txt`, `amulet_sorrow_rosary.txt`, `amulet_hypnotic_collar.txt`, `bow_corrupted_oblivion_branch.txt`, `sceptre_hate_star.txt`, `ring_normal_sapphire.txt`; and from the tune set `chest_ev_life_res__00_Hate_Pelt.txt` as `body_hate_pelt.txt` (an evasion hybrid; read since the wrapper's multi-line fix, so the unidentified case is made in memory from the Dire Nail). From `internal/htc/testdata/corpus/rares-1.0.txt.gz` (Revision 8): `belts/002` as `belt_ghoul_harness.txt` (one open prefix; its plain Exalted Orb draws 1/6 on estimated weights and is exact) and `wands/004` as `wand_blood_charm.txt` (one open prefix; 0.34, rough).
- **No network in tests.** There is no RePoE data and nothing from Craft of Exile.

## 17. Crafting and price checks after version 1

The application enables these paths for **S** and `--debug --crafts`. The item
gates still apply. The price check on its own does no crafting work.

### Costs and bases

Use `crafts.budget_divine` in config.json as a total cap in divine orbs. Zero
is unlimited. Apply the limit to known costs before choosing the variant to
show in each group. An unknown price remains visible as unknown and cannot
qualify for a recommendation. When every priced option exceeds the cap,
say so. Never advance past a price bound into planning or market comparison.

For normal equipment, allow a copy without advanced headers if the engine
can read it. For magic equipment require advanced headers. List only engine
steps with an exclusive outcome table for transmutation, augmentation, regal,
regular essences and supported annulments. Show up to three named rolls,
the probability of at least one key or valuable line in the added modifier,
and the share with unreadable text or estimated weights. A change of rarity
needs a fresh price check. Do not transfer a rare-item profit model to a base.

### Two-step routes

For each legal priced annulment, including its eligible omens, enumerate
each possible removal. Read the resulting item through the engine. Compare
stopping there against the ordinary, Greater and Perfect Exalted Orb outcomes
the engine permits. Cache the table for each removed modifier within the run.

For a removal with probability p and a subsequent roll with conditional
probability q, the path probability is p × q. The path cost includes both
currencies and any omen. Stopping pays only the first cost. Compare ending
values with the original item and charge each cost once. Discard paths above
budget. Require a continuation to improve both the mean net and its guarded
value relative to stopping. Combine the chosen branches by p to compute mean
cost, net, guarded net and outcome probabilities. Show the largest branch
cost separately. Recommend a plan only when its guarded and ordinary gains
are positive and it beats the best qualifying single step as displayed.
Incomplete removal valuations preclude a route.

Desecration offers a choice. On eligible items show boss omens separately.
When exactly one desecrated modifier is removable by Omen of Light, the
annulment can precede a bone. Re-read the result, respect level and slot
restrictions and include the first cost. Use the existing three-offer model.
State its assumptions and keep it outside expected-profit rankings.

### Independent market comparison

After optional widening, pick one priced outcome from the leading gain or
winning plan, maximizing its probability times positive net. Query the
post-craft item including recalculated local properties. Skip an unchanged
query and incomplete stat matches. Use the existing rate limiter, cancellation,
cache and shared request counter. `crafts.check_market` defaults to true.

Exclude the checked item, previously seen IDs and sellers, missing seller
keys, different bases, rarity or corruption, and incomparable listings.
Require deficit at most SameDeficit and total distance at most LikeDistance.
Use one cheapest converted ask per remaining seller and remove fresh
undercuts. Never add this sample to the pricing pool. Report the modeled
value and available independent asks. Fewer than three are inconclusive.
A median below half the estimate from at least three sellers withdraws the
recommendation. Other outcomes remain model predictions.

## 18. Modifier goals and permanent crafts

This section supersedes the version 1 exclusions in §§5 and 13 where they
conflict with supported finishing operations or the separate Plan action.
The [player guide](../../crafting.md) covers controls, examples, grade
limits and assumptions.

### 18.1 Actions and display

- **S** starts with a verdict. The numbered tabs group only the available
  comparisons. Group headings identify average net, status, reason, total
  cost or cost per use. Currency conversions also apply to crafting amounts.
  Text mode includes the row hints.
- For normal and magic bases, show the least expensive eligible quoted
  change of rarity. Require known outcomes and acceptable weight quality.
  Describe fixed rolls with their ranges and random rolls with the chance
  of a high-priority modifier. Do not extrapolate resale value across rarities.
- **P** loads a modifier catalogue lazily from the checked item. It can
  operate without a valuation. Search is local. Accept aliases, word
  prefixes and common typing mistakes. Keep selected rows visible.
  Letters and digits belong to the search while editing. Discard superseded
  calculations and reset selections on a fresh item.

### 18.2 Constraints and route cost

One intent applies to each whole modifier. Keep excludes any step with a
possible removal of a locked roll, even when the roll could be replaced.
Remove requires absence at the end. Add specifies side, stat family and an
optional tier ceiling, with lower tier numbers denoting better rolls.
Count fractured modifiers in the final capacity. Check incompatible groups
and reject contradictory constraints before enumerating actions.

Compare supported exclusive rolls on the initial item and legal continuations
through all available slots. Carry the original base through rarity changes.
Condition the roll table on occupied families and open sides. Lower tiers
and unwanted results retain their probability. Reject actions with any
chance of breaking a hard lock. Permit temporary rolls on rarity upgrades.
Further continuations must add a missing goal or remove an original or
temporary modifier. Losing a newly added target ends that attempt.

Count immediate success once. Sum each disjoint branch probability times
its continuation success probability. Charge each action in full, weighting
subsequent spend by the chance of taking each branch. Apply the budget to
the most expensive branch. For priced routes minimize expected currency
spend divided by joint success probability. Also offer the highest success
probability on one copy. Show the next action for the observed outcome.
Exclude replacement items. When all complete prices are missing, rank by
chance and leave costs unknown. Only show single-step progress for larger
goals when the search found no complete plan. Label progress separately.

### 18.3 Permanent operations

The Marks comparison covers eligible league materials, suffix Bloodmarks,
upgrading marks and fractures. Condition single-mark examples on the exact
removal, the matching side and the minimum modifier level. Report the
ordinary pool as an approximation. Plan can show this separate alternative
for one removal and at most one missing addition. A miss still fractures the
result. Exclude these estimates from the ordinary recommendation.

Finish checks eligibility before requiring a valuation or modifier engine.
Keep first and second corruption separate. Only show total value at risk for
a known item value and quoted material. Any break-even threshold must state
its survival assumption. Keep unsupported corruption odds unknown.
Sanctification draws an independent factor per eligible modifier, shared
by its hybrid lines. Where available, display the simulated interval and
the risks before and after costs. Do not assign a resale premium or
discount for the locked state.
