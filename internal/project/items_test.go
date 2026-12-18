package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
)

func TestWorkbenchSanitizedAndConcurrent(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	it := &parser.Item{Class: "Helmets", BaseType: "Steel Cap", Raw: "private raw", Dropped: []string{"private discarded"}, Note: &parser.PriceNote{}, Mods: []parser.Mod{{Text: "Life", Raw: "private line"}}}
	w, err := s.SaveItem(WorkItem{Item: it, League: "A", Checked: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	b, e := os.ReadFile(filepath.Join(s.Dir, "workbench.json"))
	if e != nil || strings.Contains(string(b), "private") || it.Raw == "" || w.Item.Note != nil {
		t.Fatal(e, string(b))
	}
	if e = s.EditItem(w, false); e != nil {
		t.Fatal(e)
	}
	next, e := s.SaveItem(w)
	if e != nil || !next.Favorite {
		t.Fatal(e, next)
	}
	if _, e = s.SaveItem(w); !errors.Is(e, ErrDraftConflict) {
		t.Fatal(e)
	}
	if e = s.EditItem(next, true); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveItem(next); !errors.Is(e, ErrDraftConflict) {
		t.Fatal("resurrection", e)
	}
}
