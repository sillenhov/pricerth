package price

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCacheHealth(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "results")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i, stamp := range []time.Time{now, now.Add(-time.Hour), now.Add(time.Hour)} {
		b, _ := json.Marshal(queryResult{Saved: stamp})
		if err := os.WriteFile(filepath.Join(root, resultFilePrefix()+strings.Repeat(string("abc"[i]), 32)+".json"), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	report, err := InspectCache(dir, now)
	if err != nil || report.Fresh != 1 || report.Expired != 1 || report.Invalid != 1 {
		t.Fatal(report, err)
	}
}
