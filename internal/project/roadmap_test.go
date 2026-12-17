package project

import (
	"pricerth/internal/character"
	"pricerth/internal/price"
	"testing"
	"time"
)

func TestRoadmapRecalculationAndWatch(t *testing.T) {
	h := character.Empty()
	h.Goals["Energy Shield"] = 100
	r := Roadmap{At: time.Now(), League: "A", Budget: 5, Profile: ProfileKey(h)}
	sum := &price.ItemSummary{BaseType: "Steel Cap", Rarity: "Rare", Props: []price.ItemProp{{Name: "Energy Shield", Value: 130}}}
	step := UpgradeStep{Slot: "Helmet", Name: "Cap", Gear: character.Gear{Stats: character.Values{"Energy Shield": 130}}, Cost: 4, Offer: price.UpgradeRule("Helmets", sum)}
	if step.Offer == nil || !step.Offer.Matches("Helmets", sum) {
		t.Fatal(step)
	}
	sum.Props[0].Value = 125
	if step.Offer.Matches("Helmets", sum) {
		t.Fatal("weaker cap matched")
	}
	r.Steps = []UpgradeStep{step}
	lib, e := (Library{}).SaveRoad(r)
	if e != nil {
		t.Fatal(e)
	}
	h.Items["Helmet"] = character.Gear{Stats: character.Values{"Life": 45}}
	h.Goals["Life"] = 40
	p := r.Progress(h)
	if !p.Changed || p.Remaining != 4 || len(p.Dropped) != 1 {
		t.Fatal(p)
	}
	dir := Store{Dir: t.TempDir()}
	if e = dir.SaveLibrary(&lib); e != nil {
		t.Fatal(e)
	}
	watches, e := dir.AddWatch(step.Watch("A"))
	if e != nil {
		t.Fatal(e)
	}
	watches.Rules[0].Recent = []WatchPoint{{At: time.Now(), Price: 3}, {At: time.Now().Add(-time.Hour), Price: 9}}
	if q, ok := step.Quote("A", watches); !ok || q.Price != 3 {
		t.Fatal(q)
	}
	if _, ok := step.Quote("B", watches); ok {
		t.Fatal("wrong league")
	}
}
