package parser

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const fixtureDir = "testdata/clipboard"

func parseFixture(t *testing.T, rel string) *Item {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(fixtureDir, rel))
	if err != nil {
		t.Fatal(err)
	}
	it, err := Parse(string(b))
	if err != nil {
		t.Fatalf("Parse(%s): %v", rel, err)
	}
	if it == nil {
		t.Fatalf("Parse(%s) returned nil item", rel)
	}
	return it
}

type modWant struct {
	Type  ModType
	Affix Affix
	Text  string
}

func (w modWant) String() string { return string(w.Type) + "/" + string(w.Affix) + ": " + w.Text }

func modsOf(it *Item) []modWant {
	var out []modWant
	for _, m := range it.Mods {
		out = append(out, modWant{m.Type, m.Affix, m.Text})
	}
	return out
}

func note(kind string, amount float64, currency string) *PriceNote {
	return &PriceNote{Kind: kind, Amount: amount, Currency: currency}
}

// Shorthands keep the expectation tables readable.
const (
	tExp   = ModExplicit
	tImp   = ModImplicit
	tFrac  = ModFractured
	tDes   = ModDesecrated
	tCra   = ModCrafted
	tRune  = ModRune
	tEnch  = ModEnchant
	tSkill = ModSkill

	aNone = AffixNone
	aPre  = AffixPrefix
	aSuf  = AffixSuffix
	aUniq = AffixUnique
	aImpl = AffixImplicit
)

func TestParseRepresentativeFixtures(t *testing.T) {
	tests := []struct {
		file   string
		class  string
		rarity Rarity
		name   string
		base   string
		ilvl   int
		mods   []modWant
		check  func(t *testing.T, it *Item)
	}{
		{
			file: "game/gear_Hate_Star.txt", class: "Sceptres", rarity: RarityRare, name: "Hate Star", base: "Rattling Sceptre", ilvl: 33,
			mods: []modWant{
				{tSkill, aNone, "Grants Skill: Level 9 Skeletal Warrior Minion"},
				{tFrac, aPre, "+3 to Level of all Minion Skills"},
				{tExp, aPre, "Allies in your Presence deal 4 to 8 added Attack Cold Damage"},
				{tExp, aPre, "Allies in your Presence deal 56% increased Damage"},
				{tExp, aSuf, "28% increased Mana Regeneration Rate"},
				{tExp, aSuf, "Minions have 30% increased maximum Life"},
				{tDes, aSuf, "Allies in your Presence have +5% to all Elemental Resistances"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Advanced", it.Advanced, true)
				expect(t, "FracturedItem", it.FracturedItem, true)
				expect(t, "Spirit", it.Properties["Spirit"], 100.0)
				expect(t, "Requirements", it.Requirements, Requirements{Level: 26})
				m := it.Mods[1]
				expect(t, "fractured Name", m.Name, "Overseer's")
				expect(t, "fractured Tier", m.Tier, 2)
				expect(t, "fractured Tags", m.Tags, []string{"Minion", "Gem"})
				m = it.Mods[2]
				expect(t, "Values", m.Values, []float64{4, 8})
				expect(t, "Ranges", m.Ranges, []Range{{3, 4}, {5, 8}})
				expect(t, "Raw", m.Raw, "Allies in your Presence deal 4(3-4) to 8(5-8) added Attack Cold Damage")
				for _, m := range it.Mods {
					expect(t, "ItemClass of "+m.Text, m.ItemClass, "Sceptres")
				}
			},
		},
		{
			file: "game/gear_Soul_Locket.txt", class: "Amulets", rarity: RarityRare, name: "Soul Locket", base: "Stellar Amulet", ilvl: 77,
			mods: []modWant{
				{tImp, aImpl, "+7 to all Attributes"},
				{tExp, aPre, "+71 to maximum Energy Shield"},
				{tDes, aPre, "32% increased maximum Energy Shield"},
				{tExp, aPre, "36% increased Evasion Rating"},
				{tExp, aSuf, "+2 to Level of all Minion Skills"},
				{tExp, aSuf, "17% increased Cast Speed"},
				{tExp, aSuf, "+34% to Fire Resistance"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "desecrated Name", it.Mods[2].Name, "Fearless")
				expect(t, "desecrated Tier", it.Mods[2].Tier, 4)
				expect(t, "desecrated Tags", it.Mods[2].Tags, []string{"Energy Shield"})
			},
		},
		{
			file: "game/gear_Midnight_Braid.txt", class: "Belts", rarity: RarityUnique, name: "Midnight Braid", base: "Linen Belt", ilvl: 21,
			mods: []modWant{
				{tImp, aImpl, "35% increased Mana Recovery from Flasks"},
				{tImp, aImpl, "Has 1 Charm Slot"},
				{tExp, aUniq, "+38 to maximum Mana"},
				{tExp, aUniq, "+13% to all Elemental Resistances"},
				{tExp, aUniq, "50% of Damage taken Recouped as Mana"},
				{tExp, aUniq, "Gain Arcane Surge when you use a Mana Flask"},
			},
			check: func(t *testing.T, it *Item) {
				for i, m := range it.Mods {
					expect(t, "Unscalable of "+m.Text, m.Unscalable, i == 5)
				}
				expect(t, "Raw", it.Mods[5].Raw, "Gain Arcane Surge when you use a Mana Flask — Unscalable Value")
			},
		},
		{
			file: "game/map_Waystone__Tier_1_.txt", class: "Waystones", rarity: RarityNormal, base: "Waystone (Tier 1)", ilvl: 66,
			check: func(t *testing.T, it *Item) {
				expect(t, "WaystoneTier", it.WaystoneTier, 1)
				expect(t, "IsWaystone", it.IsWaystone(), true)
				expect(t, "Monster Level", it.Properties["Monster Level"], 65.0)
				expect(t, "Revives Available", it.Properties["Revives Available"], 5.0)
			},
		},
		{
			file: "game/gear_Shattering_Waystone__Tier_6__of_Shocking.txt", class: "Waystones", rarity: RarityMagic, base: "Shattering Waystone (Tier 6) of Shocking", ilvl: 80,
			mods: []modWant{
				{tExp, aPre, "Monsters Break Armour equal to 25% of Physical Damage dealt"},
				{tExp, aSuf, "Area has patches of Shocked Ground"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "WaystoneTier", it.WaystoneTier, 6)
				expect(t, "Pack Size", it.Properties["Pack Size"], 7.0)
				expect(t, "Unscalable", it.Mods[1].Unscalable, true)
			},
		},
		{
			file: "game/sock_Craiceann_s_Rune_of_Warding.txt", class: "Augment", rarity: RarityCurrency, base: "Craiceann's Rune of Warding",
			check: func(t *testing.T, it *Item) {
				expect(t, "StackSize", it.StackSize, 1)
				expect(t, "MaxStackSize", it.MaxStackSize, 10)
				expect(t, "Requirements", it.Requirements, Requirements{Level: 50})
				expect(t, "IsCurrency", it.IsCurrency(), true)
			},
		},
		{
			file: "game/ritual_Omen_of_Refreshment.txt", class: "Omen", rarity: RarityCurrency, base: "Omen of Refreshment",
			check: func(t *testing.T, it *Item) {
				expect(t, "StackSize", it.StackSize, 2)
				expect(t, "MaxStackSize", it.MaxStackSize, 10)
			},
		},
		{
			file: "game/cur_Exalted_Orb.txt", class: "Stackable Currency", rarity: RarityCurrency, base: "Exalted Orb",
			check: func(t *testing.T, it *Item) {
				expect(t, "StackSize", it.StackSize, 24)
				expect(t, "MaxStackSize", it.MaxStackSize, 20)
			},
		},
		{
			file: "game/ess_Greater_Essence_of_Command.txt", class: "Stackable Currency", rarity: RarityCurrency, base: "Greater Essence of Command",
			check: func(t *testing.T, it *Item) {
				expect(t, "StackSize", it.StackSize, 1)
				if len(it.Properties) != 0 {
					t.Errorf("currency effect lines leaked into Properties: %v", it.Properties)
				}
			},
		},
		{
			file: "game/mk_uniq_Astramentis__146246a7.txt", class: "Amulets", rarity: RarityUnique, name: "Astramentis", base: "Stellar Amulet", ilvl: 34,
			mods: []modWant{
				{tImp, aImpl, "+6 to all Attributes"},
				{tExp, aNone, "+51 to all Attributes"},
				{tExp, aNone, "-4 Physical Damage taken from Attack Hits"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Advanced", it.Advanced, false)
				expect(t, "Corrupted", it.Corrupted, true)
				expect(t, "Note", it.Note, note("~b/o", 15, "chaos"))
				expect(t, "Values", it.Mods[2].Values, []float64{-4})
				expect(t, "Ranges", len(it.Mods[2].Ranges), 0)
			},
		},
		{
			file: "game/mk_bow_Arcing_Gemini_Bow__b0fe78db.txt", class: "Bows", rarity: RarityMagic, base: "Arcing Gemini Bow", ilvl: 80,
			mods: []modWant{
				{tImp, aImpl, "Bow Attacks have +50% Surpassing chance to fire an additional Projectile"},
				{tExp, aNone, "Adds 3 to 81 Lightning Damage"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Physical Damage", it.Properties["Physical Damage"], 55.5)
				expect(t, "Lightning Damage", it.Properties["Lightning Damage"], 42.0)
				expect(t, "Critical Hit Chance", it.Properties["Critical Hit Chance"], 5.0)
				expect(t, "Attacks per Second", it.Properties["Attacks per Second"], 1.15)
				expect(t, "Requirements", it.Requirements, Requirements{Level: 78, Dex: 163})
				expect(t, "Note", it.Note, note("~b/o", 1, "chance"))
			},
		},
		{
			file: "game/mk_jewel_Time_Lost_Sapphire__ad57de3f.txt", class: "Jewels", rarity: RarityMagic, base: "Time-Lost Sapphire", ilvl: 80,
			check: func(t *testing.T, it *Item) {
				expect(t, "Unidentified", it.Unidentified, true)
				expect(t, "UnidentifiedTier", it.UnidentifiedTier, 0)
			},
		},
		{
			file: "game/mk_jewel_Behemoth_Spark__786c9388.txt", class: "Jewels", rarity: RarityRare, name: "Behemoth Spark", base: "Time-Lost Sapphire", ilvl: 43,
			mods: []modWant{
				{tExp, aNone, "Notable Passive Skills in Radius also grant 1% increased Cast Speed"},
				{tExp, aNone, "Notable Passive Skills in Radius also grant 12% increased Chill Duration on Enemies"},
				{tExp, aNone, "Upgrades Radius to Medium"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Note", it.Note, note("~b/o", 1, "chaos"))
			},
		},
		{
			file: "thirdparty/sidekick_Headhunter_0cb222e4.txt", class: "Belts", rarity: RarityUnique, name: "Headhunter", base: "Heavy Belt", ilvl: 82,
			mods: []modWant{
				{tEnch, aNone, "+25% to Lightning Resistance"},
				{tImp, aImpl, "23% increased Stun Threshold"},
				{tImp, aImpl, "Has 2 Charm Slots"},
				{tExp, aUniq, "+37 to Strength"},
				{tExp, aUniq, "+25 to Dexterity"},
				{tExp, aUniq, "+60 to maximum Life"},
				{tExp, aUniq, "When you kill a Rare monster, you gain its Modifiers for 60 seconds"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "TwiceCorrupted", it.TwiceCorrupted, true)
				expect(t, "Corrupted", it.Corrupted, true)
				expect(t, "Note", it.Note, note("~b/o", 119, "divine"))
			},
		},
		{
			file: "thirdparty/sidekick_Gloom_Core_fc232781.txt", class: "Crossbows", rarity: RarityRare, name: "Gloom Core", base: "Elegant Crossbow", ilvl: 81,
			mods: []modWant{
				{tRune, aNone, "Forged by the Passion of Aldur"},
				{tRune, aNone, "40% increased Ignite Magnitude"},
				{tImp, aImpl, "35% chance to Pierce an Enemy"},
				{tExp, aPre, "Adds 174 to 260 Fire Damage"},
				{tExp, aPre, "Adds 151 to 250 Fire Damage"},
				{tExp, aPre, "Adds 48 to 91 Fire Damage"},
				{tDes, aSuf, "8% increased Spirit Reservation Efficiency of Skills"},
				{tCra, aSuf, "20% chance to gain Onslaught on Killing Hits with this Weapon"},
				{tCra, aSuf, "+4 to Level of all Attack Skills"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Sanctified", it.Sanctified, true)
				expect(t, "Corrupted", it.Corrupted, false)
				expect(t, "single-value range", it.Mods[8].Ranges, []Range{{3, 3}})
				expect(t, "Name", it.Mods[7].Name, "of the Essence")
				expect(t, "Tier", it.Mods[7].Tier, 0)
				expect(t, "Tags", it.Mods[7].Tags, []string{"Speed"})
				expect(t, "RuneSockets", it.RuneSockets, 2)
				expect(t, "Quality", it.Quality, 20)
				expect(t, "Fire Damage", it.Properties["Fire Damage"], 487.0)
			},
		},
		{
			file: "thirdparty/ee2_Sapphire_Ring_a00f399e.txt", class: "Rings", rarity: RarityMagic, base: "Sapphire Ring", ilvl: 54,
			mods: []modWant{{tImp, aImpl, "+23% to Cold Resistance"}},
			check: func(t *testing.T, it *Item) {
				expect(t, "Unidentified", it.Unidentified, true)
				expect(t, "UnidentifiedTier", it.UnidentifiedTier, 4)
			},
		},
		{
			file: "thirdparty/ee2_Dunerunner_Sandals_66c59704.txt", class: "Boots", rarity: RarityRare, base: "Dunerunner Sandals", ilvl: 68,
			check: func(t *testing.T, it *Item) {
				expect(t, "Unidentified", it.Unidentified, true)
				expect(t, "Requirements", it.Requirements, Requirements{Int: 78})
				expect(t, "Energy Shield", it.Properties["Energy Shield"], 58.0)
			},
		},
		{
			file: "thirdparty/sidekick_Herald_of_Ice_64ab87f4.txt", class: "Skill Gems", rarity: RarityGem, base: "Herald of Ice",
			check: func(t *testing.T, it *Item) {
				expect(t, "IsGem", it.IsGem(), true)
				expect(t, "GemLevel", it.GemLevel, 18)
				expect(t, "Quality", it.Quality, 20)
				expect(t, "GemSockets", it.GemSockets, 4)
				expect(t, "RuneSockets", it.RuneSockets, 0)
				expect(t, "Requirements", it.Requirements, Requirements{Level: 78, Dex: 97, Int: 97})
			},
		},
		{
			file: "thirdparty/ee2_Uncut_Skill_Gem_Level_19_43892d5e.txt", class: "Uncut Skill Gems", rarity: RarityCurrency, base: "Uncut Skill Gem (Level 19)",
			check: func(t *testing.T, it *Item) {
				expect(t, "GemLevel", it.GemLevel, 19)
			},
		},
		{
			file: "thirdparty/sidekick_You_cannot_use_this_item_Its_stats_will_be_ignored_a1f3724b.txt", class: "Quivers", rarity: RarityNormal, base: "Fire Quiver", ilvl: 8,
			mods: []modWant{{tImp, aImpl, "Adds 3 to 5 Fire damage to Attacks"}},
			check: func(t *testing.T, it *Item) {
				expect(t, "Requirements", it.Requirements, Requirements{Level: 8})
			},
		},
		{
			file: "thirdparty/ee2_Dragon_Core_8e7022e8.txt", class: "Crossbows", rarity: RarityRare, name: "Dragon Core", base: "Siege Crossbow", ilvl: 82,
			mods: []modWant{
				{tRune, aNone, "36% increased Physical Damage"},
				{tImp, aImpl, "Grenade Skills Fire an additional Projectile"},
				{tExp, aPre, "173% increased Physical Damage"},
				{tExp, aPre, "78% increased Physical Damage"},
				{tExp, aPre, "+175 to Accuracy Rating"},
				{tDes, aPre, "Adds 54 to 94 Physical Damage"},
				{tFrac, aSuf, "25% increased Attack Speed"},
				{tExp, aSuf, "+7 to Level of all Projectile Skills"},
				{tExp, aSuf, "Loads 2 additional bolts"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "FracturedItem", it.FracturedItem, true)
				expect(t, "Physical Damage", it.Properties["Physical Damage"], 728.5)
				expect(t, "Reload Time", it.Properties["Reload Time"], 0.6)
				expect(t, "Quality", it.Quality, 29)
				expect(t, "Requirements", it.Requirements, Requirements{Level: 79, Str: 89, Dex: 89})
				expect(t, "Name", it.Mods[6].Name, "of Infamy")
				expect(t, "Tier", it.Mods[6].Tier, 0)
			},
		},
		{
			file: "thirdparty/sidekick_Gloom_Lash_30154a14.txt", class: "Belts", rarity: RarityRare, name: "Gloom Lash", base: "Utility Belt", ilvl: 81,
			mods: []modWant{
				{tImp, aImpl, "20% of Flask Recovery applied Instantly"},
				{tImp, aImpl, "Has 1 Charm Slot"},
				{tDes, aPre, "Gain 9% of Maximum Mana as Armour"},
				{tExp, aPre, "136 to 154 Physical Thorns damage"},
				{tCra, aPre, "22% increased Explicit Resistance Modifier magnitudes"},
				{tExp, aSuf, "+40% to Lightning Resistance"}, // +33(31-35)% under "— 22% Increased"
				{tExp, aSuf, "+35% to Fire Resistance"},      // +29(26-30)%
				{tExp, aSuf, "+15% to Chaos Resistance"},     // +13(12-15)%
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Tags", it.Mods[5].Tags, []string{"Elemental", "Lightning", "Resistance"})
				expect(t, "Tier", it.Mods[5].Tier, 3)
				expect(t, "Name", it.Mods[5].Name, "of the Maelstrom")
				expect(t, "Unscalable", it.Mods[4].Unscalable, true)
				expect(t, "Note", it.Note, note("~b/o", 2, "divine"))
			},
		},
		{
			file: "thirdparty/sidekick_Megalomaniac_1a6b3777.txt", class: "Jewels", rarity: RarityUnique, name: "Megalomaniac", base: "Diamond", ilvl: 79,
			mods: []modWant{
				{tEnch, aNone, "Allocates Incendiary"},
				{tEnch, aNone, "Allocates Exposed to the Storm"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Corrupted", it.Corrupted, true)
				expect(t, "Unscalable", it.Mods[0].Unscalable, true)
			},
		},
		{
			file: "thirdparty/sidekick_Ironride_a13d28ea.txt", class: "Helmets", rarity: RarityUnique, name: "Ironride", base: "Visored Helm", ilvl: 81,
			mods: []modWant{
				{tEnch, aNone, "30% increased Mana Regeneration Rate"},
				{tExp, aUniq, "62% increased Armour and Evasion"},
				{tExp, aUniq, "+10% to Lightning Resistance"},
				{tExp, aUniq, "+40 to maximum Mana"},
				{tExp, aUniq, "You have no Accuracy Penalty at Distance"},
				{tExp, aUniq, "+44 to maximum Life"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Corrupted", it.Corrupted, true)
				expect(t, "enhancement Tags", it.Mods[0].Tags, []string{"Mana"})
			},
		},
		{
			file: "thirdparty/ee2_Polished_Targe_ea65c35c.txt", class: "Shields", rarity: RarityNormal, base: "Polished Targe", ilvl: 54,
			mods: []modWant{{tSkill, aNone, "Grants Skill: Raise Shield"}},
			check: func(t *testing.T, it *Item) {
				expect(t, "Block chance", it.Properties["Block chance"], 25.0)
				expect(t, "Armour", it.Properties["Armour"], 71.0)
				expect(t, "Evasion Rating", it.Properties["Evasion Rating"], 64.0)
				expect(t, "Note", it.Note, note("~b/o", 1, "aug"))
			},
		},
		{
			file: "thirdparty/sidekick_Blood_Core_fa782135.txt", class: "Crossbows", rarity: RarityRare, name: "Blood Core", base: "Bleak Crossbow", ilvl: 69,
			mods: []modWant{
				{tExp, aNone, "Adds 20 to 31 Fire Damage"},
				{tExp, aNone, "Adds 2 to 91 Lightning Damage"},
				{tExp, aNone, "Grants 3 Life per Enemy Hit"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Requirements", it.Requirements, Requirements{Level: 62, Str: 78, Dex: 78})
				expect(t, "Elemental Damage", it.Properties["Elemental Damage"], 72.0)
				expect(t, "Values", it.Mods[0].Values, []float64{20, 31})
			},
		},
		{
			file: "thirdparty/sidekick_Forsaken_Bearings_8bf30778.txt", class: "Waystones", rarity: RarityRare, name: "Forsaken Bearings", base: "Waystone (Tier 1)", ilvl: 66,
			mods: []modWant{
				{tExp, aNone, "19% increased Monster Damage"},
				{tExp, aNone, "14% increased Monster Movement Speed"},
				{tExp, aNone, "14% increased Monster Attack Speed"},
				{tExp, aNone, "11% increased Monster Cast Speed"},
				{tExp, aNone, "Monsters have 30% increased Ailment Threshold"},
				{tExp, aNone, "Monsters have 75% increased Freeze Buildup"},
				{tExp, aNone, "Monsters inflict 75% increased Flammability Magnitude"},
				{tExp, aNone, "Monsters have 75% increased Shock Chance"},
				{tExp, aNone, "Monsters have 35% increased Stun Threshold"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "WaystoneTier", it.WaystoneTier, 1)
			},
		},
		{
			file: "thirdparty/sidekick_Sacred_Bloom_9f0e5e21.txt", class: "Map Fragments", rarity: RarityCurrency, base: "Sacred Bloom",
		},
		{
			file: "thirdparty/ee2_Planar_Challenge_b876d212.txt", class: "Tablet", rarity: RarityRare, name: "Planar Challenge", base: "Delirium Precursor Tablet", ilvl: 84,
			mods: []modWant{
				{tImp, aImpl, "Adds a Mirror of Delirium to a Map\n17 uses remaining"},
				{tExp, aPre, "7% increased Pack Size in Map"},
				{tExp, aPre, "Map has 16% increased Magic Monsters"},
				{tExp, aSuf, "6% increased Stack size of Simulacrum Splinters found in Map"},
				{tExp, aSuf, "Delirium Encounters in Map are 5% more likely to spawn Unique Bosses"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Corrupted", it.Corrupted, true)
				expect(t, "Note", it.Note, note("~b/o", 1, "exalted"))
				expect(t, "out-of-range roll", it.Mods[2].Ranges, []Range{{25, 70}})
				expect(t, "two-line implicit values", it.Mods[0].Values, []float64{17})
			},
		},
		{
			file: "thirdparty/ee2_Blasted_Control_f0f2d040.txt", class: "Waystones", rarity: RarityRare, name: "Blasted Control", base: "Waystone (Tier 16)", ilvl: 79,
			mods: []modWant{
				{tExp, aPre, "30% increased Monster Damage"},
				{tExp, aPre, "Monsters are Armoured"},
				{tExp, aPre, "Players are periodically Cursed with Temporal Chains"},
				{tExp, aSuf, "Monsters have 71% increased Ailment Threshold"},
				{tExp, aSuf, "Monsters have 72% increased Stun Threshold"},
				{tExp, aSuf, "Players gain 33% reduced Flask Charges"},
				{tExp, aSuf, "Monsters Break Armour equal to 36% of Physical Damage dealt"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "reversed range", it.Mods[5].Ranges, []Range{{30, 35}})
				expect(t, "WaystoneTier", it.WaystoneTier, 16)
				expect(t, "Corrupted", it.Corrupted, true)
			},
		},
		{
			file: "thirdparty/sidekick_Transcendental_Judgment_e83d3135.txt", class: "Tablet", rarity: RarityRare, name: "Transcendental Judgment", base: "Ritual Tablet", ilvl: 79,
			mods: []modWant{
				{tImp, aImpl, "Adds Ritual Altars to a Map\n10 uses remaining"},
			},
		},
		{
			file: "game/gear_Agony_Hand.txt", class: "Gloves", rarity: RarityRare, name: "Agony Hand", base: "Goldcast Cuffs", ilvl: 50,
			mods: []modWant{
				{tRune, aNone, "+10% to Fire Resistance"},
				{tExp, aPre, "+81 to Armour"},
				{tExp, aPre, "+25 to maximum Energy Shield"},
				{tExp, aSuf, "Leech 6.06% of Physical Attack Damage as Mana"},
				{tExp, aSuf, "+23% to Cold Resistance"},
				{tExp, aSuf, "+2 to Level of all Melee Skills"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "RuneSockets", it.RuneSockets, 1)
				for _, i := range []int{1, 2} {
					expect(t, "shared header Name", it.Mods[i].Name, "Hallowed")
					expect(t, "shared header Tier", it.Mods[i].Tier, 1)
					expect(t, "shared header Tags", it.Mods[i].Tags, []string{"Armour", "Energy Shield"})
				}
				expect(t, "Values", it.Mods[3].Values, []float64{6.06})
				expect(t, "Ranges", it.Mods[3].Ranges, []Range{{6, 6.9}})
				expect(t, "Requirements", it.Requirements, Requirements{Level: 36, Str: 24, Int: 24})
				expect(t, "Armour", it.Properties["Armour"], 130.0)
				expect(t, "Energy Shield", it.Properties["Energy Shield"], 40.0)
			},
		},
		{
			file: "game/gear_Fermented_Ultimate_Mana_Flask.txt", class: "Mana Flasks", rarity: RarityMagic, base: "Fermented Ultimate Mana Flask", ilvl: 60,
			mods: []modWant{
				{tExp, aPre, "74% increased Mana Recovered"},
				{tExp, aPre, "Removes 15% of Mana Recovered from Life when used"},
			},
		},
		{
			file: "thirdparty/sidekick_Atziri_s_Step_cfaba85b.txt", class: "Boots", rarity: RarityUnique, name: "Atziri's Step", base: "Cinched Boots", ilvl: 83,
			mods: []modWant{
				{tEnch, aNone, "+21% to Fire Resistance"},
				{tEnch, aNone, "+20% to Cold Resistance"},
				{tRune, aNone, "18% increased Armour, Evasion and Energy Shield"},
				{tExp, aNone, "30% increased Movement Speed"},
				{tExp, aNone, "111% increased Evasion Rating"},
				{tExp, aNone, "+93 to Evasion Rating"},
				{tExp, aNone, "Gain Deflection Rating equal to 60% of Evasion Rating"},
				{tExp, aNone, "-9% to amount of Damage Prevented by Deflection"},
				{tExp, aNone, "Cannot be Light Stunned by Deflected Hits"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Corrupted", it.Corrupted, true)
				expect(t, "Note", it.Note, note("~b/o", 980, "divine"))
				expect(t, "Unscalable", it.Mods[8].Unscalable, true)
			},
		},
		{
			// A plain-format unique whose only text after the item level is flavour.
			file: "thirdparty/sidekick_The_Knight_errant_0bdba795.txt", class: "Boots", rarity: RarityUnique, name: "The Knight-errant", base: "Mail Sabatons", ilvl: 39,
			check: func(t *testing.T, it *Item) {
				expect(t, "Runic Ward", it.Properties["Runic Ward"], 54.0)
			},
		},
		{
			file: "thirdparty/sidekick_Layered_Urn_Relic_of_Eluding_6842537b.txt", class: "Relics", rarity: RarityMagic, base: "Layered Urn Relic of Eluding", ilvl: 80,
			mods: []modWant{{tExp, aNone, "+0.7 metres to Dodge Roll distance"}},
		},
		{
			file: "game/uslask_Igniferis.txt", class: "Amulets", rarity: RarityUnique, name: "Igniferis", base: "Crimson Amulet", ilvl: 78,
			mods: []modWant{
				{tImp, aImpl, "3.2 Life Regeneration per second"},
				{tSkill, aNone, "Grants Skill: Level 18 Warmth"},
				{tExp, aUniq, "+20% to Fire Resistance"},
				{tExp, aUniq, "28% increased Mana Regeneration Rate"},
				{tExp, aUniq, "25% increased Light Radius"},
				{tExp, aUniq, "Life Recovery from Regeneration is not applied"},
				{tExp, aUniq, "Every 4 seconds, Recover 4 Life for every 0.2 Life Recovery per second from Regeneration"},
			},
			check: func(t *testing.T, it *Item) {
				expect(t, "Values", it.Mods[6].Values, []float64{4, 4, 0.2})
			},
		},
		{
			file: "thirdparty/sidekick_Analyst_s_Stone_Charm_of_the_Practitioner_ed00fe8d.txt", class: "Charms", rarity: RarityMagic, base: "Analyst's Stone Charm of the Practitioner", ilvl: 51,
			mods: []modWant{
				{tImp, aImpl, "Used when you become Stunned"},
				{tExp, aNone, "21% increased Duration"},
				{tExp, aNone, "19% reduced Charges per use"},
			},
		},
		{
			file: "thirdparty/sidekick_Advanced_Cultist_Bow_of_the_Parched_c8804b58.txt", class: "Unknown", rarity: RarityMagic, base: "Advanced Cultist Bow of the Parched", ilvl: 60,
			mods: []modWant{{tExp, aNone, "Leeches 5.82% of Physical Damage as Mana"}},
			check: func(t *testing.T, it *Item) {
				expect(t, "Requirements", it.Requirements, Requirements{Level: 59, Dex: 135})
				expect(t, "Chaos Damage", it.Properties["Chaos Damage"], 55.0)
				expect(t, "Critical Strike Chance", it.Properties["Critical Strike Chance"], 5.0)
			},
		},
		{
			file: "thirdparty/ee2_Superior_Divine_Crown_a59635dc.txt", class: "Helmets", rarity: RarityNormal, base: "Divine Crown", ilvl: 81,
			check: func(t *testing.T, it *Item) {
				expect(t, "Quality", it.Quality, 9)
			},
		},
		{
			file: "thirdparty/sidekick_Vorana_s_Carnage_03459720.txt", class: "Augment", rarity: RarityCurrency, base: "Vorana's Carnage",
			check: func(t *testing.T, it *Item) {
				expect(t, "StackSize", it.StackSize, 2)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			it := parseFixture(t, tt.file)
			expect(t, "Class", it.Class, tt.class)
			expect(t, "Rarity", it.Rarity, tt.rarity)
			expect(t, "Name", it.Name, tt.name)
			expect(t, "BaseType", it.BaseType, tt.base)
			expect(t, "ItemLevel", it.ItemLevel, tt.ilvl)
			if got := modsOf(it); !reflect.DeepEqual(got, tt.mods) {
				t.Errorf("mods mismatch\n got: %s\nwant: %s", fmtMods(got), fmtMods(tt.mods))
			}
			if tt.check != nil {
				tt.check(t, it)
			}
		})
	}
}

func fmtMods(ms []modWant) string {
	var b strings.Builder
	for _, m := range ms {
		b.WriteString("\n  " + m.String())
	}
	if len(ms) == 0 {
		b.WriteString("(none)")
	}
	return b.String()
}

func expect[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

func TestParseRejectsNonItems(t *testing.T) {
	for _, text := range []string{"", "\n\n", "hello world", "Item Class: Rings\n"} {
		if it, err := Parse(text); err == nil {
			t.Errorf("Parse(%q) = %+v, nil; want an error", text, it)
		}
	}
}

func TestParseHandlesCRLF(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(fixtureDir, "game/gear_Gale_Halo.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lf, err := Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	crlf, err := Parse(strings.ReplaceAll(string(b), "\n", "\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(modsOf(lf), modsOf(crlf)) || lf.Name != crlf.Name || lf.ItemLevel != crlf.ItemLevel {
		t.Errorf("CRLF parse differs:\n LF: %s\nCRLF: %s", fmtMods(modsOf(lf)), fmtMods(modsOf(crlf)))
	}
}

// Under one advanced header, lines are separate mods unless they form one stat
// whose template spans several lines.
func TestParseJoinsMultiLineStats(t *testing.T) {
	text := `Item Class: Crossbows
Rarity: Rare
Test Core
Siege Crossbow
--------
Item Level: 82
--------
{ Suffix Modifier "of Test" (Tier: 1) — Attack }
Bolts fired by Crossbow Attacks have 25(20-30)% chance to not
expend Ammunition if you've Reloaded Recently
+40(30-50) to Accuracy Rating
{ Prefix Modifier "Lucky" (Tier: 2) }
20(15-20)% increased Rarity of Items found
Your other Modifiers to Rarity of Items found do not apply
{ Prefix Modifier "Plain" (Tier: 3) }
20(15-20)% increased Rarity of Items found
+10 to Strength
`
	it, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	want := []modWant{
		{tExp, aSuf, "Bolts fired by Crossbow Attacks have 25% chance to not\nexpend Ammunition if you've Reloaded Recently"},
		{tExp, aSuf, "+40 to Accuracy Rating"},
		{tExp, aPre, "20% increased Rarity of Items found\nYour other Modifiers to Rarity of Items found do not apply"},
		{tExp, aPre, "20% increased Rarity of Items found"},
		{tExp, aPre, "+10 to Strength"},
	}
	if got := modsOf(it); !reflect.DeepEqual(got, want) {
		t.Fatalf("mods mismatch\n got: %s\nwant: %s", fmtMods(got), fmtMods(want))
	}
	m := it.Mods[0]
	expect(t, "Raw", m.Raw, "Bolts fired by Crossbow Attacks have 25(20-30)% chance to not\nexpend Ammunition if you've Reloaded Recently")
	expect(t, "Values", m.Values, []float64{25})
	expect(t, "Ranges", m.Ranges, []Range{{20, 30}})
	expect(t, "Name", m.Name, "of Test")
	expect(t, "Name of the accuracy line", it.Mods[1].Name, "of Test")
}

func TestParsePlainMultiLineStat(t *testing.T) {
	text := `Item Class: Rings
Rarity: Unique
Test Loop
Gold Ring
--------
Item Level: 80
--------
15% increased Rarity of Items found
Your other Modifiers to Rarity of Items found do not apply
+20 to maximum Life
`
	it, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	want := []modWant{
		{tExp, aNone, "15% increased Rarity of Items found\nYour other Modifiers to Rarity of Items found do not apply"},
		{tExp, aNone, "+20 to maximum Life"},
	}
	if got := modsOf(it); !reflect.DeepEqual(got, want) {
		t.Fatalf("mods mismatch\n got: %s\nwant: %s", fmtMods(got), fmtMods(want))
	}
}
