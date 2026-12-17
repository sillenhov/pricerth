package character

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestCalculatedSwap(t *testing.T) {
	if os.Getenv("PRICERTH_POB_TEST") != "1" {
		t.Skip("requires local PoB2 checkout")
	}
	raw, err := os.ReadFile("../craft/testdata/items/magic_tiara.txt")
	if err != nil {
		t.Fatal(err)
	}
	input := `<PathOfBuilding2><Build className="Witch" level="85" characterLevelAutoMode="false"><PlayerStat stat="Life" value="65"/></Build><Items/></PathOfBuilding2>`
	p, err := CalculateSwap(context.Background(), exportCode(input), "Helmet", string(raw))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", p)
	found := 0
	for _, c := range p.Changes {
		switch c.Label {
		case "Lightning resistance":
			if c.After-c.Before == 37 {
				found++
			}
		case "Energy shield":
			if c.After == 214 {
				found++
			}
		case "Life":
			t.Fatal("stale baseline")
		}
	}
	if found != 2 {
		t.Fatal(p)
	}
}
func TestCompareExports(t *testing.T) {
	a, _ := Import(example)
	b, _ := Import(strings.ReplaceAll(strings.ReplaceAll(example, "1800", "2000"), "Stone Song", "Jade Song"))
	p, err := CompareExports(a, b, "Ring 2")
	if err != nil || len(p.Changes) != 1 || p.Changes[0].After != 2000 {
		t.Fatal(err, p)
	}
	if _, err := CompareExports(a, b, "Weapon 1"); err == nil {
		t.Fatal("other gear changed")
	}
	b.Label = "Other"
	if _, err := CompareExports(a, b, "Ring 2"); err == nil {
		t.Fatal("wrong character")
	}
	if _, err := readSwap("PRICERTH Life 100 200"); err == nil {
		t.Fatal("truncated output")
	}
	p, err = readSwap("PRICERTH Life 100 200\nPRICERTH TotalDPS 300 500\nPRICERTH TotalEHP inf 0\nPRICERTH_PARTIAL\nPRICERTH_END")
	if err != nil || !p.Partial || len(p.Changes) != 2 {
		t.Fatal(err, p)
	}
}

func TestLoadoutRejectsRepeatedSlots(t *testing.T) {
	a := Replacement{Slot: "Ring 1", Raw: "x"}
	for _, items := range [][]Replacement{nil, {a, a}, {a, {Slot: "Ring 2", Raw: ""}}, {a, a, a}} {
		if _, err := CalculateLoadout(context.Background(), "", items); err == nil {
			t.Fatal("invalid slots")
		}
	}
}
func TestCalculatedPair(t *testing.T) {
	if os.Getenv("PRICERTH_POB_TEST") != "1" {
		t.Skip("requires local PoB2 checkout")
	}
	input := `<PathOfBuilding2><Build className="Witch" level="85" characterLevelAutoMode="false"><PlayerStat stat="Life" value="65"/></Build><Items/></PathOfBuilding2>`
	gear := []Replacement{}
	for _, i := range [][2]string{{"Helmet", "magic_tiara"}, {"Ring 1", "ring_normal_sapphire"}} {
		raw, err := os.ReadFile("../craft/testdata/items/" + i[1] + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		text, _, _ := strings.Cut(string(raw), "Note:")
		gear = append(gear, Replacement{Slot: i[0], Raw: strings.TrimSpace(text)})
	}
	p, err := CalculateLoadout(context.Background(), input, gear)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(p.Changes)
	if p.Partial || p.Shared["Energy shield"].After != 214 || p.Shared["Life"].Before == 0 || p.Shared["Life"].Before != p.Shared["Life"].After {
		t.Fatal("incorrect baseline or helmet", p)
	}
	withSecondRing := append(gear, Replacement{Slot: "Ring 2", Raw: gear[1].Raw})
	triple, err := CalculateLoadout(context.Background(), input, withSecondRing)
	if c := triple.Shared["Cold resistance"]; err != nil || c.After-c.Before != 52 || triple.Shared["Energy shield"].After != 214 || triple.Partial {
		t.Fatal("triple", err, triple)
	}
	for stat, want := range map[string]float64{"Cold resistance": 26, "Lightning resistance": 37} {
		if change := p.Shared[stat]; change.After-change.Before != want {
			t.Error(stat, change)
		}
	}
}
