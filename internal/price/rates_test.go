package price

import "testing"

func TestRatesConvert(t *testing.T) {
	r := Rates{ExaltedPerDivine: 68.14, ChaosPerDivine: 16.55}
	cases := []struct {
		in   Amount
		to   Unit
		want Amount
		ok   bool
	}{
		{Amount{3, UnitDivine}, UnitExalted, Amount{204.42, UnitExalted}, true},
		{Amount{3, UnitDivine}, UnitChaos, Amount{49.65, UnitChaos}, true},
		{Amount{68.14, UnitExalted}, UnitDivine, Amount{1, UnitDivine}, true},
		{Amount{16.55, UnitChaos}, UnitExalted, Amount{68.14, UnitExalted}, true},
		{Amount{2, UnitExalted}, UnitExalted, Amount{2, UnitExalted}, true},
		{Amount{}, UnitExalted, Amount{}, false},
		{Amount{5, Unit("alch")}, UnitDivine, Amount{5, Unit("alch")}, false},
	}
	for _, c := range cases {
		got, ok := r.Convert(c.in, c.to)
		if ok != c.ok || got.Unit != c.want.Unit || !near(got.Value, c.want.Value) {
			t.Errorf("Convert(%v, %s) = %v, %v; want %v, %v", c.in, c.to, got, ok, c.want, c.ok)
		}
	}
	// Without rates only divine converts to itself.
	if _, ok := (Rates{}).Convert(Amount{1, UnitDivine}, UnitExalted); ok {
		t.Error("converted without rates")
	}
	if _, ok := (Rates{}).FromDivine(1, UnitDivine); !ok {
		t.Error("divine to divine needs no rate")
	}
}
