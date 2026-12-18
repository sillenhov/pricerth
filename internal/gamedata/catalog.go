package gamedata

import (
	_ "embed"
	"encoding/json"
)

// The bundled trade catalogue includes non-craftable and named variants
// missing from the crafting engine. It does not contain prices or listings.
//
//go:embed testdata/items.json
var marketCatalogue []byte

type MarketItem struct{ Kind, Base, Name string }

func MarketItems() []MarketItem {
	var groups struct {
		Result []struct {
			ID      string
			Entries []struct{ Type, Name string }
		}
	}
	if json.Unmarshal(marketCatalogue, &groups) != nil {
		return nil
	}
	var out []MarketItem
	for _, g := range groups.Result {
		for _, v := range g.Entries {
			if v.Type != "" {
				out = append(out, MarketItem{g.ID, v.Type, v.Name})
			}
		}
	}
	return out
}
