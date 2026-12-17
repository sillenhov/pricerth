package launcher

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEntryOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Launch folder", "pricerth")
	e := entry{path, "test"}
	if on, err := e.exists(); err != nil || on {
		t.Fatal(on, err)
	}
	for _, on := range []bool{true, true, false, false, true} {
		if err := e.set(on); err != nil {
			t.Fatal(err)
		}
		if got, err := e.exists(); err != nil || got != on {
			t.Fatal(got, err)
		}
	}
	if err := os.WriteFile(path, []byte("mine"), 0600); err != nil {
		t.Fatal(err)
	}
	if e.set(true) == nil || e.set(false) == nil {
		t.Fatal("modified an unrelated file")
	}
	if data, _ := os.ReadFile(path); string(data) != "mine" {
		t.Fatal(string(data))
	}
}
