package character

import (
	"context"
	"testing"
)

func TestUpgradesProtectGoalsAndCombine(t *testing.T) {
	p := Empty()
	p.Goals = Values{"Life": 100, "Dexterity": 20}
	p.Items["Ring 1"] = Gear{"Old", Values{"Dexterity": 20}}
	opts := []Option{{0, Slots("Rings"), Gear{"A", Values{"Life": 70}}, 2}, {1, Slots("Rings"), Gear{"B", Values{"Life": 30, "Dexterity": 20}}, 1}}
	got, err := p.Upgrades(context.Background(), opts, 3)
	if err != nil || len(got) == 0 || got[0].Cost != 3 || got[0].Gain != 1 || len(got[0].Swaps) != 2 {
		t.Fatal(got, err)
	}
	for _, x := range got {
		if x.Totals["Dexterity"] < 20 {
			t.Fatal("broke a goal")
		}
	}
	got, err = p.Upgrades(context.Background(), opts, 2)
	if err != nil || len(got) == 0 || got[0].Cost > 2 || len(got[0].Swaps) != 1 || got[0].Swaps[0].Slot != "Ring 2" {
		t.Fatal(got, err)
	}
	opts[1].Key = opts[0].Key
	got, _ = p.Upgrades(context.Background(), opts, 0)
	for _, x := range got {
		if len(x.Swaps) > 1 {
			t.Fatal("double-counted one listing")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Upgrades(ctx, opts, 0); err != context.Canceled {
		t.Fatal(err)
	}
}
