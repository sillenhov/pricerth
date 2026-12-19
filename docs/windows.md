# Pricerth on Windows

The Windows x64 build includes a native Win32 overlay, price checking, the craft advisor and the modifier planner. It uses the same item parser, pricing model, craft engine and configuration format as Linux. The executable runs without GTK, a separate Go runtime or a C compiler.

## Installation

Extract the Windows zip. Run **Install.cmd** to install and launch
Pricerth for this account. The installed copy is in
`%LOCALAPPDATA%\Programs\Pricerth`. Use **Pricerth** in the Start
Menu to reopen it. The standalone `pricerth.exe` is also portable.

**Launch at sign-in** starts off. Enable it from **Settings → Setup & search** or run
`.\pricerth.exe startup on`. Use `off` to remove the [Windows startup
entry](https://support.microsoft.com/en-us/windows/configure-startup-applications-in-windows-115a420a-0bff-4a6f-90e0-1934c844e473)
or `status` to inspect it. The launcher starts the installed copy.

To upgrade, quit Pricerth from the tray and run **Install.cmd** from
the new download. To remove it, quit and run **Uninstall.cmd** in the
extracted folder. Settings, drafts and project files stay on disk.
Command-line installation and removal use `.\pricerth.exe install` and
`.\pricerth.exe uninstall` from that folder. Installation from the command
line leaves the listener stopped.

## Use it in the game

1. Start Pricerth from the Start Menu or double-click the portable `pricerth.exe`. Look for the gold **P** icon in the Windows notification area, including hidden icons. Right-click it to open **Settings**, pause or resume listening, install an update or quit. Use `.\pricerth.exe hotkey` to keep a visible console.
2. Run Path of Exile 2 in a window or borderless fullscreen with English item text. Hover an item and press **Ctrl+Shift+F** or [your chosen shortcut](#change-the-shortcut), then release the keys.
3. Read the estimate and use the controls below. Repeat the shortcut without moving the mouse to refresh the same item. A new check replaces the last unpinned popup. Pinned checks and expanded workspaces stay open.

The listener [registers the shortcut globally](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-registerhotkey). If another application already uses the shortcut, the console reports the conflict. The listener checks that the active window title is exactly `Path of Exile 2` before sending **Ctrl+Alt+C**. This replaces the clipboard with the advanced item text. The listener waits for a [fresh clipboard update](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-getclipboardsequencenumber), reads the content once and checks for the English item header. If the copy fails, press the shortcut again. If the game no longer has focus when a check is ready, the listener discards it.

Run the game and Pricerth at the same privilege level. [Windows can block simulated input to an elevated process](https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-sendinput). If the shortcut fails or the window title differs, copy manually with **Ctrl+Alt+C**, then run `.\pricerth.exe check` in PowerShell.

| Control | Action |
| --- | --- |
| **L** | Show listings. Click a listing to expand a comparison where available. |
| **I** | View sources, price drivers and diagnostics. |
| **E**, **C**, **D** | Change the unit to exalted, chaos or divine orbs where rates are available. |
| **S** | Open craft advice. Use the numbered tabs or click a step to see details. |
| **P** | Open the [modifier planner](crafting.md). Type to search, for example `es` or `fire res`. |
| **F** | Open [Filters](pricing.md#adjust-the-search-for-one-item). Set weights, require particular rolls, then click **Apply & reprice**. Reset restores the first check. |
| **F2** | Pin or unpin this popup. A pinned popup survives a new check, mouse movement, timeout, right-click and opening Trade. |
| **F3** | Open the [desktop workspace](overlay.md#desktop-workspace) or return to the popup. Use Settings → Display for large text and Projects for saved crafts. |
| **F4**, **F5**, **F6** | Open Items, Watch or Projects. Choose different pages in Settings → Display. |
| **O** | Open the item's trade search in the default browser. |
| **Esc**, **Q**, **×** | Close a compact popup. Right-click also closes it when unpinned. Esc in a workspace returns to the popup. Use × to close a workspace. In Plan, Esc backs out of the tier menu, search and Plan in turn. Letter keys enter search text while Plan is open. |

In **Plan**, use **Keep** to lock an existing roll, **Remove** to require it gone, and **Add** to target a modifier. Fractured modifiers are locked. Choose **Min tier** to set a minimum roll. **T2+** accepts T2 or T1. Repeat a selected action to clear it. Scroll over the routes, prefixes or suffixes separately. Use **Highest chance** to compare the best odds for a single item with the lowest average cost per success. Click the outcome you rolled to follow a branch. The chosen steps and their costs stay visible. Use **Back** to revisit a choice or **Start over** to keep the goals and clear the path. Currency estimates exclude replacement items. Recheck after each craft.

**Forgemark** appears separately where available. Using the Reforging Bench locks the new roll even on a miss. The planner uses ordinary modifier weights to approximate chances because the bench odds are unknown.

Open **Craft → Simulate** to [practice on a copy](crafting.md#practice-on-a-copy).
Drag a tile onto the item or select it and press **Enter**. Keys **1** through **9**
select the first nine tiles outside text fields. Use **Edit mods** to set a roll
directly. From Home choose **Craft** to start with a blank base.

## Runeshape Combinations

Install Tesseract with English data in `%ProgramFiles%\Tesseract-OCR`
or put `tesseract.exe` on your PATH and restart the applet.
Use a windowed or borderless game with the English interface.
Open **Runeshape Combinations** to see
[reward values](../README.md#runeshape-combinations) automatically.
For a named skill or support, hover the badge beside the reward and press
**Ctrl+Shift+F** or your configured price shortcut. The estimate appears
in the badge with **≈**. This check leaves the clipboard alone.
Close the panel or switch out of the game to clear them. The applet
detects the panel again when you return.

**Ctrl+F** optionally hides and restores prices. If that is also
your configured item shortcut, automatic detection still works and
your item check takes priority. Choose another item shortcut such as
**Ctrl+Shift+F** to use the manual toggle too.

## Keep checks in one window

Right-click the tray icon and choose **Price check window**. Drag its
title to the spot you want. Return to the game and use your usual
shortcut. The next item replaces the previous one in that window.
Choose the tray action again to bring it back. Close the live window
with **×** to return to popups. **F2** pins a separate copy of the
displayed item and **F3** opens an independent workspace.

## Keep several items open

The Windows listener runs the checks and workspace windows in one process. Press **F2** for a compact price to compare later or **F3** to keep a full workspace, including the active page and planner. Drag a pinned popup by its title. Repeat on as many items as needed.

- Select **Hide** to put a pinned check or workspace away. It keeps its state. A new check also hides a window if it has focus or covers the pointer. Other pinned items and workspaces stay visible.
- Right-click the tray icon and choose an item under **Workspaces and pinned checks** to bring it back. **Hide all windows** cancels a pending request, closes the temporary popup and hides pinned checks and workspaces.
- Choose **Workbench home and watches** to see saved projects and open windows without copying an item. Select a window to resume it. **Esc** hides Home. To work on an actual item, check it in the game first.
- **Watch** shows saved [price alerts](pricing.md#price-alerts). Active material watches refresh about once an hour. If Windows suppresses a tray notification you can still see the alert here.
- **Quit** closes every window, including hidden ones. Open **Items** to [resume a saved draft](overlay.md#resume-a-draft). Use **Track this craft** to record actual spending.

If the tray is unavailable, the console stays open and the Hide controls are disabled. The standalone command-line check has a separate window and lifetime.

## Test the shortcut

Open **Home → Shortcut setup** in the resident app. The running listener
shows the current binding, including a one-session override. Choose
**Test price shortcut** and press it once within 15 seconds. The test
consumes one press before looking for a game window. If paused, resume
the listener first. Use **Try the offline Tiara** or run `.\pricerth.exe practice`
to try the planner with fictional prices.

## Change the shortcut

Right-click **P → Settings**, enter a shortcut such as **Ctrl+Shift+P**
and select **Save**. It works immediately. A conflict or failed save
leaves the previous binding in place. Pause releases the keys so another
application can use them. Resume registers the shortcut again.
The mouse dismissal setting applies to new checks. Use F3 → Settings → Display
in a popup for workspace size and text controls.

Quit the existing listener first if you prefer the command line.
To try **Ctrl+Shift+P** for
one session, run this from the folder containing the executable in PowerShell.

```powershell
.\pricerth.exe hotkey Ctrl+Shift+P
```

For a permanent change by hand, open `%APPDATA%\pricerth\config.json`. Add
`"windows_hotkey": "Ctrl+Shift+P"` to the existing `ui` object. If you have
no configuration yet, create the folder and use this file.

```json
{
  "ui": { "windows_hotkey": "Ctrl+Shift+P" }
}
```

Restart the listener after editing JSON. Hover over the P icon to see the active binding.
A command-line choice takes priority for that run. Removing the setting
restores **Ctrl+Shift+F**.

Use **Ctrl**, **Alt** and **Shift** in any order, followed by one letter,
digit or function key from **F1** through **F11**. Letters and digits need
Ctrl or Alt. **F2** and **F3** need a modifier so you can still pin and
expand the popup. **Ctrl+Alt+C** is reserved for copying. Choose a
combination you do not use in other apps, because the shortcut stays
registered while the listener runs. Linux users change the
[Hyprland binding](../README.md#hyprland-setup) instead.

## Windows updates

Use **Check and install update** to install the latest eligible release.
To run this automatically at listener startup, open **Settings**, enable
**Check and install updates when Pricerth starts** and save. This writes
`ui.auto_update`, which defaults to false. Automatic checks run in the
background. They contact GitHub with no game credentials or item text.
A push to the repository alone does not publish an update.

The updater trusts releases published by the maintainers of
[sillenhov/pricerth](https://github.com/sillenhov/pricerth/releases).
It accepts stable [immutable releases](https://docs.github.com/en/code-security/supply-chain-security/understanding-your-software-supply-chain/immutable-releases)
tagged `vX.Y.Z`. It checks the [GitHub asset](https://docs.github.com/en/rest/releases/assets#get-a-release-asset)
size and SHA-256 digest and checks the [Go binary metadata](https://pkg.go.dev/debug/buildinfo)
against the tagged commit, platform and project. The installed and
incoming executables must be clean Windows x64 Git builds. Older or
same-time commits are skipped. These checks rely on GitHub and the
repository maintainers. There is no separate publisher signature.

Keep Pricerth in a writable folder. Windows [replaces the executable](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-replacefilew)
and saves the old version beside it as `pricerth.exe.before-<revision>.exe`.
Quit and reopen the listener after an update. To roll back, quit it, keep
a copy of the newer file and restore the backup under the original name.
Turn off automatic updates if you want to keep using the earlier version.

## Configuration and command line

- **F3 → Settings** and applet **Home → Settings** include price units, craft budgets and data retention. Use **Data** to prune or clear [local prices](pricing.md#local-estimate-history) or remove cached trade responses and the last Profit Maker scan.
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

For maintainers, `just windows-asset` checks a clean Git build and
prepares `dist/pricerth-windows-amd64.exe`. Attach this file to a draft
GitHub release at that exact commit before publishing it with release
immutability enabled. The task only prepares a local file.

Without `just`, use this PowerShell command on Windows x64.

```powershell
go build -trimpath -o dist/windows-amd64/pricerth.exe .
```

Cross-compile from Linux with the following command.

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o dist/windows-amd64/pricerth.exe .
```

Run `just windows-installer` for a folder containing the executable and both setup scripts. Run `just windows-check` to build and vet the Windows target. On Windows it also runs the test suite. On Linux it compiles the Windows test binaries into `dist/windows-tests/`. Use `just test` for the host suite, `just race` for the host race detector with a C compiler, or `just demo` to see sample craft advice. For an offline example of the planner with illustrative costs, run the following command.

```powershell
go run ./cmd/uidemo -scenario targets -goals "es;-light res;energy shield life@1;maximum energy shield@1"
```

The Windows build was exercised in an isolated Wine environment with a simulated game window. Native Windows and a live Windows game session remain unverified. See the [embedded crafting engine notice](../internal/htc/NOTICE.md) before distributing builds.
