package project

import (
	"errors"
	"testing"
	"time"
)

func TestPositionPurchaseToSale(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	s := sample()
	if err := store.Save(&s); err != nil {
		t.Fatal(err)
	}
	start := Holding{League: s.League, Quantity: 1, Item: s.Start, Paid: 4, PaidKnown: true, Unit: 10, Strategy: "Orb"}
	lib, e := (Library{}).SetHolding(start)
	if e != nil {
		t.Fatal(e)
	}
	lib, e = lib.ListAt(s.League, start.Key(), "Orb", 13, time.Now().Add(-time.Hour))
	if e != nil {
		t.Fatal(e)
	}
	if e = store.SaveLibrary(&lib); e != nil {
		t.Fatal(e)
	}
	if _, e = store.SyncInvestment(s.ID, s.Revision, &Purchase{LibraryRevision: lib.Revision}); e == nil {
		t.Fatal("duplicate start")
	}
	lib, e = store.SyncInvestment(s.ID, s.Revision, &Purchase{Key: start.Key(), LibraryRevision: lib.Revision})
	if e != nil {
		t.Fatal(e)
	}
	old := lib.Owned[0]
	if old.Paid != 4 || old.Investment == nil || old.Listing == nil {
		t.Fatal(old)
	}
	after := *s.Current
	after.Quality++
	if e = s.Confirm(&after, "Orb", 1.5, true); e != nil {
		t.Fatal(e)
	}
	if e = store.Save(&s); e != nil {
		t.Fatal(e)
	}
	if _, e = store.SellLinked(lib, old, 14); e == nil {
		t.Fatal("sold unsynced gear")
	}
	if _, e = store.SyncInvestment(s.ID, s.Revision-1, nil); !errors.Is(e, ErrStale) {
		t.Fatal(e)
	}
	lib, e = store.SyncInvestment(s.ID, s.Revision, nil)
	if e != nil {
		t.Fatal(e)
	}
	rev := lib.Revision
	lib, e = store.SyncInvestment(s.ID, s.Revision, nil)
	if e != nil || len(lib.Owned) != 1 || lib.Revision != rev || len(lib.Withdrawals) != 1 {
		t.Fatal(e, lib)
	}
	h := lib.Owned[0]
	if h.Unit != 0 || h.Paid != 5.5 || h.Listing != nil || h.Key() == old.Key() || len(h.Investment.Steps) != 1 {
		t.Fatal(h)
	}
	after.Quality++
	if e = s.Confirm(&after, "Second orb", .75, true); e != nil {
		t.Fatal(e)
	}
	if e = store.Save(&s); e != nil {
		t.Fatal(e)
	}
	lib, e = store.SyncInvestment(s.ID, s.Revision, nil)
	if e != nil {
		t.Fatal(e)
	}
	h = lib.Owned[0]
	if h.Paid != 6.25 || len(h.Investment.Steps) != 2 {
		t.Fatal(h)
	}
	lib, e = lib.ListAt(h.League, h.Key(), "Orb", 18, time.Now().Add(-2*time.Hour))
	if e != nil {
		t.Fatal(e)
	}
	lib, e = lib.ListAt(h.League, h.Key(), "Orb", 16, time.Now().Add(-time.Hour))
	if e != nil {
		t.Fatal(e)
	}
	if e = store.SaveLibrary(&lib); e != nil {
		t.Fatal(e)
	}
	if _, e = store.SellLinked(lib, lib.Owned[0], 0); e == nil {
		t.Fatal("bad sale")
	}
	lib, e = store.SellLinked(lib, lib.Owned[0], 14)
	if e != nil {
		t.Fatal(e)
	}
	if len(lib.Owned) != 0 || len(lib.Sales) != 1 || lib.Sales[0].Spent != 6.25 || lib.Sales[0].Acquired.IsZero() || lib.Sales[0].Asking != 16 || len(lib.Sales[0].Listing.Changes) != 2 {
		t.Fatal(lib)
	}
	saved, e := store.List()
	if e != nil || saved[0].Status != Finished {
		t.Fatal(e, saved)
	}
	if _, e = lib.Attach(s, "", 0, true, ""); e == nil {
		t.Fatal("relinked sold project")
	}
	dir := t.TempDir()
	path, e := store.Backup(dir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = store.PreviewTransfer(path, dir); e != nil {
		t.Fatal(e)
	}
}
func TestInvestmentUnknownAndCollision(t *testing.T) {
	s := sample()
	s.ID = "project"
	s.CreatedAt = time.Now()
	original := Library{}
	l, e := original.Attach(s, "", 2, true, "")
	if e != nil {
		t.Fatal(e)
	}
	after := *s.Current
	after.Quality++
	if e = s.Confirm(&after, "Unknown", 0, false); e != nil {
		t.Fatal(e)
	}
	both, e := l.SetHolding(Holding{Item: &after, League: s.League, Quantity: 1})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = both.Attach(s, "", 3, true, ""); e == nil {
		t.Fatal("duplicate final roll")
	}
	l, e = l.Attach(s, "", 3, true, "")
	if e != nil {
		t.Fatal(e)
	}
	if n, k := l.Owned[0].Investment.Cost(); k || n != 2 || l.Owned[0].PaidKnown {
		t.Fatal(n, k)
	}
	l, e = l.SellHolding(s.League, l.Owned[0].Key(), 1, 15)
	if e != nil {
		t.Fatal(e)
	}
	b := l.Balance(s.League, time.Now())
	if b.Profit != 0 || b.UnknownSales != 1 {
		t.Fatal(b)
	}
}
func TestPerformanceIsolation(t *testing.T) {
	now := time.Now()
	var l Library
	for i := range 5 {
		s := Sale{Class: "Helmets", League: "A", At: now, Listing: &ListingLog{Strategy: "Orb", Changes: []AskChange{{At: now.Add(-time.Hour), Unit: 10}}}, Received: 8}
		l.Sales = append(l.Sales, s)
		if i == 3 && l.Performance("A", now)["Orb"].Proceeds(10) != 10 {
			t.Fatal("too few sales")
		}
	}
	if v := l.Performance("A", now)["Orb"]; v.Proceeds(10) != 8 || v.Speed() != 1 {
		t.Fatal(v)
	}
	if len(l.Performance("B", now)) != 0 {
		t.Fatal("league leak")
	}
	if v := l.Performance("A", now.AddDate(0, 0, 95))["Orb"]; v.Proceeds(10) != 10 {
		t.Fatal(v)
	}
}

func TestSaleUsesRecentCheckedRollsOnly(t *testing.T) {
	s := sample()
	for _, tc := range []struct {
		name string
		age  time.Duration
		edit bool
		want float64
	}{{"checked", time.Hour, false, 7}, {"stale", 25 * time.Hour, false, 0}, {"manual", time.Hour, true, 0}} {
		h := Holding{League: s.League, Quantity: 1, Item: s.Start, Unit: 8, Quoted: time.Now().UTC().Add(-tc.age), Check: &CheckedValue{Fair: 7, Quick: 5, Patient: 9}}
		l, err := (Library{}).SetHolding(h)
		if err != nil {
			t.Fatal(err)
		}
		if tc.edit {
			h.Unit = 50
			l, err = l.SetHolding(h)
			if err != nil {
				t.Fatal(err)
			}
		}
		l, err = l.SellHolding(h.League, h.Key(), 1, 6)
		if err != nil || len(l.Sales) != 1 || l.Sales[0].Estimated != tc.want || l.Sales[0].SpentKnown {
			t.Fatal(tc.name, l, err)
		}
		if _, err = l.SellHolding(h.League, h.Key(), 1, 6); err == nil {
			t.Fatal("sold same copy twice")
		}
	}
}
