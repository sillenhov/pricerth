package price

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPortableHistory(t *testing.T) {
	dir := t.TempDir()
	rows := []HistorySample{{Key: strings.Repeat("a", 32), Peer: strings.Repeat("b", 32), Confidence: ConfidenceMedium, Time: time.Now().Unix(), Divine: 2, Support: 4}}
	if e := ReplaceSamples(dir, nil, rows); e != nil {
		t.Fatal(e)
	}
	if e := ReplaceSamples(dir, nil, nil); e == nil {
		t.Fatal("overwrote newer history")
	}
	got, e := HistorySamples(dir)
	if e != nil || !slices.Equal(rows, got) {
		t.Fatal(got, e)
	}
	if e := ReplaceSamples(dir, rows, nil); e != nil {
		t.Fatal(e)
	}
	if got, _ = HistorySamples(dir); len(got) > 0 {
		t.Fatal(got)
	}
}
