package project

import (
	"testing"
	"time"
)

func TestAlertGroupSnoozeDismissAndNewerObservation(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	at := time.Now().UTC().Truncate(time.Minute)
	r := WatchRule{League: "Test", Category: "Currency", Name: "Exalted Orb", ExchangeID: "exalted", Quantity: 10}
	var updates []WatchUpdate
	for _, limit := range []float64{2, 3} {
		r.Target = limit
		l, err := s.AddWatch(r)
		if err != nil {
			t.Fatal(err)
		}
		updates = append(updates, WatchUpdate{ID: l.Sequence, At: at, Point: WatchPoint{At: at, Price: 1, Source: "test"}})
	}
	l, e := s.UpdateWatches(updates)
	if e != nil {
		t.Fatal(e)
	}
	g := GroupAlerts(l.Rules, at)
	if len(g) != 1 || len(g[0]) != 2 {
		t.Fatal(g)
	}
	l, e = s.ReviewAlerts(g[0], at.Add(time.Hour))
	if e != nil || len(GroupAlerts(l.Rules, at)) != 0 || len(GroupAlerts(l.Rules, at.Add(time.Hour))) != 1 {
		t.Fatal(l, e)
	}
	if batch, e := s.TakeAlerts(); e != nil || len(batch) != 0 {
		t.Fatal(batch, e)
	}
	if _, e = s.ReviewAlerts(g[0], time.Time{}); e == nil {
		t.Fatal("old window dismissed a snooze")
	}
	l, e = s.ReviewAlerts(l.Rules, at)
	if e != nil {
		t.Fatal(e)
	}
	if batch, e := s.TakeAlerts(); e != nil || len(batch) != 2 {
		t.Fatal(batch, e)
	}
	for i, p := range []float64{5, 1} {
		tm := at.Add(time.Duration(i+1) * time.Minute)
		if _, e = s.UpdateWatches([]WatchUpdate{{ID: 2, At: tm, Point: WatchPoint{At: tm, Price: p, Source: "test"}}}); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = s.ReviewAlerts(l.Rules, time.Time{}); e == nil {
		t.Fatal("dismissed a newer alert")
	}
	l, e = s.Watches()
	if e != nil || len(GroupAlerts(l.Rules, time.Now())) != 2 {
		t.Fatal("non-atomic review", l, e)
	}
	l, e = s.ReviewAlerts(l.Rules, time.Time{})
	if e != nil || len(GroupAlerts(l.Rules, time.Now())) != 0 || l.Rules[1].Pending {
		t.Fatal(l, e)
	}
}
