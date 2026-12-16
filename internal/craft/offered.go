package craft

import (
	"strings"

	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
)

func equipment(p *parser.Item) bool {
	c := gamedata.ClassCategory(p.Class)
	return strings.HasPrefix(c, "armour.") || strings.HasPrefix(c, "weapon.") || strings.HasPrefix(c, "accessory.")
}

func skillGem(p *parser.Item) bool {
	return p.Class == "Skill Gems" && p.Rarity == parser.RarityGem && p.GemLevel > 0
}

func finishOnly(p *parser.Item) bool {
	return skillGem(p) || p.Class == "Jewels" || p.IsUnique() && equipment(p)
}

// NeedsEngine lets state-only checks skip loading the entire roll database.
func NeedsEngine(p *parser.Item) bool {
	if p == nil {
		return false
	}
	_, stop := itemGate(p)
	return !stop
}

// Offered reports whether this item has a Crafts panel.
func Offered(it *parser.Item) bool {
	if it == nil {
		return false
	}
	if finishOnly(it) {
		return true
	}
	switch it.Rarity {
	case parser.RarityNormal, parser.RarityMagic, parser.RarityRare:
	default:
		return false
	}
	return !it.IsUnique() && !it.IsCurrency() && !it.IsGem() && !it.IsWaystone() && !strings.Contains(it.Class, "Jewel")
}
