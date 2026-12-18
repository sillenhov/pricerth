package price

import "pricerth/internal/parser"

// ProjectProperties keeps the checked base fixed and applies the proposed
// local modifiers at the new quality. DPS is derived at that quality too.
func ProjectProperties(original, changed *parser.Item) (map[string]float64, bool) {
	// A catalogue name alone does not tell us the base defence. A flat
	// modifier on a blank custom base must not become its printed total.
	if original == nil || len(original.Properties) == 0 {
		return nil, false
	}
	if arm, weapon := propsKind(original); arm {
		if original.Properties["Armour"] <= 0 && original.Properties["Evasion Rating"] <= 0 && original.Properties["Energy Shield"] <= 0 {
			return nil, false
		}
	} else if !weapon || original.Properties[propAPS] <= 0 {
		return nil, false
	}
	props, ok := recomputeProps(original, changed)
	if !ok {
		return nil, false
	}
	// A previous simulation may already have populated derived values.
	delete(props, PropPhysicalDPS)
	delete(props, PropElementalDPS)
	delete(props, PropTotalDPS)
	ps := make([]ItemProp, 0, len(props))
	for name, v := range props {
		ps = append(ps, ItemProp{name, v})
	}
	for _, p := range withDPS(ps) {
		props[p.Name] = p.Value
	}
	return props, true
}
