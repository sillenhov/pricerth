package price

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// rawTradeID is a trade listing id as the trade site sends it (64 hex
// characters); fixtures hold the dump's hash of it (dumpID) instead.
var rawTradeID = regexp.MustCompile(`\b[0-9a-f]{64}\b`)

// Fixtures may contain only hashed listing ids. On failure report the file and count without
// exposing the id.
func TestFixturesHoldNoTradeIDs(t *testing.T) {
	n := 0
	roots, err := filepath.Glob(filepath.Join("..", "*", "testdata"))
	if err != nil || len(roots) < 5 {
		t.Fatalf("testdata roots %v (%v)", roots, err)
	}
	for _, root := range roots {
		err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			n++
			if ids := rawTradeID.FindAll(raw, -1); len(ids) > 0 {
				t.Errorf("%s: %d raw trade ids", path, len(ids))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if n < 100 {
		t.Fatalf("scanned %d files: the fixture trees moved?", n)
	}
}
