# Profit Maker

Open **F3 → Price → Profit Maker** and press **I want to make money**.
The first scan uses your existing saved budget or **10 exalts**. Change
the number or choose **Divine**, **Exalted** or **Chaos** at any time.
You can also type `2 chaos` and press **Enter**. The next scan remembers
your spending limit. It must be greater than zero.

Leave **All categories** selected for the widest search, or choose a
category and optionally a type. For example, choose **Armour → Boots**
to search boots across matching presets. **Any type** returns to the
whole group. **Uniques** includes unique listings and upgrade recipes.
**Unique recipes** and **Exchange only** each focus on one source.
Press **I want to make money** to apply your choices. The next scan
remembers the category and type.

The limit covers **one deal**, including the purchase and the most expensive
crafting branch. A 5 ex item on a 10 ex budget leaves 5 ex for materials.
One scan compares built-in ideas, your saved presets and shortlist, recent
offers, unique recipes and currency trades. Your saved presets keep their
own stricter limits. Manual search drafts and price bands stay separate.

**Items to buy** ranks qualifying instant buyouts by estimated net profit.
The best item is selected. Each card shows the asking price and the estimated
profit after costs. Equal gains favor the lower maximum spend. Select another
card to see its steps and travel button. Selecting a card never triggers
travel. Check the original currency, stack size and gold fee before buying.

**Other deals** ranks exchange orders, imports and estimates without a
specific merchant listing separately. If no item qualifies, the scan
shows any alternatives here. Early estimates can change as offers arrive.
Partial scans only cover the sample read.

**Last scan** shows the time, league, category and spending limit used
for the displayed results. You can page through them while another scan
runs or after changing the controls. Cancelling a scan or getting a
request error with no usable deals keeps the previous results. A
completed scan replaces them even if it finds no profitable deals.

Offers expire after at most five minutes. The estimates, item details
and crafting steps stay visible. Scan again for live buying options
after expiry, after changing the budget or category, or when reopening
the app. Pricerth saves one local snapshot without seller names or
listing IDs. A different league hides it. **Settings → Data → Clear
cache** removes it. With **--no-history**, results stay in memory only.

- Gear must pass the [recommendation checks](#read-the-result). Profit
  uses the lower resale estimate after purchase and average material
  costs. A random craft can still lose money. Use **Inspect** for risk
  and step details.
- Exchange orders use completed trade history. The scan tries every
  whole lot size up to each route's supported maximum. Two sizes can
  round down to the same sale price, making the smaller order better.
  Buy and sell limits cover the entire lot.
- If the request allowance permits, the scan checks the most profitable
  affordable unique recipe against up to ten live offers per ingredient
  and finished item. A completed check with fewer than three independent
  eligible sellers rules out that recipe. A Runeforging buy also needs
  three sellers offering comparable upgrades for that specific base.
  Unverified Runeforging estimates stay out of automatic results. Saved
  scans hide older Runeforging picks without these comparisons and keep
  the other deals. For The Taming the plan includes one listing for each
  of the three rings or a warning if only index prices were available.
  At the end of a long scan, Profit Maker rechecks ingredient listings
  that are at least 30 seconds old if the request limit allows it.
  It drops unavailable offers and recalculates profit at updated prices.
  An item can still sell between the scan and your visit.

Check prices and gold costs in game. Orders may never fill, and listing
prices depend on finding a buyer. Pricerth never places orders.

## Travel to Hideout

**Open on trade** opens the official Instant Buyout page in your default
browser. The search uses the original currency and total asking price,
base, level and applicable item details. Several similar items can match.
Sign in, verify the listing and press **Travel to Hideout** on the trade
page. You complete the purchase in game.

To travel directly from Pricerth, set up the optional Chrome helper once.

1. In **Settings → Pricing & crafts**, select **Prepare Chrome helper**.
2. In Chrome, open `chrome://extensions`, enable **Developer mode**, choose
   **Load unpacked** and select the **pricerth-travel** folder shown in
   Settings. [Chrome's installation guide](https://developer.chrome.com/docs/extensions/get-started/tutorial/hello-world#load-unpacked)
   shows these controls.
3. Use that Chrome profile as your default browser. Sign in to the
   [English trade site](https://www.pathofexile.com/trade2) and log into
   the game. Select a result in Profit Maker and press **Travel to Hideout**.

The helper uses a focused search so newer, cheaper offers are less
likely to push your selection off the first page. It checks the listing
ID before travelling, even if several offers look identical.
Keep the tab active while it loads. Switching tabs, pressing a key or
clicking the page cancels the request.

Look for a **Pricerth** message in the lower left. The helper highlights
the exact listing and presses its travel button once. A travel request
can still require confirmation on the site. If the listing is missing,
try another ranked item or scan again. If there is no message, check
that Pricerth Travel is enabled in the Chrome profile that opened the link.
The helper never confirms a purchase, tries another listing or monitors
future listings.

Each request is signed locally and expires within 15 seconds or sooner
if the report expires. The helper only runs on the official PoE2 trade
search pages. It needs no cookie access. Keep the private pairing key
in the Pricerth config directory. Only the public key goes in the
extension. To refresh after an update, choose **Update helper files**,
then reload the extension in Chrome. **Turn off one-click travel**
removes the pairing key. You can also remove the extension in Chrome.

## Manual search

Choose **Manual search** for specific filters, imports, saved strategies
and detailed results. From a checked item, **Find similar flips** opens
this view with the base filled in. Leave the item field blank to use the
presets and shortlist. Choose **‹ Simple scan** to return.

To look for a possible doubling, choose **Exalted**, enter `10`, then
choose **High return** and **Scan all presets**.

| Target | Minimum net profit | Minimum return on total cost | First results |
| --- | --- | --- | --- |
| Standard | 1 of the selected currency | 25% | Largest net profit |
| High return | No fixed amount | 100% | Largest percentage gain |

For example, buying for 5 ex and spending 4 ex on materials costs 9 ex.
A lower resale estimate of 20 ex gives 11 ex net, or about 122% return.
These example prices are fictional. Both modes keep the same checks for
independent sellers, roll risk and the extra value gained by crafting.
Use **Advanced filters** to customize either target.

With runes enabled, **High return** checks **Vile Robe · fill one socket**
first among the built-in ideas. It looks for a rare robe with 20% quality,
at least 570 ES, two sockets and room for a Greater Iron Rune. It checks
whether that one rune reaches 600 ES and comparable sellers support a
margin after costs. Both prices and availability can change.

The selector sets the unit of numbers typed without a suffix and the unit
of the scan results. Changing the selector leaves the digits in place.
Include a suffix to fix an individual amount, such as a `50 ex` budget,
`20 ex` maximum buy and `2 chaos` maximum materials. Minimum net profit
and imported asking prices accept the same units. The tighter purchase
cap sets the currency of a broad live search or a price band. For a
specific base with a preparation target, a full-budget scan searches
across asking currencies and applies the converted limits locally. This
keeps a cheap chaos listing visible on a divine budget. The browser
can also show over-budget items in this case. Comparisons have no price cap.
**Inspect** also shows the original asking currency if different.

Saved presets keep the entered units. Each scan converts limits, listings
and materials with a single set of league rates. A missing required rate
stops the search and explains which currency needs refreshing. Previous
results keep the rates and currency of their scan.

## Try a physical damage upgrade

**Trarthan Cannon · 700 physical DPS** looks for a rare cannon with
zero quality, no sockets and at least 530 physical DPS before upgrades.
Open **Inspect** to check the actual projected damage, socket costs
and rune grades. The trade website normalizes physical DPS for quality,
so the number in its results can be higher than the unmodified item.
The preset requires 20% quality, two sockets and at least 700 physical
DPS on the finished item. It considers cheaper competitors down to 95%
of the projected damage when checking the possible asking-price gap.

## Check market leads

To review every market lead, open **Manual search** and choose
**Scan all presets**. Open
**Market leads** beside **Scan details**. If there are no recommended
listings or individual craft leads, market leads open first. **Listings** returns to the
individual offers. Use **Profit** for the biggest potential gain or
**ROI** for the biggest percentage gain. Prices expire with the scan.

**Currency Exchange** uses the last six completed hours of
[GGG's public exchange history](https://www.pathofexile.com/developer/docs/reference#currencyexchange).
Check every order in the game before spending. The trade website's bulk
listings are a separate market. Prices on a lead cover the **whole lot**.
For example, “Buy 6 · At most 10 ex” means pay up to 10 ex in total.

- Unchanged resales buy in exalts and sell in chaos. For the
  [Essence of the Body recipe](https://poe2db.tw/us/Reforging_Bench),
  combine three lesser essences at the Reforging Bench for each regular
  essence. The scan compares several lot sizes and keeps the largest
  estimated profit within your limits for each route.
- **3 exchange orders** starts with Greater Jeweller's Orbs. Trade those
  for Armourer's Scraps or Regal Orbs, then sell the whole lot for exalts.
  Check the middle order first. It can be much thinner than either end.
  The scan rounds the weakest middle rate down to a whole quantity before
  pricing the last order. It requires a potential doubling after a 10%
  resale discount. Allow for three separate gold fees.
- Every hour must show at least three lots' worth of trades on each side.
  The unit counts show how much changed hands across the six hours.
  The buy limit uses the highest hourly average rounded up for the lot.
  The sell target uses the lowest rounded down. The calculation uses the
  lower of the scan's exalted value of a chaos orb and the lowest hourly
  exchange rate for sales in chaos. All exchange sales get a 10% discount.
- Completed trades cannot tell you which orders will fill now. Check the
  gold fee, available quantity and price on both sides. If the history
  or either currency rate is missing, see **Scan details**. The app
  reuses complete hours in memory and requests only missing hours.

**[Runeforging](https://poe2db.tw/us/Runeforging)** checks a single
upgrade at the Verisium Anvil. [The Runeseeker in Act 4](https://www.pathofexile.com/forum/view-thread/4000864)
unlocks the anvil. Use **Check base** and **Check upgrade** to compare
the exact bases. Check rolls, sockets and the result preview before
spending. Each recipe needs one Medved's Crest of the Circle.

| Unique | Buy | First upgrade | Verisium |
| --- | --- | --- | ---: |
| [Lochtonial Caress](https://poe2db.tw/us/Lochtonial_Caress) | Tempered Mitts | Runemastered Tempered Mitts | 150 |
| [Splinterheart](https://poe2db.tw/us/Splinterheart) | Recurve Bow | Runeforged Recurve Bow | 205 |
| [Enfolding Dawn](https://poe2db.tw/us/Enfolding_Dawn) | Pilgrim Vestments | Runemastered Pilgrim Vestments | 230 |
| [Rampart Raptor](https://poe2db.tw/us/Rampart_Raptor) | Tense Crossbow | Runeforged Tense Crossbow | 285 |

Runeforging needs fresh poe.ninja prices with at least 100 base listings
and 40 upgraded listings. The scan uses the highest hourly average for
each material across the same six hours, rounding each purchase up to
whole exalts. Three recent independent sellers can raise the base price
limit to the third cheapest ask. The manual recipe estimate is a starting
point for checking the market.

**Items to buy** uses each base's actual asking price. A recommendation
needs three different sellers offering the exact upgraded base with
similar rolls, matching quality and the same number of sockets. The base
seller cannot count toward those three. The scan skips filled sockets,
unknown socket contents, missing rolls and items with unknown item level.

For Rampart Raptor, compare the weapon's **item level** with the item
levels of finished listings. The Runeforged Tense Crossbow requires
character level 38 to equip. Profit Maker uses a window of 15 item levels
either way for market comparisons only. It also checks increased physical
damage within 6 percentage points, attack speed within 3 and bolt speed
within 3. A low item level can qualify if comparable listings support it.

The resale estimate uses half the lower of the cheapest comparable ask
and the fresh poe.ninja price, rounded down to whole exalts. A cheaper
equal or stronger upgrade can reduce the estimate even outside the
comparison window. The estimate must cover at least twice the total cost.
The buy limit applies to the base, the craft limit to the materials and
the budget to their sum. Asking prices alone cannot establish that an
item will sell.

**[The Taming](https://poe2db.tw/us/The_Taming)** needs the hidden altar
in Azmerian Ranges. Find it before buying the three Berek's rings.
Open the four trade links to check each price and the competing rolls.
The total buy covers all three rings. With three recent independent
sellers for each ring, the scan uses the third cheapest ask per input
and the cheapest competing output. Otherwise it uses the uncorrupted
poe.ninja accessory index when enabled, with recent asks able to raise
the cost or lower the sale estimate. Potential gain includes a 10% cut
to the finished price. Allow separately for gold, access and time.

The same budget, maximum buy, price band and profit targets apply to
market leads. Requiring high confidence or a minimum break-even chance
excludes them. They never trigger alerts or place orders. Both the simple
scan and **Scan all presets** read this history and the recipe indexes
when you start a scan.

## Find a candidate

1. To add another search, enter a class such as **Body Armours**, a base
   such as **Assassin Garb** or a named unique. **Matches** searches the
   local catalogue. Use **Add to shortlist** to keep a search, **+ Add
   search** to add another and **Edit** to change one. Your first specific
   filter replaces the initial unrestricted search.
2. Set your budget per deal. Leave a spending limit blank for no limit.
   **Minimum net profit** and **Minimum return** both have to pass.
3. Choose **Scan all presets**. Each matching offer is evaluated under
   every applicable recipe. One listing appears once, with its best route.
   The common spending limits and stricter saved limits apply together.
   **Evaluate offers now** stops reading and evaluates the sample so far.
   During evaluation, **Cancel** keeps the last completed checkpoint.
   **Resume scan** continues while prices are fresh.
   Within each search, the app checks offers with room for profit first,
   using asking prices for comparable finishes. This only sets the order.
   Each recommendation still needs a supported craft or resale and a full
   price comparison. Purchase limits never restrict the comparison pool.
4. Choose **Inspect**. Check the original asking price, the purchase ceiling,
   each material and the independent sellers behind the estimate. **Simulate**
   and **Plan** open separate copies. The price check and recorded spending
   stay unchanged.

The budget covers the
purchase and the most expensive branch of the craft. Choose **0% quality**,
**No augments** (including confirmed empty sockets) or **No sockets** to
find unfinished items. A hybrid counts once for **Exact modifier count**.
Purchase limits never restrict independent comparisons.

**Advanced filters** let you set minimum open prefixes and suffixes, item
level, rarity, purchase and material caps, confidence and the minimum chance
of covering costs. Enter part of a modifier and a tier. A minimum of 3
accepts tiers 1, 2 and 3. **Required totals** accepts comma-separated
minimums like `Energy Shield=300, Elemental resistance=60`. It uses the
printed item. For example, an item whose energy shield could reach 300 at
20% quality still needs 300 today to pass this filter. You can also use
`Gem level=20`, `Waystone tier=15`, `Uses remaining=10`, `Quality=20`
or `Sockets=2`. For equipment, `Empty sockets=1` requires at least one
confirmed free socket. Trade filters by the total socket count and
Profit Maker checks the contents locally. Open-slot and modifier-count filters require verified
affix details.

Items without a verified craft can qualify for resale unchanged.
For these items the comparison requires the same base, unique identity
where applicable, variant, printed rolls, quality, sockets, corruption
and lot size. The three cheapest independent sellers must be within
50% of the lowest ask. Missing evidence stays visible under **Needs
evidence**.

## Test a crafting strategy

Open **Strategies** and select an idea, or use **+ Create preset**. Ideas
are searches to investigate. A suggestion needs at least two independent
starting sellers with profitable examples in this scan. Each example
needs enough close sellers before and after the craft. Selecting a
suggestion makes an editable copy. **Save as preset** also works from
an inspected offer.

For **High ES body armour**, start with zero quality, no installed
augments and at least 400 printed Energy Shield. Adjust those thresholds
for your league. Set **Finished totals** to `Energy Shield=500, Quality=20`
for example. Leave **Exact steps** blank to optimize or enter a sequence
such as `Quality, Socket, Greater Iron Rune`. The app checks each step in
order. An already socketed item may need only quality and the rune. An
unavailable step or missing price is reported. The app never applies
crafting currency to a real item.

The **Vile Robe · 400 to 600 ES** idea starts with at least 400 ES,
zero quality and no sockets. It tests a finish with at least 600 ES,
20% quality and two sockets. Only a fresh comparison can say whether
that craft is worth doing. You can adjust the goals or specify your
own rune grades.

**Vile Robe · ES and chaos resistance** checks a more selective market.
It starts at 590 ES, 15% chaos resistance and 30% total elemental
resistance. The finishing search keeps both resistance requirements
and looks for 850 ES, 20% quality and two sockets. Exact projections
account for existing local modifiers. Some starts will miss the goal.
The price comparison still needs independent sellers on both sides.

**Test against market** uses this strategy alone. **Save preset** keeps
the definition locally. **My presets** allows editing, duplication and
deletion. Its last test is historical. Check again before buying.

## Where the offers come from

Both scan modes check current trade listings in a single foreground
scan. Identical searches share requests. It samples each starting market,
pairs explicit finish targets early and spends remaining requests on
comparisons and additional groups of ten. Comparison prices have no
purchase cap. **Scan selected search only** checks one search in depth,
with a focused comparison when available.

**Scan details** shows the offers read live for each preset and how many
matching starts were checked across the shared pool, including imports.
A listing can contribute to multiple presets. The summary distinguishes
weak starting prices, missing finish evidence and offers below the targets.
**Partial** appears if the app could only read a sample. A large market
can contain thousands of listings while the service returns only a
hundred identifiers per query.

The shared trade limiter can stop a scan early. Each all-preset scan
allows up to 26 searches, 38 fetch batches and 165 seconds of live
requests. An isolated gateway error can retry once after eight seconds
within those limits, up to twice per scan. Explicit maintenance and rate
limits stop live requests. The service can impose lower limits. If it asks the client to
wait, the scan keeps completed reads and shows the cooldown. The next
scan prioritizes presets that missed live data. The app does
not retry in the background. A failed request cannot create a suggested
strategy or a new alert.

Set a budget or buy limit and choose **Advanced filters → Low**, **Mid**
or **High** to try a different third of the price range. Each band uses
the smaller limit.

An exact stackable currency with a known exchange identifier uses the
bulk exchange. It checks the direction of the trade, enough seller
stock to fill one whole lot and the conversion to divine orbs. The
budget and profit apply to that lot. **Trade site** on a result opens the
exchange search when available. Broad category searches use regular
listings. There is no assumed buyer or completed sale.

**Check starting prices** and **Check finished prices** request independent
comparisons for the selected item without a purchase cap. The app keeps
this evidence in memory for up to five minutes. These requests only run
when you click. A failed request never counts as proof of a quiet market.

The scan also uses your current check, complete local queries from the same
league saved within five minutes and your imports. It skips offers last
indexed more than a day ago. Reopening cached results keeps their original
age. A new search can use the enabled price feeds for conversion rates and
materials. Missing material prices stay unknown.

**Find candidates on trade site**, **Starting offers** and **Finished offers**
open a prefilled search in your browser. A finished search uses the projected
item, or an example roll for a random craft. The query includes supported
open-slot and affix counts. The app verifies the returned items against
the full filters, including modifier tiers and material budgets.
These links use the game's trade site. The
[developer documentation](https://www.pathofexile.com/developer/docs) and
[API reference](https://www.pathofexile.com/developer/docs/reference)
describe the available integrations. Opening the site does not import the
results. Check an item with your usual
shortcut or use **Import offers** to add it. There is no background polling
of equipment listings, seller contact or automatic purchase.

To import an item, paste its advanced item text or a local file path and
enter the price of the complete item or stack. **Add candidate** makes the item
eligible for inspection. **Add comparable** supplies evidence only. Use
the same seller name for that seller's offers. A seller is required for a
comparable. Imports stay in memory and changing league clears them.

## Read the result

- **Recommended** (**Top picks** in a narrow window) requires at least three close independent sellers and
  medium or high confidence for the starting item. Priced outcomes must
  meet the same standard. They must cover at least 90% of the probability.
  At most half the outcomes can lose money at estimated asks. Your stricter
  settings also apply.
- **Leads** shows a deterministic preparation whose lowest competing
  ask covers both profit targets, with at least three independent finished
  sellers. Ordinarily all three must closely match the modifiers. For
  physical DPS targets, two full matches may be accompanied by a third
  seller asking no more than either. All three must then match attack
  speed and critical chance, with physical and total DPS within 3%.
  The card flags this difference. The unchanged value or the finished
  range still lacks support. The displayed gap assumes a buyer at that price.
  Leads cannot generate alerts or strategy suggestions.
- **High upside** (**Riskier**) shows a possible gain with a weaker downside or too many
  losing outcomes. These routes can lose money even when the average is
  positive.
- **Needs evidence** (**Unproven**) explains missing prices, doubtful offers, incomplete
  item details or too few independent sellers. Fully priced offers below
  the targets are counted separately.

The comparison removes the candidate, its known seller, recognized own
listings, duplicates and suspicious prices. It groups by base, rarity,
actual quality, sockets, rune effects and known open slots on each side.
A higher printed defence after adding quality is not evidence that buyers
will pay more. To recommend crafting, the lower estimate after the craft
must beat the upper unchanged estimate plus materials. Average profit
must also improve over reselling unchanged.

Results start with the largest conservative net profit in divine orbs,
then smaller potential losses and higher returns. **Sort** can also prioritize return, lowest investment,
expected profit, chance of hitting both targets or smallest modeled loss.

## What the numbers mean

- **Maximum investment** is the purchase price plus the largest possible
  material bill along the selected route. This is what must fit the budget.
  **Average materials** weights each bill by its chance of being needed.
- **Chance of both targets** adds the probabilities of outcomes whose
  estimated asks clear your profit and ROI targets after their actual costs.
  A buyer still needs to accept the price.
- **Expected resale** is the sum of each outcome's estimated resale times
  its probability. Expected profit subtracts the purchase and average materials.
- **Conservative profit** uses the lower end of each supported asking range.
  Return divides this gain by the purchase plus average materials.
- **Buy at most** takes the smaller of lower resale minus your minimum
  profit and lower resale divided by one plus your minimum return. It then
  subtracts average materials, limits the price to keep enough rolls above
  break-even, and caps spending using the most expensive branch.
- **Rolls covering costs** counts the probability of outcomes whose central
  estimate covers investment. **Worst modeled loss** uses the lowest
  modeled recovery. An unpriced outcome keeps its probability and assumes
  zero recovery. These calculations cannot tell whether the item will sell.

**Inspect** shows what happens to profit if buyers pay 25% less than
the estimated resale value. That scenario keeps the purchase and all
material costs fixed. It is a stress test. It does not change the ranking.

For example, suppose an item costs 4 divine, preparation costs up to 0.2
and comparable finished offers start at 10. Conservative profit is
`10 − 4 − 0.2 = 5.8` divine and return is about 138%. With the default
targets the purchase ceiling is `min(10 − 1, 10 / 1.25) − 0.2 = 7.8`
divine. This example uses fictional prices.

## Verify the craft and the price

The game can combine several defensive rolls into one printed line.
With verified slot counts, the app can project quality, new sockets and
Iron Runes from those totals. Merged rolls cannot be split reliably for
random crafts. The app hides the simulator and planner for such copies.

**Simulate** selects the first supported step on a recommended copy.
Apply each step yourself. The simulator checks the actual roll against
the original prices, subtracts what you spent from the remaining budget,
and suggests the next step or **Sell now**. If the roll lacks enough
price evidence it asks you to recheck.
The copy starts with your material limit or the amount left after the
purchase, whichever is smaller. A different craft, price change or manual edit
stops the suggestion. Undo returns to the preceding branch. Quality uses
an upper bound of one material per point to reach 20%. [Artificer’s Orb](https://poe2db.tw/us/Artificers_Orb) additions
stop at the ordinary class limit. Only confirmed empty sockets are used.
Rune projections cover Lesser, ordinary, [Greater](https://www.poe2wiki.net/wiki/Greater_Iron_Rune) and
[Perfect Iron Runes](https://poe2db.tw/us/Energy_Shield) on compatible
equipment with enough information to recalculate local properties.

**Inspect → Research finishes** lists possible preparations from lowest
material cost up. The minimum resale is the price needed to cover the
purchase, materials and both profit targets. It also accounts for the
upper unchanged asking price when supported. This threshold can be useful
even when the current sample has no finished comparables. **Compare this
finish** searches for actual asking prices. **Compare finishes** lists
supported alternatives including selling unchanged. The step costs are
charged only for sockets still needed. Unknown socket contents cannot
qualify for a search that requires empty sockets.

The search can upgrade a magic item using a supported Regal Orb or essence,
followed by eligible Exalted Orbs and directional omens. The engine
rechecks the remaining slots, modifier groups, tiers and prices at each
step. After a roll it compares selling immediately with paying for more
crafting. Quality, sockets and compatible runes can wait until a good roll.
A stronger result can make another roll unnecessary.

The search tests a bounded set of continuations, including later slots.
**Best found** means other continuations remain unexplored. The estimate
includes every outcome of the chosen actions, including misses. Tier
values use midpoint rolls. Irreversible finishes and estimated replacement
weights stay in the [craft workspace](crafting.md#practice-on-a-copy).

**Refresh asks** repeats the compatible price check and bypasses the old
result cache for that item. Other searches still use local offers.
**Inspect** shows when and where the starting offer was observed. **Recheck cache** reads recent local offers when that live
check is unavailable. Reimport manual comparisons if prices have changed.
Confirm the seller's current price, item level, exact modifiers and socket
contents on the trade site before spending.

## Get shortlist alerts

Choose **Advanced filters → Watch shortlist** for the selected league.
Saving a shortlist search updates its material limits and craft choices.
Scanning all presets leaves the shortlist watch unchanged. A relevant
price check or import checks a batch against
fresh local offers and cached material prices. You can also scan manually.
The applet never polls for equipment listings.

A batch produces one alert for the highest ranked new match or a margin
improvement above 5%. Alerts expire with the prices. Use **Saved → Watch**
to pause, snooze or remove the watch. Gear notification settings and quiet
hours apply. The watch retains up to 128 recent offer fingerprints and
margins. Listing IDs, seller names and pasted item text stay out of alerts.
