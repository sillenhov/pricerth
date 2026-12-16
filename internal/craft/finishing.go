package craft

import (
	"fmt"
	"slices"
	"strings"

	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// Finish is an irreversible choice. The ordinary profit ranking cannot
// price permanent loss of craftability or a change to a different market.
type Finish struct {
	Forgemark         bool
	Replacements      []Replacement
	Name, Summary     string
	Details           []string
	Uses              []Use
	Cost              float64
	Known, League     bool
	AtRisk, BreakEven float64
	Sanctify          *Sanctification
}

func (ad *advisor) choice(a *Advice, league bool, name, summary string, spend ...string) *Finish {
	f := Finish{Name: name, Summary: summary, Known: true, League: league}
	for _, currency := range spend {
		if ad.ctx.Err() != nil {
			return nil
		}
		u := ad.use(currency)
		f.Uses = append(f.Uses, u)
		f.Known = f.Known && u.Known
		f.Cost += u.Each
	}
	if a.BudgetDivine > 0 && f.Cost > a.BudgetDivine+eps {
		a.OverBudget++
		return nil
	}
	a.Finishes = append(a.Finishes, f)
	return &a.Finishes[len(a.Finishes)-1]
}

func (ad *advisor) finishing(a *Advice) error {
	p := ad.p
	if p.Unidentified || p.Unmodifiable || p.Mirrored || p.Sanctified || p.TwiceCorrupted || !Offered(p) {
		return ad.ctx.Err()
	}
	if p.Class == "Tablet" {
		if !p.Corrupted {
			ad.choice(a, false, "Ancient Infuser", "Corrupts the tablet. The result is unpredictable.", "Ancient Infuser")
		}
		return ad.ctx.Err()
	}
	gem, jewel := skillGem(p), p.Class == "Jewels"
	if !gem && !jewel && !equipment(p) {
		return ad.ctx.Err()
	}
	if p.Corrupted {
		name := "Architect's Orb"
		if gem {
			name = "Crystallised Corruption"
		}
		f := ad.choice(a, false, "Double corruption", "Can destroy the item permanently.", name)
		if f != nil {
			if gem {
				f.Details = []string{"Used on an already corrupted skill gem. It can change the gem again or destroy it."}
			} else {
				f.Details = []string{"A surviving item can gain a corruption enchantment. Destruction loses the item and the orb."}
			}
			if now := ad.in.HeadlineDivine; ad.in.PriceBound == BoundNone && now > 0 && finite(now) && f.Known {
				f.AtRisk = now + f.Cost
				// Community estimate for the Architect's Orb only. This is a
				// break-even threshold under that assumption, never a sale forecast.
				if !gem {
					f.BreakEven = 2 * f.AtRisk
				}
			}
		}
		if p.Rarity == parser.RarityRare && (p.Class == "Amulets" || p.Class == "Rings") {
			ad.choice(a, false, "Vaal Siphoner", "After enough kills, one random modifier can weaken as others improve.", "Vaal Siphoner")
		}
		if p.Rarity == parser.RarityRare && strings.Contains(p.Raw, "{ Corruption Enhancement") {
			if orb := sacrificeOrb(p); orb != "" {
				ad.choice(a, false, orb, "Strengthens the corruption enchantment and removes a random modifier.", orb)
			}
		}
		return ad.ctx.Err()
	}
	if pendingForgemark(p) {
		a.Prep = []string{"Resolve pending marks at the Forgemaster’s Bench before choosing a finishing craft."}
		return ad.ctx.Err()
	}
	if p.Rarity == parser.RarityRare && !gem {
		ad.leagueChoices(a)
	}
	if !gem && !jewel {
		slots := trade.ClassMaxSockets(p.Class)
		if slots > p.RuneSockets {
			a.Prep = append(a.Prep, fmt.Sprintf("Check sockets first · %d of %d", p.RuneSockets, slots))
		}
		if a.QualityNote || p.Quality < 20 && strings.HasPrefix(gamedata.ClassCategory(p.Class), "armour.") && p.Class != "Quivers" {
			a.Prep = append(a.Prep, fmt.Sprintf("Check quality first · %d%% of 20%%", p.Quality))
		}
	}
	if p.Rarity == parser.RarityRare && !gem {
		f := ad.choice(a, false, "Sanctification", "Each modifier can get weaker or stronger. Most further crafting stops.", "Divine Orb", "Omen of Sanctification")
		if f != nil {
			f.Details = []string{"Scales each modifier independently from 78% to 122% of its current roll. This uses the Divine Orb instead of a normal reroll."}
			projection, err := ad.sanctification(a, f)
			if err != nil {
				return err
			}
			f.Sanctify = projection
		}
	}
	change := "Stats can improve, get worse or stay the same. Most crafting stops."
	switch {
	case gem:
		change = "Gem level, sockets or quality can change. A second corruption can destroy the gem."
	case jewel:
		change = "The jewel may gain an enchantment or lose useful modifiers. Most further crafting stops."
	case p.IsUnique():
		change = "An enchantment or changed rolls are possible. Valuable rolls can get worse."
	}
	if f := ad.choice(a, false, "Corruption", change, "Vaal Orb"); f != nil {
		if !gem && trade.ClassMaxSockets(p.Class) > 0 {
			f.Details = append(f.Details, "An extra socket is possible.")
		}
		f.Details = append(f.Details, "Stats may also stay the same. No reliable odds for pricing these outcomes.", "Check again after corruption to see the cost and destruction risk of a second attempt.")
	}
	if !gem {
		ad.choice(a, false, "Guaranteed change", "Removes the unchanged outcome. The change can still make the item worse.", "Vaal Orb", "Omen of Corruption")
		if name := qualityInfuser(p); name != "" {
			ad.choice(a, false, name, "Can raise quality up to 30%. Repeated uses risk corruption.", name)
		}
	}
	return ad.ctx.Err()
}

func sacrificeOrb(p *parser.Item) string {
	switch {
	case p.Class == "Jewels":
		return "Yugul's Orb of Sacrifice"
	case p.Class == "Quivers", strings.HasPrefix(gamedata.ClassCategory(p.Class), "weapon."):
		return "Yaomac's Orb of Sacrifice"
	case strings.HasPrefix(gamedata.ClassCategory(p.Class), "armour."):
		return "Kopec's Orb of Sacrifice"
	case strings.HasPrefix(gamedata.ClassCategory(p.Class), "accessory."):
		return "Kamasa's Orb of Sacrifice"
	}
	return ""
}

func bloodvials(class string) []string {
	switch class {
	case "Belts":
		return []string{"Bloodvial of Sevira"}
	case "Rings":
		return []string{"Bloodvial of Rithva"}
	case "Amulets":
		return []string{"Bloodvial of Rithva", "Bloodvial of Sevira"}
	case "Quivers":
		return nil
	}
	cat := gamedata.ClassCategory(class)
	switch {
	case strings.HasPrefix(cat, "weapon."):
		return []string{"Bloodvial of Komaki"}
	case strings.HasPrefix(cat, "armour."):
		return []string{"Bloodvial of Eldra"}
	}
	return nil
}

// Group by affix, never by stat line. A hybrid prefix occupies one slot.
func markTargets(p *parser.Item) (ordinary, suffixes, upgrades []string, fracturable int) {
	seen := map[int]bool{}
	for _, m := range p.Mods {
		if m.Header <= 0 || seen[m.Header] || m.Affix != parser.AffixPrefix && m.Affix != parser.AffixSuffix {
			continue
		}
		seen[m.Header] = true
		if m.Type != parser.ModExplicit && m.Type != parser.ModCrafted {
			continue
		}
		fracturable++
		if m.Type != parser.ModExplicit {
			continue
		}
		var parts []string
		for _, x := range p.Mods {
			if x.Header == m.Header {
				parts = append(parts, x.Text)
			}
		}
		text := strings.Join(parts, " / ")
		ordinary = append(ordinary, text)
		if m.Affix == parser.AffixSuffix {
			suffixes = append(suffixes, text)
		}
		if m.Tier > 1 {
			upgrades = append(upgrades, text)
		}
	}
	return
}

func (ad *advisor) leagueChoices(a *Advice) {
	p := ad.p
	if p.FracturedItem || slices.ContainsFunc(p.Mods, func(m parser.Mod) bool { return m.Type == parser.ModFractured }) {
		return
	}
	ordinary, suffixes, upgrades, n := markTargets(p)
	if !p.Advanced || len(p.Dropped) > 0 || p.ItemLevel <= 0 {
		return
	}
	if len(ordinary) > 0 {
		if p.Class != "Jewels" {
			ad.forgemarks(a, ordinary)
		}
		if p.Class == "Jewels" {
			if f := ad.choice(a, true, "Raw Bloodstone", "Replaces a chosen modifier with a random fracture at the bench.", "Raw Bloodstone"); f != nil {
				f.Details = ordinary
			}
		} else if p.ItemLevel <= 35 && len(upgrades) > 0 {
			material := "Crimson Leather"
			switch {
			case p.Class == "Quivers" || strings.HasPrefix(gamedata.ClassCategory(p.Class), "weapon."):
				material = "Crimson Copper"
			case p.Class == "Amulets" || p.Class == "Rings":
				material = "Crimson Silver"
			}
			if f := ad.choice(a, true, "Upgrade a tier", "An Upgrading Forgemark raises one chosen modifier by a tier at the bench.", material); f != nil {
				f.Details = append([]string{"Check the next tier on the bench. Possible targets"}, upgrades...)
			}
		}
	}
	if len(suffixes) > 0 && p.ItemLevel >= 65 {
		for _, name := range bloodvials(p.Class) {
			if f := ad.choice(a, true, name, "Replace one suffix with an exclusive Bloodforged roll.", name); f != nil {
				f.Details = append([]string{"One Bloodmark per item. Choose all marks before reforging. The new roll is permanent.", "Ordinary suffixes you could give up"}, suffixes...)
			}
		}
	}
	if n >= 4 {
		if f := ad.choice(a, true, "Fracturing Orb", fmt.Sprintf("Permanently locks one of %d eligible modifiers at random.", n), "Fracturing Orb"); f != nil {
			f.Details = []string{"Desecrated modifiers do not count. A fracture blocks new Forgemarks.", fmt.Sprintf("If all eligible modifiers are equally likely, a specific one has a %.1f%% chance.", 100/float64(n))}
		}
	}
}

// These are the ordinary quality limits. Skip items whose own maximum
// differs, and jewellery without a full catalyst quality roll.
func qualityInfuser(p *parser.Item) string {
	q := p.Quality
	if p.Class == "Rings" || p.Class == "Amulets" {
		q = p.CatalystQuality
	}
	if q < 20 || q >= 30 || strings.Contains(strings.ToLower(p.Raw), "maximum quality") {
		return ""
	}
	switch p.Class {
	case "Rings", "Amulets":
		return "Vaal Catalysing Infuser"
	case "Wands", "Staves", "Sceptres":
		return "Vaal Arcanist's Infuser"
	case "Body Armours", "Helmets", "Gloves", "Boots", "Shields", "Foci", "Bucklers":
		return "Vaal Armourer's Infuser"
	case "Bows", "Crossbows", "One Hand Maces", "Two Hand Maces", "Quarterstaves", "Spears", "Daggers", "One Hand Swords", "Two Hand Swords", "One Hand Axes", "Two Hand Axes", "Claws", "Flails":
		return "Vaal Blacksmith's Infuser"
	}
	return ""
}
