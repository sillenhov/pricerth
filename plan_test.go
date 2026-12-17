package main

import (
	"bytes"
	"encoding/json"
	"pricerth/internal/craft"
	"testing"
)

func TestOfflinePlan(t *testing.T) {
	var buf bytes.Buffer
	err := planCLI([]string{"internal/craft/testdata/items/magic_tiara.txt", "docs/tiara.json"}, &buf)
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Result craft.TargetResult }
	if err = json.Unmarshal(buf.Bytes(), &out); err != nil || len(out.Result.Routes) == 0 || out.Result.Partial {
		t.Fatal(err, out.Result.Message)
	}
}

func TestOfflineFlexiblePlan(t *testing.T) {
	var buf bytes.Buffer
	if err := planCLI([]string{"internal/craft/testdata/items/magic_tiara.txt", "docs/flexible.json"}, &buf); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Ranked  []craft.CraftPolicy
		Savings []craft.Saving
	}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil || len(out.Ranked) == 0 || len(out.Savings) == 0 {
		t.Fatal(err, len(out.Ranked), len(out.Savings))
	}
	for _, c := range out.Savings {
		if c.Goals.Rules.FreePrefixes != 1 || len(c.Goals.Rules.Any) != 2 || c.Goals.Rules.Minimum[c.ID] != 40 || len(c.Goals.Keep) != 1 || c.Route.Loss > 0 || c.Reduction <= 0 {
			t.Fatal("relaxed more than a single tier")
		}
	}
}
