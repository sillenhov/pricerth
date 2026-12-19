# pricerth

A price checker and crafting planner for **Path of Exile 2** on **Linux / Hyprland**
and [Windows x64](docs/windows.md). Hover an item and press your hotkey to see
a price estimate, the other listings and the strength of the evidence.
Press **S** for advice or **P** to design a craft around specific modifiers.
Supports PoE2 1.0 and the *Conquerors of Wraeclast* league.

```
pricerth practice              # offline example with fictional prices and the real planner
pricerth check                 # check the hovered item on Linux or clipboard text on Windows
pricerth check --file i.txt    # price item text from a file
pricerth check --debug         # print the parsed item and the result instead of the overlay
pricerth check --dry-run       # print the searches that would run, without pricing
pricerth check --json          # print the result as one JSON object (no overlay); for scripts
pricerth check --ui-debug      # open the overlay and log hyprctl positioning to stderr
pricerth help                  # flags, config path and cache path
```

`--debug`, `--json` and `--dry-run` exclude each other; `--crafts` goes with `--debug`.

## How it works

1. **Hover and press.** On Linux, Super+F asks the resident applet to send Ctrl+C
   through `ydotool`. On Windows, the [configurable Ctrl+Shift+F listener](docs/windows.md#change-the-shortcut)
   requests Ctrl+Alt+C. The game client must be set to English. Both plain
   and advanced copies can be priced. Planning existing affixes needs
   modifier headers.
2. **Read the price.** Start with the item name and the word beside the large number.
   - `about 7 divine` is an estimate. `under` sets an upper limit and `over` a lower one.
     The next lines explain why, for example when the closest items have fewer sockets
     or the only listed gems have higher levels. A market quote has no qualifier.
   - Below 1 exalted, the popup says `Not worth listing.` only for a completed
     trade estimate with medium or high confidence and no warnings or revisions.
     Uncertain estimates keep the price and withhold that advice. A lower limit keeps its `over` label.
   - The table shows how many items sellers have listed and the range of their asking
     prices. For tablets, check how many uses each group has left. See the
     [tablet example](docs/overlay.md#reading-a-tablet).
   - If the copied item carries an asking price and pricerth finds a matching listing,
     it shows the original ask separately and leaves that listing out of the estimate.
     An advanced rare can also match by exact rolls and properties without a price
     note. See [Listed items](docs/pricing.md#listed-items) for how matching works.
   - For armour with two shared defences, compare your ratings to the seller's in
     the **Defences** table. The price above that column is the actual ask.
   - Read the confidence line and any cautions before you list. Press **I** to see
     all the cautions when the answer says there are more.
3. **Look closer.** Press **F2** or click **Pin** to keep the overlay open while
   you move away. Drag the title to move it. Click **×** to close it.
   A new hotkey check replaces an unpinned
   popup. Pinned checks and expanded workspaces stay available from the tray. Outside Plan, the shortcuts below work when
   the overlay has focus.

   | Key (or click) | |
   |---|---|
   | **L** | Listings grouped by remaining uses or strength, cheapest first in each group. Each row shows the ask, largest difference, match and age. Excluded items appear under *Left out*. Select a row to [compare pictures and totals](docs/overlay.md#comparing-a-listing), then expand individual modifiers. |
   | **S** | [Crafts](#craft-advice) gives a recommendation and separate comparisons. Use the numbered tabs to see costs, odds and risks. |
   | **P** | [Plan](docs/crafting.md) lets you keep rolls, remove modifiers, and choose a minimum tier for additions. **Craft → More → Goals → Plan from final stats** works backward from totals. |
   | **F** | [Filters](docs/pricing.md#adjust-the-search-for-one-item) changes stat weights and required matches for this Magic or Rare item. |
   | **F2** | Pin or unpin. Pinned checks stay open on mouse movement, right-click, timeout and opening the trade site. This works inside Plan too. |
   | **F1** | Find a page or action. Type a few words, use ↑ or ↓ and press Enter. Find layout settings, background calculations and unread alerts here too. |
   | **F3** | Open the [desktop workspace](docs/overlay.md#desktop-workspace) or return to the compact price check. |
   | **F4**, **F5**, **F6** | Jump to Items, Watch or Projects while the popup has focus. Change these in Settings → Display. |
   | **O** | Opens the same search on the trade site. |
   | **I** | Details: what buyers pay for on your item, each source's price or error, every search tried, the exchange rates, and every caution when the answer had to fold some. |
   | **E** / **C** / **D** | Show prices, listings and the plan in exalted, chaos or divine when rates are available. The listed-item note keeps the original ask. Budget comparisons use divine. |
   | **Esc**, **Q**, **×** | Close. Right-click also closes an unpinned popup. In Plan, letters go to search and Esc backs out of the tier menu, search and Plan in turn. |

Everything the overlay can show, state by state, is in [docs/overlay.md](docs/overlay.md).

## Runeshape Combinations

With the applet running, open **Runeshape Combinations** in the English
game. Prices appear beside the list, leaving the runes and reward names
visible. Scroll normally in the list. Badges clear during fast scrolling
and return when the rows settle.

Each badge shows the **whole stack** at the current league's poe.ninja
exchange rate. Green marks the highest visible total. A tilde marks an
older cached quote. **Varies** means the specific unique item is still
unknown. A dash means no exact exchange price was available.
Undiscovered, covered, clipped or unreadable rewards can have no badge.

Close the panel or switch away from the game to clear the overlay.
**Ctrl+F** hides or restores prices while the panel is open. Detection
resumes when you reopen the panel or return to the game. Use **Pause**
in the tray to stop detection, or set `ui.auto_runeshapes` to `false`
and restart the applet for manual control.

While PoE2 has focus, automatic detection checks a small area for the
heading about once a second. It measures the heading to fit the badges
to the game's UI scale in windowed and fullscreen layouts. Only after
recognizing the heading does it read the rewards. It reuses readings
as you scroll and checks for changes about three times a second when
the list is still.

Recognition runs locally in memory. Only exchange categories and the
league are needed for pricing. The app never scrolls or selects a reward.

On Hyprland, install `grim`, Tesseract and its English language data.
The [Lua example](hyprland.lua.example) starts the applet when PoE2 opens.
If the game is already open, run `pricerth applet` once. The
[legacy example](hyprland.conf.example) can start the applet at login.
The optional Ctrl+F binding runs `pricerth runeshapes` while keeping Find
available in other apps. See [Windows setup](docs/windows.md#runeshape-combinations).

## Resident app

On Hyprland, run `pricerth applet` or use the [release binding](#hyprland-setup).
On Windows, start the executable or run `pricerth hotkey`. Both keep one
pricing process alive.

For **one window that follows your checks**, right-click the tray icon
and choose **Price check window**. Drag its title to place it. Each
shortcut check appears there. **F2** keeps a separate pinned copy and
**F3** opens a workspace for that item. Close the live window with **×**
to return to ordinary popups.

In an ordinary popup, press **F3** on a checked item to keep working on it
while checking other loot. **F2** keeps a compact check. Hide windows
from the tray and bring back the one you need from Home. Use **Track this
craft** in Plan to confirm spending across rolls. Open **Items** after a
restart to [resume a draft](docs/overlay.md#resume-a-draft) or compare
pinned items. **Progress** shows confirmed steps and spending.
Home lets you read saved steps, budgets and price alerts without opening
the game. Use **Watch** to set an hourly material alert. Background price
requests start only when you save a material watch.

Linux supports StatusNotifier trays including Waybar. Without a tray use
`pricerth applet prices`, `home`, `workspace`, `hide`, `pause`, `resume`, `status` or
`quit` as the applet subcommand. Use `pricerth applet open item.txt` to
send a file to the applet. File-based `check`, text output and planning
commands still run independently.

From Home, open **Shortcut setup** or press **F1** and type **setup**.
Choose **Test price shortcut** and press the binding once within 15 seconds.
This checks that the applet received the key without copying an item. Use
**Try the offline Tiara** to practice before opening the game.

In **Settings → Display**, assign **F4–F6** to your most-used pages.
**Settings → Setup & search** includes **Launch at sign-in**. Run `pricerth startup status`, `on` or `off`
to manage the same setting from the command line. Linux uses [desktop
autostart](https://specifications.freedesktop.org/autostart/latest/).
If your Hyprland session skips it, use the optional login line in
the example instead. On Windows, [install the app](docs/windows.md#installation)
before enabling startup. Quit and restart the applet after updating.

The shortcut requests one copy when the game has focus. On Wayland a
temporary listener waits for a new selection, then reads the text once.
There is no idle clipboard monitor. A **Last check** line can appear while
pricing the same item with the same settings. It uses a five-minute,
64-entry memory cache of hashes, timestamps and prices. It never supplies
the final result. The app reuses game data and loads the crafting engine
on demand. A newer quick check cancels an unfinished one.

## Desktop workspace

Use **Super+F** or the Windows price shortcut for a quick check. **F2**
pins the result. **F3** expands or returns to the compact price. **F1**
finds pages and controls, including window layout and running jobs.

| Destination | What to do |
| --- | --- |
| Price | Review comparable listings, [preview another search](docs/overlay.md#testing-a-stricter-search), inspect details or see your local history. |
| Craft | [Set goals](docs/crafting.md), explore a simulated copy, compare starting bases with Recreate or follow a saved craft. |
| Saved | Reopen an item, track spending in Projects or create a [price alert](docs/pricing.md#price-alerts). |

Open **[Price → Profit Maker](docs/profit-maker.md)** and press **I want to
make money**. The first scan uses your saved budget or 10 exalts. You can
change it in exalts, chaos or divines. Leave **All categories** selected or
narrow the scan to a group or item type. One scan compares listings, crafting
recipes and exchange orders, including your own presets. The last scan stays
visible until another finishes. Refresh expired estimates before buying. **Items to buy**
ranks instant buyouts by estimated profit after costs. Select an item to
see its asking price and the steps to take. **Open on trade** narrows the
search to that offer. The optional [Chrome helper](docs/profit-maker.md#travel-to-hideout)
lets you press **Travel to Hideout** in Pricerth. Verify the price and buy
in game. **Other deals** includes exchange estimates and unconfirmed
recipes. **Manual search** opens the preset editor, filters and imports.

Settings includes display, shortcuts, pricing, storage, notifications and
backup controls. [Restore](docs/overlay.md#backups) accepts current-format backups.

## How the price is found

- **Sources.** Rare and magic gear use trade listings. For uniques, trade generally
  leads with at least three usable listings. Otherwise pricerth tries poe.ninja, then
  poe2scout, then any available trade estimate. A socket above the class maximum gives
  trade priority even with one listing. Currency and other stackables use poe.ninja,
  poe2scout and the bulk exchange. Waystones and gems use asking prices.
- **Instant buyout only.** Item searches look only at listings you can buy at once in the
  seller's hideout, the trade site's default. Old-style whisper listings are never used.
- **The gear search** starts on the same base type where known, typically at 90 %
  of each roll. When that finds too few listings like yours, it lessens the detail a step at a
  time: all your stats at 80 % on any base type (resistances, attributes, Life, Mana, Energy
  Shield and Movement Speed as totals over every mod, whatever its source); then without the
  minor stats; then without the stat that adds least; and only when nothing was found, the two
  most valuable stats alone. A stat is never made optional: every search requires all of its
  stats. The initial check sends at most six uncached item searches. A repeat check can
  reuse cached results and continue the search.
- **Key, valuable, minor and trash mods.** A key mod (+levels to skills, Movement Speed on
  boots) is required on every search and a listing without it is left out. Trash (Light Radius
  and the like) is never searched and counts nothing. You can change the lists: see
  [Configuration](#key-valuable-minor-and-trash-mods-and-open-slots).
- **More than the mods.** Armour is searched by the defences it shows and a weapon by its DPS,
  both at 20% quality when the item can still be improved. The regular search asks
  for sockets above the class maximum. Local rune effects already in a property
  count once. Tablets go by
  type and uses left, corrupted gems by level and sockets, fractured items among fractured ones
  while the search asks for a fractured stat.
- **The estimate** gives the closest listings the most weight. It adjusts each asking
  price for differences in stats and uses the lower end of the adjusted prices. A
  comparable listing can cap the result. A very cheap new listing can be set aside.
- **Confidence** reflects the number of close matches, independent sellers and
  agreement between comparable prices. A listed item still unsold after 12 hours
  at half the estimate or less drops to low confidence.
- **Suggested asks** appear for well-supported trades. Quick sale uses the low end,
  fair market uses the headline and patient sale uses the upper end. These prices
  do not predict how long an item will take to sell.
- **Local history** appears in **I** after a later check of the same item
  in the same league. It records estimates, at most once per hour for each item.
  Open **F3 → Price → Trends** for dated samples. Use **Settings → Data** to
  prune history or clear it. Use `--no-history` to skip it for one check.
- **Recorded accuracy** was 147 of 185 estimates (79.5%) within a factor of two
  of the last ask among listings that disappeared. A listing may disappear
  because the seller removed or repriced it. Final sale amounts are unknown.

[How pricing works](docs/pricing.md) covers the search steps, caps, exceptions and measurements.

## Trying a craft

Run `pricerth practice` and choose **Craft → Plan → Load Tiara example**
to try a complete two-prefix craft with fictional prices.

Press **P** after a price check. **Current** shows the checked item and
**Target** shows the modifiers you want. Choose **Try plan in Simulate**
to select the first currency on a copy. Drag it onto the item or press
**Enter** to roll. **Undo** lets you try again.

To start from scratch, open **Home → Craft** or **Simulate → Change base**.
Search for a base and set its item level. Use **Edit mods** to add,
replace or remove modifiers and set exact values for free. See
[Practice on a copy](docs/crafting.md#practice-on-a-copy) for controls
and limits.

## Craft advice

Press **P** on a supported item to plan changes for your build. Choose **Keep**
to protect an exact modifier, **Remove** to require it gone, and **Add** on a
search result to request a new modifier. Type `fire res`, `es` or `dex`.
Use **Min tier** to pick an acceptable roll, or **Add** for any tier.
The left column shows what to use, when
to stop, the chance of meeting the goals and the estimated cost. Compare
**Lowest cost per success** and **Highest chance** when they differ. Click
the outcome you rolled to follow a branch. Earlier steps stay in order with
their costs. **Back** revisits a choice and **Start over** keeps your goals.
The planner changes nothing in the game.

Choose **Check craft value** under a price or press **S** to judge whether
a craft is worth doing for resale. The verdict stays with that price. The first
tab gives advice. Click a numbered tab or press its number to compare options.
**Marks** covers league materials and fractures. **Finish** covers permanent
changes such as sanctification and corruption. On an already corrupted item,
check the loss if double corruption destroys it. Some items, including skill
gems and unique equipment, have only finishing advice. See the
[crafting guide](docs/crafting.md) for examples and the limits of each estimate.

On rare equipment, the price card previews a socket or quality upgrade
without another search. Press **S** to compare selling now with upgrading
first. **Advice** shows material costs, the break-even sale price and the
estimated net gain or loss. Optional quality has a separate total for the
whole craft. **Rolls** compares other rune grades. When a suffix is open,
the advisor also compares eligible rolls such as an Exalted Orb and
desecration.

After adding a modifier, check the item again. The search can now require
that modifier and return a different set of sellers. A **Wide estimate**
shows the price range directly beside confidence. A jump between two
estimates alone tells you little about how much the new roll added.

**Normal and magic equipment** shows the cheapest eligible quoted rarity
upgrade and its cost per use. The Orbs and Essences tabs separate random rolls
from fixed additions. A new rarity needs a fresh price check.

**Rare equipment** starts with a recommendation. Compare average profit with
the chance of making a profit and the risk of losing item value. Profit includes
material costs. Losing item value compares the item before and after the craft.

**Best next step** names a single craft. **Best plan** describes an annulment
followed by a decision for each modifier that could be removed. Stop or use
the indicated Exalted Orb. The advisor considers ordinary, Greater and Perfect
orbs. Average cost weights each path by its chance. Maximum spend covers the
most expensive path. Set `crafts.budget_divine` to cap the total spend.

**Two-step comparison** shows an alternative that did not win. Leaving the
item as it is costs nothing. A recommendation must pass three checks.

- The roll table describes one outcome per use. At most a fifth of its probability
  depends on estimated weights.
- Every required currency has a known price.
- The average profit stays positive under the conservative model, which halves
  the item's estimated value and the value attributed to each modifier.

**When the price above is a bound.** Under a ceiling (`under 2 divine`) a craft that would
make a profit from it is not recommended: it is listed under `Could not be valued` as `price
is a ceiling`, and the verdict then reads `No step is recommended: the price above is a
ceiling, so a profit cannot be valued.` A craft that loses stays a loss. Under a floor (`over
2 divine`) the numbers are worked out from it and the panel says `The price above is a floor:
profits may be larger.`

**The rows.** Below the verdict the crafts are grouped under `Profitable on average` (`Also
profitable on average` when there is a best next step), `Could not be valued`, `Loses on
average` and `Cannot be used on this item`. Each row shows its profit or loss on average
(`, rough` when the profit does not hold at half), its loss before cost when its currency price
is unknown but it leaves the item worth no more than now anyway (`−4.6 div before cost`), or
why there is none (`price unknown`, `rough odds`, `price is a ceiling`, `34% not valued`,
`no open slot`, …). A Divine Orb, valued over 200 sample rerolls, reads `too close to call`
when its average profit is within the rerolls' margin of error. Hover a row to see what it
costs, what the item is worth now (`under` or `over` when the price above is a bound) and
after it on average, the chance of a profit, the chance it ends worth less, and the most
likely gain.

**Where the numbers come from.**

- *Values* are the item's price, scaled by what its modifiers are worth after the craft (by
  the roles and tiers the price check uses; change the roles in `config.json`). An armour
  piece or weapon is valued by the armour, evasion, energy shield or damage it would show
  after the craft.
- *Currency prices* come from poe.ninja only: with `sources.poe_ninja: false` no craft can be
  priced, and the panel says `Craft costs come from poe.ninja, which is switched off in
  config.json.`
- *Odds* come from POE2 How To Craft (https://github.com/Dboire9/POE2_HTC, commit 9ff1ada);
  its code and data are in `internal/htc`, see `internal/htc/NOTICE.md`.
- *Trade searches.* A thin pool may need up to two searches to value modifiers.
  Pressing **S** can also check one valuable outcome against new listings.
  The check excludes sellers and listing IDs already in the price model.
  It never changes the headline. If at least three new sellers have a median
  ask below half the predicted value, the advisor withholds its recommendation.
  A match supports only that outcome. Fewer than three independent asks leave
  the estimate unverified. The rune preview can use two further searches
  for the projected item. It can reuse sellers from the original search,
  counts each seller once and never establishes profit by itself. All five
  searches share the normal cache and rate limits.

**Bones and omens** show the modeled chance of at least one profitable offer.
The advisor also shows supported boss omens and, on eligible desecrated items,
Omen of Light with an annulment followed by a bone. Costs include both steps.
The engine assumes independent offers and equal weights for eligible boss
modifiers. These uncertain odds do not decide the recommendation.

**Limits.** The resale comparison can weigh an annulment followed by an
optional Exalted Orb. Plan searches multi-step routes through all available
affix slots. It can stop early, change the next action based on a roll or
report progress when a complete route is unavailable. Estimates per
success assume identical starting items and exclude replacing or restoring
the base. Some crafting methods, modifier combinations and bases lack
reliable data. See [coverage and assumptions](docs/crafting.md#coverage-and-assumptions).

`pricerth check --debug --crafts --file item.txt` prints the panel as text, then the value
model, every variant, the outcomes of each shown row with their odds and values, the trade
searches S sent, the steps the engine withheld and what the advisor could not read.

**Licence.** The craft advisor includes POE2 How To Craft, which is AGPL-3.0. A pricerth
binary built with it falls under the AGPL-3.0: if you distribute it, you must offer its
complete source under that licence.

## Local builds and packages

Use `just build` on your current platform or `just windows` to build
the Windows x64 executable. On Linux x64, `just package` prepares
[versioned archives, source and checksums](docs/packaging.md).

## Linux requirements

| What | Why | Arch package |
|---|---|---|
| Hyprland | the overlay is positioned with `hyprctl`. 0.57+ with a Lua config and older hyprlang configs both work | `hyprland` |
| GTK 4 and GTK4 Layer Shell | overlay windows and click-through Runeshape prices | `gtk4 gtk4-layer-shell` |
| grim and English Tesseract | optional Runeshape recognition | `grim tesseract tesseract-data-eng` |
| wl-clipboard | `wl-paste` after a Wayland data-control event | `wl-clipboard` |
| ydotool + a running `ydotoold` | sends Ctrl+C to the game | `ydotool` |
| xdg-utils | "Open on trade site" | `xdg-utils` |
| Go ≥ 1.26, a C compiler, GTK 4 and Wayland headers | building (cgo: gotk4, go-sqlite3). cgo is on by default | `go gcc pkgconf gtk4 gtk4-layer-shell wayland` |

`ydotoold` must be running and you need access to its socket. pricerth uses
`$YDOTOOL_SOCKET` if set; otherwise `$XDG_RUNTIME_DIR/.ydotool_socket` when that socket
exists (a per-user daemon: `ydotoold --socket-path="$XDG_RUNTIME_DIR/.ydotool_socket"`), and
ydotool's own default (`/tmp/.ydotool_socket`) after that.

Other compositors: see [GNOME and other X11 desktops](#gnome-and-other-x11-desktops).
Without Hyprland or the X11 tools the overlay still opens, but it is not moved to the
cursor and "close on mouse move" is off.

## Build and install

Run `just --list` for the available tasks. On Linux, `just build` writes
`dist/pricerth`. Run `just windows` for `dist/windows-amd64/pricerth.exe`
or `just windows-check` to check the Windows packages as well.
Open the Windows tray icon for shortcut settings, pause and
[optional startup updates](docs/windows.md#windows-updates).

### Linux

```sh
git clone https://github.com/sillenhov/pricerth.git
cd pricerth
go build -o pricerth .
install -Dm755 pricerth ~/.local/bin/pricerth   # anywhere on the PATH Hyprland sees
```

`go build` needs network access the first time, to download the modules in `go.mod`. The Linux build uses cgo for GTK. The first build takes several minutes (gotk4 compiles a lot of cgo); later builds are fast. The binary is gitignored. Rebuild after pulling.

## Hyprland setup

On **Hyprland 0.57+** copy [hyprland.lua.example](hyprland.lua.example)
into your Lua config. It starts the applet when the game opens or on the
first Super+F. It uses the registered `pricerth:check` shortcut for subsequent checks. The
compositor contacts the running app directly. The release flag matters
because the game can ignore Ctrl+C while F is held. If your installation
restricts Lua file access, use this simpler binding. It starts a short
command to forward each request to the same applet.

```lua
hl.unbind("SUPER + F")
hl.bind("SUPER + F", hl.dsp.exec_cmd("pricerth check"), { release = true, description = "pricerth: price check hovered item" })
hl.window_rule({
    name = "pricerth-overlay",
    match = { class = "^(com\\.pricerth\\.overlay)$" },
    float = true, pin = true, border_size = 0, no_shadow = true, no_blur = true,
    no_anim = true, opaque = true, move = { "cursor_x", "cursor_y" },
})
```

**Older Hyprland (hyprlang `hyprland.conf`)**: use
[`hyprland.conf.example`](hyprland.conf.example) (0.53–0.56 `windowrule = …, match:class …`
syntax, with the pre-0.53 `windowrulev2` lines in comments). It uses `bindr`, the hyprlang
form of a bind that fires on release.

pricerth works out which dispatch syntax the running Hyprland accepts: it tries
`hyprctl dispatch 'hl.dsp.window.move({ window = "address:0x…", x = X, y = Y })'` and falls back to
`hyprctl dispatch movewindowpixel exact X Y,address:0x…`. The window is addressed by its exact
Hyprland address (looked up by process id and window title), so no other window can be moved by mistake. It
also focuses the overlay (`hl.dsp.focus` / `focuswindow`) so Esc reaches it, and keeps the
window inside the usable area of the monitor under the cursor (bars excluded), flipping it to
the other side of the cursor near the right or bottom edge.

## GNOME and other X11 desktops

GNOME, KDE and most other desktops offer neither Hyprland's interfaces nor Wayland data
control, but they run an X server (XWayland) and the game runs on it under Proton. When
`DISPLAY` is set, Hyprland is not running and xdotool and xsel are installed, pricerth uses
X11 tools instead, so neither ydotool nor a root daemon is needed:

| What | Why | Fedora package |
|---|---|---|
| xdotool | sends Ctrl+C to the game; finds, moves and focuses pricerth's windows | `xdotool` |
| xsel | clears and reads the clipboard | `xsel` |
| xrandr | monitor layout, to keep windows on screen | `xrandr` |
| a StatusNotifier tray (GNOME: the AppIndicator extension) | optional tray icon | `gnome-shell-extension-appindicator` |
| Go, a C compiler, GTK 4, GTK4 Layer Shell and Wayland headers | building | `golang gcc gtk4-devel gtk4-layer-shell-devel wayland-devel` |

pricerth then runs GTK on its X11 backend (it sets `GDK_BACKEND=x11` unless it is already
set) and places its windows at the cursor with xdotool; "close on mouse move" works too. A
plain `pricerth check` goes to the resident applet over D-Bus and starts it when none is
running, as the Hyprland binding does. Set `PRICERTH_DESKTOP=wayland` to keep the
Hyprland/Wayland path, or `PRICERTH_DESKTOP=x11` to force the X11 one.

Bind `pricerth check` to a key that fires on **release**, when the game has focus.
xdotool sends a plain Ctrl+C followed by key releases. It deliberately avoids
`--clearmodifiers`: under XWayland that leaves Ctrl held down in every X11 window, so the
game only sees Ctrl+clicks.

Runeshape recognition needs Hyprland (grim and layer shell) and stays off here.

## Configuration

Optional: `~/.config/pricerth/config.json`. A missing file means all defaults.

```json
{
  "league": "",
  "unit": "",
  "contact": "you@example.com",
  "sources": { "poe_ninja": true, "poe2scout": true },
  "history": true,
  "history_days": 30,
  "search_history": true,
  "remember_items": true,
  "crafts": { "budget_divine": 0, "check_market": true },
  "ui": {
    "windows_hotkey": "Ctrl+Shift+F",
    "auto_update": false,
    "auto_runeshapes": true,
    "close_on_mouse_move": true,
    "close_distance": 50,
    "position": "cursor",
    "fixed_x": 0,
    "fixed_y": 0
  },
  "mods": {
    "key": [],
    "valuable": [],
    "minor": [],
    "trash": [],
    "normal": [],
    "open_slot_value": 0.3
  }
}
```

| Key | Default | Meaning |
|---|---|---|
| `league` | auto | Trade league id, e.g. `"Conquerors of Wraeclast"`, `"HC Conquerors of Wraeclast"`, `"Standard"`. Empty = the current challenge league from the trade API's league list (cached; a list older than 6 h is refreshed in the background, so only the very first check waits for it). |
| `unit` | auto | Force the headline unit: `"divine"`, `"exalted"` or `"chaos"`. Auto = exalted below 1 divine, divine from 1 divine up. |
| `contact` | none | Appended to the User-Agent (`pricerth/2.0 (PoE2 price checker for Linux; contact: …)`) so API operators can reach you. Recommended. |
| `history` | `true` | Read and record [local estimate history](docs/pricing.md#local-estimate-history) and enable automatic draft saves. |
| `history_days` | `30` | Keep up to 1–365 days of price samples, with a combined limit of 16,384. |
| `search_history` | `true` | Record matching trade asks and separate custom searches when history is on. |
| `remember_items` | `true` | Remember pinned items and unfinished drafts when history is on. |
| `crafts.budget_divine` | `0` | Maximum total cost in divines for any path. Zero means unlimited. Unknown costs cannot earn a recommendation. |
| `crafts.check_market` | `true` | Check one possible roll and the runed item against trade listings. |
| `sources.poe_ninja` | `true` | Use poe.ninja (currency, uniques, exchange rates, and the craft advisor's currency prices). |
| `sources.poe2scout` | `true` | Use poe2scout as a fallback for currency and uniques. |
| `ui.auto_runeshapes` | `true` | Automatically show [Runeshape prices](#runeshape-combinations) when the English panel opens. Restart the applet after changing this setting. |
| `ui.close_on_mouse_move` | `true` | Close the overlay once the cursor is more than `close_distance` px away from both where it opened and the overlay window, so the overlay can be inspected with the mouse. Turn it off to disable movement dismissal for all checks, or press **F2** to pin one. |
| `ui.close_distance` | `50` | Pixels the cursor may be away from the opening spot and from the overlay before it closes. |
| `ui.position` | `"cursor"` | `"cursor"` or `"fixed"`. |
| `ui.fixed_x`, `ui.fixed_y` | `0` | Top-left corner for `"fixed"`, in Hyprland's global layout coordinates (as `hyprctl cursorpos` reports them; monitors side by side add up, e.g. x = 2560 is the left edge of a second monitor right of a 2560 px one). Clamped to the monitor. With the Lua example's `move` rule, a fixed overlay opens at the cursor and jumps to its place; drop that rule if you use `"fixed"`. |

### Key, valuable, minor and trash mods, and open slots

Mods have a pricing role:

- **key**: mandatory when comparing. If your item has one, every search requires it (at
  least 90 % of your roll, exact for gem levels) and a listing without it is shown as
  `no key mod` and left out of the price. Built in: `# to Level of all * Skills` (every
  gem-level mod) and `Boots: #% increased Movement Speed`.
- **valuable**: the market pays for it well beyond its tier. It is among the first stats kept
  when the search has to widen, it counts as filler only from tier 8 (its tier counts two
  better), it weighs 1.5 normal mods when comparing, and a price from listings that lack it
  has low confidence. Built in: `#% increased Rarity of Items found`, `# to Spirit`,
  `#% increased Spirit` and `Gain #% of Damage as Extra * Damage`.
- **minor**: a real stat with little demand. Still required by the first searches, but all
  minor stats are given up at once, first, when the search has to widen, and none is kept by
  the widest searches of an item searched by its defences or DPS; half a normal mod when
  comparing.
  Built in: `# to Accuracy Rating`, `# Life Regeneration per second`, leech
  (`Leeches #% of Physical Damage as *`, `Leech #% of Physical Attack Damage as *`), on-hit
  gains (`Grants # * per Enemy Hit`, `Gain # * per Enemy Hit with Attacks`), shorter ailments
  on you (`#% * Duration of Bleeding on You` and the Poison, Ignite, Freeze, Chill and Shock
  ones), `# to Strength`, `# to Dexterity`, `# to Intelligence`, `Companions have *`, flask
  and charm mods on other items such as belts (`#% increased Flask *`,
  `Flasks gain # charges per Second`, `#% * Flask Charges used`, `#% increased Charm *`,
  `#% * Charm Charges used`; on a flask or charm they are the item's own mods and count as
  normal),
  `#% of * taken Recouped as *`, `Recover #% of maximum * on Kill`,
  `Causes #% increased Stun Buildup`, and flat Evasion on rings and amulets and flat Armour
  and Evasion on belts (`Rings: # to Evasion Rating`, …).
- **trash**: worth less than an empty slot. Never searched, ignored by the match %, and a
  listing whose extra mods are trash does not count as better. Built in:
  `#% increased Light Radius`, `Gain # Life per enemy killed`, `Gain # Mana per enemy killed`,
  `# to Stun Threshold`, `#% increased Stun Threshold`, `#% * Attribute Requirements`,
  `# to # Physical Thorns damage`.
- **normal**: everything else.

Each known, usable open prefix or suffix counts as `open_slot_value`
(default 0.3). Permanently fixed items get no open-slot premium. In
**Price → Overview**, matching groups of at least three sellers on each
side can show how asks differ with one prefix or suffix free. Those are
independent comparisons. They do not add a second markup to the price.

Patterns are mod texts with numbers written `#` (case-insensitive, a leading `+` ignored);
`*` matches anything, and an optional `Item Class: ` prefix (e.g. `Boots: `, `Rings: `)
limits a pattern to that class; separate several classes with commas (`Rings, Amulets: `),
and start with `!` for every other class (`!Life Flasks, Mana Flasks: `). `mods.key`,
`mods.valuable`, `mods.minor` and `mods.trash` add to the built-ins, and `mods.normal` makes a
mod normal, e.g. `"normal": ["Gain # Life per enemy killed"]`. Your patterns always beat the
built-in ones, so `"trash": ["# to Strength"]` makes Strength trash although it is a built-in
minor mod. Among your own lists `mods.normal` wins, then key, trash, valuable and minor, so
`"key": ["#% to * Resistance"]` with `"normal": ["#% to Chaos Resistance"]` makes every
resistance key except chaos. Among the built-in lists the order is key, trash, valuable, minor.
A pattern whose text contains `: ` before any `#` or `*` is read as a class prefix.

## Data sources and etiquette

| Source | Used for |
|---|---|
| pathofexile.com trade2 search + fetch | rares, gear, uniques, gems, waystones |
| pathofexile.com trade2 bulk exchange | currency and other stackables |
| pathofexile.com trade2 data (`/api/trade2/data/…`) | leagues, stat ids, currency ids, item categories (cached on disk) |
| [RePoE PoE2](https://repoe-fork.github.io/poe2/) and web.poecdn.com | Equipment and currency images for Craft, cached on demand. Only public file paths are requested. |
| [poe.ninja](https://poe.ninja/poe2) | currency, uniques, divine/exalted/chaos rates |
| [poe2scout](https://poe2scout.com) | fallback for currency and uniques |

pricerth tries to be a good API citizen:

- Its User-Agent names the application and operating system, with your
  optional `contact`.
- It reads the trade API's `X-Rate-Limit-*` and `Retry-After` headers, remembers them across
  checks in `~/.cache/pricerth/ratelimit.json`, waits when a request would exceed a limit and
  refuses with a clear message ("rate limited, retry in 40s") when the wait would be long.
  It never works around the limits. If you hammer the hotkey you will see that message; wait it
  out (GGG's lockouts get longer if you keep going).
- It fetches only the listings it needs and caches results: game data on disk, poe.ninja with
  ETag/`max-age` (about 30 min), identical searches for a few minutes.
- A POESESSID cookie is optional. On Linux, pricerth can read it from a
  signed-in Chrome or Chromium profile for trade requests. Windows uses an
  [optional environment variable](docs/windows.md#configuration-and-command-line).

## Limitations

- **A copied price note has no listing ID.** Two indistinguishable items can share an
  ask. At most one match is set aside. Without a usable note, a known item level and
  matching listing details, no automatic exclusion is possible. Stacks and gems are
  excluded from matching. The CLI can also exclude a known listing with `--exclude-item ID`.
- **Confidence measures the available evidence.** One of the 13 high-confidence
  estimates missed the last ask of a disappeared listing by more than a factor of two.
- What an extra socket is worth was measured on two unique items only; sockets on rare items,
  Talismans' sockets, the quality of mirrored and sanctified items on the trade site, and
  tablets other than one type were not measured.
- Insisting that the listings resemble your item before a search ends the climb can send more
  searches: about one check in five has a pool below 0.5.
- A price from few listings can move a lot when one listing appears or disappears: a ring read
  0.63 div and, a few hours later with three listings changed, 1.73 div (last recorded ask 0.28). Check
  the range of asking prices and the number of close matches.
- Where every listing is as good as yours (tablets, uniques with fixed rolls) the price is
  the cheapest listing that is not a fresh outlier, so one new undercut moves it at high
  confidence: a tablet read 21 exalted, and 12.8 an hour later.
- If the trade site does not know an item's base type, the trade source says so
  (`the trade site does not know the base type "…"`) and gives no price.
- A weapon's price is taken to follow about the tenth power of its DPS, as asks for bows and
  quarterstaves did on one day; other attack weapons are assumed alike, so a listing with 5 %
  less DPS counts as clearly worse. Unique weapons were not measured: their DPS counts as
  before, much less steeply.
- Displayed totals can include socket effects. A special effect like an extra arrow may carry an unpriced premium. In Evidence, select the exact augments to check their replacement cost separately.
- A tablet's price is taken to be proportional to its uses left (a listing with half your
  uses counts at twice its ask), and its match % is scaled the same way (3 uses against your
  10 read 30 %); what a use is really worth was not measured.
- Other endgame keys (logbooks, trial keys and the like) are searched by base type and item
  level only. This was not tested on the live trade site.
- The trade site's *Cultivated Vaal Unique*, *Unrevealed* and *Foreseeing* filters are not
  used: such an item is searched as the ordinary one. A modifier pricerth cannot read, an
  unrevealed desecrated one included, is left out of the price and named in a caution.

## Troubleshooting

- **Nothing happens on the hotkey.** Run `sleep 3; pricerth check` in a terminal and hover an
  item in game within the 3 seconds (pricerth presses Ctrl+C, which would otherwise go to the
  terminal) to see errors, or save the item text to a file and run
  `pricerth check --debug --file item.txt`. Check the bind is loaded
  (`hyprctl binds | grep pricerth`) and that Super+F is not still bound to something else.
- **"No item copied".** Most often the bind fires on key press: make it fire on release
  (`release = true` in `hyprland.lua`, `bindr` in `hyprland.conf`), as in the example configs.
  Also make sure the game window has focus and the cursor is on an item.
- **"Could not copy the item".** `ydotool` could not send Ctrl+C: `ydotoold` is not running or
  its socket cannot be reached. Try `ydotool key 29:1 46:1 46:0 29:0` in a terminal with an
  item hovered, then `wl-paste`. Set `YDOTOOL_SOCKET` if your daemon listens somewhere
  unusual. The cause is in the overlay's Details.
- **"Could not read the clipboard".** Check `wl-paste` from `wl-clipboard` and
  confirm the compositor supports ext or wlr data control. The cause is in the overlay's Details.
- **"could not read item data".** The clipboard held something that is not PoE2 item text.
  Copy the item with Ctrl+C in game and try `pricerth check --file` with that text.
- **The overlay opens in the middle of the screen or tiles.** Add the window rule from the
  example config. `pricerth check --debug` does not open the overlay. `pricerth check --ui-debug`
  does, and prints the `hyprctl` commands and answers on stderr. To debug positioning without
  the game, build the demo (below) and run it with `-debug`.
- **The overlay hides behind a fullscreen game.** Add `pin = true` (Lua) / `pin on` (conf)
  to the window rule, or run the game in borderless windowed mode.
- **Esc does not close it.** The overlay needs keyboard focus; pricerth asks Hyprland to
  focus it. A rule with `no_initial_focus` or `stay_focused` on the game prevents that; right-click
  the overlay or move the mouse away instead.
- **"400 Invalid query" or no listings in a new league.** Leave `league` empty to auto-detect
  it, or set the exact league id from the trade site.
- **"rate limited, retry in Ns".** You hit GGG's limit; wait. Results for the same item
  are cached for a few minutes.
- **A price looks wrong.** `pricerth check --dry-run --file item.txt` prints the item, its mods
  with their trade stat ids and every search pricerth would run (the exact one, the stats in
  the order they are kept, and the wider searches), without asking any price source.
  `pricerth check --debug --file item.txt` runs them and lists each search tried with its
  listing count. To price an item you have listed yourself as if it were not, add
  `--exclude-item <trade item id>` (several: comma-separated); its listing is then ignored.

## Developing

```sh
go test ./...                     # offline; recorded API responses live in internal/*/testdata
go test -race -timeout 40m ./...  # the craft and htc packages need more than the default 10 min
go run ./cmd/uidemo               # overlay with fake data at the cursor
go run ./cmd/uidemo -scenario unique -x 300 -y 300 -close-after 8s
```

For the optional browser replay, make Playwright available to Node and
run `PRICERTH_CHROMIUM=/path/to/chromium go test -count=1 ./internal/travel`.
It uses a temporary browser profile and synthetic trade pages.

`PRICERTH_DUMP_POOL=pool.json pricerth check …` writes the check's trade pool (the item and the listings it
was compared with, no seller data) in the format of `internal/price/testdata/pools/`, for a test to load.

`cmd/uidemo` opens the overlay with a fake item and fake source updates arriving over about
two seconds, then a final result. `-scenario list` prints the scenarios: priced items (`rare`,
`rare-many`, `listed`, `rare-below`, `rare-above`, `rare-caution`, `unique`, `currency`, `waystone`,
`armour`, `tablet`, `gem`), bounds (`better-bound`, `sockets-unique`, `sockets-aggregator`,
`gem-floor`, `gem-ceiling`, `floor`, `rare-caution-cheap`), craft advice (`crafts`, `crafts-rough`, `crafts-leave`,
`crafts-none`, `crafts-timeout`, `crafts-plan`, `crafts-base`), asking prices and history (`prices`), the states while a check runs (`partial`, `partial-low`,
`waiting`, `waiting-rate`) and everything that can go wrong (`noprice`, `ratelimit`,
`maintenance`, `unknown-base`, `error`, `error-copy`, `error-clipboard`, `error-empty`, …).

- `just plan` opens the Ancestral Tiara example with two T1 goals and sample
  prices. In the `targets` scenario, `-goals "es;-light res;maximum energy shield@1"`
  keeps an existing roll, removes another and requests a T1 addition.
  Try `-query "fier res"` to preview fuzzy search.
- `-craft-page 2` opens the second available Crafts tab.
- `-slow 5` stretches the timeline to look at the in-between states.
- `-listings`, `-details` and `-crafts` start with that panel open; `-unit chaos` (or
  `exalted`, `divine`) in that unit.
- `-tooltip 2` shows the comparison tooltip of the second row of the Listings panel (with
  `-crafts`: the second step's details), no hovering needed.
- `-png out.png` renders the window content to a PNG after the final result and exits;
  `-png-at 1.5s` renders it that long after opening instead. Run it under GTK broadway
  (`GDK_BACKEND=broadway`) so nothing opens on the desktop.
- `-close-on-mouse-move` behaves like the real overlay. Find the window with
  `hyprctl clients -j` (class `com.pricerth.overlay`) and screenshot it with
  `grim -g "X,Y WxH" out.png`.

## Fonts

The overlay uses two font families, bundled in the binary (`internal/ui/fonts/`) and
registered with fontconfig for the overlay only (written to `~/.cache/pricerth/fonts/`):
**Vollkorn** and **Vollkorn SC** (copyright 2017 The Vollkorn Project Authors) and
**Barlow Semi Condensed** (copyright 2017 The Barlow Project Authors). Both are licensed under
the SIL Open Font License 1.1; the licence texts are next to the fonts (`OFL-Vollkorn.txt`,
`OFL-VollkornSC.txt`, `OFL-BarlowSemiCondensed.txt`).
