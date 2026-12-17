# Local packages

Run `just package` from a clean Linux x64 checkout with the normal build
dependencies, Bash, GNU tar, gzip, zip, unzip and GNU coreutils. This builds
the Linux overlay and Windows x64 executable. It runs the Windows updater
fixture and checks both binaries against the Git revision. If your Go
distribution stores its licence outside GOROOT or the Arch Linux licence
directory, point `GO_LICENSE_FILE` at that file.

Packages go under `dist/packages/dev-<short-commit>/`. An existing stable
`vX.Y.Z` tag on that commit supplies the version instead. The command leaves
existing artifacts intact if their contents differ.

| File | Contents |
| --- | --- |
| `*-linux-amd64.tar.gz` | Linux overlay, Hyprland examples, docs and notices |
| `*-windows-amd64.zip` | Windows overlay, per-user install and uninstall scripts, docs and notices |
| `pricerth-windows-amd64.exe` | Identical standalone executable for the [Windows updater](windows.md) |
| `*-source.tar.gz` | Git snapshot, Go dependencies and the pinned upstream crafting engine source archive |
| `SHA256SUMS` | SHA-256 digests for all four files |

Run `sha256sum -c SHA256SUMS` in the output directory to check the files.
The Linux archive needs the [runtime dependencies](../README.md#linux-requirements)
on the target system. PoB2 remains an optional, separate installation.

The packaging script reads the engine commit from
`internal/htc/UPSTREAM.json`. Set `HTC_UPSTREAM_SRC` to an existing Git
repository containing that commit to use local sources. Otherwise it fetches
that commit from the upstream repository. A populated Go module cache is
also needed for offline use. The project source archive includes the
generated engine so rebuilding Pricerth from source requires no Node tooling.

## Before publishing

Packaging creates local files only. Review the project licence, upstream
[engine notice](../internal/htc/NOTICE.md), dependency notices and source
bundle before distributing a build. No project licence is selected by this
script. See [Windows release checks](windows.md) for the separate updater
requirements. A local development package does not publish an update.
