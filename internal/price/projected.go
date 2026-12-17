package price

import "pricerth/internal/parser"

// ProjectProperties keeps the checked base fixed and applies the proposed
// local modifiers at the new quality. DPS is derived at that quality too.
func ProjectProperties(original, changed *parser.Item) (map[string]float64, bool) {
	props, ok := recomputeProps(original, changed)
	if !ok {
		return nil, false
	}
	ps := make([]ItemProp, 0, len(props))
	for name, v := range props {
		ps = append(ps, ItemProp{name, v})
	}
	for _, p := range withDPS(ps) {
		props[p.Name] = p.Value
	}
	return props, true
}
