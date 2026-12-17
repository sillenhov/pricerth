# Reading the price overlay

Hover an item in the English game client and press **Super+F** on Hyprland
or **Ctrl+Shift+F** with the Windows listener running. Read the word beside
the large number first. Use the other listings and the confidence line to decide how
much weight to give the estimate.

| What you see | How to read it |
| --- | --- |
| **about 7 divine** | An estimate based on other items. |
| **under 3 divine** | An upper limit. A stronger item may already be available for that price. |
| **over 5 divine** | A lower limit. The closest items may have fewer sockets or weaker stats. |
| **196 exalted** | A market quote per item. A stack total appears below it when applicable. |
| **228 per exalted** | The rate runs the other way. One exalted buys about 228 units. |
| **Not worth listing.** | The final non-currency trade estimate rounds below 1 exalted, with at least medium confidence and no warnings or revisions. A lower limit still reads `over`. |
| **Too uncertain for a listing decision.** | The estimate is below 1 exalted but provisional or unreliable. Read the cautions and compare asking prices before deciding. |

The header shows the name in its rarity colour, then the base, level, quality and
other relevant facts. Long lines wrap. Look here for corruption, exceptional items,
extra sockets, a gem's support sockets or a tablet's remaining uses.

## Staying with one item

**F3** expands the price card. The header shows the page, source, check time
when available and league. **Price** keeps the listings, filters and details
beside your other tasks. Each section remembers its last page. **Back**
retraces your steps. Press **F3** again to return to the original popup and pin.

**Activity** shows calculations and unread alerts. **Layout** changes size,
position and text or detaches a copy. **F1** finds these controls and pages by
name. The build comparison can finish while you inspect another page. Changing
the item or comparison inputs invalidates its result.

## Try the Tiara offline

From Home, choose **Try the offline Tiara**, or run
`pricerth practice`. This opens a level 82 Ancestral Tiara with fictional
listings and currency prices. It uses the regular planner. Practice leaves
your projects, history and spending untouched.

1. In **Filters**, require 37% Lightning Resistance and choose **Preview search**.
   The cheapest of three asks drops out because it has only 36%. Check the
   remaining sellers before accepting the higher estimate.
2. In **Plan**, choose **Keep** beside 96% increased Energy Shield and **Remove**
   beside +37% Lightning Resistance. The price filter only affects comparable
   items. You can still remove that roll in the craft.
3. Search for `maximum life` and add the hybrid increased Energy Shield and
   maximum Life prefix. Search for `maximum energy shield` and add the flat
   Energy Shield prefix. Set **Min tier** to T1 on both. The hybrid takes
   one prefix slot, so the three prefixes fit. If removing Lightning
   Resistance alone exceeded the practice budget, check the plan again.
   The added prefixes give the planner other ways to reach the final item.
4. Choose an outcome under the first step to see the rest of that path.
   Compare the cost of the steps shown with the maximum for any branch.
   In **Compare → Roll tree**, try a miss to see where to stop.

## Testing a stricter search

**Price → Filters** shows a draft and the original evidence. **Preview search**
runs one check on demand. Check the close asks, distinct sellers and exclusions.
A higher estimate from fewer sellers can still be weak evidence. **Use this result**
applies the cached preview. **Restore original** works offline. A failed preview
keeps the active price. The quick popup still has a direct **Apply** action.

Each **Relax** button shows how many additional known sellers from the original
sample would meet the remaining minimums. A click changes the draft only. It
cannot predict how many new listings a broader trade query might find.

## Following a craft

Plan, Progress and the pinned companion use the active project’s next action.
Review **Cost now**, the maximum for this item and what remains in the budget.
The maximum includes later steps. A price per success across identical copies
can be much higher. Stop and recheck after each action. Only **Confirm step**
adds its actual cost. On a recheck, compare the proposed spend with the changes.

**Rehearse hit or miss** opens the roll tree. Select a conditional branch or
a terminal outcome to see the simulated spend, remaining budget and stop
condition. The ledger stays unchanged. An unpriced example is illustrative.
**Find a cheaper tier** checks smaller changes before broader compromises
and leaves locks in place. Apply any change explicitly.

## Buying or crafting for a build

**Character → Build goals** uses the offers and imports shared with Opportunities.
Enter goals, protect slots and set a budget. Equipment mode measures gear alone.
PoB2 mode checks shortlisted combinations against local builds, including
protected totals. Missing metrics and partial calculations cannot qualify.

**Buy + craft** compares verified additions and a bounded example from the
selected multi-step plan. The exact tier sequence has its own chance and
spend, separate from the chance of any successful branch. A sample miss is
checked separately for recovery. Sandbox outcomes with unknown odds are
illustrative. Review any new Plan goal or watch minimums before accepting.

## Reading a tablet

Suppose your tablet has 10 uses left. The estimate reads **about 1.5 divine**.

| Other tablets | Listings | Asking prices |
| --- | ---: | ---: |
| 10 uses (same as yours) | 2 | 1.5–1.7 div |
| 7 uses | 2 | 0.8–0.9 div |
| 3 uses | 1 | 0.4 div |

The 0.4-divine tablet has only three uses left. Compare yours with the two
10-use tablets first. The prices shown here are sellers' asks for whole tablets.
The estimate adjusts for the number of uses and other differences.

The row matching your use count comes first. With more than three distinct counts,
the other tablets are grouped into ranges above and below your count. Press **L**
to see individual asks in the same groups and order. If the use
counts are missing or all match yours, the table compares item strength.

## Comparing equipment

Read the table as a comparison of overall strength. Look first at **Similar
strength**. The other rows separate stronger, slightly weaker and weaker items.
The range gives the lowest and highest seller asks in each group. A single price
means all the asks in that row display at that price. Press **L** for the same
groups with individual prices.

On mixed armour, **Defences** puts your ratings beside the listing used to
calculate the estimate. The heading **25 div ask** means the seller is asking
25 divine. Your headline can be lower or higher after stat adjustments. Press
**L** and hover that listing to check the individual rolls. **At 20% quality**
means the comparison adjusted for quality.

**Close matches** count items with few stat differences in either direction.
Two rings can be similar in strength even if one has more cold damage and
the other has more life. That can give a **Similar strength** row alongside
**No close stat matches**. A price based on different stats depends more on
the adjustments made by the estimator.

Confidence can also flag a specific reason to be cautious, such as a similar item
that has been sitting unsold. These comparisons concern asking prices. Actual
sales can differ.

When the check identifies the [copied item's listing](pricing.md#listed-items),
it shows the original ask and the age if known. With no price note, the
label **Exact copy** means the item's properties and rolls matched. The
seller's identity is unknown. That listing appears under
**Left out** and contributes nothing to the estimate. If the item has been
unsold for at least 12 hours at half the estimate or less, confidence is low.

A price limit has its own explanation. Up to two cautions follow the answer.
If more apply, press **I** to see all of them at the top of Details.

## Setting an asking price

When enough sellers agree, read the three amounts below the comparison table.
**Quick sale** is the low end of the range. **Fair market** is the headline.
**Patient sale** is the upper end. The same price can suit two strategies.
Press **I** for the seller count and your previous local estimates. Press
**E**, **C** or **D** to convert the guide and history together. All three
prices come from asks. There is no guarantee of a sale time.

## Controls

| Key | Action |
| --- | --- |
| **L** | Open Listings or bulk Offers. Hover a listing for a side-by-side comparison. |
| **S** | Open Crafts. Press a tab number or click the tab. Hover a step for the breakdown. |
| **P** | Open Plan. Type to filter modifiers, then choose Keep, Remove or Add. |
| **I** | Open Details for cautions, price drivers, searches, sources, rates, league, notes and active keys. An error's cause appears here. |
| **F** | [Adjust the price search](pricing.md#adjust-the-search-for-one-item) on Magic and Rare gear. |
| **F2** | Toggle Pin, including while typing a modifier. Pin keeps the popup open when you move away, right-click, open Trade or reach a timeout. |
| **F3** | Open the [desktop workspace](#desktop-workspace) or return to the compact popup. |
| **O** | Open the corresponding trade search. An unpinned popup closes. |
| **E**, **C**, **D** | Convert the estimate, listings and crafting amounts. The excluded ask stays in its original currency. |
| **Esc**, **Q**, **×** | Close the overlay. A right-click also closes it when unpinned. |

In Plan, letters and digits go to the modifier search. Esc closes an open
tier menu, clears a nonempty search, then exits Plan on successive presses.
Click Plan to return to the price or click Filters to adjust the search. For other panels, press
the same key again to close them. You can also click an action or an
alternate price. Only available actions appear. Currency switching needs rates
and a change in the printed price. The choice lasts for the current overlay,
including during a search. Converted prices are rounded. Headline estimates
use two significant digits and quoted prices normally use three. Whole asks
below 100,000 keep their digits in their original currency. Values below 0.01
move to a smaller unit or appear as a reciprocal rate.

One panel opens at a time. The Linux popup is usually 440 pixels wide,
540 with six actions or a standard panel, and up to 940 for Plan. Panels
scroll to fit the monitor's available height. On a shorter screen, keep scrolling
past **More below** to reach the last line. The hint has its own space. The
price and controls stay visible. A panel keeps its scroll position during updates.

## Price filters

**Weight** sets the influence of a stat. **Require** excludes listings
below the displayed roll. Use **Apply & reprice** in the compact popup
or [preview the search](#testing-a-stricter-search) in the workspace.
The previous price stays visible while the search runs. A
custom price is marked above the estimate or in the Filters panel.
**Reset to defaults** restores the original price even during a new search.

## Listings and comparisons

Listings are ordered by price within each group. A brass bar marks the listing
that sets the estimate. **Difference from yours** names the largest difference,
**Match** shows how much of your item the listing covers and **Age** gives time
since indexing. A 100% match can still have stronger rolls. On tablets, a
difference in remaining uses reduces the match. **Unsold** flags an unusually
cheap listing still present after a long time.

**Left out** includes the copied item, extra listings from the same seller,
unpriced listings and items missing a key mod. When there are usable listings,
the button counts those. The list can still open when only the checked item
was found. Offers show the seller's stock and have no item comparison.

Hover a listing to see **yours** and **theirs**. A dash means that side lacks
the stat. Green and red indicate higher and lower values. A modifier with no
numeric value reads `yes`. A damage range reads `3–66`. Independent rolls read
`12% / 8%`. **Key** and **ignored** appear beside the relevant stat names.

The comparison starts with socket or use differences when relevant, then
properties and modifiers. It ends with open prefixes and suffixes when both
sides are known. A local mod already included in a property is counted there
once. Defences and physical DPS are compared at 20% quality unless the item is
corrupted. A missing key modifier explains why comparison was impossible.

In Details, longer bars indicate greater influence on the estimate.
**Ignored** means a stat contributes no value. Notes report problems such
as unreadable listings, search limits or failure to save the rate-limit state.

## Craft advice

**S** opens on Advice. Read the verdict first. On a magic item with a low
resale ceiling, saving currency may be sensible even when a cheap upgrade
is available for personal use. **Cost per use** is the price of the materials.
**Average net** is the average gain or loss in item value after paying for them.
A chance of getting a highly rated stat uses your modifier preferences.

On a rare item, **Best plan** gives the next step for each possible removal.
Check the maximum spend before starting. **One possible outcome** compares
one modeled value with independent asks when available. Scroll Rolls for
alternatives. Marks covers permanent league replacements. Finish explains
the costs and risks of irreversible changes. Some items only have finishing
options. An already corrupted item can show double corruption directly.

## Planning a craft

Press **P**. The right side shows prefixes above suffixes. Scroll the two
lists separately. Choose **Keep** to lock a current roll or **Remove** to
require it gone. Type a stat such as `fire res` and choose **Add**. Use
**Min tier** to see roll ranges and choose the weakest acceptable tier.
T2+ accepts T2 or T1. A hybrid
with several lines occupies a single slot. Choose a selected action again
to clear it.

Read the left column in order. Compare **Lowest cost per success** with
**Highest chance** when they differ. For branching routes, click the
result you rolled to reveal the next actions. Earlier steps, chosen outcomes
and costs stay in the list. Use **Back** to revisit the last choice or
**Start over** to explore the route again with the same goals. Stop when every goal matches. If you miss,
check the changed item again. The cost per attempt includes failed rolls
and the chance of reaching each subsequent step. [Read the examples and limitations](crafting.md) before
spending currency. The overlay never crafts the item for you.

## Waiting, failures and closing

The Linux hotkey dismisses the last temporary popup, verifies game focus
and sends Ctrl+C through `ydotool`. It waits up to 600 ms for a new
Wayland selection and reads it once through `wl-paste`. Both plain text and advanced
modifier headers work. You can repeat the check without moving the mouse.
The overlay ignores keys pressed with Ctrl, Alt or Super.

- **Checking prices…** means the check is running. A wait with a countdown
  continues automatically. A provisional estimate stays in view while the
  search refines it. Low-confidence trade results are held back initially.
- **No price found** can mean no other usable listing, an unknown base,
  an unidentified item or a source failure. A completed check that says
  **Try again in 40 s** requires another press after the wait.
- **No item copied** means no item text arrived. Hover an item and try again.
  **Could not copy the item** means the key injection failed. **Could not
  read the clipboard** points to the clipboard tools. See
  [troubleshooting](../README.md#troubleshooting).
- **Cannot be traded** appears for quest items. No search runs.
- During maintenance another market source can still provide a price. See
  Details for each source's status and any age warning on a cached quote.

By default the overlay stays open within 50 pixels of the starting pointer
position or the window. Moving away from both closes an unpinned check.
The resident app keeps pinned checks and F3 workspaces across new checks.
Use the tray to restore windows hidden to let the game regain focus.
Close with × to release the window and cancel its work. Opening a panel
anchors the window where possible. Shrinking it under the pointer does
not close it.

## Desktop workspace

Press **F1** and type part of a name such as `price tren` or `backup`.
Use ↑ and ↓ to select, Enter to open and Esc to return. If the first
price check is still running, **F3** queues the workspace and a second
**F3** cancels. **F1** accepts typing straight away. Press Enter to open
a unique matching page as soon as pricing finishes, or Esc to cancel.
Ambiguous searches and actions wait for your selection. Opening Find
leaves the current calculation running. The right pane lists active
workspace and planner calculations across open windows, with cancellation
controls, unread alerts and notification settings.

| Section | Pages |
| --- | --- |
| Price | Valuation, Listings, Filters, Evidence, Details, Trends and Decide. |
| Craft | Plan, Crafts, Progress, Goals, Compare, Potential, Sandbox and Recreate on craftable items. |
| Character | Equipment, build calculations, Build goals and upgrade planning. |
| Market | Opportunities, Watch and Inventory. |
| Library | Projects, Items, Queue and Roll log. |

Use **F1** to find a page by name. Home retains its shortcuts.
**Settings** is in the top row. Use **Settings → Dashboard** to show
just your favourite pages. **Layout** adjusts the current page size,
position and text size. Layouts are remembered per
page on Windows and Hyprland. Other compositors may choose the position.
The companion has its own fixed size. **Detach copy** in the resident
applet rechecks an item in a separate pinned preview. Its controls and
unsaved edits are independent. Confirm spending on a fresh game check.

In **Settings → Data → Backup**, choose three or seven daily copies.
The first window opened each active day makes a snapshot. Older daily
copies rotate only after the new file is saved. Turning backups off
keeps existing copies. Select a copy and preview it before restoring.
Backups are local and optional. They retain data even if you later clear
history. The price database imports legacy JSON once, labels existing
databases and refuses to write an unrecognised format.

Use **F3 Workspace** after a check. Press **F3** again or **Esc** to
return to the compact popup and its previous pin state. In Plan, Esc
clears an open tier menu or search first. Switching views keeps the item,
selected modifiers and route. The workspace holds the window open.

- **Plan** keeps the odds, reserve for one try and maximum step count
  visible as you scroll. Follow the branch for the roll you actually saw.
- **Compare**, **Goals**, **Decide**, **Recreate** and **Opportunities**
  use divine for both budgets and results. The compact popup and **Plan**
  use your selected display currency.
- In **Compare**, select a ranking to apply your
  values, then **View these steps** to inspect a particular route. Protect tiers
  excludes estimates and matched tier loss. Budget allows estimates.
  The chance per try ranking compares the chance of completing the full
  target on a single item. A blank replacement price limits the budget
  calculation to one attempt. Repeated-attempt costs then exclude other
  copies. Percentile reserves allow for the most expensive branch.
  **[Simulate budget](crafting.md#simulate-a-budget)** shows what 10,000
  runs would spend, including attempts that stop early.
- **Roll tree** in Compare follows one possible path. **Explore this route**
  opens a specific comparison. Read the total after each step on the left
  and the chances of finishing, stopping or continuing on the right.
  Every roll is conditional on reaching that step. Backtracking changes
  only the preview. Use **Explore recovery** to model retries separately.
- **[Trends](pricing.md#local-estimate-history)** shows dated prices for the
  current check or a saved item, with separate tabs for comparable asks
  and confirmed sales.
- **Settings → Dashboard** shows or hides Home sections for inventory,
  saved items, watches, step history and shortcut tips. **Compact** keeps
  up to five chosen item pages plus Settings and the active page. Pick
  **Trade**, **Craft** or **My gear** to start, then remove a numbered
  page and select its replacement. **More pages** opens the full list.
  Changes save locally and leave stored records and F4–F6 intact.
- **Settings → Data** controls history, saved drafts and retention. Use
  **Prune** for an immediate age cutoff, **Clear history** to start over
  or **Clear cache** to discard saved trade responses. Review the counts
  and confirm. These actions keep projects, sales, watches and pinned items.
- **Settings → Pricing & crafts** sets defaults for new checks. Choose a
  currency, optional sources, a budget in divine and craft market checks.
- **Settings → Display** saves window size, text size, opacity and page shortcuts
  in the local project directory. The compact view keeps its own sizing.
  Pick **F4**, **F5** or **F6** and choose a page or **Off**. Defaults
  are Items, Watch and Opportunities. These keys work while Pricerth has
  focus and skip pages unavailable on the current item. To change the
  global price key, use Hyprland bindings or Windows tray Settings.
- **Settings → Setup & search** finds settings by keyword. Press Enter to
  open a single result. Use **Test price shortcut** from the applet and
  press the binding within 15 seconds. This checks delivery to the applet.
  It skips clipboard access and game capture. Cancel or leave Setup to stop.
- **Launch at sign-in** is optional. It starts the resident applet without
  requesting item text. **Home** shows open windows, drafts, saved items,
  watches and confirmed spending. Reopening an item requests a fresh price.

## Sell, improve or replace

**F3 → Decide** compares an independent market estimate with the
[one- and two-step craft scan](pricing.md). Enter an assumed sale amount
to try a scenario when the price is uncertain. Only materials count
against the budget for an item you already own. The remaining project
budget still applies. Zero means no additional limit.

**Compare my options** prioritizes the chance of beating the sale value
after materials, then the expected gain. This is a resale comparison.
Adding a modifier can use a slot needed for your own goals. Check Plan
before spending on an item you intend to use.

On the right, compare ready matches and verified rebuilds using up to
six affordable offers on the same base plus an optional clean base.
The purchase counts toward the limit. No sale proceeds or replacement
copies are assumed. Use **View rebuild steps** to inspect the recipe
and save a project in Recreate.

### Risk calculator

Choose **Decide → Risk calculator** for separate scenarios. **Load
finishing costs** runs the same on-demand check as Crafts. If Crafts has
already run, its quotes are reused. The checked item determines eligibility.
For example, double corruption needs the already corrupted copy.

Enter the expected selling price of a successful result and the average
value of a miss, including the possibility of total loss. The required
success probability equals (current value + materials − miss value) divided
by (success value − miss value). Change the values for each different
outcome you want to test. No resale price or unknown odds are filled in for
you. Enter an optional chance for the whole outcome, including survival,
to see the expected net gain or loss per attempt. Compare it with the loss
on a single miss before risking your item. The estimated probabilities for selected marks and retries refer to
Plan goals. Treat reported interactions separately. This page never
changes locks, recommends permanent actions or records spending.

### Compare finishes

Open **F3 → Decide → Compare finishes** and load finishing costs.
Check the sale value in divine. The default comes from the current
estimate only when it is a full price. Use the same price basis for
every outcome. The preview does not spend, save or change a plan.

- **Sanctification** uses the complete sample from Crafts if available.
  Try a resale discount to see the adjusted median, average gain and
  share of outcomes ahead of selling now after paying for materials.
- **First corruption** accepts the good and average miss values plus your
  chance of getting a good roll. Changing to an Omen of Corruption clears
  those inputs. Leave the corruption fields blank for sanctification alone.
- **Double only on a miss** assumes a good result is kept. Enter the
  second attempt's survival chance and average value of a surviving item.
  The material is [Architect's Orb](https://poe2db.tw/us/Architects_Orb)
  for equipment or [Crystallised Corruption](https://poe2db.tw/us/Crystallised_Corruption)
  for skill gems. Recheck eligibility on the actual corrupted item.
  Destruction returns zero. A 40% first miss chance and 75% survival on
  that branch give a 10% overall loss chance. Only that branch pays the
  second material cost. The reserve still covers both steps.

Compare average gain against selling now. The highlighted result excludes
unpriced choices and over-budget branches. Active Keep locks or a paused
project suppress the highlight. Unknown corruption odds are always yours
to enter. This preview never promotes a permanent step to the safe route.

## Character

Open **F3 → Character** and equip an identified item, paste another item,
or import a local Path of Building 2 XML file or export code. Pick the ring
slot before comparing rings. Import replaces equipped items and retains
your targets. **Save profile** stores the equipment names, supported
bonuses, original summary stats and goals locally for this league. The raw
build stays in memory for comparisons until **Forget build data**,
reload or close. Saving never writes the export, links or notes.

Choose a stat and enter the total contribution you want from gear.
Comparisons show the sum of supported direct bonuses and displayed
defences before and after the swap. They exclude passive skills, buffs,
conditions, conversions and caps. The separate PoB2 totals are the original
snapshot. **Emphasize missing stats in Filters** raises matching draft
weights. Review them in the popup before running a search.

### Find upgrades by goal

Choose **Character → Build goals** or type `build goals` in Find. Set a
budget, protect slots and add offers from local files, checked items or
a search. Leave the budget blank or enter zero for no limit.

- **Equipment** uses the direct contributions and targets set in Character.
- **PoB2 totals** uses a local build and engine. Choose a metric and apply
  a final target, a percentage increase or Keep. For example, choose
  Energy shield at least 8000, Combined DPS increase 20% and Keep the
  movement multiplier. Set your individual resistance requirements.
  Complete sets are recalculated together. Existing limits, met goals and
  protected slots must hold. An alternate build must also pass. Results
  use whichever build closed less of its goal gap.
- **Buy + craft** adds priced, single-action additions to your checked
  base, using Keep locks from Plan. It considers at most two tier outcomes
  per action and shortlists up to 18 outcomes. Inspect an example in
  Sandbox. The probability is for that tier outcome. Actual values can
  vary within its ranges.

Search considers up to four slots at once. Equipment contributions help
shortlist up to 18 combinations for the local engine. The shortlist
can miss especially useful interactions. Missing metrics, incomplete
parses and failed checks cannot pass the full-build test. A goal's gap
is the distance from your starting stat to its target. Progress averages
the fraction closed for each unmet goal. An overfulfilled goal contributes
at most 100%. A regression reduces the score.

For a craft, the expected benefit counts only the shown branch. It assumes
zero progress on any other roll. Reserve enough to cover the full set.
Average spend charges the craft once and any subsequent purchases only
on the selected outcome. The calculation excludes retries and the value
of your base. Confirm the real result and requirements before buying.
The roadmap can retain the plan for follow-up.

### Calculate a character swap

After import choose **Calculate swap** to equip the checked item in
a temporary copy of the active set using the local
[PoB2 headless engine](https://github.com/PathOfBuildingCommunity/PathOfBuilding-PoE2/blob/01b8050f86f9bb5ec4680b0e27106b343ed95b48/src/HeadlessWrapper.lua).
Pricerth recalculates both sides with the imported skills, passives,
buffs and configuration. It reports changed supported metrics including
DPS, effective hit pool, maximum hits and resistances. A swap that also
unequips another slot is rejected. Manual edits here are separate.
Check missing modifiers, item requirements and configuration in PoB2.

On Linux, **just pob2** installs tested revisions of PoB2 and
[luautf8](https://github.com/starwing/luautf8/tree/1bb70d45208d4033dcc75efee968be70534dd3ab)
under the local data directory. It needs Git, Go, a C compiler, pkg-config
and LuaJIT with headers. It runs a synthetic tiara swap before installation.
On either platform you can set `PRICERTH_POB2` to an absolute, trusted
PoB2 source `src` directory with the runtime modules and lua-utf8 available,
and put `luajit` on PATH. The engine executes local code as your user.
Only run trusted software and builds. No build is sent to a service.

### Shop with your build

Import a build, then use **Rank offers by gain per divine** or
**F3 → Opportunities → PoB2**. Add priced items on the left or use the
existing search results. **Calculate swaps in PoB2** tests up to six
affordable items, cheapest first. Each calculation starts from the same
imported character. Changing the metric reorders those results without
running PoB2 again. Choose **Gain per divine** for efficiency or **Largest
increase** for the most improvement within budget.

Choose **Protect build stats** after a calculation. Select a metric such
as fire resistance or maximum physical hit. Keep the pre-swap number or
enter a minimum and press **Set minimum**. Repeat to set several limits.
The ranking explains which offers fell below your limits or lacked the
necessary totals. Limits apply in this window until you forget or replace
the import. They measure complete PoB2 totals. The separate equipment
targets in Character measure contributions from gear alone.

The shortlist excludes partial calculations, unpriced offers and listings
that cannot be reconstructed. Reconstructed offers use actual quality and
modifier lines. For special modifiers, use an advanced item copy.

For up to four replacements, set equipment targets in **Character**.
Open **Opportunities → Gear upgrades**, protect the slots you want to
keep and choose **Analyze these offers**. Choose **Test this setup in
PoB2** under one set or test the next batch of up to four sets.
Each set is equipped on a fresh copy of the imported build before
PoB2 recalculates it. An unintended change to any other slot or an
unreadable modifier stops that comparison.

**Passing checks only** shows tested sets that meet the build limits
and known Strength, Dexterity and Intelligence requirements. The order
shown protects gear targets only. Check level, skill settings and item
requirements in game before buying. Forgetting the build clears the results.

**Compare exports** works without the engine. Export after changing
just the selected slot in PoB2. Use the same class, level, passives, skills
and configuration. Pricerth checks other supported equipment names and
direct stats, then compares shared exported numbers. It cannot verify
all settings or that the second export contains the checked item.

The importer follows PoB2's [equipment set selection](https://github.com/PathOfBuildingCommunity/PathOfBuilding-PoE2/blob/dev/src/Classes/ItemsTab.lua),
[build XML](https://github.com/PathOfBuildingCommunity/PathOfBuilding-PoE2/blob/dev/src/Modules/Build.lua)
and [compressed export format](https://github.com/PathOfBuildingCommunity/PathOfBuilding-PoE2/blob/dev/src/Classes/ImportTab.lua).
It reads only the active equipment and weapon set. Unsupported lines,
variants, jewels and charms do not contribute. The local input and expanded
XML are each limited to 8 MiB.

## Projects

Open **F3 → Projects**. Your projects and sales are grouped by league.
Use **Reload** if another window saved changes.

### Sessions

Start with **Plan → Track this craft** or save a starting item in
**Recreate**. Select the project's name to see confirmed steps, spending
and the saved next action. Recheck the original item before resuming.
**Pause** stops automatic matching and **Finish** marks the project done.
Both keep its history. Deleting a paused or finished project requires a
second click. See [how to confirm a step](crafting.md#continue-on-the-same-item).

### Presets

1. Choose goals in **Plan** or **Goals**. Optionally edit **Filters** in
   the compact popup and enter costs in **Compare**. Apply the costs by
   selecting a ranking.
2. Select **Projects → Presets**, enter a name and click **Save preset**.
   The preset includes the draft search settings, even before a search.
3. Check another item and review the preset's requirements. Pause any
   tracked craft before replacing its goals. **Apply to this item** binds
   Keep to the rolls on the new item. If the class, modifiers, tiers or
   required search stats are unavailable, the current plan stays intact.
   Review **Filters** and click **Apply & reprice** to run a new search.

**Export file** creates a local text file containing a `PR1-` code.
Paste the code or its local filename into **Import preset**. Importing
adds it to the library for review. It does not apply the preset or run a
trade search.

### Sales and exports

Use **Sales** on the checked item to record the amount actually received
in divine. Asking price and total cost are optional. Include the purchase
price and materials in the cost. Blank means unknown. A zero cost means
you obtained the item for free. When an estimate was available, the
summary compares actual sales to estimates using the median ratio.

**F3 → Evidence** shows a personal asking price when at least five
sales in the last 30 days match the league, class, base, rarity,
corruption state and approximate value (half to twice the current price).
It uses the median received divided by the original estimate, with five
neutral observations of weight, a 15% adjustment limit and the existing
market range as hard limits. Wide variation blocks the adjustment.
Evidence and Sales replay up to eight recent sales in chronological order.
Each prediction uses only earlier comparable sales. After three testable
sales, adjustment pauses if its median absolute percentage error is at least
the market estimate's error. Older records lack the original listing
range, so only the 15% cap applies to their replay. Older records without
base information remain in Sales. The public
market estimate stays independent of this local history.

**What stands out** uses one offer per seller on the same base. A stat
must beat at least 90% of eight or more offers with that stat. A rare
pair needs at least three offers near each stat separately and at most
one reaching 90% of both. These counts describe the search you ran.

The same page compares strong pairs of stats on a single base and the
checked base against alternatives. Each group needs at least three
different sellers with close items. A median premium of at least 20%
and separated middle halves are required. Pairs relevant to Character
goals appear first. A feature-specific asking price uses the lower
quartile of matched asks, capped at the patient price. Treat these as
alternative listing strategies. Price differences alone cannot establish
build popularity, a sale or which feature caused the difference.

**Export league history** saves a JSON report in `projects/exports` under
the configuration directory. It contains project names, steps, changes,
costs and sales. It omits item snapshots, raw clipboard data and listing
IDs. Preset exports use the same directory. Check your own names and
notes before sharing files. Pricerth makes no uploads from this page.

## Inventory and wealth

Choose **Home → Inventory & wealth** or **F3 → Market → Inventory**.
Checking or pinning an item alone never adds it to your holdings. A saved
item can be added from its details. Choose **Add or update checked item**
to review its price and quantity. Enter the total you own for that exact
roll or currency. **Add currency or material** takes the exact name from
your shopping list. Cost and value are per unit in divine. Blank cost
means unknown, zero means free. A blank value leaves the row unpriced.

**Use local prices** applies newer standard item checks from the last day
at medium or high confidence and matching watched material prices from
the last hour. It sends no requests. **Save value snapshot** records
the current subtotal for this league and counts unpriced holdings. Keep
up to 720 snapshots across leagues. Clear them per league in Inventory.
Changes in quantities affect portfolio totals.

Select a holding to change stock, remove it or **Record sale**. Enter the
quantity sold and the full amount received. Confirming reduces stock and
records the sale together. Do this once, either here or through Projects.
Only Inventory changes quantities. Deleting a sale from Projects does
not add the items back. Gains exclude unknown costs and realized profit
uses only confirmed sales. Manual valuations do not train personal asking
prices. Holdings, snapshots and sales are explicit records in the local
project library, separate from automatic price history.

## Resume a draft

Open **Items** in the tray's project window or in an expanded workspace.
Use **Search** for a modifier, item, base or league. Select one item and
press **Compare** beside another for side-by-side rolls and property
differences. **Favorite** protects an entry from automatic eviction.

**Reopen and reprice** checks the saved copy in its original league on
request. The workspace restores its page, goals, filter draft and applied
costs. Use **Apply** in Filters to run a customized search. Copied listing
notes are discarded, so check the original in-game item before making a
listing decision. Recheck the real item to confirm a craft or spend.
A tracked project takes precedence when you check its item. Review the
changes and confirm each result or choose a separate copy.

**Progress** keeps the next action, possible outcomes, original average
per attempt, budget and actual spend together. For an adaptive recovery,
recheck after a roll to see the new next step. For a fixed route, use
the shopping list and [watch the total](pricing.md#price-alerts).

With history enabled, pinning, expanding or editing a plan keeps a parsed
snapshot in `projects/workbench.json`. An ordinary quick check adds no
workbench entry. The 40-item limit evicts the oldest unstarred entry
without a draft first. Use **Remove…** to delete an entry. Raw copied
text, sale notes and listing IDs are excluded. Set `remember_items` to false or
use `--no-history` to disable automatic saving. Projects and watches are
separate. Unsaved text fields and hypothetical rolls close with the window.

## Craft scenarios and upgrade roadmaps

After importing a local PoB2 build in Character, use **Sandbox → Test this craft in
PoB2** on a resolved branch. Supply a second export in Character and choose **Use
second export as craft scenario** to see how that same item performs in another
build. Both imports live in the current window. Compare the changes in available
combat stats, resources and attributes. Set minimums with **Protect build stats**.
The comparison uses the imported gear before any manual profile edits. Unknown
modifiers and missing stat totals can prevent complete checks.

**Compare with purchases** adds one simulated result to Gear upgrades and PoB2.
It replaces any earlier candidate from the sandbox. The cost is the spend on
this branch of an owned base. A miss can cost more. Unresolved marks and missing
material prices prevent adding a priced candidate. These simulations do not enter
market price comparisons. Select **Analyze these offers** to recalculate the best
combinations using your budget, equipment goals and protected slots.

Use **Save upgrade roadmap** to review and confirm a plan for the league.
The roadmap keeps item labels, gear contributions, equip order and costs.
Completing a step counts the cost as spent. Update Character with the actual
item first. Remaining gains and lost goals are recalculated on the current
profile. Repeat the offer analysis after changing equipment to rank alternatives.

Open **Upgrade roadmap** in Character or Opportunities. On a purchase step with
recognized stats, **Watch at this price** adds a gear alert for the displayed
base and minimums. Check imports or initiate a price check to look for matches.
Reload the roadmap for the latest observation. A recent matching price can be
applied manually. Price changes leave the watch target and gear assumptions intact.
Check the new item's actual modifiers before buying. Watches are managed separately
in Watch and stay active when a plan is removed or replaced.

## Appraisal queue and local data

Go to **Settings → Data → Appraisal queue**. Turn on **Save recent checks** to
keep the latest 100 distinct item copies across leagues. Price history and
saved items must be enabled. An incomplete copy, a reopened draft or a
check with history disabled does not enter the queue. Rechecking identical
rolls refreshes the quote and retains the tag. Compact price mode hides
secondary tables and keeps the price, confidence and cautions.

With Pricerth focused, F7 marks Sell, F8 Craft, F9 Keep and F10 Discard.
Change the assignments in queue settings or disable each key. These are
notes only. In Queue the keys apply to the selected row. Choose up to four
items for comparison. Property differences are relative to the first.
Clearing the queue removes all its entries across leagues after confirmation.
Price history and pinned drafts have separate controls.

### Moving between computers

1. **Settings → Data → Backup and restore → Create backup** writes a private
   JSON file in the local projects export folder. It includes projects, presets,
   inventory, listing history, sales, roadmaps, saved profiles, watches, appraisals,
   drafts, the recovery checkpoint and price observations. Keep this file private.
   Credentials, raw trade cache files, PoB2 exports and desktop preferences stay
   on the original computer. Use the same app version to restore.
2. On the destination choose **Preview file**, check the league data and counts,
   and confirm the replacement. This replaces all managed project data and price
   history. A separate recovery file is created first. A changed local store
   invalidates the preview. Reopen other windows after a restore to refresh drafts.
3. For just one project use **Projects → Sessions → Export full project**.
   Preview it using **Import full project**. Import adds a paused copy with a
   fresh ID and its original goals, confirmed steps, costs and saved advice.
   The checksum detects changes to file contents. Only import files you trust.

**Notifications** has local quiet hours that can cross midnight, plus separate
mute controls for gear, exchange prices, saved searches and crafting supplies.
Silenced alerts still appear in the Watch inbox. **Diagnostics** reports price
timestamps, incomplete cache entries and the source and material inputs to
check when a valuation or craft price is missing.

## From purchase to sale

1. In **Market → Opportunities → Crafts**, choose **Record purchase…**
   after you actually buy a base. Confirm the price you paid and save
   the holding. You can also start in Progress with a new purchase.
2. On the real item, track your plan. Open **Craft → Progress → Link
   purchase and track profit**. Select the matching single item and
   review its rolls, or record the original base price. A blank price is
   unknown. Zero means free. A strategy defaults to the first confirmed
   action if you leave it blank.
3. Recheck and confirm each craft. Only confirmed expenses count.
   Repeated checks replace the same project's ledger, so the cost is
   counted once. Fill any missing step price in Progress. A different
   roll clears the old valuation and closes its previous local listing.
   If a sync fails, the project keeps its confirmed step. Resolve any
   duplicate holding and use **Sync confirmed steps**.
4. Choose **Value, list or sell**. Save the new value and use **Manage
   listing** to log your asking price and reductions. These are local
   records. Change the actual price in game yourself. **Record sale…**
   takes the total received, removes that holding and finishes the
   linked project. The sale retains the purchase, expense breakdown and
   listing history. A missing cost excludes it from realized profit.

### Ranking buy-and-craft opportunities

Select the comparison you care about. Each ranking first chooses an
eligible route per base, so the suggested route may also change.

- **Margin** uses weighted low asking prices less purchase and materials.
  **Profit / div** divides that estimate by total capital at risk.
- **Lower risk** counts outcomes below cost and unpriced outcomes as
  downside. This is a roll comparison. It cannot predict a sale.
- **48 h sales** compares the historical two-day sale rate with at least
  five observations. **Less tied up** uses known costs of current
  inventory, including linked projects still in progress.
- **My sales** discounts the projected value by the median sale-to-first-ask
  ratio for the same strategy and league, capped at 100%. This needs
  five equipment sales in 90 days. Otherwise the market estimate stands.
  **Price → Decide** flags cases where your sale discounts would erase
  the gain from continuing, your recorded net is negative, or open
  listings and slow sales suggest pausing.

### From an alert to a confirmed sale

Home highlights pending craft confirmations, budget problems, unread alerts
and old listings with no fresh valuation. Dashboard switches also hide the
corresponding prompts. Activity groups thresholds crossed by the same
observation. Snooze hides the group for an hour. Dismiss clears those
notifications and leaves the watches running. Quiet hours mute desktop
notifications while preserving unread activity.

When item history is enabled, a gear alert can open the remembered item
in a separate window. Its weights and required modifiers are a draft.
Review and preview them before applying. Deleting the saved item removes
this path. A watch stores its ID, not another copy of the item.

Use Inventory → Manage listing to review the purchase, confirmed steps,
unspent route reserve, latest valuation and each recorded asking price.
Recheck saved item compares the original and current asks with a new check.
Change the price in game yourself. Sale history shows confirmed proceeds
and actual net only when all costs are known. A confirmed single-item sale
can contribute to personal calibration with a direct comparable estimate
from the past day. Manual marks and estimates for earlier rolls are excluded.

### Practice and desktop checks

Open **Try the offline Tiara** from Home or run `pricerth practice`. Start in
Valuation. Compare searches, require Lightning Resistance, preview the two
remaining sellers and decide whether to use the result. In Plan, keep the 96%
Energy Shield prefix and add maximum Life. Check the first step, chance and
cost. Try a simulated change in Sandbox. The modifier pool and planner run
locally. All example prices are fictional. Practice has no project directory
and does not save observations, send searches or use the clipboard.

On Linux, `just desktop-check` runs the GTK journeys with synthetic prices.
It uses Bash, Xvfb, xauth, mcookie, dbus-run-session, xdotool and ImageMagick
import. The report directory holds screenshots and logs. It asserts the
destination of the Settings click, keyboard search focus, backup navigation,
a pending filter preview across pages and the large-text window bounds at
2× scale. The Windows suite also exercises clicks and typing with the native
renderer. `just windows-check` runs those tests on Windows and cross-compiles
the test binaries on Linux.
