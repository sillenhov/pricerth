set windows-shell := ["powershell.exe", "-NoLogo", "-NoProfile", "-Command"]

# List build and test commands.
default:
    @just --list

# Build the native Linux overlay with GTK.
[linux]
build:
    go build -o dist/pricerth .

# Build the native Windows overlay.
[windows]
build: windows

# Build the standalone Windows x64 executable.
[unix]
windows:
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -o dist/windows-amd64/pricerth.exe .

# Build the standalone Windows x64 executable.
[windows]
windows:
    $env:CGO_ENABLED='0'; $env:GOOS='windows'; $env:GOARCH='amd64'; go build -trimpath -o dist/windows-amd64/pricerth.exe .

# Build the Windows installer folder. Keep all three files together.
[unix]
windows-installer: windows
    cp scripts/Install.cmd scripts/Uninstall.cmd dist/windows-amd64/

[windows]
windows-installer: windows
    Copy-Item scripts/Install.cmd,scripts/Uninstall.cmd -Destination dist/windows-amd64/

# Build every Windows package and test binary without executing them.
[unix]
windows-check: windows
    mkdir -p dist/windows-tests
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go test -c -o dist/windows-tests/ ./...
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go vet ./...

# Run the Windows suite and static checks.
[windows]
windows-check: windows test vet

# Run the test suite on this host.
test:
    go test ./...

# Run static checks on this host.
vet:
    go vet ./...

# Check for data races on this host (requires a C compiler).
race:
    go test -race -timeout 40m ./...

# Run an offline example with the craft advisor open.
demo:
    go run ./cmd/uidemo -scenario crafts -crafts

# Plan two T1 Energy Shield additions and a removal on a locked Magic tiara offline.
plan:
    go run ./cmd/uidemo -scenario targets -goals "es;-light res;energy shield life@1;maximum energy shield@1"

# Explore the expanded planner with a sample helmet and offline prices.
workspace:
    go run ./cmd/uidemo -scenario targets -workspace Plan -goals "es;-light res;energy shield life@1;maximum energy shield@1"

# Install and test the optional local character calculation engine.
[linux]
pob2:
    sh scripts/pob2.sh

# Prepare the standalone executable for an immutable GitHub release.
[unix]
windows-asset: windows-check
    @git rev-parse --verify HEAD >/dev/null && test -z "$(git status --porcelain)" || { echo "Use a clean checkout for release builds." >&2; exit 1; }
    PRICERTH_WINDOWS_UPDATER_FIXTURE="$PWD/dist/windows-amd64/pricerth.exe" go test -count=1 -run '^TestRedirectAndBuild$' ./internal/release
    cp dist/windows-amd64/pricerth.exe dist/pricerth-windows-amd64.exe

# Prepare the standalone executable for an immutable GitHub release.
[windows]
windows-asset: windows-check
    $state = git status --porcelain; if ($LASTEXITCODE -ne 0 -or $state) { throw 'Use a clean checkout for release builds.' }
    $env:PRICERTH_WINDOWS_UPDATER_FIXTURE=(Resolve-Path dist/windows-amd64/pricerth.exe).Path; go test -count=1 -run '^TestRedirectAndBuild$' ./internal/release
    Copy-Item dist/windows-amd64/pricerth.exe dist/pricerth-windows-amd64.exe

# Assemble and verify Linux and Windows x64 archives, source and checksums locally.
[linux]
package:
    bash scripts/package.sh

# Run the resident tray app on the current desktop.
[linux]
applet: build
    dist/pricerth applet

# Run the native Windows tray listener.
[windows]
applet: windows
    dist/windows-amd64/pricerth.exe hotkey

# Click through the GTK workspace with synthetic prices on a private X display.
[linux]
desktop-check:
    scripts/check-desktop.sh
