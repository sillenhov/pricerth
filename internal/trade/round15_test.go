package trade

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// ---- no fixture holds a live listing id or query id ----

// longHex is a run of hex as long as a listing id's tail or longer.
var longHex = regexp.MustCompile(`[0-9a-fA-F]{24,}`)

// The trade fixtures hold only hashed listing ids (16 hex) and placeholder
// query ids: no run of 24 hex characters or more, and the exchange
// results are keyed by their hashed id. The test names the file and the
// count, never the string.
func TestFixturesHoldNoLiveIDs(t *testing.T) {
	err := filepath.WalkDir("testdata", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if n := len(longHex.FindAll(b, -1)); n > 0 {
			t.Errorf("%s: %d hex runs of 24 characters or more", path, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for f, id := range map[string]string{"exchange_divine_exalted.json": "QUERYID1", "exchange_exalted_divine.json": "QUERYID2"} {
		var r ExchangeResponse
		if err := json.Unmarshal(readTestdata(t, f), &r); err != nil {
			t.Fatal(err)
		}
		if r.ID != id {
			t.Errorf("%s: query id is not the placeholder %s", f, id)
		}
		for k, v := range r.Result {
			if k != v.ID {
				t.Errorf("%s: a result is not keyed by its hashed id", f)
				break
			}
		}
	}
	var s SearchResponse
	if err := json.Unmarshal(readTestdata(t, "search_helmets.json"), &s); err != nil {
		t.Fatal(err)
	}
	if s.ID != "QUERYID3" {
		t.Error("search_helmets.json: query id is not the placeholder QUERYID3")
	}
}

// ---- a rate-limit state that cannot be saved is reported ----

// The lock file cannot be opened (a directory is in its place): the
// limiter keeps its state in memory and says why; a usable directory
// reports nothing.
func TestLimiterStoreError(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "ratelimit.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
	l := NewLimiter(dir, newFakeClock())
	if l.StoreError() != nil {
		t.Errorf("an error before any use: %v", l.StoreError())
	}
	l.Wait(PolicySearch)
	if l.StoreError() == nil {
		t.Error("no error after the state could not be saved")
	}
	ok := NewLimiter(t.TempDir(), newFakeClock())
	ok.Wait(PolicySearch)
	if err := ok.StoreError(); err != nil {
		t.Errorf("usable directory: %v", err)
	}
}

// ---- one listing that does not decode loses only itself ----

func TestClientFetchSkipsUnreadableListing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"result":[`+
			`{"id":"a","listing":{"price":{"type":"~b/o","amount":1,"currency":"divine"}},"item":{"name":"X"}},`+
			`{"id":"bad","listing":{"price":{"type":"~b/o","amount":2,"currency":"divine"}},"item":{"name":17}},`+
			`{"id":"c","listing":{"price":{"type":"~b/o","amount":3,"currency":"divine"}},"item":{"name":"Z"}}]}`)
	}))
	defer srv.Close()
	c := newTestClient(srv, nil)
	res, unreadable, err := c.Fetch(context.Background(), "q", []string{"a", "bad", "c"})
	if err != nil || len(res) != 2 || res[0].ID != "a" || res[1].ID != "c" || unreadable != 1 {
		t.Fatalf("res = %+v, %d unreadable, err %v; want a and c, 1 unreadable", res, unreadable, err)
	}
}

// ---- item searches ask for instant buyout only ----

// Every search a plan can send for an item, the exact one, the fallbacks
// of a unique or a gem, and every search its ladder can build (near, near
// without each stat, each stat alone, all of them, loose), asks for
// status securable: no code is left that can ask otherwise.
func TestEverySearchIsInstantBuyout(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	files, err := filepath.Glob(filepath.Join("testdata", "items", "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("fixtures: %v", err)
	}
	searches, ladders := 0, 0
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".txt")
		p := BuildQuery(fixtureItem(t, name), ix, game)
		if p.Kind != KindSearch {
			continue
		}
		reqs := []*SearchRequest{p.Search}
		for _, fs := range []*FallbackSearch{p.FewerSockets, p.HigherLevel} {
			if fs != nil {
				reqs = append(reqs, fs.Search)
			}
		}
		if l := p.Ladder; l != nil {
			ladders++
			fss := []*FallbackSearch{l.Near(), l.Loose()}
			var all []int
			for i := range l.Stats() {
				all = append(all, i)
				fss = append(fss, l.NearWithout([]int{i}), l.Subset([]int{i}))
			}
			fss = append(fss, l.Subset(all))
			for _, fs := range fss {
				if fs != nil {
					reqs = append(reqs, fs.Search)
				}
			}
		}
		for _, r := range reqs {
			searches++
			if r.Query.Status == nil || r.Query.Status.Option != StatusSecurable {
				t.Errorf("%s: a search asks for status %+v", name, r.Query.Status)
			}
		}
	}
	if ladders == 0 || searches < 50 {
		t.Errorf("only %d searches (%d ladders) checked", searches, ladders)
	}
}
