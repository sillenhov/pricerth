package itemstats

import "testing"

func TestGearDefences(t *testing.T) {
	v := ReadGear("test", []string{"+220 to Evasion Rating", "+24 to maximum Energy Shield", "10% increased maximum Life", "35% increased Movement Speed", "Energy Shield: 451"}, map[string]float64{"Evasion Rating": 1439}).Stats
	if v["Energy Shield"] != 451 || v["Life"] != 0 || v["Evasion Rating"] != 1439 || v["Movement Speed"] != 35 {
		t.Fatal(v)
	}
}
