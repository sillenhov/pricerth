# Pricerth on Windows

The Windows x64 build includes a native Win32 overlay, price checking, the craft advisor and the modifier planner. It uses the same item parser, pricing model, craft engine and configuration format as Linux. The executable runs without GTK, a separate Go runtime or a C compiler.

## Use it in the game

1. Double-click `pricerth.exe` or run `.\pricerth.exe hotkey`. Leave its console open. Close it to stop listening.
2. Run Path of Exile 2 in a window or borderless fullscreen with English item text. Hover an item and press **Ctrl+Shift+F** or [your chosen shortcut](#change-the-shortcut), then release the keys.
3. Read the estimate and use the controls below. Repeat the shortcut without moving the mouse to refresh the same item. A new check closes the previous overlay first.

The listener [registers the shortcut globally](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-registerhotkey). If another application already uses the shortcut, the console reports the conflict. The listener checks that the active window title is exactly `Path of Exile 2` before sending **Ctrl+Alt+C**. This replaces the clipboard with the advanced item text. The listener requires a [fresh clipboard update](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getclipboardsequencenumber) and the English item header before pricing.

Run the game and Pricerth at the same privilege level. [Windows can block simulated input to an elevated process](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-sendinput). If the shortcut fails or the window title differs, copy manually with **Ctrl+Alt+C**, then run `.\pricerth.exe check` in PowerShell.

| Control | Action |
| --- | --- |
| **L** | Show listings. Click a listing to expand a comparison where available. |
| **I** | View sources, price drivers and diagnostics. |
| **E**, **C**, **D** | Change the unit to exalted, chaos or divine orbs where rates are available. |
| **S** | Open craft advice. Use the numbered tabs or click a step to see details. |
| **P** | Open the [modifier planner](crafting.md). Type to search, for example `es` or `fire res`. |
| **F** | Open [Filters](pricing.md#adjust-the-search-for-one-item). Set weights, require particular rolls, then click **Apply & reprice**. Reset restores the first check. |
| **F2** | Pin or unpin this popup. Pin prevents movement, timeout, right-click and opening Trade from closing it. The next item check still replaces it. |
| **F3** | Open the [desktop workspace](overlay.md#desktop-workspace) or return to the popup. Use Display for large text and Projects for saved crafts. |
| **O** | Open the item's trade search in the default browser. |
| **Esc**, **Q**, **×** | Close the overlay. Right-click also closes it when unpinned. In Plan, Esc backs out of the tier menu, search and Plan in turn. Letter keys enter search text while Plan is open. |

In **Plan**, use **Keep** to lock an existing roll, **Remove** to require it gone, and **Add** to target a modifier. Fractured modifiers are locked. Choose **Min tier** to set a minimum roll. **T2+** accepts T2 or T1. Repeat a selected action to clear it. Scroll over the routes, prefixes or suffixes separately. Use **Highest chance** to compare the best odds for a single item with the lowest average cost per success. Click the outcome you rolled to follow a branch. The chosen steps and their costs stay visible. Use **Back** to revisit a choice or **Start over** to keep the goals and clear the path. Currency estimates exclude replacement items. Recheck after each craft.

**Forgemark** appears separately where available. Using the Reforging Bench locks the new roll even on a miss. The planner uses ordinary modifier weights to approximate chances because the bench odds are unknown.

## Change the shortcut

Close the existing listener console first. To try **Ctrl+Shift+P** for
one session, run this from the folder containing the executable in PowerShell.

```powershell
.\pricerth.exe hotkey Ctrl+Shift+P
```

For a permanent change, open `%APPDATA%\pricerth\config.json`. Add
`"windows_hotkey": "Ctrl+Shift+P"` to the existing `ui` object. If you have
no configuration yet, create the folder and use this file.

```json
{
  "ui": { "windows_hotkey": "Ctrl+Shift+P" }
}
```

Double-click `pricerth.exe` again. The console shows the active shortcut.
A command-line choice takes priority for that run. Removing the setting
restores **Ctrl+Shift+F**.

Use **Ctrl**, **Alt** and **Shift** in any order, followed by one letter,
digit or function key from **F1** through **F11**. Letters and digits need
Ctrl or Alt. **F2** and **F3** need a modifier so you can still pin and
expand the popup. **Ctrl+Alt+C** is reserved for copying. Choose a
combination you do not use in other apps, because the shortcut stays
registered while the listener runs. Linux users change the
[Hyprland binding](../README.md#hyprland-setup) instead.

## Configuration and command line

- The [shared configuration](../README.md#configuration) lives at `%APPDATA%\pricerth\config.json`. Cache and local estimate history live under `%LOCALAPPDATA%\pricerth`. Run `.\pricerth.exe --help` to see the resolved paths.
- Windows does not read browser profiles. The optional process environment variable `PRICERTH_POESESSID` accepts a 32-character lowercase hexadecimal session ID. Treat it as a secret. Leave it unset for anonymous requests.
- A plain `check` reads the current Unicode clipboard. A file or standard input bypasses the clipboard. Clipboard text and standard input have a 1 MiB limit. The GTK screenshot option is Linux-only.

```powershell
.\pricerth.exe check --file .\item.txt
.\pricerth.exe check --debug --crafts --file .\item.txt
.\pricerth.exe check --json --no-history --file .\item.txt
.\pricerth.exe check --dry-run --file .\item.txt
```

## Build and test

Use Go 1.26 or newer. From the repository root on Linux or Windows, run `just windows`. The output is **`dist/windows-amd64/pricerth.exe`**. The first build needs access to the Go modules in `go.mod`.

Without `just`, use this PowerShell command on Windows x64.

```powershell
go build -trimpath -o dist/windows-amd64/pricerth.exe .
```

Cross-compile from Linux with the following command.

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o dist/windows-amd64/pricerth.exe .
```

Run `just windows-check` to build and vet the Windows target. On Windows it also runs the test suite. On Linux it compiles the Windows test binaries into `dist/windows-tests/`. Use `just test` for the host suite, `just race` for the host race detector with a C compiler, or `just demo` to see sample craft advice. For an offline example of the planner with illustrative costs, run the following command.

```powershell
go run ./cmd/uidemo -scenario targets -goals "es;-light res;energy shield life@1;maximum energy shield@1"
```

The Windows build was exercised in an isolated Wine environment with a simulated game window. Native Windows and a live Windows game session remain unverified. See the [embedded crafting engine notice](../internal/htc/NOTICE.md) before distributing builds.
