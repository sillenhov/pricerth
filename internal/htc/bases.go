package htc

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"pricerth/internal/parser"
)

// Base is a name the embedded crafting engine can resolve without guessing.
type Base struct{ Class, Name string }

var baseList = sync.OnceValue(func() []Base {
	raw, err := gunzip("data/base_items.json.gz")
	if err != nil {
		return nil
	}
	var d struct {
		Items []struct {
			Class string
			Bases []string
		}
	}
	if json.Unmarshal([]byte(raw), &d) != nil {
		return nil
	}
	var out []Base
	for _, g := range d.Items {
		class := g.Class
		switch class {
		case "Crest Shields", "Tower Shields", "Targes":
			class = "Shields"
		case "TowerAugmentation":
			continue // The equipment engine rejects precursor tablets.
		}
		for _, n := range g.Bases {
			if n != "" {
				out = append(out, Base{class, n})
			}
		}
	}
	slices.SortFunc(out, func(a, b Base) int { return strings.Compare(a.Name, b.Name) })
	return slices.Compact(out)
})

func Bases() []Base { return slices.Clone(baseList()) }

// Magic names include an affix on either side. Match the longest complete base.
func BaseName(it *parser.Item) string {
	if it.Rarity != parser.RarityMagic {
		return it.BaseType
	}
	match := ""
	text := " " + it.BaseType + " "
	for _, b := range baseList() {
		if len(b.Name) > len(match) && strings.Contains(text, " "+b.Name+" ") {
			match = b.Name
		}
	}
	if match == "" {
		return it.BaseType
	}
	return match
}
