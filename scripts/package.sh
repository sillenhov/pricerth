#!/usr/bin/env bash
# Build local artifacts from a single clean commit. This script never tags,
# uploads or publishes. See docs/packaging.md.
set -euo pipefail
export LC_ALL=C TZ=UTC GOWORK=off
umask 022
cd "$(dirname "$0")/.."

die() { echo "$*" >&2; exit 1; }
clean() {
    local state
    state=$(git status --porcelain --untracked-files=normal)
    [[ -z "$state" && "$(git rev-parse HEAD)" == "$commit" ]] || die 'Use a clean checkout at one revision for packaging.'
}
commit=$(git rev-parse --verify HEAD)
clean
[[ $(go env GOOS) == linux && $(go env GOARCH) == amd64 ]] || die 'Run packaging on Linux x64.'
version="dev-${commit:0:12}"
while read -r tag; do
    if [[ $tag =~ ^v[0-9]{1,6}\.[0-9]{1,6}\.[0-9]{1,6}$ ]]; then
        [[ $version == dev-* ]] || die 'HEAD has multiple stable version tags.'
        version=$tag
    fi
done < <(git tag --points-at "$commit")
epoch=$(git show -s --format=%ct "$commit")
mkdir -p dist/packages
tmp=$(mktemp -d "$PWD/dist/packages/.package.XXXXXXXX")
trap 'rm -rf -- "$tmp"' EXIT
base="pricerth-$version"
out="$tmp/artifacts"
mkdir "$out"

# Keep the raw updater asset byte-identical to the executable in the zip.
just windows-asset
win=pricerth-windows-amd64.exe
cp "dist/$win" "$out/"
go build -trimpath -o "$tmp/pricerth" .
verify_build() {
    local metadata
    metadata=$(go version -m "$1")
    for setting in "GOOS=$2" GOARCH=amd64 vcs=git "vcs.revision=$commit" vcs.modified=false; do
        grep -Fqx $'\tbuild\t'"$setting" <<<"$metadata" || die "Unexpected executable metadata in $1 ($setting)."
    done
}
verify_build "$tmp/pricerth" linux
verify_build "$out/$win" windows
printf '%s\n%s\n' "$version" "$commit" >"$tmp/VERSION"

src="$tmp/$base-source"
mkdir "$src"
git archive "$commit" | tar -xf - -C "$src"
cp "$tmp/VERSION" "$src/"
go mod vendor -o "$src/vendor"

# Archive the exact upstream TypeScript and data alongside the generated
# engine. No upstream scripts or checkout hooks are run.
pin=$(sed -n 's/^ *"commit": "\([a-f0-9]*\)".*/\1/p' "$src/internal/htc/UPSTREAM.json")
[[ $pin =~ ^[0-9a-f]{40}$ ]] || die 'Invalid engine revision.'
repo="${HTC_UPSTREAM_SRC:-}"
if [[ -z $repo ]]; then
    repo="$tmp/upstream.git"
    git init --quiet --bare "$repo"
    git -C "$repo" fetch --quiet --no-tags --depth=1 https://github.com/Dboire9/POE2_HTC.git "$pin"
fi
[[ $(git -C "$repo" rev-parse --verify "$pin^{commit}") == "$pin" ]] || die 'Missing engine source.'
git -C "$repo" archive --prefix=POE2_HTC/ "$pin" | gzip -n >"$src/POE2_HTC-$pin.tar.gz"
tar -xOzf "$src/POE2_HTC-$pin.tar.gz" POE2_HTC/LICENSE | cmp - "$src/internal/htc/LICENSE"

# Copy only tracked documentation and notices from the exact source tree.
common="$tmp/common"
mkdir -p "$common/notices"
(
    cd "$src"
    cp --parents VERSION README.md docs/*.md internal/htc/{LICENSE,NOTICE.md,UPSTREAM.json} internal/ui/fonts/OFL-*.txt "$common"
    if [[ -f LICENSE ]]; then cp LICENSE "$common/"; fi
    find vendor -type f \( -iname 'license*' -o -iname 'notice*' -o -iname 'copying*' \) -exec cp --parents -t "$common/notices" -- {} +
)
go_license="${GO_LICENSE_FILE:-$(go env GOROOT)/LICENSE}"
if [[ -z ${GO_LICENSE_FILE:-} && ! -f $go_license ]]; then
    go_license=/usr/share/licenses/go/LICENSE
fi
[[ -f $go_license ]] || die 'Set GO_LICENSE_FILE to the licence shipped with your Go toolchain.'
cp "$go_license" "$common/notices/Go-LICENSE"
linux="$base-linux-amd64"
windows="$base-windows-amd64"
cp -R "$common" "$tmp/$linux"
cp -R "$common" "$tmp/$windows"
cp "$src"/hyprland.*.example "$tmp/$linux/"
cp "$tmp/pricerth" "$tmp/$linux/"
cp "$out/$win" "$tmp/$windows/pricerth.exe"
cp "$src"/scripts/{Install,Uninstall}.cmd "$tmp/$windows/"

cd "$tmp"
for name in "$linux" "$base-source"; do
    tar --sort=name --owner=0 --group=0 --numeric-owner --mtime="@$epoch" -cf - "$name" | gzip -n >"$out/$name.tar.gz"
    tar -tzf "$out/$name.tar.gz" >/dev/null
done
find "$windows" -exec touch -d "@$epoch" {} +
find "$windows" -type f | sort | zip -q -X "$out/$windows.zip" -@
unzip -tq "$out/$windows.zip"
for cmd in Install Uninstall; do
    unzip -p "$out/$windows.zip" "$windows/$cmd.cmd" | cmp - "$src/scripts/$cmd.cmd"
done
unzip -p "$out/$windows.zip" "$windows/pricerth.exe" | cmp - "$out/$win"
tar -xOzf "$out/$linux.tar.gz" "$linux/pricerth" | cmp - "$tmp/pricerth"
(
    cd "$out"
    sha256sum -- *.tar.gz *.zip "$win" >SHA256SUMS
    sha256sum -c SHA256SUMS
)
cd - >/dev/null
clean
dest="dist/packages/$version"
if [[ -e "$dest" ]]; then
    cmp -s "$out/SHA256SUMS" "$dest/SHA256SUMS" || die "Different files already exist in $dest."
    ( cd "$dest" && sha256sum -c SHA256SUMS )
else
    mv -T "$out" "$dest"
fi
echo "Verified $dest at $commit"
