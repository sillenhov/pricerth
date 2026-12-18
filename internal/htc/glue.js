// glue.js — pricerth's own JavaScript around the POE2 How To Craft engine (engine.js, global `HTC`).
//
// Not upstream's code, and not generated: it is what turns the engine's functions into the calls the
// Go wrapper makes. Every call takes and returns JSON strings. Nothing is kept between calls except
// the indexed patch data built once by htcInit and TEMPLATES, a cache of each modifier's text
// template (set whole, once per modifier, from the data, which does not change), so a call the host
// interrupts leaves nothing behind that a later call could see half-made.
//
// What this file decides, and what it leaves to the engine:
//   - The item arrives already read by pricerth's parser, one group per advanced-copy header. Upstream's
//     own text reader is not used: its header pattern (parseItem.ts:92, `^\{\s*(\w+)\s+Modifier`) takes
//     one word before "Modifier", so 1.0's `{ Desecrated Suffix Modifier "of Raiding" (Tier: 2) }` loses
//     its side, tier and flag. Each group is resolved by upstream's `resolveMods`, the base by
//     upstream's `findBase`; the header then settles the candidate, or the group is not read.
//   - Every probability is the engine's: `stepProbability` (plan.ts), the engine's own one-step
//     evaluator, for every currency but desecration, whose per-tier and bone-grade numbers come from the
//     probability.ts primitives that `stepProbability` itself calls — and are checked against it.
//   - The per-tier split is P(tier index >= i) - P(tier index >= i+1), both from the engine.
//   - Tiers and names are the game's: an ordinary tier's number is the engine's count (`tierDisplay`);
//     a crafted modifier is named after the ordinary tier with the same values (`twinOf`).
//   - No game rule is added here: what the engine allows, this reports; the Go side checks the tables.
'use strict';

var DATA = null;
var BASE_INDEX = null;
var CLASSES = null;

function htcInit(modsJSON, basesJSON, essencesJSON) {
  const bases = JSON.parse(basesJSON);
  DATA = HTC.indexPatch(JSON.parse(modsJSON), bases);
  BASE_INDEX = HTC.baseNameIndex(DATA);
  CLASSES = classesOf(bases);
  const essences = JSON.parse(essencesJSON);
  if (essences.patch !== DATA.patch) {
    throw new Error(`mixed-patch data: mods=${DATA.patch} essences=${essences.patch}`);
  }
  return JSON.stringify({ patch: DATA.patch, mods: DATA.mods.size, bases: DATA.bases.size });
}

// ---- Reading ----------------------------------------------------------------------------------

/**
 * The item classes, as the game prints "Item Class:", that the data has a base of: each base's
 * `class`, and the class of a category the data renamed ("Shields" for Shields_str, now Tower_Shields):
 * the category's name without its attribute suffix, underscores as spaces.
 */
function classesOf(bases) {
  const out = new Set(bases.items.map((b) => b.class));
  for (const [from, to] of Object.entries(bases.renamedBases || {})) {
    if (bases.items.some((b) => b.category === to)) out.add(from.replace(/(_(str|dex|int))+$/, '').replace(/_/g, ' '));
  }
  return out;
}

function modOf(id) {
  return HTC.resolveMod(DATA, id);
}

/** Runes whose printed effect the engine applies (`withRunes`, runes.ts), as the game prints them. */
const RUNE_EFFECTS = [
  { re: /^Can have 1 additional Crafted Modifier$/i, id: 'astrids-creativity' },
  { re: /^\+1 Suffix Modifier allowed$/i, id: 'serles-triumph' },
];

/**
 * The lines that are not explicit modifiers — runes, enchantments, implicits, granted skills — and may
 * still change what a craft can do. They take no part in crafting otherwise, so any other such line is
 * left out of the reading, whatever it says ("Bow Attacks fire an additional Arrow", "Socket-bound",
 * "Bonded: 25% increased Fire Damage").
 *   - A rune line naming an effect the engine applies becomes that rune's id (once; a second copy of
 *     the same rune is an effect the engine does not count).
 *   - Effects the engine cannot apply, returned as such: a rune line that speaks of modifiers (a pool
 *     rune's "Can roll … modifiers", an Aldur rune's "Transforms … modifiers") or of Aldur (the
 *     conversion runes: "Forged by the Passion of Aldur"); a line of any kind that changes how many
 *     modifiers are allowed or speaks of prefixes, suffixes or affixes ("Has 1 additional Prefix"); a
 *     line that is not a rune and speaks of crafted modifiers (the engine applies that only as a rune).
 */
function effectsOf(lines) {
  const runes = [];
  const unread = [];
  for (const e of lines) {
    const rune = e.kind === 'rune';
    const hit = rune ? RUNE_EFFECTS.find((r) => r.re.test(e.line)) : undefined;
    if (hit !== undefined && !runes.includes(hit.id)) runes.push(hit.id);
    else if (hit !== undefined || (rune && (/modifier/i.test(e.line) || /\bAldur\b/i.test(e.line))) ||
      /\bmodifiers?\b.*\ballowed\b/i.test(e.line) || /\b(prefix|prefixes|suffix|suffixes|affix|affixes)\b/i.test(e.line) ||
      (!rune && /crafted modifier/i.test(e.line))) {
      unread.push(e.line);
    }
  }
  return { runes, unread };
}

function sameRanges(a, b) {
  return a.length === b.length && a.every((r, i) => r[0] === b[i][0] && r[1] === b[i][1]);
}

/**
 * The ordinary tier the game names a crafted modifier after. An Essence, Perfect Essence or Alloy
 * modifier's tier is named after the essence in the data ("Greater Essence of Abrasion"), while the
 * game prints it under the ordinary tier with the same values ("Razor-sharp" (Tier: 3)): the one tier,
 * among the base's ordinary modifiers on the same side with the same template, whose ranges equal the
 * crafted tier's. undefined when no tier or more than one has them: the game's name is then not known.
 */
function twinOf(base, mod, tier) {
  if (!HTC.isEssenceMod(mod)) return undefined;
  const pool = mod.type === 'prefix' ? base.pools.normal.prefixes : base.pools.normal.suffixes;
  let hit;
  for (const id of uniq(pool)) {
    const m = modOf(id);
    if (m === undefined || HTC.isEssenceMod(m) || m.type !== mod.type || m.text !== mod.text) continue;
    for (const t of m.tiers) {
      if (!sameRanges(t.ranges, tier.ranges)) continue;
      if (hit !== undefined) return undefined;
      hit = { name: t.name, tier: HTC.tierDisplay(m, t.name), tiers: m.tiers.length, modId: id };
    }
  }
  return hit;
}

/** An essence's (or alloy's) name as the game prints it, from the tier name the data gives it. */
function gameEssenceName(tierName) {
  return GAME_ESSENCE_NAMES[tierName] || tierName;
}

/**
 * One modifier as read. `tierName` is the engine's tier (`engineTier`, what the engine state holds).
 * What the item shows is the game's: an ordinary modifier's tier as the data names and counts it; a
 * crafted modifier's as its header printed it, or on a plain copy the tier `twinOf` names (none: "" and
 * 0). `essence` is the game's name of a crafted modifier's essence.
 */
function placedOf(base, id, tierName, g, flags) {
  const mod = modOf(id);
  const tier = mod.tiers.find((t) => t.name === tierName);
  if (tier === undefined) throw new Error(`${id} has no tier named "${tierName}"`);
  const crafted = HTC.isEssenceMod(mod);
  let shown = { name: tierName, tier: HTC.tierDisplay(mod, tierName) };
  if (crafted) {
    const twin = g.header > 0 ? undefined : twinOf(base, mod, tier);
    shown = g.header > 0 ? { name: g.tierName, tier: g.tier } : twin === undefined ? { name: '', tier: 0 } : twin;
  }
  const placed = {
    header: g.header, modId: id, family: mod.family, groups: HTC.familiesOf(mod).slice(), side: mod.type,
    source: mod.source, text: mod.text, tierName: shown.name, tier: shown.tier, tiers: mod.tiers.length,
    engineTier: tierName, essence: crafted ? gameEssenceName(tierName) : '',
    itemLevel: tier.ilvl, ranges: tier.ranges, lines: g.lines.slice(),
    fractured: flags.fractured === true, desecrated: flags.desecrated === true || mod.source === 'desecrated',
    crafted, sanctified: flags.sanctified === true,
  };
  // Only when true, so that a reading without a catalyst is what it was before catalysts were read.
  if (flags.scaled === true) placed.scaled = true;
  return placed;
}

/** Every (mod, tier) a resolved line allows among `ids`, as candidates. */
function candidatesOf(base, line, ids, g, flags) {
  const out = [];
  for (const id of ids) {
    const f = qualityIn(line, id) > 0 ? Object.assign({}, flags, { scaled: true }) : flags;
    for (const name of line.tiersOf.get(id) || []) out.push(placedOf(base, id, name, g, f));
  }
  return out;
}

const quoted = (xs) => xs.map((x) => `"${x}"`).join(', ');

/**
 * One header group: its lines resolved by `resolveMods` on their own, as upstream reads an advanced
 * paste (src/lib/pasteItem.ts:175-182), then settled by what the header printed:
 *   - side: only candidates on the stated side;
 *   - crafted: a `Crafted` header is an Essence, Perfect Essence or Alloy modifier (`isEssenceMod`) and
 *     any other header is not. The game names a crafted modifier's tier after the ordinary tier with
 *     the same values ("Razor-sharp"), which is not how the data names essence tiers, so the engine's
 *     tier is the one its roll allows; the header's name and number are what the item shows, and when
 *     an ordinary tier has the essence tier's values (`twinOf`) the header must name that tier;
 *   - tier: any other header names the tier as the data spells it; the roll must allow that tier, and
 *     the header's tier number must equal the engine's count (`tierDisplay`).
 * When the lines, in the printed order, are not one modifier, the group is read by its header in
 * another order of its lines (`byHeader`).
 * Anything left open is not read: an ambiguity when several readings remain, unresolved when none.
 */
function readGroup(base, g, level, out, cat) {
  const r = resolve(base, g.lines, level, g, cat);
  let res;
  if (r.unresolved.length === 0 && r.resolved.length === 1) {
    res = settle(base, g, r.resolved[0], level);
  } else {
    res = byHeader(base, g, level, cat, r.unresolved.length > 0
      ? `no ${base.id} modifier reads ${quoted(r.unresolved.map((u) => u.line))}`
      : `the lines under one header read as ${r.resolved.length} modifiers`);
  }
  const lines = g.lines.slice();
  if (res.placed !== undefined) out.placed.push(res.placed);
  else if (res.ambiguous !== undefined) out.ambiguous.push(Object.assign({ header: g.header, lines }, res.ambiguous));
  else out.unresolved.push({ header: g.header, lines, reason: res.unread });
}

/** Upstream's `within` (tierFit.ts): a range of negatives holds the magnitude a "reduced" line prints. */
function within(range, v) {
  const lo = Math.min(...range);
  const hi = Math.max(...range);
  if (hi <= 0 && lo < 0) return Math.abs(v) >= -hi && Math.abs(v) <= -lo;
  return v >= lo && v <= hi;
}

/** The numbers of a modifier's text as upstream's reader matches them (`TOKEN` in resolveMods.ts). */
const NUMBER = /[+-]?(?:#|\d+(?:\.\d+)?)/g;

/**
 * Whether a roll — the values a reading took, in the order of the data's text — is the tier's: with
 * one range per number of the text, every value inside its range ("5%" of "5% increased Light Radius"
 * has the range [5,5]); with fewer, one range per "#", and every number the text writes without a
 * range printed as written ("+1 to Level of all Spell Skills"). A text with no number says "an" ("Loads
 * an additional bolt"): it is one, and fits a tier whose ranges are each [1,1] ("of Shelling", not "of
 * Bursting" with [2,2]). Upstream's own fit (`tiersFitting`) does not check a roll when only one tier
 * can roll, nor when the counts differ, so this is checked here for the tier the reading settles on.
 */
function rollFits(mod, tier, values, q) {
  const tokens = (mod.text || '').match(NUMBER) || [];
  if (values.length !== tokens.length) return false;
  if (tokens.length === 0) return tier.ranges.every((r) => within(r, 1));
  const d = q > 0 ? precisionOf(mod) : 0;
  if (tier.ranges.length === tokens.length) return tier.ranges.every((r, i) => withinQ(r, values[i], q, d));
  const open = (tok) => tok.replace(/^[+-]/, '') === '#';
  if (tier.ranges.length !== tokens.filter(open).length) return false;
  let k = 0;
  return tokens.every((tok, i) => (open(tok) ? withinQ(tier.ranges[k++], values[i], q, d)
    : q > 0 ? withinQ([Number(tok), Number(tok)], values[i], q, d) : Number(tok) === values[i]));
}

/*
 * Catalyst quality on a copy that prints values after quality. "Quality (Lightning Modifiers): +20%"
 * multiplies the values of every modifier with the "lightning" tag by f = 1 + 20/100. The game's own
 * advanced copy marks each such header "— 20% Increased" and prints the roll before the increase:
 * those are read as without quality, and the Go side sends no catalyst for an item with any marker.
 * A copy with a catalyst line and no marker (a plain copy, a trade listing converted to the advanced
 * format) prints the value after quality beside the range before it ("Adds 3(1-3) to 60(48-59)"):
 * that is the case below. `q` is the quality in percent that applies to a modifier: the item's, when
 * one of the modifier's tags is the catalyst's type, else 0. With q = 0 every function here is the
 * one it stands beside, unchanged.
 */

/** The most decimals any bound of any of `mod`'s tiers is written with: the precision its rolls print at. */
function precisionOf(mod) {
  let d = 0;
  for (const t of mod.tiers) {
    for (const r of t.ranges) {
      for (const x of r) d = Math.max(d, (String(x).split('.')[1] || '').length);
    }
  }
  return d;
}

/** x × (100 + q) / 100 rounded by `round` (Math.floor, Math.ceil) at d decimals (29.1 → 34.92 → 34.9 at 1). */
function scaledBound(x, q, round, d) {
  const p = Math.pow(10, d);
  return round((Math.round(x * p) * (100 + q)) / 100) / p;
}

/**
 * `within`, the range scaled by quality q: [floor(lo × f), ceil(hi × f)] at d decimals (the
 * modifier's precision), the mirror image below zero.
 */
function withinQ(range, v, q, d) {
  if (!(q > 0)) return within(range, v);
  const lo = Math.min(...range);
  const hi = Math.max(...range);
  if (hi <= 0 && lo < 0) {
    const m = Math.abs(v);
    return m >= scaledBound(-hi, q, Math.floor, d) && m <= scaledBound(-lo, q, Math.ceil, d);
  }
  return v >= scaledBound(lo, q, Math.floor, d) && v <= scaledBound(hi, q, Math.ceil, d);
}

/** upstream's `tierFit` (tierFit.ts), every range scaled by quality q; upstream's own when q = 0. */
function tierFitQ(mod, values, level, q) {
  if (!(q > 0)) return HTC.tierFit(mod, values, level);
  const rollable = level === undefined ? mod.tiers : mod.tiers.filter((t) => t.ilvl <= level);
  const names = rollable.filter((t) => rollFits(mod, t, values, q)).map((t) => t.name);
  if (names.length > 0) return { names, sanctified: false };
  const best = mod.tiers[mod.tiers.length - 1];
  if (best === undefined || best.ranges.length !== values.length || values.length === 0) return { names: [], sanctified: false };
  // upstream's aboveEveryTier, scaled: no value below the best tier's range, one above it
  const d = precisionOf(mod);
  let higher = false;
  for (let i = 0; i < best.ranges.length; i++) {
    const a = best.ranges[i].map(Math.abs);
    const v = Math.abs(values[i]);
    if (v < scaledBound(Math.min(...a), q, Math.floor, d)) return { names: [], sanctified: false };
    if (v > scaledBound(Math.max(...a), q, Math.ceil, d)) higher = true;
  }
  return higher ? { names: [best.name], sanctified: true } : { names: [], sanctified: false };
}

/** A tag as compared with a catalyst's type: case folded, "_" as a space, a trailing "s" dropped. */
const tagKey = (t) => String(t).toLowerCase().replace(/[\s_]+/g, ' ').trim().replace(/s$/, '');

/** A modifier's text as upstream's reader matches it: numbers as "#", whitespace folded, case folded. */
const templateOf = (text) => (text || '').replace(NUMBER, '#').replace(/\s+/g, ' ').trim().toLowerCase();

/**
 * The tags that say whether a catalyst applies to modifier `id` read under header group `g`: the
 * header's own, when the copy prints any; else the data's for the modifier, a tag ending in "_mod"
 * (a desecrated modifier's boss, "ulaman_mod") not counted; else, for a modifier the data gives none
 * (essence and desecrated modifiers, mostly), those of the base's ordinary modifiers with the same
 * text. None of the three: no tags, and no catalyst applies (no ring or amulet desecrated modifier
 * has an ordinary twin).
 */
function catalystTags(base, g, id) {
  if (g.tags !== undefined && g.tags.length > 0) return g.tags;
  const mod = modOf(id);
  const own = (mod.tags || []).filter((t) => !/_mod$/.test(t));
  if (own.length > 0) return own;
  const text = templateOf(mod.text);
  const out = [];
  for (const x of uniq(base.pools.normal.prefixes.concat(base.pools.normal.suffixes))) {
    const m = modOf(x);
    if (m.source === 'normal' && templateOf(m.text) === text) out.push(...(m.tags || []));
  }
  return out;
}

/** The quality (percent) the item's catalyst `cat` gives modifier `id` under group `g`; 0 when none. */
function qualityOf(base, g, id, cat) {
  if (cat === undefined) return 0;
  const want = tagKey(cat.type);
  return catalystTags(base, g, id).some((t) => tagKey(t) === want) ? cat.quality : 0;
}

/** The quality a row (see `resolve`) gives modifier `id`; 0 on a row read without a catalyst. */
function qualityIn(line, id) {
  return line.qualityOf === undefined ? 0 : line.qualityOf.get(id) || 0;
}

/** The values a row read for modifier `id`. */
function valuesIn(line, id) {
  return line.valuesOf === undefined ? line.values : line.valuesOf.get(id);
}

/** templateOf a modifier's text, kept: the data does not change once loaded. */
const TEMPLATES = new Map();
function modTemplate(id) {
  let t = TEMPLATES.get(id);
  if (t === undefined) {
    t = templateOf(modOf(id).text);
    TEMPLATES.set(id, t);
  }
  return t;
}

/** The ids upstream's reader tries for a base, in its order (`poolMods`, resolveMods.ts). */
function poolIds(base) {
  return uniq([base.pools.normal, base.pools.desecrated, base.pools.essence].reduce((a, p) => a.concat(p.prefixes, p.suffixes), []));
}

const NO_POOL = { prefixes: [], suffixes: [] };

/**
 * `resolveMods` for an item with a catalyst. Which lines form a row does not depend on the values, but
 * which modifiers of a row's candidates upstream keeps does (`one`: those whose tiers fit, else those
 * above every tier, else all), and its fit knows no quality. So each row's candidates are found again —
 * every modifier of the base whose text reads the row's lines, as upstream matches them one modifier at
 * a time — and kept by the same rule with the quality each one is given (`tierFitQ`). The row then
 * carries every kept modifier's values and quality.
 */
function refit(base, row, level, g, cat) {
  const found = [];
  const template = templateOf(row.lines.join('\n'));
  for (const id of poolIds(base)) {
    // Only a modifier whose text has the row's template can read it; upstream's reader decides.
    if (modTemplate(id) !== template) continue;
    const alone = Object.assign({}, base, { pools: { normal: { prefixes: [id], suffixes: [] }, desecrated: NO_POOL, essence: NO_POOL } });
    const r = HTC.resolveMods(DATA, alone, row.lines, level > 0 ? { level } : {});
    if (r.unresolved.length > 0 || r.resolved.length !== 1 || r.resolved[0].lines.length !== row.lines.length) continue;
    const values = r.resolved[0].values;
    const q = qualityOf(base, g, id, cat);
    found.push({ id, values, q, fit: tierFitQ(modOf(id), values, level > 0 ? level : undefined, q) });
  }
  if (found.length === 0) throw new Error(`no modifier of ${base.id} reads ${quoted(row.lines)} alone`);
  const plain = found.filter((f) => f.fit.names.length > 0 && !f.fit.sanctified);
  const anyFit = found.filter((f) => f.fit.names.length > 0);
  const kept = plain.length > 0 ? plain : anyFit.length > 0 ? anyFit : found;
  const ids = kept.map((f) => f.id);
  // upstream's `pick`: the one modifier, or the one ordinary modifier among several
  const normal = ids.filter((id) => modOf(id).source === 'normal');
  const modId = ids.length === 1 ? ids[0] : normal.length === 1 ? normal[0] : undefined;
  const fit = modId === undefined ? undefined : kept[ids.indexOf(modId)].fit;
  const out = Object.assign({}, row, {
    modIds: ids,
    modId,
    values: kept[kept.length - 1].values,
    tiersOf: new Map(kept.map((f) => [f.id, f.fit.names])),
    tierNames: fit === undefined ? [] : fit.names,
    tierName: fit !== undefined && fit.names.length === 1 ? fit.names[0] : undefined,
    sanctified: fit === undefined ? false : fit.sanctified,
    valuesOf: new Map(kept.map((f) => [f.id, f.values])),
    qualityOf: new Map(kept.map((f) => [f.id, f.q])),
  });
  if (row.alternative !== undefined) out.alternative = row.alternative.map((alt) => refit(base, alt, level, g, cat));
  return out;
}

/** `resolveMods` on `lines`, its rows found again for the item's catalyst `cat` (`refit`) when it has one. */
function resolve(base, lines, level, g, cat) {
  const r = HTC.resolveMods(DATA, base, lines, level > 0 ? { level } : {});
  if (cat === undefined) return r;
  return { resolved: r.resolved.map((row) => refit(base, row, level, g, cat)), unresolved: r.unresolved };
}

/**
 * One reading of a header group's lines (`line`, a row of `resolveMods`) settled by the header, as
 * readGroup describes: { placed }, { ambiguous: { kind, candidates } } or { unread: reason }. The tier
 * it settles on must hold the roll (`rollFits`), unless the roll is above every tier and the header
 * names the best one (Sanctified, which Craftable refuses with its own reason).
 */
function settle(base, g, line, level) {
  const flags = { fractured: g.fractured, desecrated: g.desecrated };
  const unread = (reason) => ({ unread: reason });
  const ambiguous = (kind, candidates) => ({ ambiguous: { kind, candidates } });
  const onSide = line.modIds.filter((id) => modOf(id).type === g.side);
  if (onSide.length === 0) {
    return unread(`no ${g.side} reads these lines; they fit ${quoted(line.modIds)}`);
  }
  const ids = onSide.filter((id) => HTC.isEssenceMod(modOf(id)) === g.crafted);
  const candidates = (xs) => candidatesOf(base, line, xs, g, flags);
  if (ids.length === 0) {
    return unread(g.crafted
      ? `the header says Crafted, and no Essence, Perfect Essence or Alloy ${g.side} reads these lines; they fit ${quoted(onSide)}`
      : `only crafted modifiers read these lines (${quoted(onSide)}), and the header does not say Crafted`);
  }
  let id;
  let tierName;
  if (g.crafted) {
    if (ids.length > 1) return ambiguous('modifier', candidates(ids));
    id = ids[0];
    const names = line.tiersOf.get(id) || [];
    if (names.length === 0) return unread(`the roll fits no tier of ${id}`);
    if (names.length > 1) return ambiguous('tier', candidates(ids));
    tierName = names[0];
    const mod = modOf(id);
    const twin = twinOf(base, mod, mod.tiers.find((t) => t.name === tierName));
    if (twin !== undefined && (twin.name !== g.tierName || (g.tier > 0 && twin.tier !== g.tier))) {
      return unread(`the header says "${g.tierName}" (Tier: ${g.tier}), and the ordinary tier with the values of ${id} "${tierName}" is "${twin.name}" (Tier: ${twin.tier}) of ${twin.modId}`);
    }
  } else {
    const named = ids.filter((x) => modOf(x).tiers.some((t) => t.name === g.tierName));
    if (named.length === 0) {
      return unread(`no ${g.side} with a tier named "${g.tierName}" reads these lines; they fit ${quoted(ids)}`);
    }
    if (named.length > 1) {
      return ambiguous('modifier', named.map((x) => placedOf(base, x, g.tierName, g, Object.assign({}, flags, { scaled: qualityIn(line, x) > 0 }))));
    }
    id = named[0];
    const fits = line.tiersOf.get(id) || [];
    if (!fits.includes(g.tierName)) {
      return unread(`the roll does not fit tier "${g.tierName}" of ${id}; it fits ${fits.length === 0 ? 'no tier' : quoted(fits)}`);
    }
    tierName = g.tierName;
    const counted = HTC.tierDisplay(modOf(id), tierName);
    if (g.tier > 0 && g.tier !== counted) {
      return unread(`the header says Tier ${g.tier}, and the engine counts "${tierName}" as tier ${counted} of ${modOf(id).tiers.length}`);
    }
  }
  const mod = modOf(id);
  const q = qualityIn(line, id);
  const values = valuesIn(line, id);
  const fit = tierFitQ(mod, values, level > 0 ? level : undefined, q);
  if (!rollFits(mod, mod.tiers.find((t) => t.name === tierName), values, q) && !(fit.sanctified && fit.names[0] === tierName)) {
    const holds = mod.tiers.filter((t) => (!(level > 0) || t.ilvl <= level) && rollFits(mod, t, values, q)).map((t) => t.name);
    const shown = g.crafted ? `"${g.tierName}" (${gameEssenceName(tierName)})` : `"${tierName}"`;
    const scaled = q > 0 ? ` (its ranges × ${(100 + q) / 100}, for the item's ${q}% quality)` : '';
    return unread(`the roll does not fit tier ${shown} of ${id}${scaled}; it fits ${holds.length === 0 ? 'no tier' : quoted(holds)}`);
  }
  return { placed: placedOf(base, id, tierName, g, Object.assign({}, flags, { sanctified: fit.sanctified, scaled: q > 0 })) };
}

/** Every order of a few lines, each once (identical lines give one order). */
function orders(lines) {
  if (lines.length <= 1) return [lines.slice()];
  const out = new Map();
  lines.forEach((l, i) => {
    for (const rest of orders(lines.filter((_, j) => j !== i))) {
      const o = [l].concat(rest);
      out.set(JSON.stringify(o), o);
    }
  });
  return Array.from(out.values());
}

/**
 * A header group whose lines, as printed, are not one modifier. The game prints some hybrids' lines in
 * another order than the data's text ("+31 to Armour" first, where the data starts with "#% increased
 * Armour and Energy Shield"), so the group is read by its header: every other order of its lines is
 * resolved as the printed one is (a number, written into the data's text or not, is a number:
 * `resolveMods`), and an order that reads as one modifier is settled by the header in the same way.
 * One reading → that one; several, or an order that is itself ambiguous → ambiguous; none → unread,
 * saying what was tried (`first`: why the printed order failed). Up to three lines, the longest a
 * modifier's text has.
 */
function byHeader(base, g, level, cat, first) {
  if (g.lines.length < 2 || g.lines.length > 3) return { unread: first };
  const printed = JSON.stringify(g.lines);
  const found = [];
  for (const order of orders(g.lines)) {
    if (JSON.stringify(order) === printed) continue;
    const r = resolve(base, order, level, g, cat);
    if (r.unresolved.length === 0 && r.resolved.length === 1) found.push(settle(base, g, r.resolved[0], level));
  }
  if (found.length === 0) return { unread: `${first}, and in no other order do they read as one modifier` };
  const readings = found.filter((f) => f.unread === undefined);
  if (readings.length === 0) {
    return { unread: `${first}; in another order: ${Array.from(new Set(found.map((f) => f.unread))).join('; ')}` };
  }
  // Every reading any order allows, each once: one is the group's; more, whichever orders they come
  // from, leave the group ambiguous.
  const candidates = new Map();
  for (const f of readings) {
    for (const p of f.placed !== undefined ? [f.placed] : f.ambiguous.candidates) candidates.set(`${p.modId}\u0000${p.engineTier}`, p);
  }
  if (candidates.size === 1 && readings.every((f) => f.placed !== undefined)) return { placed: Array.from(candidates.values())[0] };
  if (readings.length === 1) return readings[0];
  return { ambiguous: { kind: 'modifier', candidates: Array.from(candidates.values()) } };
}

/**
 * A plain copy (no headers): the explicit lines resolved together, as upstream reads a plain paste
 * (pasteItem.ts:183-193). Nothing printed says which side a line is on or which lines form a hybrid,
 * so the item is refused (htcRead adds the problem); what the lines allow is still reported, a line
 * placed only when its roll leaves exactly one modifier and tier — never upstream's preference
 * between candidates.
 */
function readPlain(base, plain, level, out, cat) {
  const r = resolve(base, plain.map((p) => p.line), level, { header: 0 }, cat);
  let at = 0;
  for (const line of r.resolved) {
    const take = plain.slice(at, at + line.lines.length);
    at += line.lines.length;
    const g = { header: 0, lines: line.lines.slice() };
    const flags = {
      fractured: take.some((p) => p.kind === 'fractured'), desecrated: take.some((p) => p.kind === 'desecrated'),
    };
    // A plain copy marks a crafted line "(crafted)", so a line without the mark is not one.
    const crafted = take.some((p) => p.kind === 'crafted');
    const ids = line.modIds.filter((id) => HTC.isEssenceMod(modOf(id)) === crafted);
    const candidates = candidatesOf(base, line, ids, g, flags);
    if (line.alternative !== undefined) {
      const split = line.alternative.flatMap((alt) => candidatesOf(base, alt,
        alt.modIds.filter((id) => HTC.isEssenceMod(modOf(id)) === crafted), { header: 0, lines: alt.lines.slice() }, flags));
      out.ambiguous.push({ header: 0, lines: g.lines, kind: 'grouping', candidates, split });
    } else if (candidates.length === 0) {
      out.unresolved.push({ header: 0, lines: g.lines, reason: crafted
        ? `marked crafted, and no Essence, Perfect Essence or Alloy modifier reads it; it fits ${quoted(line.modIds)}`
        : `only crafted modifiers read it (${quoted(line.modIds)}), and it is not marked crafted` });
    } else if (candidates.length === 1) {
      candidates[0].sanctified = line.sanctified;
      out.placed.push(candidates[0]);
    } else {
      out.ambiguous.push({ header: 0, lines: g.lines, kind: ids.length > 1 ? 'modifier' : 'tier', candidates });
    }
  }
  for (const u of r.unresolved) out.unresolved.push({ header: 0, lines: [u.line], reason: `no ${base.id} modifier reads "${u.line}"` });
}

/**
 * Read one item. `inputJSON` is the Go side's digest of pricerth's parser.Item:
 *   { rarity, class, baseType, level, corrupted, unidentified, advanced,
 *     groups:  [{ header, side, tierName, tier, lines, fractured, desecrated, crafted }],
 *     plain:   [{ line, kind }],   // explicit lines outside any header
 *     effects: [{ line, kind }],   // rune, enchant, implicit and skill lines
 *     dropped: [line] }            // lines of an advanced copy the parser set aside (parser.Item.Dropped)
 */
function htcRead(inputJSON) {
  const inp = JSON.parse(inputJSON);
  const out = { problems: [], placed: [], ambiguous: [], unresolved: [] };
  const level = inp.level;

  // The base, and upstream's reasons not to craft an item (src/lib/pasteItem.ts:146-164).
  const match = inp.rarity === 'magic' ? HTC.findBaseInName(BASE_INDEX, inp.baseType) : HTC.findBase(BASE_INDEX, inp.baseType);
  // Printed names such as Energy Blade can exist in two weapon classes.
  if (match.id === undefined && match.ids.length > 1) {
    const ids = match.ids.filter(id => DATA.bases.get(id)?.class === inp.class);
    if (ids.length === 1) { match.id = ids[0]; match.ids = ids; }
  }
  const found = match.id === undefined ? undefined : DATA.bases.get(match.id);
  const tablet = found !== undefined && found.category === HTC.TABLET_CATEGORY;
  const base = tablet ? undefined : found;
  if (inp.rarity === 'unique') out.problems.push('Unique items cannot be crafted — no currency this app models can change a unique’s modifiers.');
  if (tablet) out.problems.push(`${inp.baseType} is a Precursor Tablet — craft it on the Tablets tab.`);
  else if (base === undefined) {
    out.problems.push(match.ids.length > 1
      ? `“${inp.baseType}” could be ${match.ids.join(' or ')} — pick the base by hand.`
      : `“${inp.baseType}” is not a base in the ${DATA.patch} data. It may be from a newer patch.`);
  }
  if (inp.corrupted) out.problems.push('This item is Corrupted, so no currency can modify it further.');

  // What this reading needs in order to be the item.
  if (inp.unidentified) out.problems.push('The item is unidentified, so its modifiers are not printed.');
  if (!(level > 0)) out.problems.push('The copy prints no Item Level, and every tier the engine allows depends on it.');
  if (!inp.advanced && inp.plain.length > 0) {
    out.problems.push('The copy has no modifier headers (a plain Ctrl+C copy): it does not say which side each modifier is on or its tier. Copy the item with Ctrl+Alt+C.');
  }
  if (inp.dropped.length > 0) {
    out.problems.push(`The copy has lines outside any modifier header that were not read: ${quoted(inp.dropped)}. They may be modifiers the item holds.`);
  }
  const effects = effectsOf(inp.effects);

  let limits;
  let state = null;
  let weights = { poolAssumed: false, sources: [] };
  // The item's catalyst quality, sent only for a copy with no "— N% Increased" header (one that prints
  // values after quality): which modifiers it applies to is decided per modifier (`qualityOf`).
  const cat = inp.catalyst !== undefined && inp.catalyst.quality > 0 ? { type: inp.catalyst.type, quality: inp.catalyst.quality } : undefined;
  if (base !== undefined) {
    for (const g of inp.groups) readGroup(base, g, level, out, cat);
    if (inp.advanced) {
      for (const p of inp.plain) out.unresolved.push({ header: 0, lines: [p.line], reason: 'an explicit line outside any modifier header' });
    } else if (inp.plain.length > 0) {
      readPlain(base, inp.plain, level, out, cat);
    }
    // The engine's own exclusion rule, applied to the reading: no item holds a modifier twice, or two
    // modifiers of one exclusion group. A reading that does is not the item.
    for (let i = 0; i < out.placed.length; i++) {
      for (let j = 0; j < i; j++) {
        const a = out.placed[j];
        const b = out.placed[i];
        const shared = a.modId === b.modId ? [a.modId] : b.groups.filter((x) => a.groups.includes(x));
        if (shared.length > 0) {
          out.problems.push(`${quoted(a.lines)} and ${quoted(b.lines)} read as ${a.modId} and ${b.modId}, which share ${a.modId === b.modId ? 'the modifier' : `the exclusion group "${shared[0]}"`}: no item holds both.`);
        }
      }
    }
    limits = HTC.limitsOf(HTC.withRunes(base, effects.runes));
    const aw = HTC.assumedWeightsFor(DATA, base.id);
    weights = { poolAssumed: aw.poolAssumed || HTC.usesAssumedPool(effects.runes), sources: aw.sources.slice() };
    // The engine gets an item only when nothing above says the reading may not be the item.
    const complete = out.problems.length + out.unresolved.length + out.ambiguous.length + effects.unread.length === 0;
    const rarity = inp.rarity;
    if (complete && level > 0 && (rarity === 'normal' || rarity === 'magic' || rarity === 'rare')) {
      // `at` is the modifier's index in `placed` (the Go side's Item.Mods): what a removal refers to.
      const side = (s) => out.placed.flatMap((p, at) => (p.side !== s ? [] : [{
        modId: p.modId, tierName: p.engineTier, fractured: p.fractured, desecrated: p.desecrated, at,
      }]));
      state = { base: base.id, level, rarity, runes: effects.runes, prefixes: side('prefix'), suffixes: side('suffix') };
    }
  }

  return JSON.stringify({
    item: {
      baseId: base === undefined ? '' : base.id,
      baseIds: tablet ? [] : match.ids.slice(),
      classKnown: found !== undefined || CLASSES.has(inp.class),
      category: base === undefined ? '' : base.category,
      placed: out.placed,
      ambiguous: out.ambiguous,
      unresolved: out.unresolved,
      problems: out.problems,
      runes: effects.runes,
      unreadEffects: effects.unread,
      maxPrefixes: limits === undefined ? 0 : limits.prefixes,
      maxSuffixes: limits === undefined ? 0 : limits.suffixes,
      maxCrafted: limits === undefined ? 0 : limits.crafted,
      weightsAssumed: weights.poolAssumed,
      weightSources: weights.sources,
      state,
    },
  });
}

// ---- Steps and outcomes -----------------------------------------------------------------------

/**
 * The engine's ItemState for a reading, built as upstream's app builds one (`buildItemState`,
 * src/lib/engineMap.ts:186): runes folded into the base by `withRunes`, a desecrated-pool mod marked
 * desecrated whether or not the copy said so, and the item marked desecrated when any mod is.
 */
function itemOf(s) {
  const raw = DATA.bases.get(s.base);
  if (raw === undefined) throw new Error(`unknown base "${s.base}"`);
  const base = HTC.withRunes(raw, s.runes);
  const place = (list) => list.map((p) => {
    const mod = modOf(p.modId);
    if (!mod.tiers.some((t) => t.name === p.tierName)) throw new Error(`${p.modId} has no tier named "${p.tierName}"`);
    const desecrated = p.desecrated === true || mod.source === 'desecrated';
    return Object.assign({ modId: p.modId, tierName: p.tierName },
      p.fractured ? { fractured: true } : {}, desecrated ? { desecrated: true } : {});
  });
  const prefixes = place(s.prefixes);
  const suffixes = place(s.suffixes);
  const item = { base, level: s.level, rarity: s.rarity, prefixes, suffixes };
  return prefixes.concat(suffixes).some((p) => p.desecrated) ? Object.assign(item, { desecrated: true }) : item;
}

/** Where each modifier of `itemOf(s)`'s prefixes-then-suffixes sits in the reading (Item.Mods). */
function placedAt(s) {
  return s.prefixes.concat(s.suffixes).map((p) => p.at);
}

const STRENGTHS = ['', 'greater', 'perfect'];

/**
 * Each omen a step can carry: upstream's id (cost.ts `stepOmenIds`), the PlanStep field it sets, and
 * its name as the game prints it.
 */
const OMENS = {
  exalt: {
    OmenofSinistralExaltation: { set: { constrainTo: 'prefix' }, name: 'Omen of Sinistral Exaltation' },
    OmenofDextralExaltation: { set: { constrainTo: 'suffix' }, name: 'Omen of Dextral Exaltation' },
  },
  chaos: {
    OmenofWhittling: { set: { omen: 'whittling' }, name: 'Omen of Whittling' },
    OmenofSinistralErasure: { set: { omen: 'sinistral' }, name: 'Omen of Sinistral Erasure' },
    OmenofDextralErasure: { set: { omen: 'dextral' }, name: 'Omen of Dextral Erasure' },
  },
  annul: {
    OmenofSinistralAnnulment: { set: { omen: 'sinistral' }, name: 'Omen of Sinistral Annulment' },
    OmenofDextralAnnulment: { set: { omen: 'dextral' }, name: 'Omen of Dextral Annulment' },
    OmenofLight: { set: { omen: 'light' }, name: 'Omen of Light' },
  },
  'perfect-essence': {
    OmenofSinistralCrystallisation: { set: { omen: 'sinistral' }, name: 'Omen of Sinistral Crystallisation' },
    OmenofDextralCrystallisation: { set: { omen: 'dextral' }, name: 'Omen of Dextral Crystallisation' },
  },
  desecrate: {
    OmenoftheBlackblooded: { set: { boss: 'blackblooded' }, name: 'Omen of the Blackblooded' },
    OmenoftheLiege: { set: { boss: 'liege' }, name: 'Omen of the Liege' },
    OmenoftheSovereign: { set: { boss: 'sovereign' }, name: 'Omen of the Sovereign' },
    OmenofSinistralNecromancy: { set: { constrainTo: 'prefix' }, name: 'Omen of Sinistral Necromancy' },
    OmenofDextralNecromancy: { set: { constrainTo: 'suffix' }, name: 'Omen of Dextral Necromancy' },
  },
};

const BONE_NAMES = { jawbone: 'Jawbone', rib: 'Rib', collarbone: 'Collarbone' };
const BONE_GRADES = { gnawed: 'Gnawed', preserved: 'Preserved', ancient: 'Ancient' };
const ORB_NAMES = {
  transmute: 'Orb of Transmutation', augment: 'Orb of Augmentation', regal: 'Regal Orb',
  exalt: 'Exalted Orb', chaos: 'Chaos Orb', annul: 'Orb of Annulment',
};
/**
 * Essence names where upstream's tier name is not the game's: the corrupted essences carry no
 * "Perfect", and two alloys carry an apostrophe (checked against pricerth's exchange names).
 */
const GAME_ESSENCE_NAMES = {
  'Perfect Essence of Hysteria': 'Essence of Hysteria',
  'Perfect Essence of Delirium': 'Essence of Delirium',
  'Perfect Essence of Horror': 'Essence of Horror',
  'Perfect Essence of Insanity': 'Essence of Insanity',
  'Perfect Essence of the Abyss': 'Essence of the Abyss',
  'Perfect Essence of the Breach': 'Essence of the Breach',
  'The Runebinders Alloy': 'The Runebinder\'s Alloy',
  'The Runefathers Alloy': 'The Runefather\'s Alloy',
};

/** The essence-pool mods of a base with one source, in pool order. */
function essencePool(base, source) {
  const ids = base.pools.essence.prefixes.concat(base.pools.essence.suffixes);
  return ids.filter((id, i) => ids.indexOf(id) === i && modOf(id).source === source);
}

/** Every step this file can evaluate on the item, listed or not. */
function catalogue(item) {
  const out = [];
  const add = (currency, strength, omen, variant) => out.push({ currency, strength, omen, variant });
  if (item.rarity === 'normal') for (const s of STRENGTHS) add('transmute', s, '', '');
  if (item.rarity === 'magic') {
    for (const s of STRENGTHS) add('augment', s, '', '');
    for (const s of STRENGTHS) add('regal', s, '', '');
    for (const id of essencePool(item.base, 'essence')) {
      for (const t of modOf(id).tiers) add('essence', HTC.essenceLevelOf(t.name), '', id);
    }
  }
  if (item.rarity === 'rare') {
    for (const s of STRENGTHS) for (const o of ['', 'OmenofSinistralExaltation', 'OmenofDextralExaltation']) add('exalt', s, o, '');
    for (const s of STRENGTHS) for (const o of ['', 'OmenofWhittling', 'OmenofSinistralErasure', 'OmenofDextralErasure']) add('chaos', s, o, '');
    for (const id of essencePool(item.base, 'perfect_essence')) {
      for (const o of ['', 'OmenofSinistralCrystallisation', 'OmenofDextralCrystallisation']) add('perfect-essence', '', o, id);
    }
    const bone = HTC.desecrationBoneFor(item.base.category);
    if (bone !== undefined) {
      for (const s of ['gnawed', 'preserved', 'ancient']) {
        for (const o of ['', 'OmenofSinistralNecromancy', 'OmenofDextralNecromancy']) add('desecrate', s, o, bone);
      }
      if (HTC.bossOmenAllowed(item.base.category)) {
        for (const s of ['gnawed', 'preserved']) {
          for (const o of ['OmenoftheBlackblooded', 'OmenoftheLiege', 'OmenoftheSovereign']) add('desecrate', s, o, bone);
        }
      }
    }
  }
  if (item.rarity === 'magic' || item.rarity === 'rare') {
    for (const o of ['', 'OmenofSinistralAnnulment', 'OmenofDextralAnnulment', 'OmenofLight']) add('annul', '', o, '');
  }
  return out;
}

function titled(s) {
  return s.charAt(0).toUpperCase() + s.slice(1);
}

function sameStep(a, b) {
  return a.currency === b.currency && a.strength === b.strength && a.omen === b.omen && a.variant === b.variant;
}

/** The step's names as the game prints them. */
function namesOf(step) {
  const omen = step.omen === '' ? undefined : (OMENS[step.currency] || {})[step.omen];
  const names = { name: '', omenName: omen === undefined ? '' : omen.name };
  if (ORB_NAMES[step.currency] !== undefined) {
    names.name = step.strength === '' ? ORB_NAMES[step.currency] : `${titled(step.strength)} ${ORB_NAMES[step.currency]}`;
  } else if (step.currency === 'desecrate') {
    names.name = `${BONE_GRADES[step.strength] || ''} ${BONE_NAMES[step.variant] || ''}`;
  } else {
    const mod = modOf(step.variant);
    const tier = step.currency === 'essence' ? mod.tiers.find((t) => HTC.essenceLevelOf(t.name) === step.strength) : mod.tiers[0];
    names.name = tier === undefined ? '' : gameEssenceName(tier.name);
  }
  return names;
}

/** The PlanStep for a step, with its omen's field set, checked against upstream's own omen naming. */
function planStepOf(step, fields) {
  const ps = Object.assign({ currency: step.currency }, fields);
  if (step.strength === 'greater' || step.strength === 'perfect') {
    if (['transmute', 'augment', 'regal', 'exalt', 'chaos'].includes(step.currency)) ps.tier = step.strength;
  }
  if (step.omen !== '') {
    const omen = (OMENS[step.currency] || {})[step.omen];
    if (omen === undefined) throw new Error(`${step.currency} takes no omen "${step.omen}"`);
    Object.assign(ps, omen.set);
  }
  const ids = HTC.stepOmenIds(ps);
  if (ids.length !== (step.omen === '' ? 0 : 1) || (step.omen !== '' && ids[0] !== step.omen)) {
    throw new Error(`omen mapping disagrees with upstream: ${step.currency} ${step.omen} -> ${JSON.stringify(ids)}`);
  }
  return ps;
}

/**
 * P(exactly tier i) for every tier of `mod`, from the engine's P(tier index >= i). Tiers ascend by
 * item level, so once P(>= i) is 0 every better tier's is too and the walk stops.
 */
function perTier(mod, atLeast, emit) {
  let prev = atLeast(0);
  if (!(prev > 0)) return;
  for (let i = 0; i < mod.tiers.length; i++) {
    const next = i + 1 < mod.tiers.length ? atLeast(i + 1) : 0;
    const p = prev - next;
    if (p < -1e-15) throw new Error(`${mod.id}: P(tier >= ${i}) < P(tier >= ${i + 1})`);
    if (p > 0) emit(i, p);
    if (!(next > 0)) return;
    prev = next;
  }
}

/**
 * A table under construction. Each row is [P, removed, added, tier]: the removed modifier's index in
 * the reading (-1 for none), the added modifier's id ("" for none) and its tier index (-1 for none).
 * Every added id is entered in the call's modifier dictionary, which the rows refer to.
 */
function table(dict) {
  const rows = [];
  return {
    rows,
    push: (p, removedAt, added, tierIndex) => rows.push(added === undefined
      ? [p, removedAt, '', -1]
      : [p, removedAt, dict.use(added), tierIndex]),
  };
}

function uniq(ids) {
  return ids.filter((id, i) => ids.indexOf(id) === i);
}

const NOTES = {
  add: 'One modifier is added; P is the chance of this modifier at exactly this tier.',
  chaos: 'One modifier is removed and one added; P is the chance of this exact pair, the added one at exactly this tier.',
  whittling: ' The removal takes the lowest-level modifier; where several tie, the engine splits the chance evenly (an upstream ruling: probability.ts lowestLevelMods).',
  annul: 'One modifier is removed; P is the chance it is this one.',
  essence: 'The essence adds its modifier for certain.',
  perfect: 'The essence removes one modifier and adds its own; P is the chance the removed one is this one.',
  desecrate: 'One draw of the bone: P is the chance that a draw is this modifier at this tier. A bone offers 3 draws and the player keeps one; the engine treats the draws as independent (probability.ts desecrationOffered).',
  boss: ' A boss omen draws count-uniformly from that boss\'s desecrated modifiers that can land (probability.ts desecrationBossAnySideProbability).',
};

/**
 * One step's outcome table, all numbers the engine's. `at` maps the item's prefixes-then-suffixes to
 * their indices in the reading (placedAt).
 */
function evaluate(item, at, step, dict) {
  const t = table(dict);
  const dist = { exclusive: true, offers: 0, note: '' };
  const placed = item.prefixes.concat(item.suffixes);
  const c = step.currency;
  const normalPool = () => uniq(item.base.pools.normal.prefixes.concat(item.base.pools.normal.suffixes));

  if (c === 'transmute' || c === 'augment' || c === 'regal' || c === 'exalt') {
    const ps = planStepOf(step, {});
    for (const id of normalPool()) {
      perTier(modOf(id), (i) => HTC.stepProbability(DATA, item, Object.assign({}, ps, { add: id, minTierIndex: i })),
        (i, p) => t.push(p, -1, id, i));
    }
    dist.note = NOTES.add;
  } else if (c === 'chaos') {
    const ps = planStepOf(step, {});
    placed.forEach((r, k) => {
      for (const id of normalPool()) {
        perTier(modOf(id), (i) => HTC.stepProbability(DATA, item, Object.assign({}, ps, { remove: r.modId, add: id, minTierIndex: i })),
          (i, p) => t.push(p, at[k], id, i));
      }
    });
    dist.note = NOTES.chaos + (step.omen === 'OmenofWhittling' ? NOTES.whittling : '');
  } else if (c === 'annul') {
    const ps = planStepOf(step, {});
    placed.forEach((r, k) => {
      const p = HTC.stepProbability(DATA, item, Object.assign({}, ps, { remove: r.modId }));
      if (p > 0) t.push(p, at[k], undefined, -1);
    });
    dist.note = NOTES.annul;
  } else if (c === 'essence') {
    const mod = modOf(step.variant);
    if (mod.source !== 'essence' || !essencePool(item.base, 'essence').includes(step.variant)) {
      throw new Error(`${step.variant} is not an essence modifier of ${item.base.id}`);
    }
    const tierIndex = mod.tiers.findIndex((x) => HTC.essenceLevelOf(x.name) === step.strength);
    if (tierIndex < 0) throw new Error(`${step.variant} has no ${step.strength} level`);
    const p = HTC.stepProbability(DATA, item, planStepOf(step, { add: step.variant, essenceTier: tierIndex }));
    if (p > 0) t.push(p, -1, step.variant, tierIndex);
    dist.note = NOTES.essence;
  } else if (c === 'perfect-essence') {
    const mod = modOf(step.variant);
    if (mod.source !== 'perfect_essence' || !essencePool(item.base, 'perfect_essence').includes(step.variant)) {
      throw new Error(`${step.variant} is not a perfect essence modifier of ${item.base.id}`);
    }
    if (placed.length === 0) {
      const p = HTC.stepProbability(DATA, item, planStepOf(step, { add: step.variant, remove: '' }));
      if (p > 0) t.push(p, -1, step.variant, 0);
    } else {
      placed.forEach((r, k) => {
        const p = HTC.stepProbability(DATA, item, planStepOf(step, { add: step.variant, remove: r.modId }));
        if (p > 0) t.push(p, at[k], step.variant, 0);
      });
    }
    dist.note = NOTES.perfect;
  } else if (c === 'desecrate') {
    desecrate(item, step, t, dist);
  } else {
    throw new Error(`unknown currency "${c}"`);
  }
  return Object.assign(dist, { outcomes: t.rows });
}

/**
 * A Desecration: one draw's chance per modifier and tier. The numbers come from the primitives
 * `stepProbability` calls for a bone (plan.ts:159-184) — the step function has no tier target and no
 * bone grade, and returns the chance over 3 offers, not one draw. Each is checked against
 * `stepProbability` where the two can be compared: 1 - (1 - draw)^3 must equal it.
 * A Gnawed and a Preserved bone are the same draw; an Ancient bone draws from tiers of item level
 * `ANCIENT_BONE_FLOOR` and up.
 */
function desecrate(item, step, t, dist) {
  dist.exclusive = false;
  dist.offers = HTC.DESECRATION_OFFER_COUNT;
  dist.note = NOTES.desecrate;
  const bone = HTC.desecrationBoneFor(item.base.category);
  if (bone === undefined || bone !== step.variant) throw new Error(`${item.base.category} takes no ${step.variant}`);
  if (BONE_GRADES[step.strength] === undefined) throw new Error(`no bone grade "${step.strength}"`);
  const ps = planStepOf(step, {});
  if (item.rarity !== 'rare') return;
  const des = item.base.pools.desecrated;
  if (ps.boss !== undefined) {
    if (step.strength === 'ancient') throw new Error('a boss omen is modelled on a Gnawed or Preserved bone only');
    if (!HTC.bossOmenAllowed(item.base.category)) return;
    for (const id of uniq(des.prefixes.concat(des.suffixes))) {
      const draw = HTC.desecrationBossAnySideProbability(DATA, item, id, { omen: ps.boss });
      const engine = HTC.stepProbability(DATA, item, Object.assign({}, ps, { add: id }));
      if (Math.abs(engine - HTC.desecrationOffered(draw > 0 ? draw : 0)) > 1e-15) {
        throw new Error(`desecration of ${id}: step ${engine} != primitive ${draw}`);
      }
      if (!(draw > 0)) continue;
      // Desecrated modifiers have one tier each in the data; a boss draw has no tier to split.
      if (modOf(id).tiers.length !== 1) throw new Error(`${id} has ${modOf(id).tiers.length} tiers`);
      t.push(draw, -1, id, 0);
    }
    dist.note += NOTES.boss;
    return;
  }
  const floor = step.strength === 'ancient' ? HTC.ANCIENT_BONE_FLOOR : 0;
  const opts = (i) => Object.assign({ floor, minTierIndex: i }, ps.constrainTo === undefined ? {} : { constrainTo: ps.constrainTo });
  const pool = uniq(item.base.pools.normal.prefixes.concat(des.prefixes, item.base.pools.normal.suffixes, des.suffixes));
  for (const id of pool) {
    const engine = HTC.stepProbability(DATA, item, Object.assign({}, ps, { add: id }));
    const unfloored = HTC.desecrationProbability(DATA, item, id, Object.assign({}, opts(0), { floor: 0 }));
    if (Math.abs(engine - HTC.desecrationOffered(unfloored)) > 1e-15) {
      throw new Error(`desecration of ${id}: step ${engine} != primitive ${HTC.desecrationOffered(unfloored)}`);
    }
    if (!(engine > 0)) {
      // The step's own gates (rarity, open side, free family) refuse this modifier; no bone grade can
      // add it. Checked, not assumed: the floored primitive must agree.
      if (floor > 0 && HTC.desecrationProbability(DATA, item, id, opts(0)) > 0) {
        throw new Error(`desecration of ${id}: the step refuses it and the ${step.strength} draw does not`);
      }
      continue;
    }
    perTier(modOf(id), (i) => HTC.desecrationProbability(DATA, item, id, opts(i)), (i, draw) => t.push(draw, -1, id, i));
  }
}

/**
 * Everything the rows that name a modifier need, with each tier's name and number as the game shows
 * them: an ordinary tier's own; a crafted modifier's those of the ordinary tier `twinOf` finds on
 * `base` ("" and 0 when none), with `essence` the game's name of the essence.
 */
function modInfo(base, id) {
  const mod = modOf(id);
  const crafted = HTC.isEssenceMod(mod);
  return {
    modId: id, family: mod.family, groups: HTC.familiesOf(mod).slice(), side: mod.type, source: mod.source, text: mod.text,
    assumed: mod.weightsAssumed === true,
    tiers: mod.tiers.map((x) => {
      const twin = crafted ? twinOf(base, mod, x) : undefined;
      return {
        name: x.name, ilvl: x.ilvl, ranges: x.ranges, weightSource: x.weightSource || '',
        gameName: crafted ? (twin === undefined ? '' : twin.name) : x.name,
        gameTier: crafted ? (twin === undefined ? 0 : twin.tier) : HTC.tierDisplay(mod, x.name),
        essence: crafted ? gameEssenceName(x.name) : '',
      };
    }),
  };
}

/** The modifiers the tables of one call name, each once, sorted by id. */
function modDict(base) {
  const ids = new Set();
  return {
    base,
    use: (id) => { ids.add(id); return id; },
    ids: () => Array.from(ids).sort(),
  };
}

/**
 * One step's table: { step, exclusive, offers, note, outcomes }. A table the glue or the engine cannot
 * build is { step, error } — that step alone is withheld, the others stand.
 */
function tableOf(item, at, step, dict) {
  const out = { step: Object.assign({}, step, { name: '', omenName: '' }) };
  try {
    Object.assign(out.step, namesOf(step));
    return Object.assign(out, evaluate(item, at, step, dict));
  } catch (e) {
    return Object.assign(out, { error: e instanceof Error ? e.message : String(e) });
  }
}

/**
 * The answer to one call: the tables and the modifiers they name. Each modifier is described in a try
 * of its own; a table that names one that could not be described becomes { step, error }, and the
 * other tables stand.
 */
function response(item, tables, dict) {
  const mods = [];
  const failed = new Map();
  for (const id of dict.ids()) {
    try {
      mods.push(modInfo(dict.base, id));
    } catch (e) {
      failed.set(id, e instanceof Error ? e.message : String(e));
    }
  }
  const steps = failed.size === 0 ? tables : tables.map((t) => {
    const row = (t.outcomes || []).find((r) => failed.has(r[2]));
    if (row === undefined) return t;
    return { step: t.step, error: `the modifier ${row[2]} could not be described: ${failed.get(row[2])}` };
  });
  return JSON.stringify({ mods, steps });
}

/**
 * One step, as the host asked for it: the same shape as htcAll, with one table. A step outside the
 * item's catalogue is { step, unknown }: nothing this file evaluates.
 */
function htcOutcomes(stateJSON, stepJSON) {
  const s = JSON.parse(stateJSON);
  const item = itemOf(s);
  const step = JSON.parse(stepJSON);
  const dict = modDict(item.base);
  if (!catalogue(item).some((c) => sameStep(c, step))) {
    const known = (OMENS[step.currency] || {})[step.omen] !== undefined || step.omen === '';
    return response(item, [{
      step: Object.assign({}, step, { name: '', omenName: '' }),
      unknown: known ? `not a step of this ${item.rarity} ${item.base.id} item` : `${step.currency} takes no omen "${step.omen}"`,
    }], dict);
  }
  return response(item, [tableOf(item, placedAt(s), step, dict)], dict);
}

/** The same checked tables for a complete catalogue or one currency. */
function htcAll(stateJSON, currency) {
  const s = JSON.parse(stateJSON);
  const item = itemOf(s);
  const at = placedAt(s);
  const dict = modDict(item.base);
  const steps = catalogue(item);
  const selected = currency ? steps.filter((step) => step.currency === currency) : steps;
  return response(item, selected.map((step) => tableOf(item, at, step, dict)), dict);
}

/** The catalogue alone, with names: what the host walks one step at a time when htcAll runs out of time. */
function htcCatalogue(stateJSON) {
  const item = itemOf(JSON.parse(stateJSON));
  return JSON.stringify({ steps: catalogue(item).map((step) => Object.assign({}, step, namesOf(step))) });
}
