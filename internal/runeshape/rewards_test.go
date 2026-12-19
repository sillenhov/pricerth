package runeshape

import (
	"context"
	"testing"
	"time"

	"pricerth/internal/sources"
)

func TestGemOnlyPanel(t *testing.T) {
	m := &market{get: func(context.Context, string, string) (*sources.NinjaExchangeOverview, *sources.Response, error) {
		t.Error("asked the exchange for named gems")
		return nil, nil, context.Canceled
	}, cachedAsk: func(g Gem) string {
		if g.Name == "Conductive Runes" && g.Level == 20 {
			return "≈2 ex"
		}
		return ""
	}}
	rows := inspect(sample(1385, true, [2]int{230, 0}, [2]int{291, 1}, [2]int{348, 2}, [2]int{405, 3}, [2]int{463, 4}), 1385).rows
	lines := []string{"Skill Level 20: Conductive Runcs", "Verisium Pile", "Support: Concussive Runes", "Skill: Conductive Runes", "8 Undiscovered"}
	labels, missing := readings(m.lookup(t.Context(), rows, lines)).visible(rows)
	if len(missing) != 0 || len(labels) != 4 {
		t.Fatal(labels, missing)
	}
	for i, want := range []string{"≈2 ex", "Varies", "Check gem", "Check gem"} {
		if labels[i].Text != want || labels[i].Y != rows[i].y || labels[i].Best {
			t.Errorf("row %d: %+v", i, labels[i])
		}
	}
	if labels[0].Gem.Level != 20 || !labels[2].Gem.Support || labels[3].Gem.Level != 0 || labels[0].Gem.Name != labels[3].Gem.Name {
		t.Fatal(labels)
	}
}

func TestRuneshapeVariants(t *testing.T) {
	for _, line := range []string{"Very Rare Unique item", "Unique Body Armour", "Rare Unique ltem", "Unique One Hand Mace", "5x Random Currency", "Verisium Pile"} {
		if r, q := identify(line); r.count != 0 || q.text != "Varies" || q.value != 0 || q.gem.Name != "" {
			t.Errorf("random reward %q: %+v %+v", line, r, q)
		}
	}
	for _, line := range []string{"Medved’s Boon", "1x Vorana's Boon"} {
		if r, q := identify(line); r.count != 0 || q.text != "Quest item" {
			t.Error(line, r, q)
		}
	}
	for _, line := range []string{"Skill: Unknown Name", "Skill Level 20: Concussive Runes", "Skill: Repulsion text", "Support: Conductive Runes", "Uncut Skill Gem"} {
		if r, q := identify(line); r.count != 0 || q.text != "No quote" || q.gem.Name != "" {
			t.Errorf("unavailable reward %q: %+v %+v", line, r, q)
		}
	}
	for _, line := range []string{"", "?", "Undiscovered", "8 Undiscovered", "UMiSCDVGMi", "Skill Level 2O: Repulsion", "0x Exalted Orb", "x Exalted Orb", "Exalted Orb"} {
		if r, q := identify(line); r.count != 0 || q != (quote{}) {
			t.Errorf("unsafe reward %q: %+v %+v", line, r, q)
		}
	}
	for line, want := range map[string]reward{
		"1x Uncut Spirit Gem (Level 19)": {"Uncut Spirit Gem (Level 19)", 1},
		"Thaumaturgic Flux Level 20":     {"Thaumaturgic Flux (Level 20)", 1},
		"Uncut Skill Gem (Level 20)":     {"Uncut Skill Gem (Level 20)", 1},
	} {
		if got, _ := identify(line); got != want {
			t.Errorf("%s became %+v", line, got)
		}
	}
}

func TestGemCheckFollowsRewardAndRejectsChangedRows(t *testing.T) {
	g := Gem{Name: "Repulsion", Level: 20}
	first := Label{Y: 224, Text: "Check gem", Gem: g}
	other := Label{Y: 224, Text: "Check gem", Gem: Gem{Name: g.Name}}
	requests := make(chan Request, 1)
	var checks gemChecks
	started, release := make(chan Gem, 1), make(chan struct{})
	req := Request{Target: first, Lookup: func(ctx context.Context, got Gem) string {
		started <- got
		select {
		case <-ctx.Done():
			return ""
		case <-release:
			return "≈4 ex"
		}
	}}
	requests <- req
	checks.update(t.Context(), requests, []Label{other})
	if checks.ready != nil {
		t.Fatal("sent stale request for a different level")
	}
	requests <- req
	labels := []Label{first}
	checks.update(t.Context(), requests, labels)
	if labels[0].Text != "Checking…" {
		t.Fatal(labels)
	}
	select {
	case got := <-started:
		if got != g {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("missing manual check")
	}
	close(release)
	moved := first
	moved.Y += 90
	labels = []Label{other, moved}
	for deadline := time.Now().Add(time.Second); checks.ready != nil && time.Now().Before(deadline); {
		checks.update(t.Context(), requests, labels)
		time.Sleep(time.Millisecond)
	}
	if labels[0] != other || labels[1].Text != "≈4 ex" {
		t.Fatal(labels)
	}
}

func TestGemCheckValidatesQueuedKeyAfterScroll(t *testing.T) {
	checks := gemChecks{active: Gem{Name: "Repulsion"}, ready: make(chan string, 1), asks: map[Gem]string{}}
	requests := make(chan Request, 1)
	target := Label{Y: 200, Gem: Gem{Name: "Eternal March", Level: 20}}
	requests <- Request{Target: target, Lookup: func(context.Context, Gem) string { return "≈1 ex" }}
	checks.update(t.Context(), requests, []Label{target})
	if len(requests) != 1 {
		t.Fatal("dropped key during another check")
	}
	checks.ready <- "≈4 ex"
	target.Y = 260
	checks.update(t.Context(), requests, []Label{target})
	if len(requests) != 0 || checks.ready != nil {
		t.Fatal("started a queued check after its row moved")
	}
}
