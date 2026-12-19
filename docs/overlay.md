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

## Comparing a listing

Open **Listings** and select an ask. The left table shows the change from yours
to theirs. A plus means the listing has more. A question mark means the slot
count could not be established. **As shown** uses the actual properties.
**At 20% quality** uses the estimator's adjusted defences and damage. Socket
counts show the ordinary class limit after the slash.

Elemental resistance adds fire, cold and lightning. Maximum life and mana show
direct rolls. The rows including strength and intelligence include attribute
contributions. Each property already includes its local runes and affixes.

Use **Require or weight totals** to edit your draft, then **Review in Filters**
to preview it. No search runs when you click a total. A required resistance
total allows a different mix of elements. Require an individual element in
Filters if you need that element.

## Staying with one item

**F3** expands the price card. The header shows the page, source, check time
when available and league. **Price** keeps the listings, filters and details
beside your other tasks. Each section remembers its last page. **Back**
retraces your steps. Press **F3** again to return to the original popup and pin.

**Activity** shows calculations and unread alerts. **Layout** changes size,
position and text or detaches a copy. **F1** finds these controls and pages by
name.

## Try the Tiara offline

From Home, choose **Try the offline Tiara**, or run
`pricerth practice`. This opens a level 82 Ancestral Tiara with fictional
listings and currency prices. It uses the regular planner. Practice leaves
your projects, history and spending untouched.

1. In **Filters**, require 37% Lightning Resistance and choose **Preview search**.
   The cheapest of three asks drops out because it has only 36%. Check the
   remaining sellers before accepting the higher estimate.
2. In **Craft → Plan**, choose **Load Tiara example**. **Target** shows
   the 96% Energy Shield prefix to keep, the Lightning Resistance to remove
   and two T1 prefixes to add. Compare with **Current** to see the starting
   214 Energy Shield. Change any goal in **Edit goals**.
3. Choose **Try plan in Simulate**. Check the highlighted currency, its cost
   and any required omen. Drag it onto the helmet to roll, or use **Pick result**
   to explore a specific outcome. Matching tiers appear first under **Requested**.
   Picking one manually bypasses the random roll.
4. After the roll, compare the new stats, spend and next suggestion.
   **Undo** lets you try a different path. In Plan, use **Rehearse hit or miss**
   to inspect a branch without changing the simulated item.

## Testing a stricter search

**Price → Overview** shows up to four recent local estimates when at least
two are available. Each bar starts at zero. Select one to open Trends for
this item and league.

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

**Rehearse hit or miss** opens the roll tree in Simulate. **Currency bench** returns to the same copy. Select a conditional branch or
a terminal outcome to see the simulated spend, remaining budget and stop
condition. The ledger stays unchanged. An unpriced example is illustrative.
**Find a cheaper tier** checks smaller changes before broader compromises
and leaves locks in place. Apply any change explicitly.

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

When enough sellers agree, **Price → Overview** shows quick and patient
asking prices. These use listings. Neither predicts how long a sale will take.

## Controls

| Key | Action |
| --- | --- |
| **L** | Open Listings or bulk Offers. Select an equipment listing for pictures, totals and individual modifiers. |
| **S** | Open Crafts. Press a tab number or click the tab. Hover a step for the breakdown. |
| **P** | Open Craft → Plan in the workspace. Search for modifiers in Edit goals. |
| **I** | Open Details for cautions, price drivers, searches, sources, rates, league, notes and active keys. An error's cause appears here. |
| **F** | [Adjust the price search](pricing.md#adjust-the-search-for-one-item) on Magic and Rare gear. |
| **F2** | Pin a popup and drag its title to move it. Press again to unpin. In the [live window](#price-check-window), F2 pins a separate copy. |
| **F3** | Open the [desktop workspace](#desktop-workspace) or return to the compact popup. |
| **O** | Open the corresponding trade search. An unpinned popup closes. |
| **E**, **C**, **D** | Convert the estimate, listings and crafting amounts. The excluded ask stays in its original currency. |
| **Esc**, **Q**, **×** | Close the overlay. A right-click also closes it when unpinned. |

In Plan, letters and digits go to the modifier search. Esc closes an open
tier menu, clears a nonempty search, then exits Plan on successive presses.
Choose **Price** to review the estimate or **F3** for the compact popup.
For other panels, press
the same key again to close them. You can also click an action or an
alternate price. Only available actions appear. Currency switching needs rates
and a change in the printed price. The choice lasts for the current overlay,
including during a search. Converted prices are rounded. Headline estimates
use two significant digits and quoted prices normally use three. Whole asks
below 100,000 keep their digits in their original currency. Values below 0.01
move to a smaller unit or appear as a reciprocal rate.

One panel opens at a time. The Linux popup is usually 440 pixels wide,
540 with six actions or a standard panel. Panels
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

Select a listing for the [totals comparison](#comparing-a-listing).
Expand **Individual modifiers** for the original lines, **Pricing explanation**
for the main differences or **Crafting potential** to compare usable slots,
ordinary quality and sockets. Fixed items have no usable open slots.
On Linux, hovering also shows a quick comparison.

The regular estimate compares eligible defences and physical DPS at 20%
quality. **As shown** starts with the printed values in the comparison.
A missing key modifier explains why two items could not be compared.

In Details, longer bars indicate greater influence on the estimate.
**Ignored** means a stat contributes no value. Notes report problems such
as unreadable listings, search limits or failure to save the rate-limit state.

## Craft advice

Choose **Check craft value** under the price or press **S** to open Advice.
This starts the calculation and may fetch more comparable listings. Returning
to the price keeps the verdict visible until the active search changes.
A suggestion to raise rarity only estimates the upgrade cost and roll odds.
The sale value after that change is unknown. On a magic item with a low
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

For eligible equipment, **Quality and sockets** lists material costs.
If there are enough independent sellers at both stages, Advice compares
the change in asking prices after costs. Quality cost allows up to one
material per point. **Available now** on the price overview separates
open prefixes and suffixes. For a different starting item, choose
**Find similar flips** to open [Profit Maker](profit-maker.md).

## Planning a craft

Press **P** to open **Craft → Plan**. The route and earlier steps stay on
the left. On the right, **Current** shows your item and **Target** shows
the required modifiers. Choose **Try plan in Simulate** to prepare the
first supported step on a copy. See [Practice on a copy](crafting.md#practice-on-a-copy)
to start with any supported base, drag currency or edit mods for free.

**Edit goals** shows prefixes above suffixes. Scroll the two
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
  search refines it. With low confidence, the popup can show a provisional
  estimate from at least two close matches, or an **under** or **over**
  estimate based on at least two listings. A single asking price stays
  hidden until the check finishes.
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

## Price check window

Right-click the applet and choose **Price check window**. On Linux you
can also run `pricerth applet prices`. Drag the item name to position
the window, including on another monitor. Opening it does not read
the clipboard or start a search.

Each shortcut check updates this window in place. On Linux this also
works with `pricerth applet open item.txt`. A late price for the previous
item cannot replace a newer check. Your chosen display currency follows
the window. Item filters and craft selections stay with their item.

Press **F2** or click **Pin copy** for a separate, movable popup. Press **F3** to work
on that item in its own workspace. New checks leave those copies alone.
Looking at items in the live window does not pin them to **Items**.
Normal price history settings still apply.

Choose **Price check window** again to restore it. **Hide** keeps this
mode active. Close the live window with **×**, **Esc** or **Q** to
return to ordinary popups.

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

| Section | Tasks |
| --- | --- |
| Price | Overview, Listings, Filters, Details and Trends |
| Craft | Choose modifiers, plan steps, simulate on a copy or track progress |
| Saved | Items, Projects and Watch |

Press **F1** and type `layout` to adjust the page size or position. Search
`activity` for current jobs and alerts. Settings is always available on a
regular check or Home. Practice runs in isolation.

In **Settings → Data → Backup**, choose three or seven daily copies.
The first window opened each active day makes a snapshot. Older daily
copies rotate only after the new file is saved. Turning backups off
keeps existing copies. Select a copy and preview it before restoring.
Backups are local and optional. They retain data even if you later clear
history. Price history uses only the current database format.

Use **F3 Workspace** after a check. Press **F3** again or **Esc** to
return to the compact popup and its previous pin state. In Plan, Esc
clears an open tier menu or search first. Switching views keeps the item,
selected modifiers and route. The workspace holds the window open.

- **Plan** keeps the odds, reserve for one try and maximum step count
  visible as you scroll. Follow the branch for the roll you actually saw.
- **Compare**, **Goals** and **Recreate**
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
- **Roll tree** in Simulate follows one possible path. **Explore this route**
  opens a specific comparison. Read the total after each step on the left
  and the chances of finishing, stopping or continuing on the right.
  Every roll is conditional on reaching that step. Backtracking changes
  only the preview. Use **Explore recovery** to model retries separately.
- **[Trends](pricing.md#local-estimate-history)** shows dated prices for the
  current check or a saved item, with separate tabs for comparable asks
  and related checks.
- **Settings → Data** controls history, saved drafts and retention. Use
  **Prune** for an immediate age cutoff, **Clear history** to start over
  or **Clear cache** to discard saved trade responses and the last Profit Maker scan. Review the counts
  and confirm. These actions keep projects, watches and pinned items.
- **Settings → Pricing & crafts** sets defaults for new checks. Choose a
  currency, optional sources, a budget in divine and craft market checks.
- **Settings → Display** saves window size, text size, opacity and page shortcuts
  in the local project directory. The compact view keeps its own sizing.
  Pick **F4**, **F5** or **F6** and choose a page or **Off**. Defaults
  are Items, Watch and Projects. These keys work while Pricerth has
  focus and skip pages unavailable on the current item. To change the
  global price key, use Hyprland bindings or Windows tray Settings.
- **Settings → Setup & search** finds settings by keyword. Press Enter to
  open a single result. Use **Test price shortcut** from the applet and
  press the binding within 15 seconds. This checks delivery to the applet.
  It skips clipboard access and game capture. Cancel or leave Setup to stop.
- **Launch at sign-in** is optional. It starts the resident applet without
  requesting item text. **Home** shows open windows, drafts, saved items,
  watches and confirmed spending. Reopening an item requests a fresh price.

## Projects

Open **F3 → Saved → Projects**. Your projects are grouped by league.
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
recheck after a roll to see the new next step. Use **Watch** for
[individual material price alerts](pricing.md#price-alerts).

With history enabled, pinning, expanding or editing a plan keeps a parsed
snapshot in `projects/workbench.json`. An ordinary quick check adds no
workbench entry. The 40-item limit evicts the oldest unstarred entry
without a draft first. Use **Remove…** to delete an entry. Raw copied
text, sale notes and listing IDs are excluded. Set `remember_items` to false or
use `--no-history` to disable automatic saving. Projects and watches are
separate. Unsaved text fields and hypothetical rolls close with the window.

## Backups

Settings → Data creates a private backup of saved items, crafts, presets,
price alerts and price history. Restore accepts only the current backup format.
An imported project opens paused. Recheck the item before continuing.
Older presets, watchlists and JSON price histories stay on disk. They
are no longer imported. Pruning or clearing price history affects the
current database only.

### Practice and desktop checks

Open **Try the offline Tiara** from Home or run `pricerth practice`. Start in
Valuation. Compare searches, require Lightning Resistance, preview the two
remaining sellers and decide whether to use the result. In Plan, choose
**Load Tiara example**. Check the first step, chance and cost. Choose
**Try plan in Simulate** to test a roll. The modifier pool and planner run
locally. All example prices are fictional. Practice has no project directory
and does not save observations, send searches or use the clipboard.

On Linux, `just desktop-check` runs the GTK journeys with synthetic prices.
It uses Bash, Xvfb, xauth, mcookie, dbus-run-session, xdotool and ImageMagick
import. The report directory holds screenshots and logs. It asserts the
destination of the Settings click, keyboard search focus, backup navigation,
a pending filter preview across pages, currency drops, undo, keyboard
selection, free modifier edits and the large-text window bounds at 2× scale. The Windows suite also exercises clicks and typing with the native
renderer. `just windows-check` runs those tests on Windows and cross-compiles
the test binaries on Linux.
