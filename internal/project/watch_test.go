package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func TestWatchTransitions(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	r := WatchRule{League: "Test", Category: "Currency", Name: "Exalted Orb", ExchangeID: "exalted", Target: 2, Quantity: 10}
	l, err := s.AddWatch(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AddWatch(r); err == nil {
		t.Fatal("duplicate watch")
	}
	w := l.Rules[0]
	start := time.Now().UTC()
	update := func(i int, quote float64, msg string) Watch {
		at := start.Add(time.Duration(i) * time.Minute)
		l, err := s.UpdateWatches([]WatchUpdate{{w.ID, at, WatchPoint{At: at, Price: quote, Source: "test"}, msg}})
		if err != nil {
			t.Fatal(err)
		}
		return l.Rules[0]
	}
	if update(1, 3, "").Pending || !update(2, 2, "").Pending {
		t.Fatal("threshold")
	}
	batch, err := s.TakeAlerts()
	if err != nil || len(batch) != 1 {
		t.Fatal(batch, err)
	}
	if update(3, 0, "offline").Pending || update(4, 1, "").Pending || update(1, 4, "").Recent[0].Price != 1 {
		t.Fatal("stale, unavailable or repeated")
	}
	if update(5, 3, "").Pending || !update(6, 1, "").Pending {
		t.Fatal("second crossing")
	}
	if _, err = s.ChangeWatch(batch[0], ReadWatch); err == nil {
		t.Fatal("stale acknowledgement")
	}
	l, _ = s.ChangeWatch(w, PauseWatch)
	if update(7, 4, "").Recent[0].Price != 1 || !l.Rules[0].Paused {
		t.Fatal("paused")
	}
	s.ChangeWatch(w, ResumeWatch)
	s.ChangeWatch(w, QuietWatches)
	update(8, 3, "")
	w = update(9, 1, "")
	if w.Pending || !w.Unread {
		t.Fatal("muted watch lost local alert")
	}
	l, err = s.ChangeWatch(w, ReadWatch)
	if err != nil || l.Rules[0].Unread {
		t.Fatal("acknowledge", err)
	}
	for i := 10; i < 28; i++ {
		w = update(i, 3, "")
	}
	if len(w.Recent) != 12 {
		t.Fatal("unbounded history")
	}
	s.ChangeWatch(w, DeleteWatch)
	if l, e := s.UpdateWatches([]WatchUpdate{{ID: w.ID, At: time.Now()}}); e != nil || len(l.Rules) != 0 {
		t.Fatal("resurrected")
	}
	r.Above = true
	if !r.Hit(2) || r.Hit(1.9) {
		t.Fatal("upper threshold")
	}
}

func TestGearWatchPrivacyAndScope(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	r := WatchRule{League: "Test", Name: "Bow", Target: 2, Quantity: 1, Offer: &price.OfferRule{Base: "Bow", Class: "Bows", Rarity: "Rare"}}
	_, e := s.AddWatch(r)
	if e != nil {
		t.Fatal(e)
	}
	g := &price.ItemSummary{BaseType: "Bow", Rarity: "Rare"}
	res := &price.Result{Item: &parser.Item{Class: "Bows", Raw: "PRIVATE"}, League: "Test", Compared: []price.Listing{{ID: "PRIVATE", Item: g, Divine: 2.5, Seller: "PRIVATE"}}}
	l, _ := s.WatchOffers("Other", res, "Bows", g, 1)
	if len(l.Rules[0].Recent) != 0 {
		t.Fatal("wrong league")
	}
	l, _ = s.WatchOffers("Test", res, "", nil, 0)
	if l.Rules[0].Unread {
		t.Fatal("over budget")
	}
	l, _ = s.WatchOffers("Test", nil, "Bows", g, 1)
	if !l.Rules[0].Unread || l.Rules[0].Alert.Source != "Import" {
		t.Fatal("import")
	}
	body, _ := os.ReadFile(filepath.Join(s.Dir, watchFile))
	if len(body) == 0 || strings.Contains(string(body), "PRIVATE") {
		t.Fatal("saved private identifiers")
	}
}

func TestProfitWatch(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	rule := WatchRule{Profit: true, League: "L", Name: "Profit Maker", Quantity: 1, Above: true}
	if rule.UsesExchange() {
		t.Fatal("profit watch tried to refresh exchange")
	}
	l, e := s.AddWatch(rule)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.AddWatch(rule); e == nil {
		t.Fatal("duplicate")
	}
	if _, e = s.WatchOffers("L", nil, "Helmets", nil, 2); e != nil {
		t.Fatal(e)
	}
	sample := WatchPoint{At: time.Now().UTC(), Key: strings.Repeat("a", 32), Source: "Helmet", Price: 3}
	sample.Expires = sample.At.Add(price.ResultTTL)
	publish := func(p WatchPoint, league string, want int) Watch {
		t.Helper()
		l, e := s.WatchProfits(league, []WatchPoint{p, p})
		if e != nil {
			t.Fatal(e)
		}
		a, e := s.TakeAlerts()
		if e != nil || len(a) != want {
			t.Fatal(e, len(a), want, l)
		}
		return l.Rules[0]
	}
	stale := sample
	stale.Expires = time.Now()
	publish(stale, "L", 0)
	publish(sample, "other", 0)
	w := publish(sample, "L", 1)
	if w.Visible(sample.Expires) || len(w.Recent) != 1 {
		t.Fatal("expired or duplicated")
	}
	publish(sample, "L", 0)
	sample.Price = 3.01
	publish(sample, "L", 0)
	sample.Price = 4
	w = publish(sample, "L", 1)
	if _, e = s.ReviewAlerts([]Watch{w}, time.Now().Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
	sample.Price = 5
	w = publish(sample, "L", 0)
	if w.Visible(time.Now()) {
		t.Fatal("lost snooze")
	}
	if _, e = s.ChangeWatch(w, PauseWatch); e != nil {
		t.Fatal(e)
	}
	sample.Price = 6
	if publish(sample, "L", 0).Alert.Price == 6 {
		t.Fatal("paused")
	}
	if _, e = s.ChangeWatch(w, ResumeWatch); e != nil {
		t.Fatal(e)
	}
	if _, e = s.ChangeWatch(w, ReadWatch); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SetAlertHours(AlertHours{MuteGear: true}); e != nil {
		t.Fatal(e)
	}
	if !publish(sample, "L", 0).Visible(time.Now()) {
		t.Fatal("muted gear should stay in Activity")
	}
	if len(l.Rules) != 1 {
		t.Fatal(l)
	}
}
