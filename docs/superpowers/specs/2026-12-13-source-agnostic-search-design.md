# Source-agnostic stat search (pseudo totals) — design

**Date:** 2026-12-13 · decided by Claude in autonomous mode; rulings marked **Call**.

## Intent

User (screenshot of the trade site filter `DESECRATED # to Strength and Dexterity ≥ 12`
that pricerth generated): "This desecrated stats and other stat sources should be pseudo
stats...". A buyer pays for the stat, not for where it came from: a filter on the
desecrated (or fractured / crafted) variant only finds listings where that exact mod is
desecrated, and misses the same stat rolled as an explicit, or Strength coming from an
implicit, a rune or a different hybrid.

## Evidence

- The 1.0 stat list has pseudo totals for: total/fire/cold/lightning/chaos resistance,
  Strength, Dexterity, Intelligence, all attributes, maximum Life, maximum Mana, maximum
  Energy Shield (flat), increased maximum Energy Shield (%), Movement Speed.
- Exiled Exchange 2 (maintained, commit ea5ef6e, 2026-12-11) prices with the same two
  rules: fractured / desecrated / crafted mods are searched by their **explicit** stat id
  when one exists (`create-stat-filters.ts`), and resistance / attribute / life / mana / ES /
  movement-speed mods become pseudo totals (`filters/pseudo/index.ts`), life counting
  Strength ×2 and mana Intelligence ×2 as the trade site's totals do.

## Rules (trade stat filter selection, strict search and relaxed retry)

1. **Pseudo totals replace their parts.** A searched mod (explicit, fractured, desecrated,
   crafted, enchant) that feeds one of these pseudo stats is not searched by its own stat;
   the pseudo filter is, with the value = the item's total over **all** its mods of every
   source (implicit and rune included), × the usual factor:

   | Pseudo id | Parts (weight) |
   |---|---|
   | `pseudo.pseudo_total_elemental_resistance` | as today (fire/cold/lightning 1, all-elemental 3, dual 2, element+chaos 1) |
   | `pseudo.pseudo_total_chaos_resistance` | chaos 1; fire/cold/lightning-and-chaos 1 (chaos part) |
   | `pseudo.pseudo_total_strength` | Strength 1; Strength-and-Dexterity 1; Strength-and-Intelligence 1; all Attributes 1 |
   | `pseudo.pseudo_total_dexterity` | Dexterity 1; Strength-and-Dexterity 1; Dexterity-and-Intelligence 1; all Attributes 1 |
   | `pseudo.pseudo_total_intelligence` | Intelligence 1; Strength-and-Intelligence 1; Dexterity-and-Intelligence 1; all Attributes 1 |
   | `pseudo.pseudo_total_life` | `# to maximum Life` 1 (needed for the filter to exist), plus Strength total ×2 |
   | `pseudo.pseudo_total_mana` | `# to maximum Mana` 1 (needed), plus Intelligence total ×2 |
   | `pseudo.pseudo_total_energy_shield` | global `# to maximum Energy Shield` 1 (not on armour: local there, left to defence totals) |
   | `pseudo.pseudo_increased_energy_shield` | global `#% increased maximum Energy Shield` 1 (not on armour) |
   | `pseudo.pseudo_increased_movement_speed` | `#% increased Movement Speed` 1 |

   A pseudo filter exists only when at least one searched mod feeds it (an implicit-only
   total does not create one, as today for resistances). It takes the best tier of its
   parts, is required ("and" group) when any part is fractured, and is a **key** filter
   (always required, strict factor) when any part is a key mod (e.g. Movement Speed on
   boots). Trash mods never feed a pseudo filter. Negative totals → no filter.
   **Call** — cost: life/mana totals with ×2 attribute terms follow EE2; if the trade
   site's multiplier differs, those filters are slightly loose or tight.
2. **Explicit ids for other sources.** A fractured, desecrated or crafted mod that feeds no
   pseudo is searched by the **explicit** stat id with the same stat (same text) when the
   stat list has one; otherwise by its own category's id. Fractured mods keep their
   "and"-group priority. The existing "fractured item" requirement for a fractured local
   defence mod stays.
3. The debug output and `StatSummary` show the pseudo ids; the trade site link opens with
   them.

## Non-goals

Pseudo-aware comparison (the hover comparison still pairs mods one to one); new pseudo
stats beyond the list above; spirit / attack speed / crit totals (EE2 leaves them off too).
