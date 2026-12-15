package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"pricerth/config"
)

// The game data main creates sends the configured User-Agent on its
// /api/trade2/data requests (leagues and static).
func TestNewGameDataUserAgent(t *testing.T) {
	var mu sync.Mutex
	got := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got[r.URL.Path] = r.Header.Get("User-Agent")
		mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/leagues"):
			w.Write([]byte(`{"result":[{"id":"Conquerors of Wraeclast","text":"Conquerors of Wraeclast"}]}`))
		case strings.HasSuffix(r.URL.Path, "/static"):
			w.Write([]byte(`{"result":[{"id":"Currency","label":"Currency","entries":[{"id":"divine","text":"Divine Orb"}]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{Contact: "me@example.com"}
	game := newGameData(t.TempDir(), cfg.UserAgent())
	game.BaseURL = srv.URL + "/api/trade2/data"
	ctx := context.Background()
	if _, err := game.DefaultLeague(ctx); err != nil {
		t.Fatal(err)
	}
	if err := game.LoadStatic(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	want := "pricerth/2.0 (PoE2 price checker for Linux; contact: me@example.com)"
	for _, path := range []string{"/api/trade2/data/leagues", "/api/trade2/data/static"} {
		if got[path] != want {
			t.Errorf("%s User-Agent = %q, want %q", path, got[path], want)
		}
	}
}

// Config warnings carry their "config: " prefix once.
func TestPrintConfigWarnings(t *testing.T) {
	cfg := &config.Config{Unit: "mirror"}
	cfg.Warnings = cfg.Validate()
	var buf bytes.Buffer
	printConfigWarnings(&buf, cfg.Warnings)
	want := "Warning: config: unknown unit \"mirror\" (use divine, exalted or chaos); using automatic unit\n"
	if got := buf.String(); got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
}
