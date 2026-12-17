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

func TestFourSwapsNeededToRestoreCaps(t *testing.T) {
	p := Empty()
	slots := []string{"Helmet", "Boots", "Gloves", "Belt"}
	stats := []string{"Dexterity", "Cold Resistance", "Strength", "Fire Resistance"}
	p.Goals["Life"] = 40
	var options []Option
	gear := map[int]Gear{}
	for i, slot := range slots {
		p.Goals[stats[i]] = 20
		p.Items[slot] = Gear{slot, Values{stats[i]: 20}}
		gear[i] = Gear{slot, Values{stats[(i+1)%4]: 20, "Life": 10}}
		options = append(options, Option{i, []string{slot}, gear[i], 1})
	}
	got, err := p.PlanUpgrades(context.Background(), options, 4)
	if err != nil || len(got.Choices) != 1 || len(got.BySlot) != 0 || got.Evaluated != 15 || got.Limited {
		t.Fatal(got, err)
	}
	set := got.Choices[0]
	if len(set.Swaps) != 4 || set.Cost != 4 || set.Gain != 1 || set.Totals["Life"] != 40 || p.EquipOrder(set, gear) != nil {
		t.Fatal(set)
	}
	if got, _ := p.Upgrades(context.Background(), options, 3.99); len(got) > 0 {
		t.Fatal("overspent", got)
	}
	options[3].Key = 1
	if got, _ := p.Upgrades(context.Background(), options, 5); len(got) > 0 {
		t.Fatal("same item twice", got)
	}
}

func TestGearValueAndSafeOrder(t *testing.T) {
	p := Empty()
	p.Goals = Values{"Life": 100, "Dexterity": 20}
	p.Items["Helmet"] = Gear{"Head", Values{"Dexterity": 20}}
	options := []Option{{0, []string{"Helmet"}, Gear{"Head", Values{"Life": 70}}, 2}, {1, []string{"Boots"}, Gear{"Feet", Values{"Life": 10, "Dexterity": 20}}, .1}, {2, []string{"Boots"}, Gear{"Feet", Values{"Life": 30, "Dexterity": 20}}, 1}}
	got, e := p.PlanUpgrades(context.Background(), options, 3)
	if e != nil || len(got.BySlot) != 1 || got.BySlot[0].Cost != .1 || got.Choices[0].Gain != 1 {
		t.Fatal(got, e)
	}
	u := got.Choices[0]
	order := p.EquipOrder(u, map[int]Gear{0: options[0].Gear, 2: options[2].Gear})
	if len(order) != 2 || order[0].Slot != "Boots" || order[1].Slot != "Helmet" {
		t.Fatal(order)
	}
	options[2].Cost = 0
	got, _ = p.PlanUpgrades(context.Background(), options, 3)
	if got.BySlot[0].Cost != 0 || MoreEfficient(got.BySlot[0], u) >= 0 {
		t.Fatal("free item lost")
	}
}

func TestPlannerDisclosesBoundedSearch(t *testing.T) {
	p := Empty()
	p.Goals["Life"] = 100
	var options []Option
	for _, slot := range []string{"Helmet", "Gloves", "Boots", "Belt"} {
		for n := 1; n <= 30; n++ {
			options = append(options, Option{len(options), []string{slot}, Gear{slot, Values{"Life": 1}}, 1})
		}
	}
	got, err := p.PlanUpgrades(context.Background(), options, 0)
	if err != nil || !got.Limited || got.Evaluated > searchLimit || len(got.Choices) == 0 {
		t.Fatal(got, err)
	}
}
