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
