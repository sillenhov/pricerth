package gamedata

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// hangTransport never answers: it reports each request on asked and
// waits for the request's context to end.
type hangTransport struct{ asked chan string }

func (h hangTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case h.asked <- filepath.Base(r.URL.Path):
	default:
	}
	<-r.Context().Done()
	return nil, r.Context().Err()
}

// With an old cached league list the league comes back at once, and the list is refreshed in the
// background for the next check.
func TestDefaultLeagueOldCacheDoesNotWait(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile(filepath.Join("testdata", "leagues.json"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "data", "leagues.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	h := hangTransport{asked: make(chan string, 1)}
	d := New(dir)
	d.BaseURL, d.HTTPClient = "http://trade.invalid/api/trade2/data", &http.Client{Transport: h}

	got := make(chan string, 1)
	go func() {
		l, err := d.DefaultLeague(context.Background())
		if err != nil {
			l = "error: " + err.Error()
		}
		got <- l
	}()
	select {
	case l := <-got:
		if l != "Conquerors of Wraeclast" {
			t.Errorf("league %q, want the cached one", l)
		}
	case <-time.After(5 * time.Second): // a guard, not a wait: the answer is immediate
		t.Fatal("DefaultLeague waited for the league request")
	}
	select {
	case endpoint := <-h.asked:
		if endpoint != "leagues" {
			t.Errorf("background request for %q", endpoint)
		}
	case <-time.After(5 * time.Second):
		t.Error("no background refresh of the old list")
	}
}
