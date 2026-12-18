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
click_control 985 78
assert_screen 'Workspace page ' 'Workspace page Settings'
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
# A pinned title moves the window. An unpinned one leaves the popup in
# place. Use the actual window geometry so this covers native GTK input.
popup_x() {
    xdotool getwindowgeometry --shell "$win" | awk -F= '/^X=/{print $2}'
}
drag_title() {
    xdotool mousemove --window "$win" 105 29 mousedown 1 sleep .08 \
        mousemove_relative 24 6 sleep .08 mousemove_relative 80 20 sleep .08 mouseup 1
    sleep .2
}
start_x=$(popup_x)
drag_title
test "$(popup_x)" = "$start_x"
xdotool key F2
sleep .15
drag_title
test "$(popup_x)" -gt "$start_x"
snapshot pinned
kill "$pid"
wait "$pid" || true
unset pid

# Dropping outside the item must not consume an action. A valid drop,
# Undo, and a keyboard application should each change the frame exactly once.
start_example bench -scenario targets -workspace Plan -slow 0.1
find_page simulate Simulate
wait_bench() {
    for _ in {1..100}; do
        if grep -F 'Bench frame ' "$log" | tail -1 | grep -Eq "frame $1 choices [1-9]"; then sleep .25; return; fi
        sleep .08
    done
    tail -12 "$log" >&2
    exit 1
}
drag_regal() {
    xdotool mousemove --window "$win" 105 317 mousedown 1 sleep .12 \
        mousemove_relative 22 12 sleep .12 mousemove --window "$win" "$1" "$2" sleep .12 mouseup 1
    sleep .35
}
wait_bench 0
snapshot bench
drag_regal 215 525
wait_bench 0
drag_regal 739 205
wait_bench 1
snapshot rolled
click_control 642 369
wait_bench 0
xdotool key 1 Return
wait_bench 2  # A second branch from the starting item.
click_control 272 181
assert_screen 'Bench frame ' 'editing true'
snapshot edit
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
kill "$pid"
wait "$pid" || true
unset pid
start_example scaled-tiara -scenario targets -workspace Plan -slow 0.1
snapshot scaled-plan
geometry=$(xdotool getwindowgeometry --shell "$win")
width=$(awk -F= '/^WIDTH=/{print $2}' <<<"$geometry")
height=$(awk -F= '/^HEIGHT=/{print $2}' <<<"$geometry")
(( width <= 1680 && height <= 1050 ))
find_page simulate Simulate
wait_bench 0
snapshot scaled-bench
geometry=$(xdotool getwindowgeometry --shell "$win")
width=$(awk -F= '/^WIDTH=/{print $2}' <<<"$geometry")
height=$(awk -F= '/^HEIGHT=/{print $2}' <<<"$geometry")
(( width <= 1680 && height <= 1050 ))
xdotool key 1 Return
wait_bench 1
snapshot scaled-rolled
echo "Desktop journeys passed"
JOURNEY
