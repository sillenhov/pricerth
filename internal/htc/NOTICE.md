# internal/htc — notice

This package runs the crafting engine of **POE2 How To Craft** (https://github.com/Dboire9/POE2_HTC)
inside pricerth.

## What is upstream's

Licensed under the **GNU Affero General Public License v3.0** (the text is in `LICENSE`, copied from
upstream). Built from commit `9ff1ada19e035e4a93675ce6bd92e908933b7481` (2026-12-16), game patch
1.0.0; `UPSTREAM.json` records the commit, the esbuild version and the sha256 of every generated file.

- `engine.js` — upstream's TypeScript engine, bundled unmodified by esbuild from the re-exports in
  `tools/htc/entry.ts` (no code of pricerth's is in it).
- `data/mods.json.gz`, `data/base_items.json.gz`, `data/essences.json.gz` — upstream's
  `data/patches/1.0.0/*.json`, gzipped unchanged.
- `LICENSE` — upstream's licence file.

Nothing generated may be edited by hand. Anything wrong in it is reported upstream, not patched here.

## What is pricerth's

- `glue.js` — the JavaScript that calls the engine and returns JSON to Go.
- `*.go` — the Go API, the interpreter host (goja), and the checks every outcome table must pass.
- `tools/htc/build.sh`, `tools/htc/entry.ts`, `tools/htc/golden.mjs` — the build and the golden run.
- `testdata/items/*.txt` — item copies from pricerth's own test sets (game copies and third-party
  copies already in `internal/parser/testdata`, and real items from a trade-listing sample). The five
  `crossbow_*_core.txt` are trade listings written out as advanced copies by pricerth's tuning
  scripts, not copied in game: every sample item with `Forged by the Passion of Aldur`. Two items
  are derived in the tests rather than copied, and say so where they are made: a plain copy of
  `ring_dire_nail.txt` (headers removed, implicit lines marked) and a Magic ring built from its
  modifiers.
- `testdata/items/body_dread_pelt.txt` — a body armour copied in game (Ctrl+Alt+C), whose
  "Crusader's" hybrid prints its lines in another order than the data's text.
- `testdata/corpus/rares-1.0.txt.gz` — 530 real rare items of patch 1.0: trade listings converted
  to advanced copies by pricerth's tuning scripts. Item text only — no seller, account, listing id,
  price or search — each item after a line `=== <class>/<index>` (`rings/005`).
  `testdata/corpus/manifest.txt` is the reviewed record, item by item, of whether it is craftable,
  of the kinds of reason it is refused for if not, and of what each of its groups reads as
  (`TestCorpus`). Rewrite it with `go test ./internal/htc -run TestCorpus -htc.write-corpus` only
  after reviewing every changed line.
- `testdata/hysteria-evidence.json` — six rings from the live trade site (no sellers) whose crafted
  modifier is Perfect Essence of Hysteria's: the evidence that the game names it "of Euphoria"
  (Tier: 2), after its ordinary twin (`TestReadHysteriaIsNamedAfterItsTwin`).
- `testdata/golden/*` — for each golden item: the parser's input (`*.input.json`), what Node computes
  for it (`*.json`: the reading, the modifiers the tables name once each, then each step's table with
  one outcome row per line), and the reviewed manifest of which steps are listed or withheld and why
  (`*.manifest.txt`).

The bundle and data are distributed with pricerth under the AGPL-3.0 terms of upstream; whoever
distributes pricerth with this package must offer the corresponding source of the whole work.

## How to regenerate

From the repository root, on a machine with git, Node.js and npm (network needed for the clone and
for esbuild from the npm registry):

```sh
tools/htc/build.sh
```

It clones upstream at the pinned commit into `tools/htc/.upstream` (removed afterwards), checks the
commit and the data's patch, bundles `tools/htc/entry.ts` with the pinned esbuild (run from
`tools/htc`, never inside the clone, and with no `npm install` in it), and rewrites `engine.js`,
`data/*.json.gz`, `LICENSE` and `UPSTREAM.json`. `HTC_UPSTREAM_SRC=/path/to/clone` clones from a local
copy instead of GitHub; the commit is checked either way. Two runs give byte-identical files.

To move to a new upstream commit, change `UPSTREAM_COMMIT` (and `PATCH` if the data's patch changed)
in `build.sh`, run it, then `go test ./internal/htc` and regenerate the golden files:

```sh
go test ./internal/htc -run TestGolden -htc.write-inputs
node --permission \
  --allow-fs-read="$PWD/internal/htc" \
  --allow-fs-write="$PWD/internal/htc/testdata/golden" \
  tools/htc/golden.mjs
go test ./internal/htc
```

If `TestWithheldManifest` then fails, the steps the advisor can offer have changed. Rewrite the
manifests with `go test ./internal/htc -run TestWithheldManifest -htc.write-manifests` only after
reviewing every changed line, and check `TestWithheldAsTheSpecSays` against the design.

`golden.mjs` runs the same `engine.js` and `glue.js` in a bare `vm` context (no `require`, `process`
or `fetch`), under Node's permission model: it reads only `internal/htc`, writes only the golden
directory, and may not spawn processes or workers.
