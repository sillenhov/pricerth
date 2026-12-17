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
