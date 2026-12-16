# Pricing and crafting passes

Start from the 21:28 build. Preserve the existing hotkey, compact price view, one-action controls, instant-buyout searches, shared rate limiter and exclusion of the checked listing. Use the existing engine and recorded data. Keep the work local.

| Pass | Deliverable | Acceptance check |
| --- | --- | --- |
| 1. Estimation | Measure disagreement between comparable asks after stat adjustments. Reflect uncertainty in confidence. Evaluate price changes against the existing estimator. | Reprice recorded items from their peers. Report disappearance separately from unchanged listings. Check fresh undercuts, one seller and price limits. |
| 2. Market validation | Compare a high-impact predicted outcome against a separate trade search. Show what was checked, how many comparable asks exist and any disagreement. | No searches on a normal price check for this feature. Enforce the advisor's request budget, exclusion rules, cancellation and cache. Avoid presenting a model prediction as a verified sale. |
| 3. Planning | Compare a two-step craft with stopping and single steps. Include joint probabilities and total cost. Allow a spending limit. | Check branch probabilities and costs on actual engine outcomes. Respect item restrictions, missing prices and the configured budget. |
| 4. Coverage | Use supported normal and magic item transitions. Cover additional engine-supported variants where odds permit. | Test eligible and blocked items. Explain missing data and distinguish available outcomes from profitable recommendations. |
| 5. History and model evaluation | Store limited local observations by item and league. Evaluate a trained model on held-out pools. | Store no raw item text, seller identity, session, search link or listing ID. Test retention and repeat checks. Compare log error and large misses using unseen pools. |
| 6. Listing strategy | Show quick, fair and patient asking prices with the evidence in Details and text output. | Respect units, price limits and uncertainty. Avoid invented spreads and guarantees about sale time. Verify dense and short layouts. |

Run offline tests, race checks for affected packages, vet, build and off-screen renders. Keep the previous binary until the successor passes. No changes to Git history, licensing, system installation or external publishing.

## Implementation record

1. The estimator excludes fresh outliers from training and moderates confidence when sellers repeat or adjusted asks diverge. See [measurements](../../pricing.md#how-accurate-it-is).
2. The advisor checks one possible outcome against an independent set of sellers when eligible. A large disagreement can withdraw the recommendation.
3. Annulment branches compare stopping against three Exalted Orb strengths. The spending limit covers each possible path.
4. Normal and magic items have a cost and odds view. Eligible rare items show additional bone and omen combinations. See [the scope and assumptions](../specs/2026-12-16-craft-advisor-design.md#17-crafting-and-price-checks-after-version-1).
5. Local history is capped at 4,096 observations and 30 days. The experimental correction missed more recorded asks than the baseline, so it remains an offline evaluation.
6. Well-supported checks show quick, fair and patient asks. Details and command-line output carry the supporting figures. See [reading the guide](../../overlay.md#setting-an-asking-price).
