package project

import (
	"bytes"
	"encoding/json"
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

func TestWorkbenchVerifiesSavedSnapshotWhenItemFieldsChange(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	draft := Preset{Name: "Draft"}
	draft.Costs.Budget = 2
	item := &parser.Item{Class: "Helmets", BaseType: "Steel Cap", RuneSockets: 1}
	w, err := s.SaveItem(WorkItem{Item: item, League: "Example", Draft: &draft})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Dir, "workbench.json")
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(w.Item)
	saved := bytes.Replace(raw, []byte(`"EmptyRuneSockets":0,`), nil, 1)
	id := itemDigest(w.League, bytes.Clone(saved))
	if id == w.ID {
		t.Fatal("fixture did not change the stored representation")
	}
	record := bytes.Replace(current, raw, saved, 1)
	record = bytes.Replace(record, []byte(w.ID), []byte(id), 1)
	write := func(b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(record)
	list, err := s.Items()
	if err != nil || len(list) != 1 || list[0].ID != w.ID || list[0].Draft == nil || list[0].Revision != w.Revision {
		t.Fatal("draft lookup failed", err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, record) {
		t.Fatal("reading modified the saved item")
	}
	if next, err := s.SaveItem(list[0]); err != nil || next.Revision != w.Revision+1 || next.ID != w.ID {
		t.Fatal("editing recovered draft", err)
	}
	if _, err := s.SaveItem(list[0]); !errors.Is(err, ErrDraftConflict) {
		t.Fatal("stale edit", err)
	}
	for _, invalid := range [][]byte{
		bytes.Replace(record, []byte("Steel Cap"), []byte("Changed Cap"), 1),
		bytes.Replace(record, []byte(w.League), []byte("Different league"), 1),
		bytes.Replace(record, []byte(id), []byte(w.ID[:16]), 1),
		bytes.Join([][]byte{record[:len(record)-1], current[1:]}, []byte(",")),
	} {
		write(invalid)
		if _, err := s.Items(); err == nil {
			t.Fatal("accepted a modified or duplicate item")
		}
	}
}
