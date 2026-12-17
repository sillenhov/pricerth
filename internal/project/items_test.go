package project

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pricerth/internal/character"
	"pricerth/internal/parser"
	"pricerth/internal/price"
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
func TestUpgradeWatchUsesSavedCaps(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	p := character.Empty()
	p.Items["Helmet"] = character.Gear{Name: "Old", Stats: character.Values{"Life": 45, "Fire Resistance": 30}}
	p.Goals = character.Values{"Life": 80, "Fire Resistance": 30}
	if e := s.SaveProfile("A", p); e != nil {
		t.Fatal(e)
	}
	offer := &price.OfferRule{Base: "Cap", Class: "Helmets", Rarity: "Rare"}
	if _, e := s.AddWatch(WatchRule{Offer: offer, Upgrade: true, Name: "Cap", League: "A", Quantity: 1, Target: 2}); e != nil {
		t.Fatal(e)
	}
	it := &price.ItemSummary{BaseType: "Cap", Rarity: "Rare", Mods: []price.ItemMod{{Text: "+90 to maximum Life"}}}
	l, e := s.WatchOffers("A", nil, "Helmets", it, 1)
	if e != nil || l.Rules[0].Unread {
		t.Fatal(e, l)
	}
	it.Mods = append(it.Mods, price.ItemMod{Text: "+35% to Fire Resistance"})
	l, e = s.WatchOffers("A", nil, "Helmets", it, 1)
	if e != nil || !l.Rules[0].Unread {
		t.Fatal(e, l)
	}
}
