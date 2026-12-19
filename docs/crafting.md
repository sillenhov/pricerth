# Planning a craft

After checking an item, choose **P Plan** for a build goal or **S Crafts**
to judge the next step for resale. All actions in the overlay are previews.
Use the game to perform a craft, then check the changed item again.

## Make a plan

1. Check the name and base in the header. Plan uses this exact copy.
2. On the right, click **Keep** beside the rolls that must survive.
   Click **Remove** beside any modifier you want gone. Unmarked rolls can
   change. Fractured modifiers are locked automatically.
3. Search for a modifier. Try `es`, `fire res`, `hp` or `dex`. The search
   accepts partial names and common typos. It keeps selected rows visible.
   Scroll prefixes and suffixes separately.
4. Click **Add** to accept any tier, or **Min tier** beside a search result
   to see its roll ranges and add it with a minimum. T2+ accepts T2 and T1.
   Click **Any tier** or the minimum on an added row to change it. On an
   eligible existing roll, choose **Min tier** to target a replacement.
   Release **Keep** first if you want to replace that exact roll. **Reset**
   clears all goals.
5. Compare **Lowest cost per success** with **Highest chance** when they
   differ. The first minimizes expected currency spend across many copies.
   The second gives you the best modeled odds with one copy. When prices are
   available, both compare fully priced options within your budget.
6. Read the numbered steps on the left. A single continuation appears
   automatically with the roll it needs. At a branch, select your outcome.
   Earlier steps and their costs stay in the list. **Back** returns to the
   last choice. **Start over** clears the path and keeps your goals.
   Stop when all goals match. If no option matches, recheck the changed item.
   **Cost of steps shown** adds up this path. The estimate at the top still
   covers the entire attempt from the original item, including other outcomes.

Press **F2** or click **Pin** before moving the mouse away. A fresh item
check opens a new popup. Use the same popup to keep exploring a preview.

**Keep** excludes any modeled action that could remove that exact modifier
at any step, even if a fresh roll could have the same stat. **Remove** requires
the entire modifier to be absent on that side at the end. A new copy of
the same modifier fails that goal. Removal can leave a different roll in
the slot. **Add** requires the modifier at the chosen tier or better.

The counts show slots in the planned item. Keeping a three-line hybrid
reserves one slot. A removal reserves none. A modifier can have one action
at a time. If your locks rule out every ordinary route, the planner explains
the conflict and leaves the locks in place.

## Two examples

**Ancestral Tiara, item level 82.** Keep 96% increased Energy Shield.
Remove +37% Lightning Resistance. Add T1 flat Energy Shield and the T1
hybrid that grants both increased Energy Shield and maximum Life. Run
`just plan` to try these exact goals with illustrative currency prices.

One possible route is to use a Regal Orb. If you hit either requested T1
prefix, activate an Omen of Sinistral Exaltation and use a Greater Exalted
Orb for the other. If both prefixes are now present and Lightning
Resistance is still the only suffix, the model can replace it using an
Omen of Dextral Crystallisation and Perfect Essence of Thawing. This adds
a different suffix. An Omen of Dextral Annulment with an Orb of Annulment
leaves the slot open instead. Both satisfy **Remove**. Prices can change
the preferred grades and order. The higher-chance route can continue
through an extra suffix from the Regal. If the first annulment removes
Lightning Resistance, stop immediately.

**Bramble Cloak.** Keep all three defence prefixes. Remove reduced Ignite
Duration. Add Fire Resistance. This allows other suffixes to change.
If Dexterity and Lightning Resistance are essential, keep those as well.
An ordinary random suffix removal now risks a lock. When an eligible
Forgemark can select the unwanted modifier directly, the permanent option
has its own comparison. A miss can lock an unwanted stat onto the item.

## Reading the numbers

| Label | Meaning |
| --- | --- |
| Step cost | Price of this currency and its required omen, if any. |
| All goals in one try | Probability that the final item meets every request, including removals and minimum tiers. |
| Chance of progress | Probability of at least one requested change while retaining existing matches. The full goal needs more steps. |
| Average per try | Each step costs its full price when taken. The average weights that price by the chance of reaching it, including attempts that fail. |
| Maximum per try | Most expensive branch of a single attempt. A positive `crafts.budget_divine` filters known prices against this amount. |
| Currency per success | Average spend per attempt divided by success probability, assuming identical starting items. Acquiring or restoring each base costs extra. |
| Unknown | At least one price is unavailable. Check the missing price before relying on your budget. |

For example, spend 1 divine now and another 2 only on half of first rolls.
Average spend is 2 divine and maximum spend is 3. If one in four attempts
meets every goal, the estimate is 8 divine per success, plus replacement
items. It does not predict the number of rolls on this one item.

The suggested ordinary route has the lowest modeled currency cost per
success among eligible, fully priced candidates. When prices are missing
for every route the planner ranks by chance. Prices come from the same
currency quotes as Crafts. Changing a search does not send a trade query.

## Advice and permanent changes

**S** opens the resale advice. Press a displayed number to switch tabs.
The available tabs depend on the item. On Linux, hover a row for details.
On Windows, click the row. The amount on the right follows the heading.

- **Advice** gives a verdict. A low-value magic item can show a recommendation
  to save currency alongside the cheapest quoted rarity upgrade.
- **Orbs** and **Essences** show the cost per use and examples of random
  and guaranteed rolls. A highly rated stat follows your modifier settings.
- **Rolls** compares net gains and losses after material costs. A status
  or reason replaces a number when the model cannot price a step.
- **Marks** covers eligible Forgemarks, Bloodmarks and fractures. Check
  which modifier would be sacrificed. Apply the intended marks before
  reforging. A fracture prevents new marks.
  [Forgemark rules](https://poe2db.tw/us/Forgemarks) and
  [Bloodmark rules](https://poe2db.tw/us/Bloodmarks).
- **Finish** covers sanctification, corruption and eligible quality options.
  Review the resale costs in **Advice** before spending on sockets or quality.
  On an already corrupted item the first
  tab can show double corruption and the value at risk. Equipment and skill
  gems use different currencies. See [corruption](https://poe2db.tw/us/Corrupted_Items)
  and [sanctification](https://poe2db.tw/us/Sanctified_Items).
- **Bones** compares offers subject to the assumptions in the
  [resale guide](../README.md#craft-advice).

### Reading a rare equipment preview

The price card previews the stat change. Press **S** to compare the
projected sale with selling the item as it is. The **break-even sale**
is the current value plus all materials. The **net** is the projected
sale minus that break-even price. A negative number means selling now
looks better.

For example, suppose an armour piece is worth 1 ex and its projected
sale after runes is 2 ex. These example costs illustrate both choices.

| Upgrade | Materials | Break-even sale | Estimated net |
|---|---:|---:|---:|
| Two sockets and two Greater Iron Runes | 12.6 ex | 13.6 ex | −11.6 ex |
| Same upgrade plus 20% quality at full cost | 59.3 ex | 60.3 ex | −58.3 ex |

The second row includes up to 46.7 ex of Armourer's Scrap. The advisor
counts only the remaining quality points, allowing one material per point.
The ordinary comparison already assumes 20% quality. The advisor counts
an extra resale premium only when comparable listings support it.

The socket cost includes Artificer's Orbs for new sockets and one rune
per new or confirmed empty socket. Existing augments stay in place.
**Rolls** compares the cost, break-even sale and net for other grades.

When matched listings are scarce, the advisor can estimate the upgrade
using the same price model as the original item. A positive estimate
alone cannot earn a resale recommendation. Missing costs or a price
that is only a floor or ceiling leave the net unknown.

With market checks enabled, **S** can use up to two searches from its
existing allowance to estimate the runed item. This separate estimate
cannot establish profit. For a resale recommendation the advisor needs
independent offers at both stages with matching open affixes, a known
material cost and price ranges that remain separated after costs.

If an affix slot is open, the advisor can show alternatives even when no
roll offers reliable profit. The percentages describe modeled outcomes.
An example is one possible roll. Desecration offers have estimated
weights and stay outside the ordinary profit ranking.

## Coverage and assumptions

Plan uses the embedded [POE2 How To Craft data](../internal/htc/NOTICE.md).
Advanced item text with modifier headers is needed to place existing
affixes. Unsaved goals reset on the next check. Unsupported bases, missing
headers, ambiguous rolls and locked items can prevent planning.

The ordinary comparison can follow a plan through every available affix
slot. Each continuation advances rarity, adds a missing modifier at the
requested tier, removes a starting or temporary roll, or combines those
changes. It compares eligible upgrades, additions, annulments, replacements,
essences and omens. A Magic item can advance to Rare with an unselected
modifier and continue. A Normal base can use a temporary upgrade when a
direct route to a requested modifier is unavailable.

The recommendation is the best among the modeled routes. A miss without
a listed continuation ends this attempt. The model omits indefinite retry
cycles, recovery after losing an acquired goal, some temporary rolls, bones
and chains of permanent crafts. Progress odds are shown separately when
a longer goal has no complete route in the model. A failed search leaves
open the possibility of another method.

### League options

Choose **Remove** on one or more ordinary modifiers, then **League options**
in Plan. Each comparison uses one material per chosen modifier. Place all
marks before using the Reforging Bench. The original targets are chosen,
the replacements are random and permanent. A roll can bring back the same
unwanted stat.

For multiple [Forgemarks](https://poe2db.tw/us/Forgemarks), the model
clears the selected slots together. Each replacement changes the remaining
pool. For two or three targets, Plan checks every roll order for each
grade and compares priced grade assignments within budget. The range
covers the different orders. The headline uses the lowest chance, with
cost breaking ties between mixtures. For four to six marks, the single-grade
estimates use printed order. A separate limited search compares priced
mixtures by testing the printed and reverse orders, one assignment per
set of grades on each side. Other orders may fall outside this interval.
The search checks up to 36 mixtures and discards incomplete probabilities. Verify the picker before spending. Mixed
grades, bench order and weights remain uncertain. A miss can be permanent.
These estimates stay outside the safe plan.

**Crafts → Marks** shows alternatives. A reported essence or Abyss reset
is a player observation. Check eligibility before spending. A side-specific
omen alone cannot guarantee which modifier is removed. Pending marks are
shown together, including their minimum modifier levels when known. A bare
placeholder cannot establish which previous roll was sacrificed.

**Verified** describes an established rule. **Estimated** uses assumptions
about a roll. **Reported** needs further confirmation and **Unsupported**
means the model cannot calculate that interaction. These league options
remain outside ordinary recommendations. The catalogue targets patch 1.0.0.


- For a single eligible removal and at most one missing addition, Plan can
  compare individual Forgemarks. The model fixes the chosen removal, limits
  the ordinary roll pool to that side and grade, then measures how many
  weighted results satisfy all goals. The exact bench probabilities are
  unknown. Even a failed replacement is permanent. In Crafts the resale
  examples skip key, valuable, local and hybrid targets and require every
  considered outcome to be valued. They omit the market effect of a fracture.
- The Marks tab uses item level and material class to filter grades. It
  limits basic marks to level 64, early upgrading marks to level 35 and
  Bloodmarks to level 65 or above. The latter is a conservative filter
  based on the available modifiers. Check the bench before spending.
- The sanctification estimate samples 400 outcomes, drawing one multiplier
  per eligible modifier from 78% through 122% in whole percentage steps.
  Hybrid lines share a draw. The model holds fixed numbers and fractured
  rolls constant. To try one example on a copy, open
  [Simulate → Irreversible finishes](#explore-risks-and-next-steps).
- Corruption has uncertain outcome weights. The double corruption loss
  includes the item and material when both can be priced. The equipment
  break-even example assumes half survive. This is a
  [community estimate](https://www.poe2wiki.net/wiki/Architect%27s_Orb).
  The overlay makes no sale-price prediction from it.

## Offline example

From a built development checkout, open the sample tiara with two protected
modifiers and a Life goal. The example uses illustrative currency prices.

```sh
go run ./cmd/uidemo -scenario targets -goals 'es;light res;maximum life'
```

## Budget and recovery

Plan starts with the highest verified chance among priced routes for one item.
Use **Compare estimated rolls** to include inferred weights. Exact Keep
locks still apply. The 50% and 90% currency figures assume independent
attempts with identical fresh bases. A reserve covers the longest branch
every time. You can spend less when an attempt stops early.

**Same-item retries** require proof that every miss leaves a slot that
the same removal rule can target again. The comparison covers Chaos and
annulment followed by an addition, including the free first opening when
a slot is already vacant. Read the maximum cost before starting. The
default example uses ten rolls without a configured cap. With a budget,
a mixed comparison rounds each paid trial up to a fraction of that
budget. The single-grade alternatives use the original quotes.

## Offline planner and JSON output

Run these commands from the repository root. The fixture uses sample prices.

```sh
./pricerth plan internal/craft/testdata/items/magic_tiara.txt
./pricerth plan internal/craft/testdata/items/magic_tiara.txt docs/tiara.json
```

The first lists modifier IDs and tiers. The second returns the raw
alternatives and ranked complete policies. Use the same IDs in Keep,
Remove and Add. Objective accepts Safe, Cheapest, Fastest, Budget, Profit
and Maximum potential. The last compares completion chance for the chosen
target. Fastest uses expected action count including failed attempts.
Deep extends the offline search timeout from 20 seconds to three minutes
and allows up to 30 seconds per engine call. This gives expensive reveal
tables time to finish on slower machines. A search timeout sets
`Result.Partial` and explains the limit in `Result.Message`. If only
the savings comparison times out, the original rankings remain available
with a `Warning`.

All amounts are divine. Set Costs.Initial for the first purchase and
Costs.Replacement with ReplacementKnown for further bases. Salvage credits
each failed item in expectation, never in the spending limit. Profit
requires a Finished value with FinishedKnown and known costs. Unknown
replacement prices leave currency-only estimates and one-copy budget odds.

## Continue on the same item

Choose **Plan → Track this craft** and enter a budget. Zero removes
the limit. Craft budgets and costs accept `0.5 div`, `25 ex` or `2 chaos`.
Numbers without a unit use divine. The app converts amounts using fresh
rates from an item check or Profit Maker scan in the same league.
Saved expenses keep their converted value when rates change. This also
works for practice budgets, base prices, replacement costs and simulations.

Different projects can stay active together. Saving pauses a
previous project only if the league, item class, base and item level all
match. Pause all but one before opening your project file with a version
that supports only one active project.
After each in-game step, check the item again. Compare the changes, correct
the suggested action and actual cost, then choose **Confirm step**. Two
copies can look identical. Choose **Different item** if this is another
copy, or **Record miss** for an unchanged roll on the original. Rejecting
a match leaves the saved project alone. When you confirm a step, other
windows with older instructions stop offering them. Choose **Show updated
plan** to return to the window with the new instructions.

A new check alone never records spending. A missing cost pauses a limited
budget until you fill it in under **History**. A changed Keep roll also
stops planning. Release it explicitly to proceed. Use **Save next step**
after changing goals, **Pause** to keep a project for later and **Finish**
to stop automatic matching. Snapshots in the local config directory under
`projects` omit raw clipboard text and trade notes.

## Flexible goals and savings

Open **Craft → More → Goals** after choosing modifiers in Plan. Enter a minimum
for the first numeric value of a required roll. The solver uses whole
tiers whose low end clears that minimum. A tier that could reach the
minimum with a lucky roll may therefore be excluded.

- **One of** requires at least one of the selected alternatives.
- **Prefer** describes an optional upgrade. **Avoid** excludes a modifier
  from the finished item. The open-slot controls reserve space on each side.
- **Compare lower tiers** tries the next attainable tier for one required
  modifier at a time. Savings compare the cheapest safe completions at
  the costs applied in Compare. Changing tiers requires an explicit click.
  Numeric minimums, Keep locks and other conditions stay in force.

A saved project includes these conditions. Offline requests accept a
`Rules` object with `Minimum` keyed by modifier ID, `Any` and `Prefer`
arrays of goals, `Avoid` IDs and `FreePrefixes` / `FreeSuffixes` counts.

The [flexible tiara example](flexible.json) requires flat Energy Shield,
either Fire or Cold Resistance and room for one more prefix. Set
`"Savings": true` to include single-tier alternatives in the JSON.

```sh
./pricerth plan internal/craft/testdata/items/magic_tiara.txt docs/flexible.json
```

## Practice on a copy

**Start with your item.** Press **P** after a price check to open **Craft**.
In **Current**, choose **Keep** or **Remove** next to a modifier. Choose
the same action again to clear it. **Find a prefix** and **Find a suffix**
open the search for that side. Search by name or abbreviation and choose
a minimum tier in **Edit goals**. **Target** shows your requested modifiers
and the ranges for the weakest acceptable tiers. Other modifiers may change. Choose
**Try plan in Simulate** to select a supported first step and its omen,
or open **Simulate** to choose your own. Selecting a step costs nothing.

**Start from scratch.** Open **Home → Craft** or **Simulate → Change base**.
Enter an item level from 1 to 100 and search by base name or equipment
class. Choose a result to start a normal item with no explicit modifiers.
The picker covers the equipment bases in the crafting engine. It does
not roll base properties or look up a selling price. Starting from Home
without currency quotes leaves costs unknown. **Use checked item** returns
to the original item when available. Starting over clears the simulated
steps, branches and costs.

### Try currency

On narrow displays the item stays above the controls. Open **Item & costs**
to see its rolls, step history and budget. Choose **Currency & tools** or
press **Esc** to return to the stash.

1. Choose a group on the left. To use an omen, arm it in **Omens** first.
   The available currency changes to show compatible choices.
2. Drag a currency tile onto the item card. You can also
   select the tile, then click the card or choose **Apply to copy**. With
   focus outside a text field, **1** through **9** select tiles in reading
   order and **Enter** applies the selection. **Esc** cancels a selection.
   **Pick result** lets you explore an outcome directly. **Requested**
   marks rolls that meet a target tier. The order never changes their odds.
3. Check the changes and remaining budget. **New** marks
   additions. **Changed** marks rerolled values or tiers. A removed stat
   stays visible for the step that removed it.
4. **Undo** returns to the previous copy. **Redo** takes the latest branch.
   Use **Branches** to revisit another result or **Reset** to start over.
   Every branch has its own costs and material counts.

Hover a tile to see the effect and price. An orb tile always shows its own
price. The armed omen has a separate price. Select the orb to see the
combined cost for one step. **Unpriced** means no usable quote was found. **Options** shows how many of each
material you used, why some currency is unavailable and the practice
budget. The budget starts at the available project or plan limit
for checked copies. Set it to zero for unlimited practice. You can continue
past a warning without spending real currency or changing a saved budget.
An unpriced material leaves the total uncertain. Known costs still count.

A random roll uses the modeled modifier weights and rolls numeric values
within the tier. **Options → Random seed** lets you repeat a roll from the
same state. Use **Pick result** when offered to explore a specific outcome.
For multi-offer choices, pick manually. The displayed probability then
describes one draw.

In **Bench**, eligible copies can also reach 20% quality, gain sockets or
take an Iron Rune in a confirmed empty socket. Quality is a single practice
step with an upper bound on the number of scraps or whetstones. Each tile
shows a unit price. The selected action and **Spent** use the whole step.
The card updates the printed defence or damage numbers when the starting
properties are known. Check [Profit Maker](profit-maker.md) for a comparison
against independently listed finished items.

**Bench** lets you select an eligible ordinary modifier to mark. Mark
additional slots or reforge all pending marks together. Reforge weights
are estimates. Bloodmarks, upgrading marks and reported interactions
with special modifiers are outside this model.

### Set modifiers without spending currency

When a side is empty, choose **Add prefix · free** or **Add suffix · free**
on the item. For other changes choose **Edit mods**. Select a modifier
to change its values, replace it or remove it. To fill a slot, add a
prefix or suffix, search for a modifier and select its tier. Enter each value within the displayed
range, then choose **Apply edit · no currency**. The editor checks the
item level, modifier groups, slot limits and locks. It offers ordinary
rollable tiers. A second prefix or second suffix makes a magic item rare.
Manual edits appear in the same undo history and leave the spend unchanged.

### Explore risks and next steps

**Irreversible finishes** is separate and unavailable with Keep locks.
The Vaal Orb preview illustrates unchanged modifiers. Double corruption
shows survival and destruction examples. Sanctification rolls are
estimates. These examples do not predict the odds of each outcome or
the finished item's market value.

With active goals on a checked copy, Simulate checks your goals after
each change and looks for the next safe step within the remaining budget.
**Replan from this copy** retries that calculation. A missing required
quote pauses budgeted recommendations. Restart after changing Keep locks.
Simulated steps
stay in this window and never enter your project or affect the game.

In **Settings → Display**, choose **Load on demand** for game icons or
**Cached only** to avoid new image requests. Missing thumbnails show
initials. The offline practice example always uses cached images.

**Rehearse hit or miss** opens a route in Simulate. **Simulate budget**
from Compare samples repeated attempts. Choose **Currency bench** to
return to your simulated copy. Neither preview spends currency.

## Recreate an item

**Craft → More → Recreate** uses either the checked modifiers or your Plan goals.
It requests each affix at that tier or better. Numeric minimums in Goals
still apply. Exact random rolls, fracture status, special sources, sockets,
quality and rune effects can differ. Keep becomes a tier requirement for
another starting item. Remove becomes an exclusion. Original locks remain
unchanged. Rolls on the new base that already satisfy requirements are
locked during its search.

Enter a clean base price, add advanced copies and prices, or use eligible
offers from the check. **Search with current filters** runs the existing
price search on demand and observes its cache and rate limits. Cached
summaries or merged trade lines without an unambiguous affix mapping
require an advanced item copy. Use a local text file for multiline input
if your desktop paste drops line breaks.

The comparison processes eight offers at a time plus the optional clean
base. **Plan goals** includes your current item as a single owned copy,
preserving exact locks with no purchase required. The comparison counts
purchases against the budget applied in Compare and respects a smaller
remaining tracked budget. The
first choice maximizes verified completion probability and breaks ties by
the maximum first-attempt cost. **Save as paused project** keeps a plan
for a future check of that starting item. Buying or crafting is manual.

## Simulate a budget

Choose **Craft → More → Compare → Simulate budget** on a priced route. Start with
**One item** to see how far your currency goes on the item in hand.
Each of 10,000 runs follows the actual branches of the plan. Look at
**Met all goals**, **90% spent at most** and **Why runs failed** together.
Low spending can mean the craft stopped early. A rare result can have
zero hits even when the modeled chance is greater than zero.

To try up to 10 or 100 copies, enter the price of an identical replacement.
An ordinary miss can start another copy. Losing a protected matched tier
ends the run. Each attempt reserves enough to cover the longest branch,
charges only for actions reached and never spends projected recovery
credits. The remaining project budget still applies. Reuse a seed to
repeat the experiment. No simulation changes the item or the project.

For repeated attempts on the same item, **Recover from misses** shows
the results of following a recovery plan, including its own 10,000 runs.
The sampling interval describes the variation from random rolls. It
cannot account for inaccurate prices or estimated weights.

## Plan from final stats

In **Craft → More → Goals**, reserve any empty prefixes and suffixes first. Choose **Plan from final stats**.
Enter up to eight totals on the checked item and a crafting budget. For example,
use 1,400 evasion, 450 energy shield and 80 combined elemental resistance. The latter
adds fire, cold and lightning resistance. It does not impose a separate floor on each.

The search tests up to 12,000 combinations, retains existing rune effects and derives
local defences and weapon DPS from the printed base. Rounding can affect the projection.
Unselected explicit rolls contribute nothing. A contributing current roll becomes a Keep
lock. Quality at 20% is an optional projection. Verify eligibility and budget for quality
separately. The search starts with strong eligible tiers and relaxes them while the low
end still reaches the requested totals. Up to four candidate plans receive a priced route
comparison. This is a bounded search and can miss other combinations.

**Depends on the roll** means only the upper end reaches a target. For up to three
examples, the planner can derive individual first-stat thresholds and estimate an
eight-action recovery route using uniform whole-number rolls. More complex hybrids
may only show the range. **Review goals in Plan** transfers the thresholds, locks
and budget even when prices are missing. If no priced route is found, the planner
can show an eight-action example with its first move and a possible follow-up.
The example ignores prices and the spending limit. Check prices in Compare before
spending. Examples never enter the budget ranking. The ordinary route still requires full tiers to meet every minimum.
Compare shows a separate partial-tier estimate for up to 24 actions when available.
The model cannot establish the true distribution of values within a tier.

## Search recovery routes

In **Craft → More → Compare → Recover from misses**, enter your budget and the
first item cost. Choose 6, 12, 24, 48 or 96 actions and
click **Search recovery routes**. This question concerns one copy. The
budget deducts a first purchase, respects the current craft cap and never
borrows against the value of a failed item. An omen and its currency count
as one action. A zero budget still enforces the action limit.

Read **All goals on this copy** for the chance of meeting all required
goals, including recoveries. **Average spend** includes stops after a miss.
**Reserve** is the most expensive branch. The displayed follow-ups are
examples. Check the actual item again before spending. The ordinary search
excludes unpriced actions and estimated rolls, preserves every Keep lock
and protects matched requirements. Preferences are optional. A separate
bench estimate can compare marking a selected ordinary removal, reforging,
then crafting around that permanent roll. It cannot enter the ordinary plan.

When local history is enabled, cancelling during the final route evaluation
saves the completed layers of decisions in one local working file. Use
**Search recovery routes** again with the same item, goals, budget and depth.
The solver rebuilds the moves, verifies their prices and replays saved choices.
Changes invalidate reuse. Cancelling during initial setup has no completed
layers to save. This is separate from continuing to a deeper horizon.

The search includes low-tier misses, removal and replacement loops and
recovery after losing a newly acquired target. The regular search explores
up to 400 states with one temporary affix. Above 24 actions it can hold
two temporary affixes and expand 640 states. Above 48 actions the limits rise to three temporary affixes and 880 states. The separate league comparison can examine up to eight priced setup choices. The workspace shows shorter searches as they finish. **Save checkpoint** remembers one completed depth locally. **Resume checkpoint** recomputes at the next depth with current prices for the same item, league, goals and budget. This does not save a partial search graph. Unexplored outcomes count as
stops. The planner uses an exact subdivision of the budget when possible.
Otherwise it rounds up to 1/60 of the budget, or 1/120 on the longer
search. The reserve still uses actual quotes. A failed search does not
prove that the craft is impossible.

**When to stop retrying** compares the best policies found at shorter
limits. The optimal first move can change with the limit. **What if I
miss?** filters examples of first rolls with a priced continuation. Recheck
the actual roll before spending. The separate Abyss estimate compares
eligible reveals and up to three priced setups using Light or Perfect
Essences to remove a desecrated roll. It conditions on a single removal,
then assumes independent offers. A missed setup counts as failure.

The retry comparison charges for every reveal and reset that you reach.
The reserve covers the longest branch within your budget and action limit.
For an empty slot, a missed reveal can be reset with [Omen of Light](https://poe2db.tw/us/Omen_of_Light)
and an Orb of Annulment. For a Perfect Essence setup, the model counts
another cycle only when the reveal replaces that specific essence on the
same side, every possible replacement in that slot avoids a group conflict,
and the next essence removes the new desecrated modifier. A failed reset
ends the branch. Always check that the original state is restored before
continuing. The final miss stays on the item. These estimates assume
repeatable pools and do not assign odds to reported Forgemark resets.

The offline JSON option `RetrySteps` accepts 1 through 48. Its separate
`Recovery` report includes the spending trials for a priced recovery
and any estimated Abyss routes under `Alternatives`. See [the tiara
example](tiara.json) for ordinary steps. To try the [Bramble Cloak
example](bramble-recovery.json), run this command.

```sh
./pricerth plan internal/price/testdata/bramble_cloak.txt docs/bramble-recovery.json
```

This example keeps five affixes and replaces the desecrated prefix with
any tier of maximum Life. It uses illustrative prices of one divine per
material and one for the starting item. With nine left for materials,
compare one reveal with up to three reveals. The assumed offers stay
outside `Ranked`.

## Follow a tracked craft

**Plan → Track this craft → Save and start** enables the copilot for this
project. After each craft, check the same item, verify the highlighted
changes and enter the actual cost. **Confirm step** records the spend and
recalculates the next action. If the roll left the item unchanged,
recheck it and use **Record miss**. Each check can confirm only one step.
Use **Different item** if another copy was matched. A check by itself
never records a transaction.

Choose **Pin craft companion** in Plan or Progress. The narrow window shows
the current step, confirmed costs, remaining budget and protected rolls. Open
**Previous steps** to see how you got here. New checks compatible with the
followed project open in this view. Verify the item before confirming any
step. **Stop following** clears the automatic companion preference.

The copilot compares complete priced ordinary routes against a fresh
recovery search of up to 96 actions. Choose 6, 12, 24, 48 or 96 under
**Progress** and **Update copilot** to set the limit for this project. It selects the better completion chance on
this item under the remaining budget. The maximum reserve is for the
selected route, including the next step. The preview shows up to two
possible continuations with their conditions and costs. Use just the first
step, then check the item again. Home, Projects and **Progress → Saved branches** retain the priced
recipe for a fixed route or examples of follow-ups for an adaptive one.
A recheck that changes the item requires confirmation before proposing
a new step. Previously saved branches then expire. Lost locks, missing costs on a limited budget and
outdated project data stop the recommendation. A removed stat stays
excluded on future checks. Reported interactions and permanent bench
starts remain separate.

Choose **Other routes** to inspect the full planner or follow a branch.
**Save next step** in that view selects manual tracking. Choose **Resume
copilot** to turn automatic recommendations back on. **History** retains
confirmed actions, changes and costs across checks.

**Progress** also lets you set a low asking price at which to consider
selling. The copilot flags it when the conservative price guide has at
least three independent sellers. A changed next action after a roll
indicates a strategy change. Recheck before spending. A quoted price is
never recorded as a sale automatically.

**Explain value change** compares local standard checks for the starting
and resulting rolls. The starting estimate must be within an hour before
tracking began. The resulting check must be within an hour before the
latest confirmation or later. When both endpoints have a matching query
with at least three sellers and adequate confidence, the change in median
asks gives an estimate of market movement. The remainder can include
model and seller differences. This calculation needs retained history.
Unpriced steps leave the change after costs unknown.
