#!/usr/bin/env bash
# Run only synthetic examples with a private X display, session bus and home.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
for dependency in Xvfb xauth mcookie dbus-run-session xdotool import; do
    command -v "$dependency" >/dev/null || { echo "Missing $dependency" >&2; exit 1; }
done
report=$(mktemp -d)
echo "Desktop test report in $report"
go build -o "$report/uidemo" ./cmd/uidemo
unset WAYLAND_DISPLAY DISPLAY HYPRLAND_INSTANCE_SIGNATURE
export HOME=$report XDG_CACHE_HOME=$report/cache XDG_CONFIG_HOME=$report/config XDG_RUNTIME_DIR=$report
export GDK_BACKEND=x11 GSK_RENDERER=cairo GTK_A11Y=none XAUTHORITY=$report/.auth
export GDK_SCALE=1
export DISPLAY=:$((3000 + RANDOM % 20000))
touch "$XAUTHORITY"
xauth add "$DISPLAY" . "$(mcookie)"
Xvfb "$DISPLAY" -screen 0 1680x1050x24 -nolisten tcp -auth "$XAUTHORITY" >"$report/display.log" 2>&1 &
server=$!
trap 'kill "$server" 2>/dev/null || true; wait "$server" || true' EXIT
sleep .25
kill -0 "$server"
dbus-run-session -- bash -eu -o pipefail <<'JOURNEY'
trap 'if [[ -n ${pid:-} ]]; then kill "$pid" 2>/dev/null || true; fi' EXIT
start_example() {
    log="$HOME/$1.log"
    shift
    "$HOME/uidemo" -debug -scenario bramble -projects "$HOME/projects" "$@" >"$log" 2>&1 &
    pid=$!
    for _ in {1..100}; do
        win=$(xdotool search --onlyvisible --pid "$pid" 2>/dev/null | tail -1 || true)
        [[ -z "$win" ]] || break
        sleep .05
    done
    test -n "$win"
    # The first mapped surface can still be the compact checking view.
    # Wait until the workspace resize has reached X before sending keys.
    for _ in {1..100}; do
        width=$(xdotool getwindowgeometry --shell "$win" | awk -F= '/^WIDTH=/{print $2}')
        (( width < 800 * ${GDK_SCALE:-1} )) || break
        sleep .05
    done
    (( width >= 800 * ${GDK_SCALE:-1} ))
    xdotool windowfocus --sync "$win"
    sleep .25
}
assert_screen() {
    local pattern=$1 expected=$2
    for _ in {1..55}; do
        if grep -F "$pattern" "$log" | tail -1 | grep -Fq "$expected"; then return; fi
        sleep .08
    done
    tail -15 "$log" >&2
    echo "Expected $expected" >&2
    exit 1
}
click_control() {
    xdotool mousemove --window "$win" "$1" "$2" click 1
    sleep .18
}
snapshot() {
    sleep .12
    import -window "$win" "$HOME/$1.png"
}
find_page() {
    xdotool windowfocus --sync "$win"
    xdotool key F1
    assert_screen 'Workspace page ' 'Workspace page Find'
    xdotool type --delay 35 "$1"
    xdotool key Return
    assert_screen 'Workspace page ' "Workspace page $2"
    sleep .15
}
start_example normal -workspace Valuation -slow 0.1
assert_screen 'Workspace page ' 'Workspace page Valuation'
snapshot price
# Deliberately click the visible Settings tab. F1 could hide a misrouted click.
click_control 560 78
assert_screen 'Workspace page ' 'Workspace page Settings'
click_control 85 134
assert_screen 'Settings tab ' 'Settings tab Setup'
xdotool type --delay 90 backup
assert_screen 'Settings tab ' 'search length 6'
snapshot search
xdotool key Return
assert_screen 'Settings tab ' 'Settings tab Data tool Backup'
snapshot backup
find_page filters Filters
click_control 91 318
assert_screen 'Filters draft ' 'draft true preview false active false'
click_control 755 229
assert_screen 'Filters draft ' 'draft true preview true active false'
snapshot preview
find_page listings Listings
find_page filters Filters
assert_screen 'Filters draft ' 'draft true preview true active false'
xdotool key F3
sleep .3
snapshot compact
kill "$pid"
wait "$pid" || true
unset pid

# A 2x monitor gives the workspace only 840 by 525 logical pixels.
mkdir -p "$HOME/projects"
echo '{"Version":1,"Width":940,"Height":640,"Large":true}' >"$HOME/projects/display.json"
export GDK_SCALE=2
start_example narrow -workspace Valuation -slow 0.1
assert_screen 'Workspace page ' 'Workspace page Valuation'
find_page settings Settings
snapshot scaled
geometry=$(xdotool getwindowgeometry --shell "$win")
width=$(awk -F= '/^WIDTH=/{print $2}' <<<"$geometry")
height=$(awk -F= '/^HEIGHT=/{print $2}' <<<"$geometry")
echo "Scaled window ${width}x${height}"
(( width <= 1680 && height <= 1050 && width > 800 && height > 400 ))
find_page filters Filters
snapshot scaled-search
assert_screen "Workspace page " "Workspace page Filters"
echo "Desktop journeys passed"
JOURNEY
