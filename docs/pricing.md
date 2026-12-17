# How pricerth searches and prices

The rules behind the number, in full. The short version is in the
[README](../README.md#how-the-price-is-found); the reasons and the measurements behind each
rule are in the design notes under `docs/superpowers/specs/`.

## Adjust the search for one item

Press **F** or click **Filters** after checking identified Magic or Rare gear.
The available rows depend on the item's properties and the modifiers the trade
stat index recognizes. Changes stay in this popup. **Apply & reprice** runs the
check again. **Reset to defaults** cancels a pending check and restores the
initial result from memory. Custom weights and locks have separate histories.

- **Weight** changes how much a difference in a stat moves the comparison.
  Use **−** and **+** to choose 0.5× to 3×. At 1× the stat has its usual
  importance. At 2× the same shortfall contributes twice the deficit. The
  final price still depends on the listings. Higher weights also give the
  search more reason to keep a modifier as it widens.
- **Require** sets a minimum equal to the roll shown. It works independently
  of the weight. You can require a stat at 1× or give it 2× without locking
  it. A required +37% Lightning Resistance needs at least 37% from that
  specific affix stat. Cold Resistance, an implicit or a rune cannot replace
  it. Matching explicit, fractured, crafted and desecrated contributions
  are added together. For a damage range the trade stat compares its
  average. A flag must be present. A reduction must be at least as large.
- **Lock only** appears on rows without a separate weight. To prioritize
  a local defence or damage modifier, adjust the defence or total DPS it
  contributes to. You can still require the local modifier itself. The base
  row keeps the exact base through broader searches when the base is known.

For example, on Bramble Cloak, weight **Energy Shield** at 2× and require
**Evasion Rating · 1439** to compare only with chests reaching that evasion
threshold. Require both to insist on both ratings. The quality convention
below still applies. If these conditions leave no usable listings, edit or
reset them. The search keeps every lock even on its broadest attempt and
checks the fetched items before counting them. Reopening Crafts uses the
updated comparisons. Plan keeps its own goals and tier selections.

## What the search asks for

Item searches look only at **instant-buyout** listings: the
trade site's default, items you can buy at once in the seller's hideout. Old-style whisper
listings are never used. (Currency and other stackables are priced from poe.ninja,
poe2scout and the bulk exchange instead.)

First your item stat for stat, on the same base type: every searched mod is required at
90 % of your roll, whichever source it came from (fractured, desecrated and crafted mods as
the ordinary explicit stat, so a listing with the same stat rolled normally is found too).
Trash mods, weak filler (tier 6 and worse, unless key) and a pending league mark
(`Greater Forgemark` on a line of its own) are left out. A stat is never made optional:
every search requires all of its stats.

Some items are asked for by more than their mods:
- **Armour and weapons.** Magic and rare armour is searched by the Armour, Evasion and
  Energy Shield it shows, at 90 %, and weapons by their damage per second (total DPS, plus
  physical or elemental DPS when that is at least half of it) and their attacks per second,
  both at 95 % (a weapon's price follows its DPS steeply). The mods that only feed those
  numbers (flat and % defences on armour; added damage, % physical damage and attack speed
  on weapons) are not asked for separately. A `#% increased Critical Hit Chance` line on a
  weapon whose Critical Hit Chance is 0 multiplies nothing: it is treated as trash.
- **Quality.** Those numbers are compared as at 20 % quality, as the trade site filters
  them: an item at 0 % quality is not compared with items 17 % stronger. A corrupted item
  can take no more quality, so its numbers are asked for as they are. A Normal or Magic
  base with quality above 20 % asks for its quality on every search.
- **Sockets.** What is in the sockets is ignored. An item with more sockets than its class
  takes (more than two on body armours and two-handed weapons, more than one on other
  weapons and armour, any on jewellery) asks for its sockets on every search; a unique that
  nobody lists with them is priced from the ones with fewer sockets, and the price says it
  is a floor ("over …"). Such an item is never headlined by poe.ninja or poe2scout while
  the trade site has any price for it: they price the ordinary item, so when they are all
  there is, their price is a floor too.
- **Tablets.** A tablet, unique ones included, is searched by its own type and its uses
  left on every search, never by item level. The match percentage is multiplied by
  the smaller use count divided by the larger one if both are known. With identical
  stats, 5 uses compared with 10 gives a 50% match.
- **Corrupted skill gems.** A search keeps single and double corruption
  separate through every fallback. It asks for the same level and at least
  the copied socket count first. A higher level gives a ceiling. At the
  original level, one fewer socket gives a floor.

- **Fractured items.** A fractured item is searched among fractured items only while the
  search asks for a stat a fractured mod gives it (a fractured key stays fractured-only
  everywhere; a fractured damage line, which only feeds the DPS, or a fractured trash mod
  never is).

When the exact search finds fewer than 3 listings, pricerth lessens the detail a step at
a time:
- **All your stats at 80 %, any base:** every stat at 80 % of your roll or better (key mods
  stay at 90 %, a weapon's DPS at 95 % and its attacks per second at 90 %), on any base type.
  Resistances, Strength, Dexterity, Intelligence, maximum Life, Mana and Energy Shield, and
  Movement Speed are asked as the trade site's *pseudo totals*
  (e.g. `+# total to Strength`), which add up every mod on the item (explicit, implicit,
  rune, fractured, desecrated and crafted; Life also counts 2 per Strength and Mana 2 per
  Intelligence).
  This is the search a person runs by hand: every listing it finds has everything yours
  has. When it finds more than it can read, the same search at 90 % follows.
- **One stat short:** every stat but the minor ones, all given up at once (the search list
  says `without minor stats`, or names the stat when there is only one); if that still finds
  too little, also without the stat that
  adds least to the price. An item without minor stats: every stat but the one that adds
  least, then every stat but the two that add least. What a stat adds is its role (key,
  valuable, normal, minor) times how good its tier is.
- **The most valuable stats:** only when the steps above found nothing. The two stats that
  matter most, never a minor one when the search has a defence or DPS total (a weapon whose
  stats are all minor is then searched by its DPS alone, at 95 %; without such a total a
  minor stat only when there is nothing else); if that finds too little, the top one alone
  at 80 % (not a minor one when there is a defence or DPS total; a weapon's DPS at 90 %).
  Then the other stats are added back one at a time, as long as a search still finds
  listings. This is for an item with a stat nobody else has together with the rest.

The exact search, "all your stats" and "one stat short" end this climb only when what has
been found so far resembles your item: three listings are not enough when all of them are
far better or far worse than yours (their combined closeness, the *support*, must be at
least 0.5). Otherwise the next step runs. From "the most valuable stats" on, the listing
count decides: their listings lack your other stats by design, and adding those back is
what finds closer ones.

At most five uncached follow-up searches run per check after the exact one, and a search that could only
find what an earlier one already failed to find is not sent. The trade site allows 3
searches every 5 seconds and 15 a minute, so the first three go out at once and an item
that needs more waits for the limit (up to 10 s per search, never into the check's time
limit; the overlay says `Waiting 5 s for the trade rate limit…`). A search that would
need longer is skipped and a caution says so; an exact search that would need longer shows
how long to wait. If the check uses its search budget, Details explains that a
repeat check can use the cache and continue. It also reports unreadable listings
even when another search supplies the price. `pricerth check --debug` lists every search it tried and
`pricerth check --dry-run` shows them without searching, in climbing order; not all of
them run (near at 90 % only after near prices, loose only when the core does not,
tightening only when it does; later tightening steps are not shown), and a search that
repeats an earlier one says so.

## How the price is worked out (rare and magic gear)

Every listing the searches found
goes into one pool and is compared with your item stat by stat. Each stat has a weight:
its role (valuable, normal, minor; trash counts nothing; an open slot counts a little)
times how good its tier is. Socketed rune effects (what is in the sockets now: a buyer
replaces runes) count nothing and are shown as ignored; rune lines that add to damage, a
defence or a total such as resistances count through it. A weapon's DPS counts most and
is priced at a fixed rate (about the tenth power of the DPS, see Limitations); the rate
learned from the listings prices its other stats. A listing's distance from your item is
what it lacks plus
what it has on top. Listings close to yours count fully, far ones hardly at all, and
each asking price is first corrected for the difference (a listing that lacks one of
your stats is worth less than your item, so its ask is scaled up; a better one is scaled
down). The estimate takes a low quantile of those corrected asks. The cheapest
listing lacking at most 0.25 units of your stats caps the result, except for a fresh
outlier as described below. A listing can also set an upper bound if it lacks at
most 1.25 units and is ahead overall by at least 1.5 units. That second rule applies
when the listing is at least an hour old or its age is unknown. A binding upper
limit lowers confidence to low and explains the limit under the price.

**Mixed defences.** On a rare body armour with evasion and energy shield,
both ratings need to be close. A chest with 15% less of each can cost much
less even when its resistances and other rolls look similar. Each defence
normally gets one unit on a two-defence piece. For this pairing the weight
rises to seven each at 1,000 evasion and 300 energy shield. It starts rising
when both exceed half those values and follows the lower proportion. This
keeps one small evasion roll on a shield robe from dominating the estimate.
Other slots, defence pairings and rarities keep their usual weights. The
craft advisor limits the effect of changing these defences to two units in
either direction when projecting a new price.

**Confidence** counts the strongest comparison from each known seller and
uses the support thresholds of 1.5 for medium and 6 for high. When at least
four effective comparisons support the estimate, the central half of the
adjusted asks provides a check on disagreement. For a ratio above two between
the upper and lower quartiles, divide the effective support by
`1 + log₂(ratio / 2)`. A medium rating also drops to low if a similar item
has remained unsold for 12 hours at half the price. A fresh outlier is excluded
from both the price and the estimate of how much buyers pay for each stat.

The correction for ordinary stats is limited to about a factor of two. A weapon's
DPS adjustment is calculated separately. When the cheapest eligible cap is less
than an hour old and below half the next eligible ask, pricerth sets it aside. With fewer than 8 listings
to learn from, what one stat is worth is taken from a typical market instead of fitted.
A socket above the class maximum counts as much as a good stat (1.5 units) on both sides;
a tablet's ask is first scaled by its uses left against yours (a listing with half your
uses counts at twice its ask).

## Listed items

Copy an item with its `Note: ~b/o 3 divine` or `Note: ~price 3 divine` intact.
The check looks for the same amount in the original currency, name, rarity,
base, item level, quality, corruption, sockets and remaining uses. A rare needs
a name. For normal, magic and unique items, the visible rolls must also match
in any order. A modifier split across clipboard lines still matches the same
lines in a single trade entry. Stacks, gems and items without an item level
do not qualify. The note
identifies a possible match without identifying a seller.

Without a note, a complete advanced rare copy can still match. It must
have the same identifying details, at least two numerical properties and
five distinct rolled stats. All properties, known stat IDs, values and
visible roll text must agree after combining split rolls. Unmatched lines
prevent inference. The trade site's conditional Bonded rune bonuses are
ignored. The overlay labels this match **exact copy** because ownership
is uncertain. In JSON, the field `inferred` is true for this case.
A conflicting note always prevents this fallback.

The first matching listing ID is excluded before seller grouping, search
decisions and price calculation. All searches in the check and in the craft
advisor keep that ID out. A different item can reuse the complete cached results.
A manual `--exclude-item` filter runs first.

For matches with a price note, look for the original ask and its age under
the estimate. The row appears as `this item` under **Left out**. If it is the only result,
the trade search has no estimate. An independent market quote can still appear.
At 12 hours or longer without selling at half the estimated price or less,
the same item's ask caps confidence at low. Its asking price never supplies
the estimate. Other listings can independently produce the same number.

The CLI reports the match as `ownListing` in JSON and `this item (excluded)`
in debug output. The JSON object contains the ask and currency, its divine
value, index time when known and the unsold flag. It omits the excluded ID.
Ordinary source entries and comparisons in JSON can still contain live IDs.

## Suggested asking prices

Quick sale, fair market and patient sale use the low end, headline and high
end of the trade estimate. For adjusted comparisons these correspond to the
10th percentile, the support-dependent 20th to 40th percentile and the 60th
percentile, subject to the same caps. For simple matching asks, they are the
cheapest, median and highest prices in the estimate window.

The guide requires at least three distinct known sellers of usable matches,
medium or high confidence, an actual estimate and no cautions. It is hidden
if the proposed prices coincide, span more than a factor of two or fall
below a usable listing price. The quick price has a minimum of one exalted
when exchange rates are available. These are possible asking prices, with
no guarantee of a buyer or a particular sale time.

## Local estimate history

Open **F3 → Trends** from a price check, or **Home → Trends** to
find a saved item. **F2** pins a check for later. Pick a period to see
the actual observation span, first and last amounts, percentage change,
median, range and dated samples. One point shows a price without a trend.
Reading these numbers never sends a trade request.

Choose **Individual samples** or **Daily median**. Select a dated bar to
inspect the value, change since the preceding observation and available
seller or confidence details. Daily groups use local calendar days and
show the observed range. Bars start at zero and share the same scale
across pages. Days without samples are skipped. The same controls appear
in watch histories and inventory value snapshots.

- **Estimate** tracks a single item's value in divine, at most once an
  hour per item and league. A price note or stack size change keeps the
  same history. Different rolls, sockets, filters or weights can start a
  separate series. Bounds, cautions and incomplete prices are excluded.
  Details shows older estimates converted at current exchange rates.
- **What changed?** shows confidence and close sellers at the beginning
  and end. When both checks used the same primary search, it also compares
  the two observed ask medians and seller counts. Opposite movements or a
  change in seller coverage are reasons to inspect Evidence. They cannot
  establish why a seller changed their price. Typical movement is the median
  absolute percentage change between consecutive observations. Intervals
  can differ. Old estimates keep their original values with unknown support.
- **Same base** compares the latest standard checks of other items. It needs
  three medium or high confidence estimates. The group uses the same league,
  class, printed base, rarity, ten-level band, sockets, gem and area levels,
  map tier and corruption, fracture, mirror and sanctification states.
  Unique names must match. This gives context without changing your price.
- **Search asks** shows the median for the same primary trade query and
  search settings. A sample requires at least two known sellers. Each
  contributes their cheapest eligible listing, excluding your identified
  listing and seller. Reusing the cached response keeps its original
  time and adds no duplicate. Older cache files alone cannot reconstruct
  past estimates. Search tracking starts with qualifying checks.
- **My sales** uses amounts you confirmed for the same league, item class,
  base, rarity and corruption state. The rolls can differ. These records
  live in Projects and stay separate from the price database.

**Settings → Data** shows storage use. Choose how long to keep samples
and save. The next recorded check expires old samples. **Prune** applies
a one-time cutoff immediately and frees database pages for reuse.
**Clear history** removes the database and any previous history file.
**Clear cache** separately removes cached trade results for this version.
Each action asks for confirmation and keeps drafts, pinned items, projects,
sales, watches and rate limits. Remove a saved item from **Items**.

The local database is `history-v2.db` under `~/.cache/pricerth` on Linux
or `%LOCALAPPDATA%\pricerth` on Windows. The previous `history-v1.json`
is removed after a successful import. The database holds fingerprints,
times, prices, confidence and seller counts. It excludes item text, account names and
listing IDs. By default the newest 16,384 observations across all items
and searches are kept for up to 30 days.

Set `history_days` to 1–365, `search_history` to false to skip search
snapshots and custom series, or `remember_items` to false to disable
automatic draft saves independently. `"history": false` disables all three.
Use `--no-history` for a single check. `--exclude-item` skips recording.
JSON output includes optional `history` and `listingPrices` objects with
per-item amounts in divines.

## How accurate it is

In one search for a rare Assassin Garb, the old estimate of 3.11 divine
used a 2.59-divine jacket missing 223 evasion and 61 energy shield. The
revised estimate of 20.35 divine uses a 25-divine Assassin Garb with 49 more
evasion, four less energy shield and better suffix rolls. Confidence is low
with only one close match. In a separate set of 62 nearby listings, the
number of estimates within a factor of two of the asking price rose from
40 to 47 when each listing was priced from the others. That sample informed
the weights. It cannot establish accuracy on unseen items or completed sales.

The second recorded sample contained 442 listings. Each listing was priced
from the others in its pool. One had no estimate. Of the 185 listings that
disappeared within hours, 147 were within a factor of two of the last ask.
Of 256 unchanged listings checked after six hours or more, 10 had an estimate
above twice the ask. A disappearance can mean a cancellation or a repricing.
Neither the transaction nor the final price was observed.

| Confidence | Disappeared, within a factor of two | Unchanged, estimated above twice the ask |
| --- | ---: | ---: |
| High | 12 / 13 | 0 / 28 |
| Medium | 47 / 59 | 0 / 55 |
| Low | 88 / 113 | 10 / 173 |

The offline regression experiment fits a bounded price correction on other
pools. Each test excludes the entire target pool and any pool sharing one
of its listings. The estimates use the same features available before a
listing disappears. Mean absolute log₁₀ error on disappeared listings rose
from 0.2068 to 0.2188 in the first sample and from 0.2205 to 0.2274 in the
second. The live estimator remains unchanged by this experiment. Run
`PRICERTH_CALIB_DIR=/path/to/sample go test -count=1 -v -run '^TestEvaluateMarketModel$' ./internal/price`
on a recorded calibration directory to repeat it.

Waystones and gems use the cheapest matching asks. For a unique, the trade
estimate normally takes priority at three usable listings. With fewer, market
sources take priority if available. An extra socket changes that order as described
above. Currency and other stackables prefer market prices to bulk-exchange asks.

## Evidence and crafting potential

**F3 → Evidence** groups comparable asks and distinct known sellers. A close
match uses the estimator's distance threshold. The hybrid armour count
requires both evasion and Energy Shield to reach 90% of yours. A price
check supported by one close match can move sharply when it disappears.
The sensitivity check removes the main listing and other offers from its
known seller, then runs the same comparison model on the remaining pool.
Evidence flags a change of 25% or more in either direction and identifies
multiple close offers with fewer than two confirmed independent sellers.
Earlier checks show up to six recent estimates from local history.
These figures describe asking prices. Listing age and disappearance alone
cannot establish that an item sold.

**Potential** prices the outcomes of a single selected craft against this
check. Keep locks apply. The 10th and 90th percentiles and the mean use the
priced outcomes only, weighted by the engine's probabilities. Missing price
mass stays visible. Gain and loss chances then show lower bounds and there
is no overall profit figure. Choice-based outcomes require a selection rule
and are left unpriced. No extra trade search runs for these projections.

## Price alerts

Open **Watch** from the tray's project window or from **F3** on a checked
item. Watches are optional and specific to a league.

- **Materials** tracks the total for a quantity. Choose the league and
  category, type part of the name and select **Find prices**. Choose the
  exact item, quantity, direction and target in divine. For example, watch
  100 Exalted Orbs at or below 0.5 divine to hear when all 100 together
  cost at most 0.5 divine. The rate is a market reference. It does not
  guarantee that quantity is available.
- **Gear from this check** uses the checked base, item class, rarity,
  corruption state and any required rolls applied with **F**. Without
  requirements, any rolls on the matching base qualify. Weights only
  affect ranking. The lowest eligible ask in each checked pool and
  individual priced imports can trigger an alert. Known own listings,
  bait and duplicates are excluded. Gear watches never run background
  trade searches. Use **Opportunities → Search with current filters** to
  request another search.
- **Also require a discount** sets a second condition on gear alerts.
  Choose 10%, 20% or 30% below the median of at least three other matching
  sellers. One cheapest offer per known seller counts. Ties at the bottom,
  incomparable offers, imports alone and a middle range wider than twofold
  cannot establish a deal. Use **Check current search** to refresh on demand.
  Apply the rolls you care about first. A lower price can reflect weaker gear.
- **Trends → Search asks** can alert on a lower median for that exact
  search, including custom filters. Three observations at least an hour
  apart establish a fixed reference for the selected period. Reusing the
  same response cannot trigger a second alert. Run a matching check with
  history and search recording enabled to update this watch.
- **New drop alert** under an existing watch creates a separate threshold
  10%, 20% or 30% below its last observed value. It preserves any upgrade,
  discount, basket or craft requirements. The original watch stays active.
- **Upgrades only** uses your saved equipment goals. A candidate needs an
  equipped slot, a positive gain and continued coverage of every goal you
  already meet. This checks visible gear contributions. Verify build
  interactions in Character.
- **Progress → Watch the shopping list** prices all the stock needed to
  follow any one branch of a planned attempt. It includes omens. A missing
  or ambiguous material blocks the whole quote.
- **Craft or buy?** uses the buy price and base costs applied in Compare.
  A watch here compares the average cost per success with the fixed buy
  threshold. Each material's mean consumption accounts for early stops and
  branching. Divide mean currency cost by success probability, then add
  the first base and the expected cost of replacement bases. No resale
  credit is assumed. The calculation requires a complete, verified route.
  Save another rule if you change the plan, prices or goals.

The applet checks active materials about once an hour through the
[poe.ninja economy API](https://poe.ninja/docs/api). Items in the same
league and category share a request. Only the league and category go
in the query. **Refresh materials** respects the same HTTP cache and
source setting as pricing. Set `sources.poe_ninja` to false to disable
this source. **Reload** reads local results without requesting prices.

The first qualifying price raises an alert. Another alert requires a
price outside the target followed by one that meets it again. A missing
or stale quote cannot trigger or reset an alert. **Mark read** clears the
unread indicator. **Mute notifications** keeps the alerts in Watch.
**Pause** stops one rule. Pausing the hotkey leaves watches running.
Quit the applet to stop background updates.

The local `projects/watchlist.json` holds up to 48 rules, their latest
alerts and up to 12 observations each. The chart shows each amount and time,
newest first. Its bars share a zero baseline and the longest bar is the
highest price in view. Click an alert to open the linked project or watch
when your desktop supports notification actions.
Rules omit raw item text, account names and trade listing IDs. They
remain separate from automatic price history. Use **Remove** to delete
a rule and its observations.

## Find opportunities

Choose **F3 → Opportunities**. The first pool is the current check.
**Search with current filters** makes one user-requested search with the
existing cache and rate limits. Add other items manually by pasting text
or choosing a local file and entering the purchase price in divine.
Pinned items in the same league appear under **From other open windows**.
Enter a price before adding one, or leave it blank for an owned item.
The copy stays in this window even if you close the original.
**Analyze these offers** compares the current pool locally. Results are
a snapshot. Analyze again after changing the budget, filters or equipment.

**Price gaps** removes the candidate, its seller and your listing before
estimating the candidate from other sellers. It requires three close
independent sellers with the same base, rarity and corruption state,
medium or high confidence, and a sufficiently narrow range. The gap is
the low estimate minus the asking price. A positive gap is a reason to
inspect a listing, with no assurance of a sale or profit.

In **Gear upgrades**, choose **Keep equipped** on slots to leave alone
and enter one budget for the whole purchase. Add other item classes via
local item copies or pinned checks. **Analyze these offers** compares
sets of up to four replacements, including both ring positions. Each
listing and slot can appear only once in a set. Every gear target earns
up to 100 points. A set must improve the score and preserve targets you
already meet. The planner checks smaller sets first and warns if it
reaches the 500,000 search node limit.

- **Total gain** shows the strongest set first and keeps cheaper options
  with different tradeoffs. Check the equip order. An **Equip together**
  warning means every order temporarily drops a met gear goal.
- **Gain per divine** prioritizes progress for the money. Free
  improvements appear first. **Best per slot** gives one independent
  option per slot. The same ring may fit either position.
- **Keep, buy or craft** compares equipped gear, the checked item and
  the selected Sandbox result. The simulation shows the cost of that
  specific outcome, excluding the starting item and retries.

Trade defences use comparison quality. Imported items use displayed
values. Check requirements and special equipment restrictions in game.
Use a [local PoB2 build](overlay.md#shop-with-your-build) to test the
combined setup, known attributes and build limits.

**Find profitable crafts** checks the cheapest eight eligible bases
and looks up material costs on demand. The budget includes both purchase
and materials. Each step must preserve every existing modifier. The
first pass checks up to 384 rolls per base, smaller tables first. The
three guaranteed additions with the highest weighted low asks after cost
can lead to a second step. Each gets a new modifier catalogue and up to
256 more rolls. Oversized tables are skipped whole. Both steps must have
verified odds and known costs. Multiple-choice actions are excluded.

The scan uses a representative roll for each tier. Each supported roll
needs a price from at least three other close sellers of the finished
base, rarity and corruption state. A missing property, unmatched addition
or thin market may prevent a valuation. Unpriced outcomes contribute zero.
The best route per item must beat the minimum after costs, have price
coverage of 80% or more and beat total cost on at least 50% of the roll
weight. When the unchanged item has an independent low estimate, crafting
also has to improve on selling it unchanged after paying for materials.
The estimated margin is the weighted sum of low asks less the purchase
and craft costs. This excludes selling time and any subsequent crafting.
Check the item and market again before spending.

## Roll combinations and sale timing

In **Evidence**, compare the asking prices for one to three exact minimum
rolls with similar items missing one minimum. Only close, same-base items
from identified independent sellers count. Each seller contributes their
cheapest eligible listing. The comparison needs at least six sellers, at
least three in each group for a supported difference, a 20% median gap
and separated middle ranges. A scarce combination by itself cannot raise
the estimate. A suggested listing to test stays within the patient price.

**Review these required rolls** adds the base and minimums to the search
draft. Choose **Apply & reprice** to request prices. Existing requirements
stay selected. With few close sellers, a hybrid armour check also offers
to require both evasion and energy shield. The five cheapest lower asks
show how each compares or why it was excluded.

**Opportunities → Price gaps** ranks gaps by amount or per divine spent.
**Require gap without main seller** repeats the estimate without its
price-setting seller and still requires three close independent sellers
and a supported price range. A gap to a low asking price can disappear
before a sale.

In **Projects → Sales**, record the original ask and time from listing to
sale in hours. Fractional hours work. **Evidence** shows the median and
middle half after five timed sales with asks within 10% of their original
estimates. It uses the same class, base, rarity, corruption, league, price
band and 30-day window as personal price calibration. Completed sales
exclude unsold stock. Disappearing listings never supply a sale time.

## Independent price range and diagnostics

Open **Evidence** after a gear check. The second comparison uses the cheapest eligible
offer per known seller on the same base with matching rarity and corruption. It requires
both defining stats when available, retaining a third top-tier roll where identified.
Hybrid defences and DPS take priority. Weapons with at least 65% of damage in one
component check that component too. Tablets must match uses remaining.

Close listings must retain at least 90% of each selected amount and 96% of total DPS.
An offer over 10% stronger on any selected stat is considered for a separate upgrade
comparison if its overall deficit is small. The middle half of close asks is shown from
three sellers. An isolated cheapest offer below 60% of the next price is set aside when
the following three cluster within a factor of 1.6. Wide spreads, isolation and major
disagreements outside the matching prices reduce confidence and withhold automatic
listing suggestions and the item trend point. The original estimate remains visible. On an unfiltered check with no other caution,
a sharp disagreement may revise the headline to the lower quartile of matching asks.
This requires two searchable defining stats, at least five independent sellers within
a 1.5× spread, no isolated low ask and at least three offers meeting all defining values
with little deficit elsewhere. A cheaper eligible equivalent can block an increase.
The original price and rationale appear in Evidence. **Review a stricter search** stages
the defining minimums for you to check before repricing. Individual median differences
hold the other defining minimums fixed and need at least three sellers per group.
The reference range describes asking prices. A thin sample cannot establish resale value.

**Rune replacement costs** lets you select exact augments using enabled exchange quotes.
Adding the same rune twice uses two sockets. This is a separate shopping total.
**Pricing diagnostics** groups league sales by category, estimate bracket or the
defining stats saved when recording a checked item. Positive bias means overpricing.
The median absolute error uses the amount received as denominator. Sales with missing
estimates are excluded. Results describe the sales you entered and can be biased toward
items that sold quickly.

**Pricing diagnostics → Your market** tests a separate category suggestion on recent
sales within half to twice the current price in this league. Each prediction uses
only earlier sales. At least four held-out predictions must improve median absolute
percentage error by over one percentage point after the first six examples. Three
listings open at least two days at the current ask or three cuts over 10% block
increases. Unsold offers never count as completed sales. Adjustments stay within
12% and the supported asking range.
