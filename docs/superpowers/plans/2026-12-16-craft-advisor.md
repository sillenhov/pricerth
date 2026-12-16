# Craft advisor Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** On S (or `pricerth check --debug --crafts`), tell the user the single best next craft for a rare item, or "Leave it as it is" with the reason, with every step's expected value after cost from the engine's exact odds and the check's own estimator.

**Architecture:** `internal/htc` (built, fix round 1 running; not touched here) gives exact outcome tables. `internal/craft` applies our rules, turns each outcome into a hypothetical `parser.Item`, values it through a small `Valuer` interface, decides the verdict (`Advise`) and writes the panel lines (`Render`). `internal/price` implements the valuation on the check's listings (`Revaluer`). `main` adapts one to the other and wires the overlay's `ui.CraftsFunc` and `--crafts`. `internal/numfmt` holds the overlay's number rules for both `ui` and `craft`.

**Tech Stack:** Go 1.26, goja (inside `internal/htc` only), the standard library (`math/rand/v2` PCG for Divine samples). No new dependency.

**Spec:** `docs/superpowers/specs/2026-12-16-craft-advisor-design.md` (Revision 4). Also read: overlay spec `docs/superpowers/specs/2026-12-16-overlay-redesign-design.md` §5 and §7.3; the wrapper's API in `<scratch>/sdd8/htc-report.md` §2 as changed by `sdd8/htc-fix-1-brief.md` (re-read `go doc -all ./internal/htc` when you start: the fix round's report has the final API).

## Global Constraints

- No commits. Leave every change in the working tree.
- TDD: write the failing test first, run it and see it fail for the expected reason, then implement.
- Gate after every task: `gofmt -l .` prints nothing; `go vet ./...` is clean apart from the known gotk4 cgo warning (`conflicting types for built-in function 'free'`); `go test -count=1 ./...` is green.
- No network in any test: no request to the trade site, poe.ninja, poe2scout or any game site. Tests use the fake trade API of `internal/price/run_test.go`, fake `craft.Valuer`s and the embedded engine.
- Every user-visible string exactly as spec §9 (and §9.3's Revision 4 item 16). Money only through `internal/numfmt`: values and nets `numfmt.SigEstimate` (2), costs `numfmt.SigQuoted` (3), no trailing zeros.
- Exact odds or none: a probability is the engine's, or 1 for our deterministic Light step, or 1/200 per Divine sample. Never "1 in N", never a guess.
- The verdict is never a step with rough odds (`Assumed`, desecration, Reforge), an unknown cost, a low-confidence value (step or V0), U > 10%, or an unconfirmed rule (R13 Divine).
- At most 5 extra trade searches per advice (`craft.MaxSearches`, guarded by `price.MaxAdviceSearches`), and none unless the user pressed S or ran `--crafts`.
- Advice is cancellable (closing the overlay cancels its context) and reports progress through `Inputs.Report`.
- Step advice for rare items only; magic and normal items get V11.
- `internal/craft` imports `htc`, `parser`, `modvalue`, `numfmt`, `trade` (only `trade.IsPlaceholder`); never `price` or `ui`. `internal/numfmt` imports no `pricerth/...` package.
- Do not edit `internal/htc` or `tools/htc` (the fix round owns them). AGPL code and data stay there. Nothing from Craft of Exile anywhere.
- Test fixtures are whole real item copies, copied byte for byte with `cp` (never edited in place; a test that needs a variant derives it in code): from `internal/htc/testdata/items/` and one file from the tune set. No downloaded data dump is copied.
- Tests that use the engine share one `*htc.Engine` (`sync.Once`) with `SetBudget(5 * time.Minute)`, so `-race` does not turn steps into `ErrTimeout`.

## Review Focus

1. **A plain Ctrl+C copy** (the game's default copy key): V13 `No craft advice: the copy has no modifier headers.`, no engine step and no Divine Orb. Pinned: Task 2 `TestAdvisePlainCopy`.
2. **A modifier the data cannot read** (11% of real rares; Dex body armour evasion hybrids): V13 with the right count, no odds for a reading that is not the item. Pinned: Task 2 `TestAdviseUnreadableHybrid`.
3. **A cheap item priced in exalted**, whose orbs cost under 0.01 divine: every amount in a unit that shows it, with the unit written; never "0 div". Pinned: Task 5 `TestCraftMoneyCheapItem`.
4. **Offline or poe.ninja down**: every cost unknown, so no verdict rests on a price, rows say `price unknown`, nothing is "too expensive". Pinned: Task 2 `TestAdviseOfflineCosts`, Task 4 `TestCurrencyCostOffline`.
5. **Overlay closed during the searches**: no further search, no further report, the next S runs again (`Retry`). Pinned: Task 2 `TestAdviseCancelledDuringSearch`, Task 5 `TestCraftsCancelledRetry`.

## Values the tests use

Computed by the plan's probe of upstream's 1.0.0 data (weights over the eligible tiers, families excluded), the same method that reproduced the wrapper's 121/27 and 30/25. If the engine's number differs, the engine is right: report the difference, do not bend the code to the plan.

| Case | Value |
|---|---|
| Dire Nail (`ring_dire_nail.txt`, level 51), Exalted Orb: P(added Fire Resistance) | 5000/96550 = 0.0517866 (121 outcomes, 27 modifiers) |
| … with Omen of Dextral Exaltation | 5000/58250 = 0.0858369 (66 outcomes, 16 modifiers) |
| … Greater Exalted Orb | 2000/24650 = 0.0811359 (30 outcomes, 25 modifiers) |
| … Greater Exalted Orb with Omen of Dextral Exaltation | 2000/15550 = 0.1286174 |
| … Perfect Exalted Orb | withheld, `ErrNoEffect` |
| Skull Whorl (`ring_skull_whorl.txt`, level 75), Chaos Orb: P(Fire Resistance added) | (7000/72855 + 7000/72855 + 7000/68855)/6 = 0.0489709 |
| … the largest (removed, added) group: "of Raiding" removed, Fire Resistance added | 7000/68855/6 = 0.0169438 |
| … with Omen of Dextral Erasure: P(each suffix removed) | 1/3 each; that group 7000/68855/3 = 0.0338876 |
| Fire Resistance tiers: level 51 ring all tiers 6–30; level 75 ring 6–40 | merged texts `+(6–30)% to Fire Resistance`, `+(6–40)% to Fire Resistance` |
| Skull Whorl `htc.Item.Mods` order | 0 Electrocuting, 1 Blue, 2 Collector's, 3 of the Thunderhead, 4 of the Ice, 5 of Raiding (desecrated, level 24) |
| Dire Nail levels | Stout 33, Collector's 29 (the unique lowest), of the Yeti 38, of Sortilege 51 |

---

### Task 1: `internal/numfmt`, one set of number rules

**Files:**
- Create: `internal/numfmt/numfmt.go`, `internal/numfmt/numfmt_test.go`
- Modify: `internal/ui/format.go` (thin wrappers; same names and signatures)
- Modify: `cmd/uidemo/main.go` (the canned craft amounts, lines 510–627)
- Unchanged: `internal/ui/format_test.go` and every other `internal/ui/*_test.go`

**Interfaces:**
- Consumes: nothing.
- Produces:
```go
package numfmt
const (SigEstimate = 2; SigQuoted = 3; MinShown = 0.01)
type Unit string
const (Divine Unit = "divine"; Exalted Unit = "exalted"; Chaos Unit = "chaos")
type Converter func(v float64, from, to Unit) (float64, bool)
type Money struct{ Num string; Unit Unit; Per bool }
func (m Money) String() string    // "7 div", "228 per ex"
func (m Money) UnitShort() string // "div", "per ex"
func (m Money) Word() string      // "divine", "per exalted"
func Num(v float64, sig int) string
func ToMoney(v float64, u Unit, sig int, conv Converter) Money
func JoinMoney(ms []Money) string
func OtherUnits(v float64, u Unit, sig int, conv Converter) []Money
func Short(u Unit) string
func Percent(p float64) string // p is a share, 0..1
func Thousands(n int64) string
func Count(n int) string
func Plural(n int, one, many string) string
func JoinAnd(items []string) string
func Sentence(s string) string
func Capitalise(s string) string
func Age(d time.Duration) string
```

- [ ] **Step 1: Write the failing tests** in `internal/numfmt/numfmt_test.go`: `TestNum`, `TestToMoney`, `TestJoinMoney`, `TestCount`, `TestShort`, `TestAge`, `TestOtherUnits`, `TestJoinAnd`, `TestSentence`, `TestThousands` are `internal/ui/format_test.go`'s tables moved over unchanged in their values, calling the numfmt names. Their converter is built from 1 divine = 195.8 exalted = 30.8 chaos (no rates: a converter that returns false). New:

```go
func TestPercent(t *testing.T) {
	for p, want := range map[float64]string{0: "0%", 0.004: "under 1%", 0.0049: "under 1%", 0.005: "1%",
		0.0517866: "5%", 0.0858369: "9%", 0.34: "34%", 1: "100%"} {
		if got := Percent(p); got != want { t.Errorf("Percent(%v) = %q, want %q", p, got, want) }
	}
}
func TestNoTrailingZeros(t *testing.T) { // the craft demo's old strings (spec Revision 4 item 13)
	for v, want := range map[float64]string{1.1: "1.1", 0.9: "0.9", 1.2: "1.2", 0.3: "0.3", 0.07: "0.07"} {
		if got := Num(v, SigEstimate); got != want { t.Errorf("Num(%v) = %q, want %q", v, got, want) }
	}
}
```

- [ ] **Step 2: Run** `go test ./internal/numfmt/` — expected FAIL: package has no Go files / undefined names.

- [ ] **Step 3: Implement** the produced names in `internal/numfmt/numfmt.go` by moving the bodies of `fmtNum`, `toMoney`, `joinMoney`, `otherUnits`, `shortUnit`, `count`, `thousands`, `plural`, `joinAnd`, `sentence`, `capitalise`, `ageShort` and the `money` methods; `Converter` replaces `price.Rates.Convert`. `Percent`: 0 → "0%"; 0 < p < 0.005 → "under 1%"; else `math.Round(p*100)` with "%".

- [ ] **Step 4: Make `internal/ui/format.go` thin.** Keep every unexported name and signature `ui` and its tests use (`fmtNum`, `sigEstimate`, `sigQuoted`, `money{Num, Unit price.Unit, Per}` with `String`, `unitShort`, `word`, `toMoney`, `joinMoney`, `otherUnits` returning `[]unitLink`, `shortUnit`, `count`, `thousands`, `plural`, `joinAnd`, `sentence`, `capitalise`, `ageShort`, `finite`, `minShown`, `unitOrder`, `smallerUnit`), each delegating to numfmt. The converter wraps `price.Rates.Convert`: `func(v, from, to) { c, ok := r.Convert(price.Amount{Value: v, Unit: price.Unit(from)}, price.Unit(to)); return c.Value, ok }`.

- [ ] **Step 5: Fix the demo's craft amounts.** In `cmd/uidemo/main.go` `sketch1`, `sketch2Best`, `sketch2`, write every amount through numfmt on the same numbers: values and nets `numfmt.Num(v, numfmt.SigEstimate)`, costs `numfmt.Num(v, numfmt.SigQuoted)`, plus " div" (a net with "+" or "−"). Result: "1.20 div" → "1.2 div", "1.10 div" → "1.1 div", "0.90 div" → "0.9 div", "0.30 div" → "0.3 div".

- [ ] **Step 6: Verify.** `go test -count=1 ./internal/numfmt/ ./internal/ui/` PASS; `git diff --stat -- internal/ui/*_test.go` prints nothing; `go build ./cmd/uidemo/` exits 0; then the gate.

---

### Task 2: `internal/craft` core: reading, rules, outcomes, values, verdict

**Files:**
- Create: `internal/craft/types.go` (every exported type of spec §7, with the constants below), `text.go` (§4.5), `hypo.go` (§6.1, §6.4), `gates.go` (§4.2, §5), `steps.go` (§4.3 catalogue and groups), `numbers.go` (§6.3, §6.5), `advise.go` (`Advise`, searches, reports), `offered.go`
- Create tests: `text_test.go`, `hypo_test.go`, `gates_test.go`, `advise_test.go`, `helpers_test.go`
- Create fixtures: `internal/craft/testdata/items/` — `cp` from `internal/htc/testdata/items/`: `ring_skull_whorl.txt`, `ring_dire_nail.txt`, `ring_rift_eye.txt`, `bow_plague_strike.txt`, `bow_plague_thunder.txt`, `amulet_sorrow_rosary.txt`, `amulet_hypnotic_collar.txt`, `bow_corrupted_oblivion_branch.txt`, `sceptre_hate_star.txt`, `ring_normal_sapphire.txt`; and `cp <scratch>/tune/items1/chest_ev_life_res__00_Hate_Pelt.txt internal/craft/testdata/items/body_hate_pelt.txt`.

**Interfaces:**
- Consumes: `htc` (fix round 1 API; read `go doc -all ./internal/htc` first): `Engine.Read/Steps/Withheld/Outcomes/Patch`, `Item{BaseID, Category, Class, Level, Rarity, Advanced, Mods, MaxPrefixes, MaxSuffixes, MaxCrafted, Unresolved, Ambiguous, UnreadEffects, Runes}`, `(*Item).Craftable/Prefixes/Suffixes`, `Placed{Header, Side, Source, Tier, TierName, ItemLevel, Fractured, Desecrated, Crafted, Sanctified, Essence}`, `Roll{ModID, Side, Source, Text, Ranges, Tier, TierName, Essence}`, `Distribution{Outcomes, Exclusive, Offers, Assumed}`, `Outcome{P, Removed, Added}`, `Step{Currency, Strength, Omen, Variant, Name, OmenName}`, `*StepError` (`errors.Is` with `ErrNoEffect`, `ErrInconsistent`, `ErrTimeout`), `*RefusalError{Reasons}`, `ErrNotItem`; `parser.Parse`, `parser.Item{…, Dropped}`; `modvalue.Rules.Role`; `trade.IsPlaceholder`.
- Produces: spec §7 exactly (`Engine`, `Valuer`, `Confidence` {`NoConfidence`, `Low`, `Medium`, `High`}, `Why` {`Valued`, `TextNotKnown`, `PricedByDPS`, `PricedByDefences`, `NoTradeStat`, `NoPrice`, `TookTooLong`}, `Valuation`, `Inputs`, `MaxSearches`, `DivineSamples`, `Advise`, `Offered`, `Money`, `Advice`, `VerdictID` {`VCorrupted`, `VMirrored`, `VSanctified`, `VUnmodifiable`, `VUnidentified`, `VBest`, `VNoGain`, `VNoValuedGain`, `VNoneValued`, `VNothingApplies`, `VRarity`, `VClass`, `VNoAdvice`, `VNoPrice`} in that order from 1, `NoAdvice` {`PlainCopy`, `Unidentified`, `PendingForgemark`, `SlotsUncertain`, `EngineMissing`} from 1, `Verdict`, `Kind` {`KindExalt` "exalt", `KindChaos`, `KindAnnul`, `KindLight`, `KindEssence`, `KindDesecrate`, `KindDivine`, `KindReforge`}, `Odds` {`OddsExact` "exact", `OddsRough` "rough", `OddsOffers` "offers", `OddsNone` "none"}, `Standing` {`Best`, `Gains`, `Unvalued`, `Loses`} from 1, `Step`, `Use`, `Material`, `Offer`, `Likely`, `Outcome`, `BlockID` {`NoOpenSlot`, `LevelTooLow`, `AlreadyDesecrated`, `DesecrationNoSlot`, `AlreadyCrafted`, `WhittlingTied`, `WhittlingLowest`, `NothingToMark`, `ReforgeFractured`, `ReforgeLevel`} from 1, `Blocked`, `LineKind`, `Line`). `Render`/`WriteText` are Task 3's. Unexported, pinned by tests:
```go
func rollLines(r *htc.Roll) (lines []string, ok bool) // "+28(26-30)% to Fire Resistance"
func rollText(r *htc.Roll) (string, bool)             // "+28% to Fire Resistance"
func rangeText(template string, ranges [][2]float64) (string, bool) // "+(26–30)% to Fire Resistance"
func hypothetical(p *parser.Item, it *htc.Item, kind Kind, o htc.Outcome) (hyp *parser.Item, removed, added string, ok bool)
func reroll(p *parser.Item, rng *rand.Rand) (*parser.Item, bool)
func whittling(mods []htc.Placed) (b Blocked, ok bool)
func materials(category string, level int) (mats []Material, b Blocked, ok bool)
func display(v float64) float64 // v rounded to 2 significant digits (comparisons, spec §6.3)
const (
	statusStart     = "Working out the crafts…"
	statusValuing   = "Valuing outcomes (%d of %d)…"
	statusSearching = "Searching the trade site (%d of %d)…"
	statusWaiting   = "Waiting %d s for the trade site's rate limit…"
)
```

**Test helpers** (`helpers_test.go`): `engine(t)` (shared, budget 5 min); `item(t, name) *parser.Item` (`parser.Parse` of a fixture); `plainCopy(text)` (copy of `internal/htc/read_test.go`'s helper: drop `{ … }` header lines, mark implicit lines " (implicit)"); `fake` implementing `Valuer` with fields `value func(*parser.Item) Valuation`, `costs map[string]float64` (absent = unknown), `replaceable func(*parser.Item) []int`, `search func(ctx, *parser.Item, func(time.Duration)) (int, error)`, and records `seen []*parser.Item`, `searched int`; `fire(v0, bonus)` returns a value func: `Valuation{Divine: v0 (+bonus when an explicit mod's Text ends "to Fire Resistance"), Confidence: High, Listings: 10}`; `stepOf(a, kind, strength, omen) *Step` searches `a.Steps` and their `Variants`.

#### 2a. Text and the hypothetical item

- [ ] **Step 1: Write the failing tests.**

```go
func TestRollLines(t *testing.T) { // spec §4.5 cases 1–4, values from upstream's data
	for _, tc := range []struct{ text string; ranges [][2]float64; lines []string; plain string; ok bool }{
		{"+#% to Fire Resistance", [][2]float64{{26, 30}}, []string{"+28(26-30)% to Fire Resistance"}, "+28% to Fire Resistance", true},
		{"Adds 1 to # Lightning damage to Attacks", [][2]float64{{1, 4}, {60, 71}}, []string{"Adds 2(1-4) to 65(60-71) Lightning damage to Attacks"}, "Adds 2 to 65 Lightning damage to Attacks", true},
		{"Adds 1 to # Lightning damage to Attacks", [][2]float64{{1, 1}, {4, 6}}, []string{"Adds 1 to 5(4-6) Lightning damage to Attacks"}, "Adds 1 to 5 Lightning damage to Attacks", true},
		{"# Life Regeneration per second", [][2]float64{{13.1, 18}}, []string{"15.5(13.1-18) Life Regeneration per second"}, "15.5 Life Regeneration per second", true},
		{"#% reduced Charm Charges used", [][2]float64{{-10, -8}}, []string{"9(8-10)% reduced Charm Charges used"}, "9% reduced Charm Charges used", true},
		{"5% increased Light Radius\n#% increased Mana Regeneration Rate", [][2]float64{{15, 15}, {18, 22}},
			[]string{"15% increased Light Radius", "20(18-22)% increased Mana Regeneration Rate"}, "15% increased Light Radius\n20% increased Mana Regeneration Rate", true},
		{"Adds # to # Fire damage", [][2]float64{{1, 2}}, nil, "", false},
	} { /* rollLines and rollText on &htc.Roll{Text, Ranges}: equal lines, plain, ok */ }
}
func TestRangeText(t *testing.T) {
	// ("+#% to Fire Resistance", [[16,30]]) → "+(16–30)% to Fire Resistance" (en dash)
	// ("5% increased Light Radius\n#% increased Mana Regeneration Rate", [[15,15],[13,22]]) → "15% increased Light Radius\n(13–22)% increased Mana Regeneration Rate"
	// ("#% reduced Charm Charges used", [[-25,-8]]) → "(8–25)% reduced Charm Charges used"
}
func TestHypotheticalAddsARoll(t *testing.T) {
	// Dire Nail; o = htc.Outcome{P: 1, Removed: -1, Added: &htc.Roll{ModID: "Rings/FireResistance", Side: "suffix",
	//   Source: "normal", Text: "+#% to Fire Resistance", Ranges: [][2]float64{{26, 30}}, Tier: 4, TierName: "of the Furnace", ItemLevel: 48}}
	// kind KindExalt: the new mod has Text "+28% to Fire Resistance", Affix suffix, Type explicit, Name "of the Furnace",
	//   Tier 4, Ranges [{26 30}], Header 6 (one above the item's highest, 5); added == "+28% to Fire Resistance"; ok.
	// The input parser.Item still has 5 mods (copy, not edit).
	// kind KindDesecrate: Type desecrated. kind KindEssence with Tier 0, TierName "": Type crafted, Name "", Tier 0.
}
func TestHypotheticalRemovesAHeaderGroup(t *testing.T) {
	// Skull Whorl read by engine(t); o = htc.Outcome{P: 1, Removed: 5}: hyp has no mod "13% increased Rarity of Items found",
	// keeps "14% increased Rarity of Items found"; removed == "13% increased Rarity of Items found"; added == "".
	// Removed: 0 (Electrocuting, parser header 2, not index 0): no mod "Adds 3 to 66 Lightning damage to Attacks" remains, the implicit
	// "+23% to Lightning Resistance" does; removed == "Adds 3 to 66 Lightning damage to Attacks".
}
```

- [ ] **Step 2: Run** `go test ./internal/craft/ -run 'Roll|Range|Hypothetical'` — FAIL (undefined).
- [ ] **Step 3: Implement** `rollLines`, `rollText`, `rangeText` in `text.go` and `hypothetical` in `hypo.go`. Decisions the tests leave: the middle of a range is (min+max)/2 rounded toward zero at the precision of the range ends (`strconv.FormatFloat(v, 'f', -1, 64)` for printing); negative values print as absolute values, and the range hint as (|max|-|min|); a written "+" or "-" before a slot takes the value's sign; numeric slots are `[+-]?(?:#|\d+(?:\.\d+)?)`. The minimal item text is spec §6.1's; `{Kind}` comes from the step (`KindDesecrate` → "Desecrated ", `KindEssence` → "Crafted ", else ""); a roll with `Tier` 0 gets `{ {Kind}{Side} Modifier }`.
- [ ] **Step 4: Run** the same command — PASS.

#### 2b. Gates and verdicts that need no values

- [ ] **Step 1: Write the failing tests** (`gates_test.go`, `advise_test.go`; `fake` with V0 1 everywhere unless said):

```go
func TestGateVerdicts(t *testing.T) { // Advise(...).Verdict
	// ring_skull_whorl + "--------\nCorrupted\n"     → {ID: VCorrupted}
	// … + "--------\nMirrored\n"                      → {ID: VMirrored}
	// … + "--------\nSanctified\n"                    → {ID: VSanctified}
	// … + "--------\nUnmodifiable\n"                  → {ID: VUnmodifiable}
	// … + "--------\nUnidentified\n"                  → {ID: VUnidentified}
	// bow_corrupted_oblivion_branch                   → {ID: VCorrupted}
	// ring_normal_sapphire                            → {ID: VRarity, Text: "normal"}
	// sceptre_hate_star                               → {ID: VClass, Text: "Sceptres"}
	// amulet_hypnotic_collar                          → {ID: VNoAdvice, Reason: PendingForgemark}
	// Inputs{Engine: nil, EngineErr: errors.New("x")} → {ID: VNoAdvice, Reason: EngineMissing}; Reasons contains "x"
	// ring_skull_whorl + "--------\n+1 Prefix Modifier allowed (enchant)\n" → {ID: VNoAdvice, Reason: SlotsUncertain, Text: "+1 Prefix Modifier allowed"}
	// bow_plague_thunder with "+1 Suffix Modifier allowed (rune)" inserted after its "Can have 1 additional Crafted Modifier (rune)" line
	//   → {ID: VNoAdvice, Reason: SlotsUncertain, Text: "+1 Suffix Modifier allowed"} (Serle's Triumph: htc applies it, R6 is ours)
	// In every case Steps is empty and the fake saw no item.
}
func TestAdvisePlainCopy(t *testing.T) { // Review Focus 1
	// plainCopy(ring_dire_nail) → {ID: VNoAdvice, Reason: PlainCopy}; Steps empty (no Divine Orb either); Reasons non-empty.
}
func TestAdviseUnreadableHybrid(t *testing.T) { // Review Focus 2
	// body_hate_pelt: it, _ := engine(t).Read(p); n := len(it.Unresolved)+len(it.Ambiguous)+len(p.Dropped) (+ the Placed.Sanctified mods, none here);
	// n >= 1 and Verdict == {ID: VNoAdvice, Reason: Unidentified, N: n}; Steps empty; Reasons has one entry per RefusalError reason.
}
func TestWhittling(t *testing.T) { // R14 on hand-made []htc.Placed (ItemLevel, flags)
	// levels {33, 29, 38, 51} plain                    → ok
	// {75, 70, 29, 37, 71, 24 desecrated}              → Blocked{ID: WhittlingLowest, What: "desecrated"}, false
	// {20, 20, 40}                                     → Blocked{ID: WhittlingTied}, false
	// {10 fractured, 29, 33}                           → Blocked{ID: WhittlingLowest, What: "fractured"}, false
	// {12 crafted, 29}                                 → Blocked{ID: WhittlingLowest, What: "crafted"}, false
}
func TestMaterials(t *testing.T) { // R15–R17
	// ("Rings", 51)  → Vermilion Gold (0), Auric Gold (35), Eternal Gold (50); ok
	// ("Rings", 75)  → Blocked{ID: ReforgeLevel, Name: "Vermilion Gold"}, false
	// ("Belts", 60)  → Scarlet Hide, Incurable Hide (35), Undying Hide (50)
	// ("Bows", 64)   → Crimson Iron, Sanguine Iron (35), Sovereign Iron (50)
	// ("Bows", 65)   → Sanguine Iron (35), Sovereign Iron (50); no Crimson Iron (R16)
	// ("Tablets", 70) → nil, Blocked{}, false
}
func TestOffered(t *testing.T) { // §10, captures in internal/parser/testdata/clipboard/game/
	// true: gear_Dire_Nail.txt, gear_Abundant_Gargantuan_Life_Flask_of_the_Endless.txt (magic: offered; the advice is V11)
	// false: cur_Exalted_Orb.txt, map_Waystone__Tier_1_.txt, gear_Shattering_Waystone__Tier_6__of_Shocking.txt,
	//        mk_jewel_Hypnotic_Stone__969e9e5d.txt, mk_uniq_Kaom_s_Heart__704de93d.txt, sock_Glacial_Rune.txt,
	//        ess_Essence_of_the_Mind.txt, ritual_Omen_of_Dextral_Exaltation.txt
}
```

- [ ] **Step 2: Run** `go test ./internal/craft/ -run 'Gate|Plain|Unreadable|Whittling|Materials|Offered'` — FAIL.
- [ ] **Step 3: Implement** in `gates.go`: the order of spec §4.2's table after V1–V5 and V11 (parser flags; `Rarity` other than Rare → V11 with the rarity lower-cased). `Read` returning `ErrNotItem` → V12; another error → V13 `EngineMissing` (the error in `Reasons`). The SlotsUncertain line is the first `UnreadEffects` entry, else (Serle's) the first parser rune mod `Text` matching `(?i)\b(prefix|suffix) modifiers? allowed\b`. A refusal reason the table does not name: V13 `Unidentified` with n = the modifiers over a side's limit, or the number of explicit mods when the copy has no item level (open question 2 in the report). `Offered`: not unique, currency, gem, waystone, divination card or jewel (`Class` contains "Jewel"), rarity Normal, Magic or Rare. Material groups: spec §5 "Slot classes"; floors 0, 35, 50; Crimson Iron only up to 64; Hide and Gold above 64 → `ReforgeLevel` with the base material.
- [ ] **Step 4: Run** — PASS.

#### 2c. Catalogue, rules on steps, numbers and the verdict

- [ ] **Step 1: Write the failing tests.**

```go
func TestAdviseDireNailExalted(t *testing.T) {
	// ring_dire_nail; fake{value: fire(0.35, 0.95), costs: {"Exalted Orb": 0.01, "Greater Exalted Orb": 0.05,
	//   "Omen of Dextral Exaltation": 0.06, "Omen of Sinistral Exaltation": 0.06, "Orb of Annulment": 0.02}}
	// a.Final; a.Verdict.ID == VBest; a.Steps[0] is Kind exalt, Engine.Strength "", Engine.Omen "", Standing Best,
	//   Odds exact, Confidence High, Count 121, Mods 27, CostKnown, Cost 0.01,
	//   EV 0.3991973, Net 0.0391973, Ahead 0.0517866, Behind 0, Unvalued 0, Top 1.3 (all ±1e-6),
	//   Likely == &Likely{Added: "+(6–30)% to Fire Resistance", Removed: "", P: 0.0517866, Value: 1.3}.
	// Its Variants hold: Dextral (Count 66, Mods 16, Net 0.0115451), Greater (Count 30, Mods 25, Net 0.0270791),
	//   Greater+Dextral (Net 0.0121865), Sinistral (Net -0.07), Greater+Sinistral (Net -0.11); no perfect variant.
	// a.Blocked == [{ID: LevelTooLow, Name: "Perfect Exalted Orb", Floor: 50, Level: 51}, {ID: NothingToMark}]
	//   (Perfect Chaos is ErrInconsistent: not a row); a.Withheld has an entry with "chaos/perfect".
	// Exactly one shown row per group; Chaos row's Standing Unvalued (costs unknown); Annulment row Loses, Net -0.02.
}
func TestAdviseVerdictSkipsUnknownCost(t *testing.T) {
	// as above without "Exalted Orb" in costs → Verdict VBest with Greater Exalted Orb (Engine.Strength "greater", Omen ""), Net 0.0270791.
}
func TestAdviseVerdictSkipsRoughOdds(t *testing.T) {
	// amulet_sorrow_rosary with `{ Suffix Modifier "of the Sharpshooter" (Tier: 1) }\n+3 to Level of all Projectile Skills\n` cut (as htc's TestAssumedIsPerStep);
	// fake value V0 1, +1 when the hyp has more explicit mods than the checked item; costs Exalted Orb 0.01, both Exaltation omens 0.06.
	// Verdict VBest with Engine.Omen "OmenofSinistralExaltation", Net 0.93; the plain and Dextral variants have Odds rough.
}
func TestAdviseSkullWhorl(t *testing.T) { // the user's ring
	// fake{value: fire(1.2, 1.0), costs: {"Chaos Orb": 0.01, "Omen of Dextral Erasure": 0.3, "Orb of Annulment": 0.02, "Omen of Light": 0.28}}
	// Verdict VBest: Chaos Orb (Strength "", Omen ""), Net 0.0389709, Likely {Added: "+(6–40)% to Fire Resistance",
	//   Removed: "13% increased Rarity of Items found", P: 0.0169438, Value: 2.2}.
	// Dextral Erasure variant: Likely.P 0.0338876, Likely.Removed the same.
	// Light step: Kind light, Count 1, Outcomes[0] {P: 1, Removed: "13% increased Rarity of Items found", Added: ""}, Net -0.3, Standing Loses;
	//   the hyp the fake saw for it keeps "14% increased Rarity of Items found".
	// Annulment variants: plain 6 outcomes of P 1/6; Sinistral 3 of 1/3 removing Electrocuting's, Blue's and Collector's lines; Dextral the three suffixes.
	// No step of Kind exalt or desecrate; no Whittling variant; no essence variant without an omen;
	//   7 entries of a.Withheld start with "htc: perfect-essence/" (D8; StepError.Error() is "htc: {step}: {reason}");
	//   no Step or Variant has Engine.Currency "perfect-essence" with Engine.Omen "". a.Quality == 0 (a ring).
	// a.Blocked == [{NoOpenSlot "Exalted Orb"}, {AlreadyDesecrated}, {WhittlingLowest What "desecrated"}, {NothingToMark}].
}
func TestAdviseBonesAndCrafted(t *testing.T) {
	// ring_rift_eye (level 70, one crafted suffix): Blocked has {AlreadyCrafted}; bones present; no variant with
	//   Strength "gnawed" (R9) and none with Omen in {OmenoftheBlackblooded, OmenoftheLiege, OmenoftheSovereign}; the bone row's Odds "offers".
	// ring_dire_nail: a "gnawed" bone variant exists; every bone variant has FullSide "" (both sides open).
	// bow_plague_thunder (Astrid's: MaxCrafted 2, two crafted): Blocked has {AlreadyCrafted}.
}
func TestAdviseDesecrationBound(t *testing.T) {
	// ring_rift_eye, fake fire(1, 1), costs {"Preserved Collarbone": 0.04}: the Preserved Collarbone step:
	// q := Σ P of its engine outcomes that add Fire Resistance (from engine(t).Outcomes, Offers 3);
	// AtLeast == 1-(1-q)^3 (±1e-9); Offers[0] == {Text: rangeText of those tiers, AtLeast: same}; Standing Unvalued; never the verdict.
}
func TestAdviseNoPrice(t *testing.T) { // V14
	// ring_dire_nail, Inputs.Value nil → Verdict VNoPrice; every engine step has Why NoPrice; no search; Final.
}
func TestAdviseOfflineCosts(t *testing.T) { // Review Focus 4
	// ring_dire_nail, fake fire(0.35, 0.95), costs empty: every engine step has CostKnown false and Standing Unvalued;
	// the Divine step (cost 1, no lookup) is Loses; Verdict {ID: VNoValuedGain} (V8), never VNoGain or VBest.
}
func TestAdviseTimedOutStep(t *testing.T) {
	// ring_dire_nail; a wrapper Engine around engine(t) whose Steps leaves out every step with Currency "exalt" and whose Withheld
	// returns them instead, each as &htc.StepError{Step: s, Reason: htc.ErrTimeout}: the exalt row is titled "Exalted Orb" (the first in
	// engine order), Why TookTooLong, Standing Unvalued; a.Withheld lists them; no Blocked LevelTooLow row comes from a timeout.
}
```

- [ ] **Step 2: Run** `go test ./internal/craft/ -run 'Advise'` — FAIL.
- [ ] **Step 3: Implement** `steps.go`, `numbers.go` and `Advise`'s first pass in `advise.go`. Decisions the tests leave:
  - Groups and their order: exalt, chaos, annul (with Light), essence, desecrate, divine, reforge. `Advice.Steps` holds one row per group: the verdict's step first, then `Gains` by net descending, `Unvalued` in group order, `Loses` by net descending (smallest loss first).
  - Standing: `Best` for the verdict; `Gains`/`Loses` for a step valued well (spec §6.5 conditions 1–4) by `display(Net) > 0`; `Unvalued` otherwise (rough, offers or none odds, unknown cost, `Why != Valued`, low confidence, U > 10%). An R13 Divine is `Loses` when valued well with `display(Net) <= 0`, else `Unvalued` (spec Revision 4 item 15).
  - The shown variant: largest net among the valued-well ones; else the cheapest with a known cost; else the first in engine order.
  - Verdict: `VBest` if any step qualifies with `display(Net) > 0`; `VNothingApplies` when there is no step at all; `VNoneValued` when no step is valued well (or V0's confidence is below Medium); `VNoValuedGain` when some row is `Unvalued`; else `VNoGain`.
  - Light: our own `Step{Kind: KindLight, Engine: htc.Step{Currency: "annul", Omen: "OmenofLight", Name: "Orb of Annulment", OmenName: "Omen of Light"}}` when exactly one `Placed.Desecrated` mod; htc's own Light step is dropped.
  - Removal-only steps: `Mods` counts the distinct removable modifiers.
  - `Uses`: the orb or essence or bone (`Step.Name`), then the omen (`OmenName`); `Cost` their sum; unknown when any is.
  - `Top`: sort valued outcomes by value descending, accumulate P, the value at which the sum first reaches 0.05.
  - An unvalued outcome takes the lowest valued value of the step and counts as low confidence; a step whose outcomes are all unvalued has `Why` = the reason with the most P.
  - V0 = `Value(the checked item)`; values memoised by the hyp's explicit lines sorted and joined.
  - `Quality` (spec §7: 1–19, else 0): set once the gates pass, on armour (Body_Armours, Boots, Gloves, Helmets, Bucklers, Crest_Shields, Targes, Tower_Shields) and martial weapons (Bows, Crossbows, Daggers, OneHand_Maces, OneHand_Swords, Quarterstaves, Spears, TwoHand_Maces, TwoHand_Swords) by `htc.Item.Category`.
  - `Class`: the parser item's class, lower case, on every advice (for the Reforge title note of spec §5).
  - `FullSide`: for a bone without a Necromancy omen, the side that is full when the other is open.
- [ ] **Step 4: Run** — PASS.

#### 2d. Divine Orb and Reforge

- [ ] **Step 1: Write the failing tests.**

```go
func TestDivineRerolls(t *testing.T) {
	// ring_dire_nail, fake V0 0.35: the Divine step has Count 200, each outcome P 0.005; two Advise runs give the same 200 Added texts;
	// every rerolled number lies in its parser.Range and is an integer (all ranges here are integral);
	// at least one sample changes the implicit "+27% to Lightning Resistance".
	// bow_plague_strike: in every sample the four fractured mods' Text equals the original; the Divine step has Unconfirmed true
	//   and Standing Unvalued even when the fake gives +5 to every reroll (R13), and is never the verdict.
	// plainCopy(ring_dire_nail): no Divine step (and V13 anyway).
	// a fake whose Value returns Unpriced PricedByDPS for every reroll → the Divine step's Why is PricedByDPS.
}
func TestAdviseQuality(t *testing.T) {
	// bow_plague_strike with "Quality: +20% (augmented)" replaced by "Quality: +12% (augmented)" → a.Quality == 12; unchanged → 0.
}
func TestReforge(t *testing.T) {
	// ring_dire_nail, fake replaceable returns the Header of the parser mod "13% increased Rarity of Items found", costs {"Vermilion Gold": 0.5, "Auric Gold": 1}:
	//   one reforge row: Kind reforge, Material "Vermilion Gold", Marks ["13% increased Rarity of Items found"], Odds none, Standing Unvalued,
	//   Materials [{Vermilion Gold 0.5 true 0}, {Auric Gold 1 true 35}, {Eternal Gold 0 false 50}], Uses one per mark.
	// the same with replaceable returning a fractured mod's header on bow_plague_strike → Blocked {ReforgeFractured} (R18 before anything else).
	// replaceable returning nil → Blocked {NothingToMark}. ring_skull_whorl with Blue's header replaceable → Blocked {ReforgeLevel Name "Vermilion Gold"} (level 75).
}
```

- [ ] **Step 2: Run** `go test ./internal/craft/ -run 'Divine|Reforge|Quality'` — FAIL.
- [ ] **Step 3: Implement** `reroll` and the two steps. `rand.New(rand.NewPCG(0x5eed, 0xc0ffee))` per Advise; each mod (implicit or explicit, not fractured) whose `Ranges` and `Values` have the same non-zero length gets uniform values at its ranges' decimal places, written into `Text` in order; a mod with differing lengths makes the step `TextNotKnown`. A sample's `Outcome.Added` is its changed lines joined by "\n", `Removed` "" and `Roll` nil. Reforge order: fractured on the item → `ReforgeFractured`; no plain replaceable mod (fractured, desecrated and crafted headers removed from `Replaceable`'s answer) → `NothingToMark`; then `materials`. The title material is the first allowed material.
- [ ] **Step 4: Run** — PASS.

#### 2e. Searches, reports, cancellation

- [ ] **Step 1: Write the failing tests.**

```go
func TestAdviseReportsFirstPassBeforeSearching(t *testing.T) {
	// ring_dire_nail; fake value: Confidence Low until searched (then High); search counts calls.
	// Reports in order: statusStart with nil; "Valuing outcomes (i of n)…" lines; then "Searching the trade site (1 of 5)…" with sofar != nil,
	// sofar.Final false; the first Search call comes after that report.
	// Exactly 5 Search calls (MaxSearches) though more hyps are low; statuses "(1 of 5)…" … "(5 of 5)…"; the returned advice is Final and
	// was valued again (fake saw the checked item again after the last search); len(a.Searches) == 5.
}
func TestAdviseSearchErrorStops(t *testing.T) {
	// search returns (0, errors.New("rate limit")) on the 2nd call → exactly 2 calls; a.Searches[1] ends ": rate limit".
	// a search that calls wait(3500*time.Millisecond) → a report "Waiting 4 s for the trade site's rate limit…".
}
func TestAdviseCancelledDuringSearch(t *testing.T) { // Review Focus 5
	// the fake's search cancels the context on its 1st call → Advise returns (nil, context.Canceled); 1 Search call;
	// no Report after the cancel. A context cancelled before Advise → (nil, context.Canceled), the fake saw nothing.
}
func BenchmarkAdviseSkullWhorl(b *testing.B) // fake valuer returning instantly; report ns/op (spec §4.1: engine part ≤ 3 s)
```

- [ ] **Step 2: Run** `go test ./internal/craft/ -run 'Report|Search|Cancelled'` — FAIL.
- [ ] **Step 3: Implement** the status `Valuing outcomes ({i} of {n})…` before each evaluated variant (n = the engine's listed steps after our drops, plus Light and Divine; i from 1), and the search loop of spec §6.2: rank low-confidence hyps by Σ over steps of p × |v − V0|; at most `MaxSearches`; one `Searches` line each: `"{added}" in place of "{removed}": {n} listings added` (`"{added}": …` when nothing is removed, `…: {err}` on error); stop at the first error; when any search added listings, clear the memo and value V0 and every outcome again. Check `ctx.Err()` before `Read`, after `Steps`, before each step's outcomes, every 64 valuations and before each search. Report the first-pass advice together with the first search status, and only when a search will run.
- [ ] **Step 4: Run** `go test -count=1 ./internal/craft/` — PASS; run the benchmark once and note ns/op in the task report; then the gate.

---

### Task 3: `internal/craft` presentation: the lines of §9

**Files:**
- Create: `internal/craft/render.go`, `internal/craft/render_test.go`, `internal/craft/testdata/golden/sketch1.txt`, `internal/craft/testdata/golden/sketch2.txt`

**Interfaces:**
- Consumes: Task 2's types (only the fields; no engine in these tests); `numfmt.Num`, `numfmt.Percent`, `numfmt.Plural`, `numfmt.JoinAnd`, `numfmt.SigEstimate`, `numfmt.SigQuoted`.
- Produces:
```go
func Render(a *Advice, money Money) []Line
func WriteText(w io.Writer, lines []Line) error    // two spaces per Indent; Text, two spaces, Right; Details one indent deeper ("label\tvalue" as "label  value")
func Debug(w io.Writer, a *Advice, money Money) error // the --- variants --- … --- reading --- sections of spec §10
func Title(s *Step, class string) string            // the §9.2 title; class is Advice.Class
```

Test money: `func(v float64, sig int) string { return numfmt.Num(v, sig) + " div" }`.

- [ ] **Step 1: Write the failing tests.**

```go
func TestRenderSketch1(t *testing.T) { // spec §10 sketch 1
	// Advice{Final: true, Verdict: {ID: VNoGain}, Patch: "1.0.0", Now: {Divine: 1.2, Confidence: High},
	//  Steps (all Standing Loses, Odds exact, CostKnown, Confidence High):
	//   {Kind divine, Engine{Name "Divine Orb"}, Unconfirmed true (R13: the ring is desecrated), Net -0.31}, {Kind light, Engine{Currency "annul", Omen "OmenofLight", Name "Orb of Annulment", OmenName "Omen of Light"}, Net -0.35},
	//   {Kind essence, Engine{Currency "perfect-essence", Name "Perfect Essence of the Mind", OmenName "Omen of Sinistral Crystallisation"}, Net -0.48},
	//   {Kind chaos, Engine{Currency "chaos", Name "Chaos Orb", OmenName "Omen of Dextral Erasure"}, Net -0.62},
	//  Blocked: NoOpenSlot{Name "Exalted Orb"}, AlreadyDesecrated, WhittlingLowest{What "desecrated"}, NothingToMark}
	// visible(Render(a, money)) == testdata/golden/sketch1.txt, where visible prints each line's Text and Right
	// ("  " per Indent, two spaces between) and skips Details.
}
func TestRenderSketch2(t *testing.T) { // spec §10 sketch 2; first step: Kind exalt, Engine{Name "Exalted Orb", OmenName "Omen of Dextral Exaltation"},
	// Uses [{Exalted Orb 0.01 true} {Omen of Dextral Exaltation 0.06 true}], Cost 0.07, EV 0.47, Ahead 0.34, Behind 0.41, Filler 0.30, Top 1.1,
	// Likely {Added "+(16–30)% to Fire Resistance", P 0.05, Value 0.9}, Count 66, Mods 16, Standing Best; Now 0.35;
	// then Chaos Orb with Omen of Whittling (Gains, +0.02), Preserved Collarbone (desecrate, Unvalued), Swift Alloy (-0.05),
	// Orb of Annulment (-0.08), Divine Orb (-0.64); Blocked LevelTooLow{Perfect Exalted Orb 50 51}, NothingToMark.
	// visible(...) == testdata/golden/sketch2.txt; the "Worth after, on average" fact has Gain +1; Kinds: verdict, fact, detail, heading, step, note as laid out.
	// With Final false the first line is "Best so far: Exalted Orb with Omen of Dextral Exaltation."
}
func TestRenderVerdicts(t *testing.T)   // V1–V14 texts of spec §9.1 for each VerdictID (V11 "No craft advice for normal items yet.",
	// V12 "No craft advice for sceptres yet.", V13 Unidentified N 1 "No craft advice: 1 modifier could not be identified.", N 2 "… 2 modifiers …",
	// SlotsUncertain "No craft advice: open slots are not certain for this item (+1 Suffix Modifier allowed)."); a verdict-only advice
	// (VCorrupted) renders exactly one line, no notes.
func TestRenderBlockedRows(t *testing.T) // every row of spec §9.4's "Cannot be used" table: Title, Right, Details[0] exactly
	// (e.g. LevelTooLow{Perfect Exalted Orb 50 51} → "Perfect Exalted Orb: no modifier of level 50 or more can roll at item level 51.").
func TestRenderRightText(t *testing.T)   // precedence of spec §9.2: Why NoTradeStat + unknown cost → "no trade stat"; unknown cost + rough → "price unknown";
	// rough → "rough odds"; Unconfirmed Net 0.2 → "not confirmed here"; Unconfirmed Net -0.31 → "−0.31 div" Gain -1;
	// Confidence Low → "rough estimate"; Unvalued 0.11 → "rough estimate";
	// Net 0.0117 → "+0.012 div" Gain 1; Net -0.05 → "−0.05 div" (U+2212) Gain -1; reforge → "result is random"; desecrate → "rough odds"; TookTooLong → "took too long".
func TestTitle(t *testing.T)
	// exalt {Name "Exalted Orb"} → "Exalted Orb"; with OmenName "Omen of Dextral Exaltation" → "Exalted Orb with Omen of Dextral Exaltation";
	// light → "Orb of Annulment with Omen of Light"; divine → "Divine Orb"; desecrate {Name "Preserved Collarbone"} → "Preserved Collarbone";
	// reforge Material "Vermilion Gold", class "rings" → "Reforge with Vermilion Gold";
	// Material "Crimson Iron", class "wands" → "Reforge with Crimson Iron (not confirmed for wands)"; likewise "staves"; Material "Scarlet Hide", class "foci" → "… (not confirmed for foci)".
func TestRenderDetails(t *testing.T)
	// Divine row (Uses [{Divine Orb 1 true}], Now 1.2, EV 1.89, Ahead 0.31, Behind 0.44): Details ==
	//  ["Rerolls every modifier value on the item, the good rolls too.", "Cost\t1 div", "Worth now\t1.2 div", "Worth after, on average\t1.9 div",
	//   "Ends worth more than now plus the cost\t31%", "Ends worth less than now\t44%", "Valued over 200 sample rerolls."]
	// Light row (Uses Orb of Annulment 0.02, Omen of Light 0.28; Now 1.2, EV 1.1, Ahead 0, Behind 1, Count 1, Mods 1, Outcomes [{Removed "13% increased Rarity of Items found"}]):
	//  ["Removes \"13% increased Rarity of Items found\", the item's desecrated modifier.", "Cost\t0.3 div",
	//   "Orb of Annulment 0.02 div and Omen of Light 0.28 div.", "Worth now\t1.2 div", "Worth after, on average\t1.1 div",
	//   "Ends worth more than now plus the cost\t0%", "Ends worth less than now\t100%", "No outcome gains more than the cost.", "1 outcome from 1 modifier."]
	// (the Divine row has no line 9; spec Revision 4 item 15)
	// Desecration row (sketch 2 Preserved Collarbone, Cost 0.04, AtLeast 0.4, Offers [{"+(16–30)% to Fire Resistance" 0.12}]):
	//  ["Cost\t0.04 div", "It offers three modifiers and you keep one.", "Rough odds: the weights of desecrated modifiers are not published.",
	//   "At least one offer gains more than the cost\tat least 40% of bones", "+(16–30)% to Fire Resistance\tat least 12% of bones"]
	// Reforge row (TestReforge's numbers, Eternal Gold unknown): ["This cannot be undone.", "Cost\t0.5 div", "Mark: \"13% increased Rarity of Items found\".",
	//  "Each mark becomes a random fractured modifier at the bench.", "The item must not be equipped.", "Vermilion Gold\t0.5 div",
	//  "Auric Gold\t1 div, modifier level 35 or more (not confirmed)", "Eternal Gold\tprice unknown, modifier level 50 or more (not confirmed)"]
	// Divine with Unconfirmed: the second detail is "What it does to fractured and desecrated values is not confirmed."
	// Bones: Strength "gnawed" adds "Gnawed bones work up to item level 64."; "ancient" adds "Ancient bones only offer modifiers of level 40 or more.";
	//   FullSide "prefix" adds "With the prefix side full, which side a bone adds to without a Necromancy omen is not confirmed."
	// Reforge with an Iron material ends with "Crimson Iron works up to item level 64."
	// A Light row with Count 1 and Mods 1 reads "1 outcome from 1 modifier."; Count 66, Mods 16 "66 outcomes from 16 modifiers."
	// An essence row with TierUnknown has, after its outcomes line, "Tier not known: the game's tier for this essence modifier is not in the data, so it is valued as an unknown tier."
	// Quality: Advice{Quality: 12} adds heading "Before you list it" and the detail
	//  "Quality is 12%: buyers see it as if it were 20%, so raising it does not change the price."
func TestWriteTextAndDebug(t *testing.T) // WriteText of a row with Details prints them one indent deeper; Debug prints, in order,
	// "--- variants ---", "--- outcomes: {title} ---" per shown row (with "raises the value", "same value", "lowers the value"),
	// "--- searches ---" then "(none)", "--- withheld ---", "--- reading ---".
```

`testdata/golden/sketch2.txt` (sketch 1's file is spec §10 sketch 1 in the same form, with full titles where the sketch truncates, e.g. `Perfect Essence of the Mind with Omen of Sinistral Crystallisation  −0.48 div`):

```
Best next step: Exalted Orb with Omen of Dextral Exaltation.
  Cost  0.07 div
  Exalted Orb 0.01 div and Omen of Dextral Exaltation 0.06 div.
  Worth now  0.35 div
  Worth after, on average  0.47 div
  Ends worth more than now plus the cost  34%
  Ends worth less than now  41%
  Ends with a modifier buyers ignore  30%
  One result in twenty is worth at least  1.1 div
  Most likely gain: +(16–30)% to Fire Resistance, 5%, then worth about 0.9 div.
  66 outcomes from 16 modifiers.
Also gains on average, after cost
  Chaos Orb with Omen of Whittling  +0.02 div
Could not be valued
  Preserved Collarbone  rough odds
Loses on average, after cost
  Swift Alloy  −0.05 div
  Orb of Annulment  −0.08 div
  Divine Orb  −0.64 div
Cannot be used on this item
  Perfect Exalted Orb  item level too low
  Reforge  nothing to mark
Values come from the listings found for this item, compared again as if the craft had happened.
Odds from POE2 How To Craft, patch 1.0.0.
```

- [ ] **Step 2: Run** `go test ./internal/craft/ -run 'Render|WriteText'` — FAIL.
- [ ] **Step 3: Implement** `render.go`. Decisions the tests leave: the verdict step's lines are spec §9.3 lines 1–13 as `fact`/`detail` Lines at Indent 1; every other row carries the same lines as `Details` (facts as "label\tvalue"); Divine has no line 9; lines 5 and 6 always, 7 only when filler > 0, 8 only when `display(Top) > display(V0 + C)`; a heading is emitted when the `Standing` changes; notes only when there is at least one row; `{±m}` uses "+" or "−" (U+2212) and `money(|v|, SigEstimate)`; a cost with `money(v, SigQuoted)`; a fact's Gain only on "Worth after, on average".
- [ ] **Step 4: Run** `go test -count=1 ./internal/craft/` — PASS; then the gate.

---

### Task 4: `internal/price` exports: `Revaluer` and `CurrencyCost`

Starts only after the backend fix wave in `internal/price` and `internal/trade` has landed. The unexported names below are today's; **re-check each one marked (re-check)** against the tree before using it, and adapt the call, not the behaviour.

**Files:**
- Create: `internal/price/revalue.go`, `internal/price/revalue_test.go`
- Modify (only if needed to share code, no behaviour change in `Run`): `internal/price/run.go` (factor the runner's setup into a constructor)

**Interfaces:**
- Consumes (re-check): `runner` and its fields `client`, `cache`, `rates`, `matcher`, `rules`, `league`, `game`; `run`'s setup in `run.go`; `(*runner).cachedSearch(ctx, "search", req)`; `(*runner).search`; `maxFetch`; `MaxLadderWait`; `(*trade.Limiter).Wait(trade.PolicySearch)` and `Sleep`; `*trade.RateLimitError`; `listing`, `queryResult`; `listedItemSummaryWith`; `mineSummaryWith`; `compareIn`; `profileOf`, `profile.units`; `itemKind`; `estimatePoolWith`; `defaultParams`; `inPool`; `(*rateResolver).get` and `converter.toDivine`; `withCurrentRoles`; `excludeListings`; `trade.BuildQueryWith(item, matcher, game, rules) *trade.Plan` and `Plan.Search`; `trade.IsLocalDamageText`, `trade.IsLocalDefenceText`; `GameLookup.ExchangeID`, `ExchangeCategory`; `sources.Ninja.Currency`, `Quote.Divine`.
- Produces (spec §7 "Needed from internal/price"):
```go
type Valuation struct { Divine, Low, High float64; Confidence Confidence; Support float64; Listings int; Unpriced string }
const (UnpricedDPS = "dps"; UnpricedDefences = "defences"; UnpricedNoStat = "no stat")
type Revaluer struct{ /* unexported */ }
func NewRevaluer(ctx context.Context, res *Result, opts Options, deps Deps) (*Revaluer, error)
func (v *Revaluer) Value(it *parser.Item) Valuation
func (v *Revaluer) Search(ctx context.Context, it *parser.Item, wait func(time.Duration)) (added int, err error)
func (v *Revaluer) Cost(ctx context.Context, name string) (divine float64, ok bool)
func (v *Revaluer) Replaceable(it *parser.Item) []int
const MaxAdviceSearches = 5
var ErrAdviceBudget = errors.New("price: advice search budget spent")
func CurrencyCost(ctx context.Context, deps Deps, opts Options, name string) (divine float64, ok bool)
```

- [ ] **Step 1: Write the failing tests** (fake trade API and `fakeMatcher` of `run_test.go`; `ladder_test.go`'s `fakeClock` for waits):

```go
func TestRevaluerValueOfCheckedItem(t *testing.T)
	// res from Run on the keyed-mod setup of run_test.go (keyedMine with keyedItem listings): rv.Value(res.Item).Divine ==
	// e.Value (±1e-9) and Confidence == e.Confidence, where e := estimatePoolWith(clone of res.Compared, res.Item.Class, now, defaultParams())
	// (not res.Headline: V0 is the pool's own estimate, spec §6.2); Unpriced "". 
func TestRevaluerValueOfHypothetical(t *testing.T)
	// keyedMine without its key mod is worth less than with it (both Value on the same Revaluer); the res's listings are unchanged
	// (Cmp pointers and Sets flags equal before and after).
func TestRevaluerUnpriced(t *testing.T)
	// a body armour res: adding "+50 to Evasion Rating" (local defence) → Unpriced "defences"; a bow res: adding "Adds 3 to 9 Physical Damage"
	// → "dps"; adding a line the fakeMatcher does not know → "no stat"; the checked item itself → "".
func TestRevaluerSearch(t *testing.T)
	// the fake API answers the hypothetical's exact query with 4 listings (2 ids already in res.Compared) → added 2; Value afterwards uses 2 more
	// listings; a second Search of the same hyp is served from the result cache (no request, budget unchanged).
	// The 6th uncached search → ErrAdviceBudget (no request).
func TestRevaluerSearchWaits(t *testing.T)
	// limiter needs 4 s → wait called once with 4 s, then the search runs; limiter needs 11 s (> MaxLadderWait) → *trade.RateLimitError, no request, wait not called.
func TestRevaluerReplaceable(t *testing.T)
	// rareHelmet with a trash mod (a modvalue Trash line) → its header listed; its key mod and its local defence lines not listed.
func TestCurrencyCost(t *testing.T)
	// "Divine Orb" → 1, true, no request; "Exalted Orb" with the fake poe.ninja exchange answer → its Quote.Divine, true; an unknown name → 0, false.
func TestCurrencyCostOffline(t *testing.T) // Review Focus 4
	// poe.ninja handler returns 503 → 0, false; DisableNinja → 0, false without a request.
func TestNewRevaluerNeedsListings(t *testing.T) // a res with no comparable listing → error, nil Revaluer.
func BenchmarkRevaluerValue(b *testing.B)        // 200 listings; target ≤ 2 ms/op (spec §4.1); report the number.
```

- [ ] **Step 2: Run** `go test ./internal/price/ -run 'Revaluer|CurrencyCost'` — FAIL.
- [ ] **Step 3: Implement** `revalue.go`. Decisions the tests leave: the Revaluer keeps its own copy of `res.Compared` (each listing's summary and `profileOf` computed once) and never writes to `res`; `Value` builds `mineSummaryWith(hyp, matcher, rules)`, compares every pooled listing with `compareIn(class, mine, l.Item)` on a copy, then `estimatePoolWith(copy, class, now, defaultParams())`; `Confidence` and `Listings` (= `Used`) from the estimate; memoised by the hyp's sorted explicit lines. `Unpriced`: the first explicit line that is in the hyp and not in the checked item, or the reverse, that is a local damage line on a weapon (`itemKind`), a local defence line on armour, or has no stat in the hyp's summary. `Search`: the exact search `trade.BuildQueryWith(hyp, …).Search` through the same result cache kind ("search"), `maxFetch` and TTL as the ladder; listings converted as `priceListings` does (rates, excluded items), de-duplicated by ID. `Cost` memoises `CurrencyCost`. `CurrencyCost`: spec §8. `Replaceable`: spec §5 (`ReplaceableUnits = 0.2`; units of the profile with and without the header group; not local; not feeding a pseudo filter of `trade.BuildQueryWith(it, …).Search` (re-check how the plan exposes pseudo filters)).
- [ ] **Step 4: Run** `go test -count=1 ./internal/price/` — PASS; benchmark once; then the gate.

---

### Task 5: Wiring: overlay, `--crafts`, README, end to end

**Files:**
- Create: `crafts.go` (package main), `crafts_test.go`
- Modify: `main.go` (`checkFlags.crafts`, `parseFlags`, `printUsage`, `runCheck`, `runDebug`)
- Modify: `README.md` (a "Craft advice" section)

**Interfaces:**
- Consumes: `craft.Advise`, `craft.Inputs`, `craft.Offered`, `craft.Render`, `craft.WriteText`, `craft.Debug`, `craft.Money`, `craft.Line`, `craft.MaxSearches` (Tasks 2–3); `price.NewRevaluer`, `price.Valuation`, `price.Unpriced*`, `price.MaxAdviceSearches` (Task 4); `numfmt.ToMoney`, `numfmt.Converter` (Task 1); `htc.New`, `(*htc.Engine).SetBudget`, `Upstream()`, `Patch()`; `ui.CraftsFunc`, `ui.CraftStatus`, `ui.CraftAdvice`, `ui.CraftLine`, `ui.CraftVerdict`, `ui.CraftFact`, `ui.CraftDetail`, `ui.CraftHeading`, `ui.CraftStep`, `ui.CraftNote`.
- Produces (package main):
```go
type crafter struct {
	opts      price.Options
	deps      func() price.Deps // ready once the check has run
	engine    func() (*htc.Engine, error) // built once (sync.Once) on first use
	newValuer func(ctx context.Context, res *price.Result) (craft.Valuer, error) // the price adapter; tests swap it
}
func (c *crafter) run(ctx context.Context, res *price.Result, report func(ui.CraftStatus)) ui.CraftAdvice // a ui.CraftsFunc
func craftsFor(item *parser.Item, c *crafter) ui.CraftsFunc // nil unless craft.Offered(item)
func uiLines(lines []craft.Line) []ui.CraftLine
func moneyFor(res *price.Result) craft.Money
type priceValuer struct{ rv *price.Revaluer }  // implements craft.Valuer
func flagError(f checkFlags) error              // "--crafts needs --debug"
func printCrafts(w io.Writer, ctx context.Context, c *crafter, res *price.Result) // the --crafts output
```

- [ ] **Step 1: Write the failing tests** (`crafts_test.go`):

```go
func TestParseFlagsCrafts(t *testing.T) // parseFlags({"--debug","--crafts"}).crafts; flagError(parseFlags({"--crafts"})).Error() == "--crafts needs --debug"; with --debug nil.
func TestUILines(t *testing.T)          // each craft LineKind maps to its ui kind; Right → Cost; Text, Indent, Gain, Details kept.
func TestCraftMoneyCheapItem(t *testing.T) { // Review Focus 3; rates 1 div = 195.8 ex = 30.8 chaos
	// headline 0.5 exalted: moneyFor(res)(0.0051, 3) == "0.999 ex"; moneyFor(res)(0.00001, 3) == "511 per ex"
	// headline 7 divine: moneyFor(res)(0.004, 3) == "0.123 chaos"; (0.004, 2) == "0.12 chaos"; (1.1, 2) == "1.1 div"
	// no headline: divine; no rates: (0.004, 2) == "250 per div"
}
func TestValuerAdapter(t *testing.T)    // price.Valuation{Confidence: "medium", Unpriced: price.UnpricedDPS} → craft.Valuation{Confidence: craft.Medium, Unpriced: craft.PricedByDPS};
	// "high"→High, "low"→Low, ""→NoConfidence; "defences"→PricedByDefences; "no stat"→NoTradeStat.
func TestMaxSearchesAgree(t *testing.T) // craft.MaxSearches == price.MaxAdviceSearches == 5
func TestCraftsForOnlyOffered(t *testing.T) // craftsFor(Kaom's Heart capture) == nil; craftsFor(Dire Nail capture) != nil
func TestCraftsSkullWhorlEndToEnd(t *testing.T) {
	// internal/htc/testdata/items/ring_skull_whorl.txt (the user's ring); res := &price.Result{Item: parsed, Headline: 1.2 divine, Rates as above};
	// crafter with the real engine (budget 5 min) and newValuer returning a fake (V0 1.2 high; fire +1; costs Chaos Orb 0.01, Orb of Annulment 0.02, Omen of Light 0.28).
	// ui lines: [0] == {Kind: CraftVerdict, Text: "Best next step: Chaos Orb."}; a CraftStep "Orb of Annulment with Omen of Light" with Cost "−0.3 div"; heading "Cannot be used on this item"
	// followed by steps ("Exalted Orb","no open slot"), ("Desecration","already desecrated"), ("Omen of Whittling","not confirmed here"),
	// ("Reforge","nothing to mark"); the last two lines are the notes; no step titled with "Exalted Orb with", "Collarbone" or "Gnawed".
	// report received ui.CraftStatus{Text: "Working out the crafts…"} first.
}
func TestCraftsCancelledRetry(t *testing.T) // Review Focus 5: a cancelled ctx → ui.CraftAdvice{Retry: true}, no Lines.
func TestPrintCrafts(t *testing.T)          // printCrafts on the same setup: sections in order "=== crafts ===", "--- variants ---", "--- outcomes: ",
	// "--- searches ---", "--- withheld ---", "--- reading ---", "--- engine ---", then
	// "POE2 How To Craft 9ff1ada19e035e4a93675ce6bd92e908933b7481 (2026-12-16), patch 1.0.0".
```

- [ ] **Step 2: Run** `go test . -run 'Crafts|UILines|Money|Valuer|MaxSearches|PrintCrafts'` — FAIL.
- [ ] **Step 3: Implement.** Decisions the tests leave:
  - `runCheck`: `if err := flagError(flags); err != nil { fail(true, uiOpts, err); return }` before reading the item; `uiOpts.Crafts = craftsFor(item, c)` before `ui.Show`, where the crafter's `deps` is filled by the price goroutine before it sends the final result.
  - `crafter.run`: `newValuer` returns nil (no error) in the No price state (`price.NewRevaluer` error); engine errors go to `Inputs.EngineErr`; `Report` forwards `ui.CraftStatus{Text: status, Advice: &ui.CraftAdvice{Lines: uiLines(craft.Render(sofar, money))}}` (Advice nil when sofar is nil); a cancelled run returns `ui.CraftAdvice{Retry: true}`.
  - `moneyFor`: unit = `res.Headline.Unit`, divine when zero; the divine value is converted with `res.Rates.FromDivine` (divine when it fails), then `numfmt.ToMoney(v, unit, sig, conv).String()`.
  - `runDebug` with `--crafts`: after `printListings`, `printCrafts(os.Stdout, ctx2, c, res)` with `ctx2` a fresh 60 s context (the check's own may be spent). `printCrafts` writes "=== crafts ===", `craft.WriteText(craft.Render(a, money))`, `craft.Debug`, "--- engine ---" and the engine line (`Upstream().Commit`, `CommitDate` as 2006-01-02, `Patch()`); on cancel "crafts: " and the error.
  - `printUsage`: `pricerth check [--debug [--crafts] | --json | --dry-run] …` and `  --crafts      with --debug: print the craft advice and its odds`.
- [ ] **Step 4: README.** Add a "Craft advice" section: press S after a check for the Crafts panel (what the verdict and the rows mean, in two short paragraphs from spec §1 and §9); `pricerth check --debug --crafts --file item.txt` for the full table; the AGPL sentence of spec §12 verbatim; the credit: "Crafting odds come from POE2 How To Craft (https://github.com/Dboire9/POE2_HTC, commit 9ff1ada, AGPL-3.0); its code and data are in internal/htc, see internal/htc/NOTICE.md."
- [ ] **Step 5: Run** `go test -count=1 .` — PASS; then the gate; then by hand `go run . check --debug --crafts --file internal/htc/testdata/items/ring_skull_whorl.txt` only if the user allows network (it prices the item live) — otherwise skip and say so.
