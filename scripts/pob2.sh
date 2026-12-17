#!/bin/sh
set -eu
umask 077
root="${XDG_DATA_HOME:-$HOME/.local/share}/pricerth"
target="$root/pob2"
if [ -e "$target" ]; then
    echo "An engine already exists at $target. Move it first to change versions." >&2
    exit 1
fi
command -v luajit >/dev/null
command -v pkg-config >/dev/null
mkdir -p "$root"
work=$(mktemp -d "$root/.pob.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
checkout() {
    git init --quiet "$work/$1"
    git -C "$work/$1" fetch --quiet --depth=1 "https://github.com/$2.git" "$3"
    git -C "$work/$1" checkout --quiet --detach "$3"
}
checkout engine PathOfBuildingCommunity/PathOfBuilding-PoE2 01b8050f86f9bb5ec4680b0e27106b343ed95b48
checkout utf8 starwing/luautf8 1bb70d45208d4033dcc75efee968be70534dd3ab
cc -O2 -shared -fPIC $(pkg-config --cflags luajit) "$work/utf8/lutf8lib.c" -o "$work/engine/src/lua-utf8.so"
cp "$work/utf8/LICENSE" "$work/engine/lua-utf8-LICENSE"
PRICERTH_POB2="$work/engine/src" PRICERTH_POB_TEST=1 go test -count=1 -run '^TestCalculatedSwap$' ./internal/character
mv -T "$work/engine" "$target"
printf 'Installed local PoB2 at %s\n' "$target"
