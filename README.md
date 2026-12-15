# pricerth

A price-check overlay for **Path of Exile 2** on **Linux / Hyprland**. Hover an item in
game, press a hotkey, and a small window at the cursor shows what the item is worth: one
headline price in one unit, its range, how many listings back it, and how confident that
estimate is. Updated for PoE2 1.0 and the *Conquerors of Wraeclast* league.

```
pricerth check                 # copy the hovered item (Ctrl+C) and price it
pricerth check --file i.txt    # price item text from a file
pricerth check --debug         # print the parsed item and the result instead of the overlay
pricerth check --ui-debug      # open the overlay and log hyprctl positioning to stderr
pricerth help                  # flags, config path and cache path
```

## How it works

1. The hotkey runs `pricerth check`. It clears the clipboard, presses Ctrl+C through
   `ydotool` (PoE2 copies the hovered item as text) and waits up to 600 ms for the item text
   to show up on the clipboard (`wl-paste`). Both the in-game *advanced* format
   (`{ Prefix Modifier … }` headers) and the Market's plain "Copy Item" format work.
2. The overlay opens right away with the item name and "checking prices…".
3. Each price source adds a row as it answers: estimate, listing count and confidence, or why
   it failed. When all have answered, the headline price appears in large type with its
   range, listing count, confidence and any warnings, plus an **Open on trade site** button.
4. Move the mouse onto the overlay to inspect it: it stays open while the cursor is within
   50 px of where it opened or within 50 px of the overlay itself, and closes once the cursor
   is outside both. **Esc**, **q** or a **right-click** closes it at any time (left and
   middle clicks never close it, they only press buttons). A new `pricerth check` closes the
   previous overlay.
5. **Units:** under the headline, `≈ 205 exalted · 49.6 chaos` shows the price in the other
   two units. Click one (or press **e** exalted, **c** chaos, **d** divine) to show every
   number in the overlay in that unit. Needs the exchange rates, so it works once the final
   result has arrived.
6. **Listings:** `Listings (N) ▸` (or **l**) expands the listings or exchange offers behind
   the estimate, cheapest first (at most 20; scrolls when tall). One row each: price, **match %**
   (how closely the listed item's mods match yours: green from 80 %, amber from 50 %, red below),
   an arrow (`▲` better than yours, `▼` worse, `=` about even) and age; bulk offers show the stock
   instead of match and arrow. Seller and "listed as" are in the hover tooltip. Dimmed rows were
   not used by the estimate: more expensive than the window, `bait` (far below the median,
   struck through), `dup` (the seller has a cheaper listing) or `?` (currency with no known rate).
7. **Hover a listing** (item searches) to see that item next to yours: name, ilvl, quality,
   price, age and seller, then `vs yours: 3 better · 1 worse · 2 missing · 1 extra`, the
   properties (yours, theirs) and every mod. Theirs is green when higher and red when lower,
   `—` when one side lacks the property; mods only one item has are tagged `only theirs` /
   `not on theirs`, and the right column shows `74 → 81 (+7)`. Bulk-exchange offers have no
   item and no tooltip.
8. **O** opens the search on pathofexile.com.
9. **What the search asks for:** stats are searched no matter which source they came from.
   Resistances, Strength, Dexterity, Intelligence, maximum Life, Mana and Energy Shield, and
   Movement Speed use the trade site's *pseudo totals* (e.g. `+# total to Strength`), which add up
   every mod on the item: explicit, implicit, rune, fractured, desecrated and crafted. Life also
   counts 2 per Strength and Mana 2 per Intelligence, as the trade site's totals do. Any other
   fractured, desecrated or crafted mod is searched as the ordinary explicit stat, so a listing
   with the same stat rolled normally is found too.

## Requirements

| What | Why | Arch package |
|---|---|---|
| Hyprland | the overlay is positioned with `hyprctl`. 0.57+ with a Lua config and older hyprlang configs both work | `hyprland` |
| GTK 4 | the overlay window | `gtk4` |
| wl-clipboard | `wl-copy --clear` / `wl-paste` | `wl-clipboard` |
| ydotool + a running `ydotoold` | sends Ctrl+C to the game | `ydotool` |
| xdg-utils | "Open on trade site" | `xdg-utils` |
| Go ≥ 1.25.5, a C compiler, GTK 4 headers | building (cgo: gotk4, go-sqlite3). cgo is on by default | `go gcc pkgconf gtk4` |

`ydotoold` must be running and you need access to its socket. pricerth uses
`$YDOTOOL_SOCKET` if set; otherwise `$XDG_RUNTIME_DIR/.ydotool_socket` when that socket
exists (a per-user daemon: `ydotoold --socket-path="$XDG_RUNTIME_DIR/.ydotool_socket"`), and
ydotool's own default (`/tmp/.ydotool_socket`) after that.

Other compositors: the overlay still opens, but it is not moved to the cursor and
"close on mouse move" is off (both need `hyprctl`).

## Build and install

```sh
git clone https://github.com/sillenhov/pricerth.git
cd pricerth
go build -o pricerth .
install -Dm755 pricerth ~/.local/bin/pricerth   # anywhere on the PATH Hyprland sees
```

`go build` needs network access the first time, to download the modules in `go.mod`. cgo must stay enabled (`CGO_ENABLED` is `1` by default); gotk4 and go-sqlite3 do not build without it. The first build takes several minutes (gotk4 compiles a lot of cgo); later builds are fast. The binary is gitignored. Rebuild after pulling.

## Hyprland setup

**Hyprland 0.57+ with `hyprland.lua`**: copy [`hyprland.lua.example`](hyprland.lua.example)
into your config. It binds **Super+F** to `pricerth check`, firing when the key is released,
and adds a window rule for the overlay's class `com.pricerth.overlay` (float, pin, no
border/shadow/blur/animation, opaque, open at the cursor). The bind must fire on release: a
bind that fires on key press runs pricerth while F is still held, and PoE2 then ignores the
Ctrl+C that pricerth sends.

```lua
hl.unbind("SUPER + F")   -- only if Super+F is bound already, e.g. to fullscreen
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
Hyprland address (looked up by process id), so no other window can be moved by mistake. It
also focuses the overlay (`hl.dsp.focus` / `focuswindow`) so Esc reaches it, and keeps the
window inside the usable area of the monitor under the cursor (bars excluded), flipping it to
the other side of the cursor near the right or bottom edge.

## Configuration

Optional: `~/.config/pricerth/config.json`. A missing file means all defaults.

```json
{
  "league": "",
  "unit": "",
  "contact": "you@example.com",
  "sources": { "poe_ninja": true, "poe2scout": true },
  "ui": {
    "close_on_mouse_move": true,
    "close_distance": 50,
    "position": "cursor",
    "fixed_x": 0,
    "fixed_y": 0
  },
  "mods": {
    "key": [],
    "trash": [],
    "normal": [],
    "open_slot_value": 0.5
  }
}
```

| Key | Default | Meaning |
|---|---|---|
| `league` | auto | Trade league id, e.g. `"Conquerors of Wraeclast"`, `"HC Conquerors of Wraeclast"`, `"Standard"`. Empty = the current challenge league from the trade API's league list. |
| `unit` | auto | Force the headline unit: `"divine"`, `"exalted"` or `"chaos"`. Auto = exalted below 1 divine, divine from 1 divine up. |
| `contact` | none | Appended to the User-Agent (`pricerth/2.0 (PoE2 price checker for Linux; contact: …)`) so API operators can reach you. Recommended. |
| `sources.poe_ninja` | `true` | Use poe.ninja (currency, uniques, exchange rates). |
| `sources.poe2scout` | `true` | Use poe2scout as a fallback for currency and uniques. |
| `ui.close_on_mouse_move` | `true` | Close the overlay once the cursor is more than `close_distance` px away from both where it opened and the overlay window, so the overlay can be inspected with the mouse. Turn it off to keep it open until Esc, **q** or a right-click. |
| `ui.close_distance` | `50` | Pixels the cursor may be away from the opening spot and from the overlay before it closes. |
| `ui.position` | `"cursor"` | `"cursor"` or `"fixed"`. |
| `ui.fixed_x`, `ui.fixed_y` | `0` | Top-left corner for `"fixed"`, in Hyprland's global layout coordinates (as `hyprctl cursorpos` reports them; monitors side by side add up, e.g. x = 2560 is the left edge of a second monitor right of a 2560 px one). Clamped to the monitor. With the Lua example's `move` rule, a fixed overlay opens at the cursor and jumps to its place; drop that rule if you use `"fixed"`. |

### Key mods, trash mods and open slots

Mods have a pricing role:

- **key**: mandatory when comparing. If your item has one, every search requires it (at
  least 90 % of your roll, exact for gem levels) and a listing without it is shown as
  `✗ no key mod` and left out of the price. Built in: `# to Level of all * Skills` (every
  gem-level mod) and `Boots: #% increased Movement Speed`.
- **trash**: worth less than an empty slot. Never searched, ignored by the match %, and a
  listing whose extra mods are trash does not count as better. Built in:
  `#% increased Light Radius`, `Gain # Life per enemy killed`, `Gain # Mana per enemy killed`,
  `# to Stun Threshold`, `#% increased Stun Threshold`, `#% * Attribute Requirements`,
  `# to # Physical Thorns damage`.
- **normal**: everything else.

An empty prefix or suffix counts as `open_slot_value` (default 0.5, half a normal mod; trash
counts 0), so a listing that fills your open slots with trash compares as worse than yours.
Open slots are known when your item was copied with its advanced text (pricerth does that)
and the listing's mods carry tiers.

Patterns are mod texts with numbers written `#` (case-insensitive, a leading `+` ignored);
`*` matches anything, and an optional `Item Class: ` prefix (e.g. `Boots: `, `Rings: `)
limits a pattern to that class. `mods.key` and `mods.trash` add to the built-ins;
`mods.normal` removes a mod from both, e.g. `"normal": ["Gain # Life per enemy killed"]`.
A pattern whose text contains `: ` before any `#` or `*` is read as a class prefix.

## Data sources and etiquette

| Source | Used for |
|---|---|
| pathofexile.com trade2 search + fetch | rares, gear, uniques, gems, waystones |
| pathofexile.com trade2 bulk exchange | currency and other stackables |
| pathofexile.com trade2 data (`/api/trade2/data/…`) | leagues, stat ids, currency ids, item categories (cached on disk) |
| [poe.ninja](https://poe.ninja/poe2) | currency, uniques, divine/exalted/chaos rates |
| [poe2scout](https://poe2scout.com) | fallback for currency and uniques |

pricerth tries to be a good API citizen:

- It sends an honest User-Agent (`pricerth/2.0 (PoE2 price checker for Linux)` plus your
  `contact`).
- It reads the trade API's `X-Rate-Limit-*` and `Retry-After` headers, remembers them across
  checks in `~/.cache/pricerth/ratelimit.json`, waits when a request would exceed a limit and
  refuses with a clear message ("rate limited, retry in 40s") when the wait would be long.
  It never works around the limits. If you hammer the hotkey you will see that message; wait it
  out (GGG's lockouts get longer if you keep going).
- It fetches only the listings it needs and caches results: game data on disk, poe.ninja with
  ETag/`max-age` (about 30 min), identical searches for a few minutes.
- A POESESSID cookie is optional. If you are logged in to pathofexile.com in Chrome/Chromium,
  pricerth reads the cookie from the browser's cookie store and sends it with trade requests.

## Limitations

- Weapons are priced by their mods only (no DPS filters yet), uniques by name and base, and
  waystones by tier and rarity.

## Troubleshooting

- **Nothing happens on the hotkey.** Run `sleep 3; pricerth check` in a terminal and hover an
  item in game within the 3 seconds (pricerth presses Ctrl+C, which would otherwise go to the
  terminal) to see errors, or save the item text to a file and run
  `pricerth check --debug --file item.txt`. Check the bind is loaded
  (`hyprctl binds | grep pricerth`) and that Super+F is not still bound to something else.
- **"no item text on the clipboard after Ctrl+C".** Most often the bind fires on key press:
  make it fire on release (`release = true` in `hyprland.lua`, `bindr` in `hyprland.conf`), as
  in the example configs. Otherwise `ydotoold` is not running or ydotool
  cannot reach its socket: try `ydotool key 29:1 46:1 46:0 29:0` in a terminal with an item
  hovered, then `wl-paste`. Set `YDOTOOL_SOCKET` if your daemon listens somewhere unusual.
  Also make sure the game window has focus and the cursor is on an item.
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

## Developing

```sh
go test ./...                     # offline; recorded API responses live in internal/*/testdata
go run ./cmd/uidemo               # overlay with fake data at the cursor
go run ./cmd/uidemo -scenario unique -x 300 -y 300 -close-after 8s
```

`cmd/uidemo` opens the overlay with a fake item and fake source updates arriving over about
two seconds (one source fails), then a final result. Scenarios: `rare`, `rare-better` (most
listings beat yours), `unique`, `currency` (a cheap stack priced via poe.ninja), `divine`,
`waystone` (a long source note), `noprice`, `nofinal`, `error`; `-slow 5` stretches the timeline to look at the in-between
states; `-listings` starts with the listings expanded and `-unit chaos` (or `exalted`, `divine`) in
that unit; `-png out.png` renders the window content to a PNG after the final result and exits (run it under GTK broadway so nothing opens on the desktop); `-tooltip 2` shows the second listing's hover tooltip inline (no hovering needed); `-close-on-mouse-move` behaves like the real overlay. Find the window with
`hyprctl clients -j` (class `com.pricerth.overlay`) and screenshot it with
`grim -g "X,Y WxH" out.png`.
