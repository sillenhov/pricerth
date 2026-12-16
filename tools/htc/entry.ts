// Bundle entry for internal/htc/engine.js: re-exports from the upstream POE2 How To Craft sources and
// nothing else — no code of pricerth's is in the bundle. `htc-upstream/` is the pinned upstream clone,
// mapped by tools/htc/build.sh with esbuild's --alias. pricerth's own JavaScript is internal/htc/glue.js.

// Patch data: parsed JSON -> the engine's indexed snapshot.
export { indexPatch } from 'htc-upstream/packages/engine/src/indexPatch.ts';

// Reading an item: the base by its printed name, and each modifier group by its lines. (Upstream's own
// text reader, parseItemText/readPastedItem, is not used: it misses 1.0's two-word headers.)
export { baseNameIndex, findBase, findBaseInName } from 'htc-upstream/packages/engine/src/baseLookup.ts';
export { TABLET_CATEGORY } from 'htc-upstream/packages/engine/src/types.ts';
export { resolveMods } from 'htc-upstream/packages/engine/src/resolveMods.ts';
export { tierDisplay, tierFit } from 'htc-upstream/packages/engine/src/tierFit.ts';

// The item model: pools, exclusion groups, limits, runes, assumed weights.
export { resolveMod, familiesOf } from 'htc-upstream/packages/engine/src/pool.ts';
export { limitsOf } from 'htc-upstream/packages/engine/src/item.ts';
export { withRunes, usesAssumedPool } from 'htc-upstream/packages/engine/src/runes.ts';
export { assumedWeightsFor } from 'htc-upstream/packages/engine/src/assumedWeights.ts';

// One step's probability: the engine's own single-step evaluator, and the primitives it does not expose
// per tier (desecration) or per bone grade (the Ancient bone's floor).
export { stepProbability } from 'htc-upstream/packages/engine/src/plan.ts';
export {
  desecrationProbability, desecrationBossAnySideProbability, desecrationOffered,
  desecrationBoneFor, bossOmenAllowed, isEssenceMod, ANCIENT_BONE_FLOOR, DESECRATION_OFFER_COUNT,
} from 'htc-upstream/packages/engine/src/probability.ts';

// Upstream's names for what a step spends: omen ids and essence levels.
export { stepOmenIds, essenceLevelOf } from 'htc-upstream/packages/optimizer/src/cost.ts';
