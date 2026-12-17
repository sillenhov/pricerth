package price

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
	"pricerth/internal/parser"
)

func historicalResult() *Result {
	return &Result{Item: &parser.Item{Class: "Rings", BaseType: "Sapphire Ring", Name: "Secret name", Raw: "private raw text", StackSize: 1}, League: "Private league", Headline: Amount{Unit: UnitExalted, Value: 5}, Rates: Rates{ExaltedPerDivine: 10}, Basis: BasisSimilar, Confidence: ConfidenceMedium, Compared: []Listing{{ID: "listing123", Seller: "seller456"}}}
}

func TestHistoryPrivacyIntervalRetention(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1800000000, 0)
	r := historicalResult()
	observe := func(at time.Time) *PriceHistory {
		t.Helper()
		r.History = nil
		if err := recordHistory(r, dir, at); err != nil {
			t.Fatal(err)
		}
		return r.History
	}
	if observe(now) != nil {
		t.Fatal("first check has history")
	}
	path := filepath.Join(dir, historyFile)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		t.Fatalf("expected a regular history file: %v", err)
	}
	// Windows reports the read-only attribute, not POSIX owner permissions.
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatal("public history")
	}
	for _, s := range []string{"Rings", "Sapphire", "Secret", "Private", "private", "seller", "listing"} {
		if strings.Contains(string(data), s) {
			t.Fatalf("history retained %q", s)
		}
	}
	r.Item.Note = &parser.PriceNote{Amount: 4, Currency: "divine"}
	r.Item.Raw = "updated price"
	r.Item.StackSize = 4
	r.Headline.Value = 7
	if observe(now.Add(time.Minute)) != nil {
		t.Fatal("immediate repeat entered history")
	}
	h := observe(now.Add(time.Hour))
	if h == nil || h.Count != 1 || h.Previous != .5 || !h.At.Equal(now) {
		t.Fatalf("previous %+v", h)
	}
	h = observe(now.Add(2 * time.Hour))
	if h == nil || h.Count != 2 || h.Min != .5 || h.Max != .7 || h.Previous != .7 {
		t.Fatalf("range %+v", h)
	}
	r.League = "Other league"
	if observe(now.Add(3*time.Hour)) != nil {
		t.Fatal("league leaked")
	}
	r.League = "Private league"
	r.Item.RuneSockets++
	if observe(now.Add(3*time.Hour)) != nil {
		t.Fatal("distinct item merged")
	}
	r.Item.RuneSockets--
	if observe(now.Add(32*24*time.Hour)) != nil {
		t.Fatal("expired samples")
	}
	if stats, err := HistoryUsage(dir); err != nil || stats.Estimates != 1 {
		t.Fatal("history did not prune")
	}
}

func TestHistoryParallelAndBounded(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(1800000000, 0)
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			r := historicalResult()
			r.Item.Name = fmt.Sprintf("name%d", i)
			if err := recordHistory(r, dir, now); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	stats, err := HistoryUsage(dir)
	if err != nil || stats.Estimates != 10 {
		t.Fatal("lost updates", stats, err)
	}
	if err = historyDB(dir, true, func(b *bolt.Bucket) error {
		for i := range historyLimit {
			if e := putPoint(b, observation{Key: fmt.Sprintf("%032x", i), Time: now.Unix() - int64(i+1), Divine: 1}); e != nil {
				return e
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := recordHistory(historicalResult(), dir, now); err != nil {
		t.Fatal(err)
	}
	if stats, err = HistoryUsage(dir); err != nil || stats.Estimates != historyLimit || stats.Oldest.Unix() != now.Unix()-(historyLimit-11) {
		t.Fatal("limit", stats, err)
	}
}

func TestHistoryRunOptOutAndExclusions(t *testing.T) {
	_, deps, res, clock := revalueRun(t, 4)
	opts := opts()
	path := filepath.Join(deps.CacheDir, historyFile)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("disabled history was saved")
	}
	opts.RecordHistory = true
	opts.ExcludeItems = []string{"id00"}
	_ = Run(context.Background(), res.Item, opts, deps, nil)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("evaluation entered history")
	}
	opts.ExcludeItems = nil
	r := Run(context.Background(), res.Item, opts, deps, nil)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("no sample: %v %v %v", r.Basis, r.Cautions, r.Confidence)
	}
	if err := clock.Sleep(context.Background(), time.Hour); err != nil {
		t.Fatal(err)
	}
	if r = Run(context.Background(), res.Item, opts, deps, nil); r.History == nil {
		t.Fatal("no history attached")
	}
}

func TestListingPrices(t *testing.T) {
	r := historicalResult()
	r.HeadlineSource = SourceTrade
	r.Like = 4
	r.Low = Amount{Value: 4, Unit: UnitExalted}
	r.High = Amount{Value: 7, Unit: UnitExalted}
	for _, s := range []string{"a", "b", "C", "c"} {
		r.Compared = append(r.Compared, Listing{Divine: .5, Seller: s, Status: ListingUsed, Cmp: &Comparison{}})
	}
	p := listingPrices(r)
	if p == nil || p.Quick != .4 || p.Fair != .5 || p.Patient != .7 || p.Sellers != 3 {
		t.Fatalf("suggestions %+v", p)
	}
	for _, change := range []func(*Result){
		func(r *Result) { r.Basis = BasisAbove }, func(r *Result) { r.Basis = BasisBelow }, func(r *Result) { r.BetterBound = true },
		func(r *Result) { r.Cautions = []string{"missing stats"} }, func(r *Result) { r.Like = 2 },
		func(r *Result) { r.High.Value = 10 }, func(r *Result) { r.Confidence = ConfidenceLow }, func(r *Result) { r.Rates = Rates{} },
		func(r *Result) { r.Compared = r.Compared[:3] }, func(r *Result) { r.High, r.Low = r.Headline, r.Headline },
	} {
		c := *r
		change(&c)
		if listingPrices(&c) != nil {
			t.Fatal("unsupported guide")
		}
	}
	r.Basis = BasisAsks
	r.Sources = []SourceResult{{Source: SourceTrade, Entries: r.Compared}}
	if p := listingPrices(r); p == nil {
		t.Error("comparable asking prices omitted")
	}
	r.Sources[0].Entries[1].Status = ListingOwn
	if p := listingPrices(r); p != nil {
		t.Error("own ask counted")
	}
}

func TestListingPricesFromCheck(t *testing.T) {
	api, deps, res, _ := revalueRun(t, 6)
	api.mu.Lock()
	api.sellers = []string{"a", "b", "c", "d", "e", "f"}
	for i := range api.prices {
		api.prices[i] = div(1 + float64(i)/10)
	}
	api.mu.Unlock()
	deps.CacheDir = t.TempDir()
	r := Run(context.Background(), res.Item, opts(), deps, nil)
	if p := r.Suggestions; p == nil || p.Sellers != 6 || p.Quick > p.Fair || p.Fair > p.Patient {
		t.Fatalf("prices %+v %v %v %v %v %v %d %v", p, r.Headline, r.Low, r.High, r.Basis, r.Confidence, r.Like, r.Cautions)
	}
}

func TestRecentHistoryIsBoundedAndNewestFirst(t *testing.T) {
	dir, r := t.TempDir(), historicalResult()
	start := time.Unix(1800000000, 0)
	for n := range 10 {
		r.Headline.Value = float64(10 + n)
		r.History = nil
		if err := recordHistory(r, dir, start.Add(time.Duration(n)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	h := r.History
	if h == nil || h.Count != 9 || len(h.Recent) != 6 || h.Recent[0].Divine != h.Previous || !h.Recent[5].At.Equal(start.Add(3*time.Hour)) {
		t.Fatalf("%+v", h)
	}
}

func TestHistoryNewerSchema(t *testing.T) {
	dir := t.TempDir()
	if err := historyDB(dir, true, func(b *bolt.Bucket) error { return nil }); err != nil {
		t.Fatal(err)
	}
	db, err := bolt.Open(filepath.Join(dir, historyFile), 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(tx *bolt.Tx) error { return tx.Bucket([]byte("schema")).Put([]byte("version"), []byte("3")) })
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := HistoryUsage(dir); err == nil {
		t.Fatal("read newer database")
	}
	if err := historyDB(dir, true, func(b *bolt.Bucket) error { t.Fatal("modified newer database"); return nil }); err == nil {
		t.Fatal("write allowed")
	}
}
