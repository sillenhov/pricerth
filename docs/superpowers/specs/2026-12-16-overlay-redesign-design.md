# Price overlay design

Revised 2026-12-16. The [overlay guide](../../overlay.md) gives examples for players.
The estimator supplies the price, bounds and comparisons. The overlay groups the asking
prices and formats the result. The craft advisor supplies the steps, costs and outcomes.

## 1. Why

The user's words: "It is feeling cluttered and not well structured … all aspects."

What is wrong today (review of eleven rendered states, `scratchpad/ux/cur_*.png`):

| # | Problem | Example |
|---|---|---|
| 1 | No hierarchy under the price: five kinds of small text follow at equal weight. | conversions, range, source rows, notes, warnings, legend |
| 2 | The same number is shown up to three times, and three listing counts disagree. | headline 1.50 divine, source row 1.50 divine, "14 listings", "14/63 listings", "Listings (16)" |
| 3 | Diagnostics sit in the main view. | `poe2scout — 503 Service Unavailable`, "timed out" |
| 4 | Notes are run-on fragments joined by semicolons. | "closest listings lack …; exact match: 1 at ~2.40 divine; 3 bait listings ignored" |
| 5 | The verdict can contradict the headline. | 3.00 divine above "most listings beat yours — likely under 1.00 divine" |
| 6 | Alarm colour is used for routine information. | amber "⚠ corrupted: compared with corrupted listings only" |
| 7 | The key list is a dense legend; the only button is the least-used action. | `e/c/d units · L listings · O trade site · Esc / right-click to close` |
| 8 | The listing table encodes state three ways at once. | strike-through + colour + brightness |
| 9 | The comparison tooltip takes two lines per mod with boxed tags. | |
| 10 | Text is 11–12 px grey; tiny conversions show noise digits. | "0.0000643 divine" |

## 2. What the overlay is for

A player hovers an item, presses the hotkey and looks at the overlay for one to three seconds, in the middle
of a session. Four jobs, in this order:

1. **Glance.** One price, and how far to trust it.
2. **Why.** What the price is based on, in one sentence, and the one thing that could make it wrong.
3. **Inspect.** The listings behind it, each compared with the player's item.
4. **Act.** Open the trade site, switch unit, ask for craft advice.

Job 1 must work without reading a sentence. Jobs 3 and 4 are one key away and never in the way of job 1.

## 3. Reading order

Identify the item, read the price with its qualifier, then check the asking prices and
confidence. Keep the comparison legible without knowing a scale or a legend. The action
row opens the individual listings, craft advice and calculation details.

## 4. Tokens

### 4.1 Colour

| Name | Hex | Use |
|---|---|---|
| Soot | `#15181C` | panel background |
| Slate | `#1E2329` | raised surfaces: header band base, hovered row, key-caps, tooltip |
| Seam | `#2E353D` | the two hairlines (under the header band, above the action row), key-cap outline |
| Bone | `#E6DFD0` | primary text, the price numeral |
| Ash | `#C5BEAF` | secondary text |
| Brass | `#DFB969` | the unit word, key-cap letters, the open panel's underline, focus ring |
| Verdigris | `#83CEAB` | "better" (a value higher than yours) |
| Rust | `#F08C78` | "worse" (a value lower than yours), cautions' marker |

The header band mixes 10% of the rarity colour into Slate. Name colours are normal
`#D4D4D4`, magic `#AEAFFF`, rare `#FFFF77`, unique `#F39956`, currency `#D2C29C`
and gem `#52CEC7`. Check name contrast on the tinted band and small text on both dark
surfaces. Keep at least 4.5 to 1 contrast. Write out the meaning of coloured cues.

### 4.2 Type

Two families, bundled with the program (OFL): **Vollkorn** (with its small-caps cut, Vollkorn SC) and
**Barlow Semi Condensed**.

| Role | Face | Size (px) | Colour |
|---|---|---|---|
| Item name | Vollkorn SC SemiBold | 18 | rarity |
| Price numeral | Vollkorn Bold, features `lnum`, `pnum` | 46 | Bone |
| Small headline (no price, error) | Vollkorn Bold | 24 | Bone |
| Qualifier and unit | Barlow Semi Condensed SemiBold | 18 | Bone, Brass |
| Other units and explanation | Barlow Semi Condensed Medium | 16 | Ash, Bone |
| Asking prices | Barlow Semi Condensed SemiBold, tabular | 17 | Bone |
| Comparison groups and counts | Barlow Semi Condensed Regular, tabular | 16 | Bone |
| Confidence | Barlow Semi Condensed SemiBold and Regular | 16 | Brass, Ash |
| Rows, cautions and panel text | Barlow Semi Condensed, tabular numbers | 15 | Ash or Bone |
| Group headings | Barlow Semi Condensed SemiBold | 15 | Brass |
| Key letters, units in listing rows and annotations | Barlow Semi Condensed | 14 | Brass, Ash |

Use small caps for item names. Enable lining figures for the price numeral and
tabular figures for aligned columns.

Fallbacks: `"Vollkorn SC", "Vollkorn", serif` and `"Barlow Semi Condensed", "Noto Sans", sans-serif`.
No monospace anywhere. No all-caps text. Line height 1.25 for sentences, 1.0 for the numeral.

### 4.3 Space and shape

- Window width 440 px; 540 px while a panel is open. Padding 18 px left and right, 14 px top and bottom of each block.
- Corner radius 6 px on the window, 3 px on key-caps, 0 elsewhere. One 1 px Seam outline around the window.
- Row height 26 px. Vertical rhythm in steps of 4 px.

### 4.4 Motion

- The price fades in once (150 ms) when the first estimate arrives. Later changes to the number do not animate.
- Opening or closing a panel changes the window at once. (A slide resizes the window on every frame, and
  Hyprland re-centres a floating window on each resize: the overlay would drift and snap back.)
- Nothing else moves. When GTK's `gtk-enable-animations` is off, there is no motion at all.

## 5. Words

- **Vocabulary.** "listing" (an offer on the trade site), "yours" (the player's item), "similar",
  "stronger", "weaker", "match" (the percentage). An action keeps one name everywhere: Listings, Crafts,
  Trade site, Details.
- **Sentences.** Sentence case. Full sentences end with a full stop; labels and row cells do not. No
  semicolon chains: one fact per line, at most two lines of evidence and two cautions.
- **Units.** Spelled out next to the numeral ("divine", "exalted", "chaos"); short in rows and sentences
  ("div", "ex", "chaos").
- **Numbers.** Thousands separator; never scientific notation; trailing zeros dropped ("7", "7.4", "0.65").
  - An **estimate** — a price worked out from listings: the headline for the bases `similar`, `below`,
    `above` and `asks`, its low and high, and the same value in the other units — has **two** significant
    digits, so it does not claim a precision it does not have: "about 7 divine", "1,400 ex", "220 chaos",
    "0.051 ex".
  - A **quoted price** — a listing's ask, a market price (poe.ninja, poe2scout, bulk exchange), a rate, a
    cost — has up to **three**: "5.5 div", "42 exalted", "196 exalted".
  - A value under 0.01 of its unit is never printed in that unit, anywhere (headline, other units, rows,
    sentences, asking prices, tooltip, Details): it is given in the next smaller unit that reaches 0.01
    (divine, then chaos, then exalted), with that unit written; when even exalted is under 0.01 it is
    shown the other way round ("228 per exalted"). In the two "other units" lines such a value is left out.
  - Counts have a thousands separator ("1,379 listings").
- **Qualifiers.** Words, not symbols: "about", "under", "over". None for a market price.
- **Ages.** "12 min", "14 h", "3 d".
- **Errors** say what happened and what to do; they do not apologise.
- Not used: "≈" in front of every number, "·" chains, "→", "⚠", exclamation marks.

- **Whole quoted prices** (2026-12-16, after the re-review): a quoted price that is a whole number below
  100,000 is printed in full (`1,375 ex`, never `1,380 ex`): a listing's ask must read as it does on the
  trade site. The three-significant-digit rule applies to a quoted price's fraction (`5.5`, `4.24`,
  `30.8`) and to numbers from 100,000 up.
- **Converted prices are estimates** (2026-12-16, round 3): the whole-price rule applies only to a price
  shown in the currency it was quoted in; converted to another (the unit keys, the other units, the 0.01
  rule, a "per" price), it always has three significant digits (10 div shown in exalted at 195.8 →
  `1,960 ex`, not `1,958 ex`).

## 6. Structure

The band identifies the item. The answer gives the price and the evidence.
The action row stays visible above any open panel.

```text
Planar Challenge
Delirium Precursor Tablet, level 84, 10 uses

about 1.5 divine                             290 ex  E
                                           46 chaos  C

Other tablets                   Listings  Asking prices
10 uses (same as yours)                2    1.5–1.7 div
7 uses                                 2    0.8–0.9 div
3 uses                                 1        0.4 div

Medium confidence                       2 close matches

L Listings 5           O Trade site           I Details
```

### 6.1 Band

Use the item's in-game name and rarity colour. Show the base, level, quality, stack,
corruption, sockets or remaining uses when applicable. Measure both the name and the
facts. When the two labels do not fit, put the facts on a second line. Allow both
labels to wrap. Keep item state visible even at the compact width.

### 6.2 Headline

`[qualifier] NUMBER unit`, on one baseline: qualifier in Bone 18, numeral in Bone 46, unit in Brass 18.

- The unit is the one the pricing chose; **E**, **C** and **D** (or a click on a unit at the right)
  switch it to exalted, chaos or divine. The player's choice holds for the life of the overlay.
- Right-aligned, on two lines in Ash 16: the same price in the two other units ("1,371 ex", "216 chaos").
  A line is left out when its value would be under 0.01.
- Stacks: the headline is the price of one; the meaning line starts with the stack ("Stack of 8: 0.035 ex.").
- Cheap stackables: "228 per exalted" (numeral "228", unit "per exalted").
- Under one exalted (round 4, after the live pass: nothing is listed below 1 exalted in practice, so
  "0.63 exalted" is not a price anyone can use): when the headline comes from the trade source, the item
  is not currency, rates are known, the basis is not `above` and the headline, printed in exalted as the
  headline would print it, reads below 1 (`0.99`, or `per exalted`; round 5: decided by the printed
  value, so 0.995 exalted, which prints `0.99`, is under and 0.9951 is not), the headline reads
  `under 1 exalted` (qualifier `under`, numeral `1`, unit `exalted`)
  whatever unit is selected, without the amounts in the other units at the right. E, C and D still
  switch the prices in the rows. The first explanation reads `Not worth listing.`
  Keep important cautions even in this state.

### 6.3 Asking prices

For a priced item with usable comparisons, show a compact table. Its three columns
give the group, the listing count and the range of actual asking prices. Align the last
two columns to the right. Allow the first to wrap. Never require players to interpret
marks on an axis. Use the same currency rules as the individual listing rows.
If both endpoints display identically, print one price. Keep the unit on both when they
differ. Never include a listing marked **Left out**.

- When an ordinary stat estimate shares at least two armour ratings with its
  reference listing, show those ratings in a separate grid above the groups.
  Label the numeric columns **Yours** and the actual listing ask in the chosen
  currency. Use **At 20% quality** when the comparison carries the quality note.
- For tablets with known and differing use counts, put the group with the same count
  as the player's first, if present. Sort the rest by descending uses. With more than
  three distinct counts, group higher and lower counts separately and show the actual
  span of each group. Show sellers' whole-tablet asking prices. Only the estimator
  adjusts for remaining uses.
- Otherwise use **Similar strength**, **Stronger**, **Slightly weaker** and
  **Weaker**, in that order. Omit empty groups. Asking prices can overlap.
  An item of similar overall strength can have a different mix of stats.
  Use **No close stat matches** when a strength table backs an ordinary
  estimate and there are no close comparisons or more specific concerns.
- For a market quote, keep the source and any relevant second quote or bulk comparison.
  Omit the table if there are no usable comparisons.

### 6.4 Meaning, confidence and cautions

Use **about** for estimates, **under** for an upper bound and **over** for a lower
bound. A market quote needs no qualifier. Explain a bound with its typed reason.
Keep the stack total where applicable. When the copied item was identified, give
its original asking price and age if known. State that it was excluded.

Show confidence in words, followed by one reason. On a normal comparison use the
estimator's count of close matches, which considers differences in both directions.
A stronger item in the table need not be a close match. Use a specific concern such
as an unsold item when one applies. Allow the explanation to wrap. Avoid repeating
the count in the price explanation.

Show up to two cautions. When there are more, tell the player how many remain and
put them at the start of Details. Keep the main price explanation separate from
the caution count.

### 6.5 Actions

One row under a Seam line, height 40 px. Each action is a key-cap and a word; the whole thing is one
button (hover: text turns Bone). The buttons do not take keyboard focus, so Space or Enter can never press
one (Enter is the game's chat key); the keys act on the window.

| Key | Label | Shown when | Does |
|---|---|---|---|
| L | `Listings {n}` (`Offers {n}` for a bulk exchange) | there are listings | opens or closes the Listings panel |
| S | `Crafts` | the check is done and the item can have craft advice (craft spec §10) | opens or closes the Crafts panel |
| O | `Trade site` | there is a URL | opens the search in the browser and closes the overlay |
| I | `Details` | always, right-aligned | opens or closes the Details panel |

- A key-cap is an 18 × 18 px Slate square with a 1 px Seam outline and the letter in Brass 14.
- The open panel's action has Bone text and a 2 px Brass underline. Only one panel is open at a time.
- **Esc**, **Q** and a right click close the overlay. These, and E/C/D, are listed in Details and in the
  README, not in the main view.

## 7. Panels

A panel opens below the actions. Measure the main view and reserve the screen margins and
panel padding before assigning scrollable space. Use up to 520 px for the panel content. The window keeps its top-left corner where it is and widens to 540 px.

- This holds from the first time a panel is opened, in every state (waiting, partial, final): from then on
  the window is never placed by the pointer again, it only shifts as far as the screen edge needs.
- Closing a panel, or switching to a shorter one, shrinks the window under the pointer. The area the window
  covered before it shrank counts as the overlay until the pointer is inside the window again, so the
  overlay never closes because it resized itself. "Inside" means inside the window once it has kept its
  rectangle for 300 ms (Hyprland first re-centres a resized window). A window that grows again keeps the
  area the same way: only the pointer inside the grown window forgets it (round 4).
- A panel whose action disappears (the final result has no listings) closes.
- A panel keeps its scroll position when the content is redrawn (a unit switch, an update).

### 7.1 Listings (L)

Display column headings for the ask, difference, match and age. Bulk offers show
the price and stock. Keep amounts aligned, with a short unit beside each. Give the
difference the remaining width. Use the comparison tooltip for the full text.

Use the summary's groups and order for both tablets and equipment. Sort by price
within each group. Omit empty groups. Plain offers without comparisons need no
strength headings. In either mode, put excluded rows last under **Left out**.
The copied item's row reads **this item**.

- **Gap** is the listing's largest difference from the player's item in a few words, from
  `Listing.Gap` (§9). It is the only description on the row.
- The listing that sets the price to beat (`Listing.Sets`) has a 3 px Brass bar at its left edge.
- A listing flagged `Stuck` shows its age in Bone and the word `unsold` after it.
- `Left out` rows are Ash throughout and show their reason in the gap column: `same seller`,
  `unknown currency`, `no key mod`, `too cheap`, `not compared`. This holds for bulk offers too, and for a
  listing in a grouped result that turns out not to be comparable.
- No strike-through anywhere. No per-row colours except the age rule above.
- Show at most 12 lines, including group headings. Reduce that limit on shorter
  screens. Reserve a separate footer for the number of hidden lines. Recalculate
  the count on scroll and leave the last row fully readable.

- Bulk exchange offers: price per unit, `stock {n}` in the gap column, no match, no age.
- Hovering a row that has item details opens the comparison tooltip (§7.2).

### 7.2 Comparison tooltip

Opens beside the overlay window, never over the list (round 3, after the live test: GTK's own tooltip
opened under the pointer and covered the rows below): to the right of the window when it fits on the
monitor, else to the left (when neither side has room, the side with more, kept on the monitor); its top
level with the hovered row's top, moved only to stay on the monitor; 8 px from the window.

It opens after the pointer rests on the row for 0.5 s, at once when moving on from another row's
tooltip, and closes when the pointer leaves the row. Closing the overlay cancels a tooltip still waiting
to open.

A redraw (a unit switch, an update, the Crafts advice's progress) that leaves the hovered listing or step
under the pointer keeps its tooltip: reopened at once, after the redraw's layout; a tooltip still waiting
for its 0.5 s keeps what was left of it. A redraw that removes the row or moves it from under the pointer
closes it. What a redraw keeps is used at most once, and forgotten when the pointer starts on another
row, leaves a row or the window, and 1 s after the redraw at the latest (round 5); coming back to the row
later waits the full 0.5 s.

Exactly 440 px wide (labels are ellipsized, never the cause of a wider tooltip), Slate background, 1 px
Seam outline. The tooltip of a row is built once and reused while the content is the same. A Crafts
step's details open the same way (§7.3).

```
 BRAMBLE QUILL                                  19.3 ex
 Topaz Ring, level 82, listed 14 h ago
 61% match

                                     yours     theirs
 Total elemental resistance           83%        72%
 Maximum mana                         158        177
 Rarity of items found                27%        28%
 Lightning damage to attacks        3–66       3–66
 Cast speed                             –        16%
 Light radius (ignored)               15%          –
```

- Line 1: the listing's name in its rarity colour (Vollkorn SC 16); right, its price in the overlay's unit.
- Line 2, Ash 15: base type, level, quality when above 0, age. Line 3, Ash 15: `{n}% match`.
  A match below 100 % never reads `100%` and one above 0 never `0%`: they read `99%` and `1%` (round
  4), here and in the Listings rows' match column (plain numbers: the column is 44 px).
- Then one line per stat: label (Bone 15, wraps), `yours` (Ash, `tnum`, right-aligned),
  `theirs` (right-aligned; **Verdigris** when higher than yours, **Rust** when lower, Ash when equal).
  A side that lacks the stat shows `–`: in Rust when the listing lacks a stat of yours, Ash otherwise.
  A stat whose line has no number ("Immune to Curses") shows `yes` on a side that has the line and `–` on
  one that does not, coloured as a numbered row (round 6): only theirs `–` / `yes` (Verdigris), only
  yours `yes` / `–` (Rust), both `yes` / `yes` (Ash). A line in the trade site's wording whose number
  is a `#` ("Grants # additional Skill Slot") has no value either and reads `yes` the same way (round 8).
  A listing shown without a comparison prints such a line with an empty value, as before.
- Order (round 5): first the property rows (Armour, Energy Shield, Total DPS, …), in the summary's order,
  as one block, each coloured by its comparison; then the modifier rows: stats where theirs is lower, then
  where theirs is higher, then only theirs, then equal ones, then ignored (trash) ones. Within a group,
  the item's own order.
- A modifier row whose lines are already in a compared property (`ItemMod.InProps`: an armour's local
  defence line, a DPS-priced weapon's local damage or attack-speed line) is left out, by the backend's
  one definition `ModDiff.InProps()`: the user's line's flag, or for a row only the listing has, the
  listed line's (both items are of one class, so the two sides agree but for a merged line). So a body armour shows
  one `Armour` row, the property's, not also "+31 to Armour". The header counts are the backend's
  (they skip those lines), and the Listings row's difference (`Listing.Gap`, the backend's) never names
  such a line: the overlay shows it as given and does not work one out of the comparison.
- Labels and values are derived from the mod's text (`ItemMod.Text`), by the first rule that matches;
  `N` is a number with its sign and `%`:

  | Text | Label | Value |
  |---|---|---|
  | `N to X` | `X`, first letter capitalised | `N` without a leading `+` |
  | `N total X` | `Total X` | `N` without a leading `+` |
  | `N increased X` | `X`, first letter capitalised | `N` |
  | `N reduced X` | `X`, first letter capitalised | `−N` |
  | `Adds A to B X` | `X`, first letter capitalised | `A–B` |
  | anything else | the template, see below | preserve signs and units, separate independent values with ` / `, join a true range with `–` |

  Examples: "+158 to maximum Mana" → "Maximum Mana", "158"; "14% increased Rarity of Items found" →
  "Rarity of Items found", "14%"; "+83% total Elemental Resistance" → "Total Elemental Resistance", "83%";
  "Adds 3 to 66 Lightning damage to Attacks" → "Lightning damage to Attacks", "3–66".
  A named rule needs a number for `N` (a "#" for `N` has no value) and an `X` that does not start with a
  number or "#" ("# to # Physical Thorns damage" is not `N to X`).

  **The template** (round 5, replacing the round-4 rule that dropped every "#"): every number, with a
  "+" or "−" directly before it, becomes `#` (a "%" after it stays); a "#" already in the text (the trade
  site's wording) counts the same. Then:
  - with **exactly one** `#` that can go without leaving a gap, the `#` and its "%" are dropped and
    spaces collapsed. It can go when it is not the last word; the text after it (and its "%") is a space
    and a letter; the word before it (if any) is none of `by, to, of, at, for, per, than, every, with, a,
    an, is, are, equal`; and the word after it is none of them either (so "#% of Damage taken Recouped as
    Life" and "Gain #% of Damage as Extra Fire Damage" keep it). A label that started with the `#`
    starts with a capital;
  - otherwise the label is the template as it is, `#` included.

  | Text | Label | Value |
  |---|---|---|
  | `Grants 1 additional Skill Slot` | `Grants additional Skill Slot` | `1` |
  | `Has 3 Charm Slots` | `Has Charm Slots` | `3` |
  | `Flasks gain 0.25 charges per Second` | `Flasks gain charges per Second` | `0.25` |
  | `12% chance to revive one of your Persistent Minions` | `Chance to revive one of your Persistent Minions` | `12%` |
  | `Increases Movement Speed by 10%, plus 1% per 100 Evasion Rating, up to a maximum of 30%` | `Increases Movement Speed by #%, plus #% per # Evasion Rating, up to a maximum of #%` | `10% / 1% / 100 / 30%` |
  | `Immobilise enemies at 12% buildup instead of 100%` | `Immobilise enemies at #% buildup instead of #%` | `12% / 100%` |
  | `Enemies in your Presence are Slowed by 20%` | `Enemies in your Presence are Slowed by #%` | `20%` |
  | `+2 to 4 Physical Thorns damage` | `# to # Physical Thorns damage` | `+2–4` |
  Whether theirs is higher or lower comes from the comparison (`ModDiff.Kind`), never from the text.
- Put `key` or `ignored` next to the relevant label, before the value columns.
  Retain the same alignment for both numbers in ignored rows. Use 14 px for annotations.
- Show open prefixes and open suffixes on separate lines when known on both sides.
- Put any comparison note at the end in Ash 14.

- A listing that cannot be compared shows the reason in place of the table.


**Open slots in the tooltip** (2026-12-16, after the re-review): two rows, `Open prefixes` and `Open
suffixes`, each with the plain numbers under yours and theirs. No value may push the label column under
60 % of the tooltip's width; a long label wraps to a second line instead of being cut.

### 7.3 Crafts (S)

Follow the verdict and any restrictions with the estimated net profit and the
two probabilities. Keep costs and before-and-after values together. The display
order is independent of the command-line order.

```
 Best next step: Exalted Orb with Omen of Dextral Exaltation.
   Estimated profit                                                   +0.42 div
   Chance of a profit                                                       34%
   Chance it ends worth less                                                41%
   Cost                                                                0.07 div
   Worth now                                                           0.35 div
   Worth after, on average                                             0.84 div
   Most likely gain: +(16–30)% to Fire Resistance, 5%, then worth about 0.9 div.
   66 outcomes from 16 modifiers.
   About 17% of these odds rest on estimated weights.
 Also profitable on average
   Chaos Orb with Omen of Whittling                             +0.3 div, rough
 Could not be valued
   Perfect Essence of the Mind with Omen of Sinistral Crystallisation  34% not valued
   Greater Exalted Orb                                            price unknown
   Preserved Collarbone                                              rough odds
 Loses on average
   Swift Alloy                                                        −0.05 div
   Orb of Annulment                                                   −0.08 div
 Cannot be used on this item
   Perfect Exalted Orb                                       item level too low
   Reforge                                                      nothing to mark
 Profit is the average worth after a step, minus the worth now and the step's cost. Values are this
 item's price, scaled by what its modifiers are worth after the craft.
 Odds from POE2 How To Craft, patch 1.0.0.
```

(Round 5, the craft spec's Revisions 5 and 6; round 7, the user's word "profit".) The first group is
`Profitable on average` when there is no verdict step. A profit the guarded net does not confirm reads
`{+net}, rough`; steps without a usable net read `price unknown`, `rough odds`, `{U} not valued`, a short
reason, `too close to call` or `not confirmed here`. The right column takes its natural width and is
never ellipsized; the title gives way. At the panels' 540 px the longest title above fits beside the
longest right text (`not confirmed here`) with about 30 px to spare. On an item priced at low confidence
a first note, `This item's price is a low-confidence estimate; profits and losses scale with it.`, comes
before the two others. The first of those is two sentences and wraps inside the panel.

Line kinds (`ui.CraftLine.Kind`):

| Kind | Looks | Fields |
|---|---|---|
| verdict | Bone 15 Medium, wraps | `Text` |
| fact | label Ash 15 left, value Bone 15 `tnum` right-aligned (Verdigris or Rust when `Gain` is +1 or −1); indented 14 px | `Text` (label), `Cost` (value), `Gain` |
| detail | Ash 15, indented 14 px, wraps | `Text` |
| heading | Brass 15 SemiBold, sentence case | `Text` |
| step | title Bone 15 (ellipsized), right column Ash 15 `tnum` (Verdigris or Rust by `Gain`); indented 14 px; 26 px row | `Text`, `Cost`, `Gain`, `Details` |
| note | Ash 14, wraps, last | `Text` |
| progress | Ash 15, where the verdict will be | made by the overlay from the advisor's status text |

- A **step row with `Details`** shows them on hover in the §7.2 tooltip frame (440 px): each detail is one
  line, Ash 15; a detail of the form `label<TAB>value` is laid out as a fact (label left, value right).
  Rows without `Details` have no tooltip. (Round 6, after the live test: with the pointer between two
  rows one could not tell which step the numbers belong to.) The tooltip starts with a title line: the
  row's text as the row prints it, in the listing tooltip's title style (Vollkorn SC 16, Bone; a long one
  wraps rather than being cut), and at the right of the same line the row's right-hand text in the row's
  tone (Ash, Verdigris or Rust). A step row has the listing row's hover mark (the Slate band of `.lrow`,
  across the panel's width), set and cleared by the pointer as a listing row's; a redraw or closing the
  panel replaces the row. The verdict and the verdict step's lines have no tooltip and no hover mark.
- Right-column figures line up on their right edge across all rows of the panel.
- Nothing else is coloured. No boxes, no icons, no "·" chains.
- **Results so far.** The advisor may hand over advice before it is finished. The panel shows the latest
  advice with the status line as its last line, in Ash, until the advisor returns. (Round 5: the advisor
  sends no trade search any more, so its status lines are `Working out the crafts…` and `Valuing
  outcomes ({i} of {n})…`; the mechanism stays.)
  The panel keeps its scroll position across these updates.
- The contract: `type CraftsFunc func(ctx context.Context, res *price.Result, report func(CraftStatus)) CraftAdvice`
  with `type CraftStatus struct { Text string; Advice *CraftAdvice }` (`Text` the status line; `Advice` nil
  or the advice so far). The callback is never called with a nil result: Crafts is not offered when the
  check ended without one. It only reads the result.


**Scrolling.** Keep the hint for hidden advice in a dedicated footer. Reserve
space for it within the panel height so it cannot cover the bottom row.

### 7.4 Details (I)

Lead with the cause of an error or the cautions folded in the main view. Otherwise
start with the price drivers. Use 15 px body text and Brass section headings.
Wrap technical messages and long driver names. Keep the league in one place.


```
 What buyers pay for
   Rarity of Items found                27%   ▬▬▬▬▬▬▬▬▬▬
   Lightning damage to Attacks         3–66   ▬▬▬▬▬▬▬
   Total Elemental Resistance           83%   ▬▬▬▬▬▬
   Maximum Mana                         158   ▬▬▬▬▬▬
   Light Radius                         15%               ignored
   Open slots               1 prefix, 0 suffixes   ▬▬
 Sources
   Trade         7.0 div      12 listings
   poe.ninja     no price for this item
   poe2scout     not reachable (503)
 Searches
   Exact stats: 0 found.
   All stats at 80 % or better: 0 found.
   Without mana and resistance: 256 found, about 161 ex.
   Without resistance: 11 found, about 10 div.
 Rates
   1 divine = 195.8 exalted = 30.8 chaos (poe.ninja)
 League
   Conquerors of Wraeclast
 Notes
   2 mods could not be matched: "Grants 1 additional Skill Slot".
 Keys
   L listings · S crafts · O trade site · I details
   E, C, D switch unit · Esc, Q or right click close
```

The Keys lines are the one place a `·` list is allowed: it is a legend. A key is listed only when its
action exists in this state.

**What buyers pay for** (from `Result.Drivers`, in its order; the section is absent when there are none):
label (Bone 15, wraps), amount (Ash 15 `tnum`, right-aligned), then a bar: a 4 px high Brass line whose
length is the driver's `Units` on a scale where 2.0 units are 80 px (longer ones are cut at 80 px). A driver
with 0 units has no bar and the word `ignored` in Ash 14; a driver whose `Role` is `key` has `key` in Brass 14
after its label. The bar is the weight the estimate gives that stat when it compares listings with the item;
it carries no price.

(Round 8, after the live check: the game showed Armour 517 beside the section's 620.) When the user's item
(`Result.Mine`) is below 20 % quality and a line of the section is a property the price compares as at 20 %
quality (`Armour`, `Evasion Rating`, `Energy Shield`, `Physical DPS`, `Total DPS`), the section ends with
one quiet line in the tooltip note's style (Ash 14): `Defences and physical DPS are shown as at 20% quality,
the way buyers compare them.` No line at 20 % quality or above, when no such property is listed, or without
`Result.Mine`.

For a bulk exchange the Sources line says `offers`, not `listings`.

(Round 3) **Searches** names the ladder's searches: `exact` → `Exact stats`, `near` → `All stats at 80 % or
better`, `totals` → `Totals` (older results); any other name is capitalised. When the trade site is down
for maintenance, the Sources row for Trade reads `down for maintenance`.

**Fold** (round 3): when the panel can scroll and is not at the bottom, its last visible line is `More below`
in Ash (no count), laid over the bottom of the scrolled area as in Listings (7.1).

## 8. States

| State | Band | Answer | Actions |
|---|---|---|---|
| Waiting for the first source | item | `Checking prices…` (Ash 15) under a 2 px Brass progress line that slides (static when motion is off) | Details; Trade site as soon as a search has a link |
| Partial (searches still running) | item | Show a medium, high or market estimate with one provisional status line. Keep low-confidence guesses in the waiting state. Include a rate-limit countdown when supplied. | as available |
| Final | item | everything in §6 | all that apply |
| No price | item | `No price found` (Vollkorn Bold 24) and one sentence: `No instant-buyout listing matches this item, even with fewer stats.` or, when sources failed, `The trade site did not answer. Try again in a moment.` | Trade site, Details |
| Rate limited | item | `No price found` and `Trade rate limit reached. Try again in {s} s.` | Trade site, Details |
| No price, unidentified item (round 4) | item (its facts say `unidentified`) | `No price found` and `This item is unidentified. Identify it and check again.` (in place of the nothing-found sentence; a failed or rate-limited search keeps its own sentence). An unidentified item that gets a price is shown as any other | Trade site, Details |
| Quest item (round 4) | item | `Cannot be traded` (Vollkorn Bold 24) and `Quest items cannot be traded.`, in every state, decided from the item's rarity (`Quest`), not from the result | Details |
| Check failed | item when one was read, else `pricerth` in Ash | `The price check failed` (Vollkorn Bold 24) and one sentence by cause: no connection (DNS, dial, timeout) → `No connection to the trade site. Check the network and press the hotkey again.`; an HTTP error → `The trade site answered with an error ({code}). Try again in a minute.`; anything else → `Try again. The cause is in Details.` The technical error text is shown only in Details, under a heading `Cause`, wrapped | Details |
| Trade site down for maintenance (round 3) | as for No price or Check failed | When the trade source's error text or note contains `down for maintenance` (any case) and nothing priced the item, or the check failed with such an error: `The trade site is down for maintenance.` (Vollkorn Bold 24, wraps) and `Try again in a few minutes.` When another source priced the item, the answer shows as usual and Details' Sources row for Trade reads `down for maintenance` | as for No price or Check failed |
| No item copied | none; the band reads `pricerth` in Ash | `No item copied` and `Hover an item in the game and press the hotkey again.` Then, Ash 15: `If this keeps happening, the hotkey must fire on key release. See the README.` | none |

On another press of the hotkey, close the previous overlay and wait briefly for
focus to return before copying again. A stationary pointer over an item must work.
A message view shows **Esc to close** even when it has no action row.

## 9. Data the overlay reads

Defined by the estimator spec §8 and §9.14–15 in `internal/price/result.go`.
The overlay does no pricing and no comparing of its own: it formats.

- `Result.Basis` (`similar`, `below`, `above`, `asks`, `market`, or empty), `Result.Like`, `BoundKind`, `BoundReason`, `OwnListing`, `Result.Headline`, `Low`,
  `High`, `Confidence`, `ConfidenceReason`, `Cautions []string`, `Diagnostics []string`, `Rates`,
  `League`, `TradeURL`, `Sources` (each with `Tried`, `Pending`, `Err`, `Note`).
- `Result.Compared []Listing`: every listing compared with the player's item, pooled over all searches,
  each with `Standing` (`better`, `same`, `close`, `worse` or empty), `Gap`, `Sets`, `Stuck`, `Cmp`
  (the comparison, with `Match`) and the fields it has today.
- For results without `Compared` (uniques, currency), the Listings panel shows the headline source's
  `Entries` as plain rows.

A result without a `Basis` comes from an older build (a cached result): an empty `Basis` with a headline is
treated as `asks` (`market` when the headline source is not the trade search), and its `Warnings` are shown
as cautions. A result **with** a `Basis` shows only `Cautions` as cautions and only `Diagnostics` in Details,
also when both are empty. Missing `Standing` means plain rows; a listing without `Cmp` is compared on hover
(`price.Compare`). `Result.Drivers` feeds Details (§7.4).

## 10. Fonts in the binary

- Files in `internal/ui/fonts/`, embedded with `go:embed`: `Vollkorn[wght].ttf`, `VollkornSC-SemiBold.ttf`,
  `BarlowSemiCondensed-Regular.ttf`, `-Medium.ttf`, `-SemiBold.ttf`, and the three `OFL-*.txt` licences
  (about 1.1 MB in all). The files are already in that directory.
- At start, before GTK is initialised: write the files to `<cache dir>/fonts/` when missing or of a
  different size, then register that directory as application fonts with fontconfig
  (`FcConfigAppFontAddDir`). If either step fails, carry on: the CSS fallbacks apply.
- The README's licence section names both families and the OFL.

## 11. What is deliberately left out

- **Orb icons** next to prices. They would make units recognisable faster, but need the game's artwork
  fetched and cached. Text units for now.
- **Pinning the overlay**, copying a price, themes, a settings screen.
- Changes to the command-line output.

## 12. How it is checked

- **View-model tests** (no GTK): every sentence in §6.4 and §8 from a constructed `Result`; number
  formatting in §5 (including "0.65", "7.0", "1,371", the under-0.01 rules); listing grouping, order,
  the 12-row cap and `{n} more below`; asking price ranges, use groups, estimates and exclusions; tooltip row
  order and colours; which actions are shown.
- **Off-screen renders** (`cmd/uidemo -png`, broadway): one PNG per state in §8 and per panel in §7,
  for rare (similar, below, above, with a caution), unique, currency, cheap currency, waystone; a body
  armour's comparison tooltip (`armour`, round 5); the Crafts panel with a recommended step, a rough
  profit only, only losses, no advice and a time-out (`crafts`, `crafts-rough`, `crafts-leave`,
  `crafts-none`, `crafts-timeout`). The designer reviews them against this document.
- **Live**: the hotkey in the game, hover and keys only.
- The overlay's existing tests for placement, closing, keys and single-instance keep passing unchanged.
