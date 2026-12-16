package craft

import (
	"context"
	"slices"
	"testing"
)

func TestSpecialOffers(t *testing.T) {
	for _, name := range []string{"ring_rift_eye.txt", "ring_skull_whorl.txt"} {
		p := item(t, name)
		f := &fake{costs: map[string]float64{"Orb of Annulment": .02, "Omen of Light": .03, "Preserved Collarbone": .04, "Omen of the Liege": .05}}
		a, err := Advise(context.Background(), Inputs{Item: p, Engine: engine(t), Value: f, Plan: true})
		if err != nil {
			t.Fatal(err)
		}
		light := name == "ring_skull_whorl.txt"
		if light != (a.LightRemoval != "") || len(a.SpecialOffers) == 0 {
			t.Errorf("%s %q offers %d", name, a.LightRemoval, len(a.SpecialOffers))
		}
		known := false
		for _, s := range a.SpecialOffers {
			if s.Engine.Strength == "gnawed" || s.Odds != OddsOffers || s.Standing == Best || !light && !slices.Contains(bossOmens, s.Engine.Omen) {
				t.Fatal(s.Engine)
			}
			if s.CostKnown {
				known = true
				if light && (s.Cost < .09-eps || s.Uses[0].Name != "Orb of Annulment") {
					t.Fatalf("missing first cost %+v", s.Uses)
				}
			}
		}
		if !known {
			t.Error("expected at least one priced option")
		}
		if len(Render(a, nil)) == 0 {
			t.Fatal("empty result")
		}
	}
}
