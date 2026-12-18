package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeArchiveAndRestore(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	cache := t.TempDir()
	x := sample()
	if err := s.Save(&x); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveItem(WorkItem{Item: x.Current, League: "A", Page: "Queue"}); err != nil {
		t.Fatal(err)
	}
	lib := Library{Sales: []Sale{{Name: "Cap", League: "A", Received: 2}}}
	if e := s.SaveLibrary(&lib); e != nil {
		t.Fatal(e)
	}
	rule := WatchRule{League: "A", Quantity: 1, Name: "Orb", Category: "Currency", ExchangeID: "orb", Target: 1}
	l, e := s.AddWatch(rule)
	if e != nil {
		t.Fatal(e)
	}
	rule.ProjectID = x.ID
	l.Rules = append(l.Rules, Watch{ID: 2, WatchRule: rule})
	l.Sequence = 2
	if e = saveLocal(filepath.Join(s.Dir, watchFile), l); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e = s.Upgrade(cache); e != nil {
			t.Fatal(e)
		}
	}
	paths, _ := filepath.Glob(filepath.Join(s.ArchivePath(), "before-cleanup-*.json"))
	if len(paths) != 1 {
		t.Fatal(paths)
	}
	tr, e := s.PreviewTransfer(paths[0], cache)
	if e != nil || tr.content.Backup.archivedCount() != 2 {
		t.Fatal(e)
	}
	for pass := range 2 {
		if pass == 1 {
			if _, e = s.Restore(tr, cache); e != nil {
				t.Fatal(e)
			}
		}
		items, e := s.Items()
		if e != nil || len(items) != 1 || items[0].Page != "Valuation" {
			t.Fatal(e, items)
		}
		l, e := s.Watches()
		if e != nil || len(l.Rules) != 1 || l.Rules[0].Name != "Orb" {
			t.Fatal(e, l)
		}
		lib, e := s.LoadLibrary()
		if e != nil || len(lib.Sales) > 0 {
			t.Fatal(e)
		}
		sessions, e := s.List()
		if e != nil || len(sessions) != 1 || sessions[0].ID != x.ID {
			t.Fatal(e)
		}
	}
}

func TestUpgradeArchiveFailurePreservesOriginal(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	lib := Library{Sales: []Sale{{Name: "Ring", League: "A", Received: 2}}}
	if e := s.SaveLibrary(&lib); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(s.ArchivePath(), []byte("occupied"), 0600); e != nil {
		t.Fatal(e)
	}
	if s.Upgrade(t.TempDir()) == nil {
		t.Fatal("missing archive")
	}
	got, e := s.LoadLibrary()
	if e != nil || len(got.Sales) != 1 || got.Revision != lib.Revision {
		t.Fatal(e)
	}
}
