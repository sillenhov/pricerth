package price

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTrendsCachedAsksPrivacyAndFilterIsolation(t *testing.T) {
	dir := t.TempDir()
	at := time.Unix(1800000000, 0)
	r := historicalResult()
	q := &queryResult{Saved: at}
	add := func(id, seller string, price float64, status ListingStatus) {
		q.Listings = append(q.Listings, listing{ID: id})
		r.Compared = append(r.Compared, Listing{ID: id, Seller: seller, Divine: price, Status: status})
	}
	add("myID", "mySeller", .01, ListingOwn)
	r.OwnListing = &r.Compared[len(r.Compared)-1]
	add("another", "mySeller", .02, ListingUsed)
	add("one", "buyerOne", 4, ListingUsed)
	add("two", "buyerTwo", 2, ListingAbove)
	add("repeat", "buyerONE", 8, ListingUsed)
	add("bad", "badSeller", .1, ListingBait)
	r.Compared = append(r.Compared, Listing{ID: "fallback", Seller: "extraSeller", Divine: 80, Status: ListingUsed})
	s := marketSnapshot{cacheKey("search", r.League, "query"), q}
	record := func(now time.Time) {
		if e := recordSnapshots(r, dir, now, 30, s); e != nil {
			t.Fatal(e)
		}
	}
	record(at)
	record(at.Add(time.Minute))
	fresh := at.Add(2 * time.Hour)
	q.Saved = fresh
	r.Compared[3].Divine = 6
	record(fresh)
	saved := historicalResult()
	got, err := saved.Trends(dir, fresh, 30)
	if err != nil || len(got.Estimates) != 2 || len(got.Asks) != 2 || got.Asks[0].Divine != 4 || got.Asks[1].Divine != 3 || got.Asks[1].Sellers != 2 || !got.Asks[1].At.Equal(at) {
		t.Fatal(got, err)
	}
	r.filterChoices = []FilterChoice{{ID: "resist", Weight: 2, Required: true}}
	record(fresh)
	if got, err = r.Trends(dir, fresh, 1); err != nil || !got.Filtered || len(got.Estimates) != 1 || len(got.Asks) != 1 {
		t.Fatal(got, err)
	}
	if got, err = saved.Trends(dir, fresh, 30); err != nil || len(got.Estimates) != 2 || len(got.Asks) != 2 {
		t.Fatal("filtered prices changed standard check", got, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, historyFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"mySeller", "buyerOne", "Sapphire", "Secret", "Private league", "private raw", "resist", "extraSeller"} {
		if strings.Contains(string(b), private) {
			t.Fatal("private data persisted", private)
		}
	}
	if n, err := PruneHistory(dir, fresh); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if stats, err := HistoryUsage(dir); err != nil || stats.Estimates != 2 || stats.Searches != 2 {
		t.Fatal(stats, err)
	}
	if err = ClearHistory(dir); err != nil {
		t.Fatal(err)
	}
	if stats, err := HistoryUsage(dir); err != nil || stats != (HistoryStats{}) {
		t.Fatal(stats, err)
	}
}
func TestHistoryImportsLegacyOnceAndProtectsMalformedData(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := filepath.Join(dir, legacyHistory)
	r := historicalResult()
	data, _ := json.Marshal([]observation{{Time: now.Add(-3 * time.Hour).Unix(), Divine: 5, Key: historyKey(r)}})
	for range 2 {
		if err := os.WriteFile(old, data, 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := r.Trends(dir, now, 1); err != nil || len(got.Estimates) != 1 || got.Estimates[0].Divine != 5 {
			t.Fatal(got, err)
		}
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(old, []byte("malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := HistoryUsage(dir); err == nil {
		t.Fatal("silent data loss")
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != "malformed" {
		t.Fatal(string(b), err)
	}
	if err := ClearHistory(dir); err != nil {
		t.Fatal(err)
	}
}
func TestClearSearchCacheOnlyTouchesQueryFiles(t *testing.T) {
	dir := t.TempDir()
	cache := newResultCache(dir, time.Now)
	file := cache.file(cacheKey("search", "X", nil))
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(file), "settings.json")
	for _, name := range []string{file, other} {
		if err := os.WriteFile(name, []byte("content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, clear := range []bool{false, true} {
		if n, size, err := SearchCache(dir, clear); err != nil || n != 1 || size != 7 {
			t.Fatal(n, size, err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("unrelated file lost", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("did not clear cache")
	}
}

func TestTradeCheckUsesOriginalFetchTimeForTrends(t *testing.T) {
	api, deps, first, clock := revalueRun(t, 4)
	api.sellers = []string{"a", "b", "c", "d"}
	deps.CacheDir = t.TempDir()
	if err := clock.Sleep(t.Context(), time.Minute); err != nil {
		t.Fatal(err)
	}
	opts := opts()
	opts.RecordHistory, opts.RecordSearches = true, true
	var last *Result
	for i := 0; i < 2; i++ {
		last = Run(t.Context(), first.Item, opts, deps, nil)
		if err := clock.Sleep(t.Context(), time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	cached := newResultCache(deps.CacheDir, nil).get(last.searchHistory)
	if cached == nil {
		t.Fatal("missing cached query")
	}
	trend, err := last.Trends(deps.CacheDir, clock.Now(), 1)
	if err != nil || len(trend.Asks) != 1 || len(trend.Estimates) != 1 || trend.Asks[0].Sellers < 2 || !trend.Asks[0].At.Equal(cached.Saved.Truncate(time.Second)) {
		t.Fatalf("exact query not tracked: %+v, %v %v %v", trend, err, last.searchHistory, last.Compared)
	}
}
