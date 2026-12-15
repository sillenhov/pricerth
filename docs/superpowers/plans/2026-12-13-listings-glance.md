# Listings at a glance (match %) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development. Steps use checkbox (`- [ ]`) syntax.

**Goal:** Each listing row reads at a glance: price · match % · better/worse arrow · age.
**Architecture:** Backend fills `Comparison.Match` and implements `Comparison.Direction()`; the overlay's pure `listingRows` gains match/arrow cells (seller/listed move to the tooltip); uidemo can render to PNG off-screen.
**Tech Stack:** Go, gotk4. **Spec:** `docs/superpowers/specs/2026-12-13-instant-buyout-compare-design.md` ("Iteration 2").

## Global Constraints

- Contract frozen (add only): `Comparison.Match`, `Comparison.Direction()` signature.
- Not a git repo; `gofmt -l .` empty, `go vet ./...` clean, `go test -count=1 ./...` passes.
- Copy (exact): header `price  match  age`; arrows `▲` `▼` `=`; `92% match · vs yours: …`; `listed as <n> <Currency Name>`; `1,200 in stock`.
- Colours: match ≥ 80 green, 50–79 amber, < 50 red.
- Never open a window on the user's desktop: visual checks only via `-png` under broadway (`/tmp/claude-1000/s/732543532883/scratchpad/scripts/bwpng.sh`).

## Review Focus

1. Listing whose mods are identical to the user's → 100 %, `=`.
2. Listing with no item or no `Result.Mine` → blank match/arrow, no panic.
3. Negative values ("reduced") on both sides → closeness by absolute values; opposite signs → 0.
4. Unit switch keeps match/arrow cells (they don't depend on unit).
5. Long price text (e.g. `0.00438 exalted`) still fits the row with match + arrow + age within 420 px.

---

### Task 1: Backend — Match and Direction

**Files:** Modify `internal/price/compare.go`; Test `internal/price/compare_test.go`
- [ ] Failing tests: `TestCompareMatch` (identical mods → 1.0; the live ring example: mine 27/74/13/25/18 vs theirs 28/97/17/40/16 + 2 extras → (27/28+74/97+13/17+25/40+16/18)/7 within 1e-9; opposite signs → 0 for that pair; both 0 → 1; no mods either side → 1); `TestCompareDirection` (4 better/1 worse/0 missing/2 extra → +1; 1 better/3 missing → −1; even → 0).
- [ ] Run → FAIL; implement; run → PASS; full price/trade tests, vet, gofmt.

### Task 2: UX — row redesign, tooltip summary, `-png`

**Files:** Modify `internal/ui/model.go`, `internal/ui/compare.go`, `internal/ui/overlay.go`, `internal/ui/styles.go`, `cmd/uidemo/main.go`, `README.md`; Test `internal/ui/model_test.go`, `internal/ui/compare_test.go`
- [ ] Failing tests: `TestListingRowsMatch` (Match/MatchClass/Arrow from a given Comparison: 0.92 → `92%` high `▲`; 0.6 → mid; 0.3 → low; Direction 0 → `=`; no Mine or no Item → blank; seller and listed no longer in the row); `TestListingHeader`; `TestTooltipHeaderListedAs` (listed in another currency → `listed as 100 Exalted Orb`; same currency → absent; seller present); `TestTooltipSummaryWithMatch` (`92% match · vs yours: 3 better · 1 worse`); exchange rows → `1,200 in stock`.
- [ ] Run → FAIL; implement; run → PASS.
- [ ] `-png PATH` in uidemo (render window content via WidgetPaintable/GskRenderer to PNG after the final result, then exit); produce PNGs with bwpng.sh for: rare `-listings`, rare `-listings -tooltip 2`, currency `-listings`. Read them; adjust spacing until the row is clean.
