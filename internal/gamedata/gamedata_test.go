package gamedata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// snapshotServer serves the recorded /api/trade2/data/* snapshots from testdata.
// It counts requests per endpoint and can be switched to failing mode.
type snapshotServer struct {
	*httptest.Server
	hits    map[string]*atomic.Int32
	failing atomic.Bool
	ua      atomic.Value
}

func newSnapshotServer(t *testing.T) *snapshotServer {
	t.Helper()
	s := &snapshotServer{hits: map[string]*atomic.Int32{}}
	for _, name := range []string{"leagues", "static", "stats", "items", "filters"} {
		s.hits[name] = &atomic.Int32{}
	}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		s.ua.Store(r.Header.Get("User-Agent"))
		if c, ok := s.hits[name]; ok {
			c.Add(1)
		}
		if s.failing.Load() {
			http.Error(w, `{"error":{"code":3,"message":"Rate limit exceeded"}}`, http.StatusTooManyRequests)
			return
		}
		b, err := os.ReadFile(filepath.Join("testdata", name+".json"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *snapshotServer) data(cacheDir string) *Data {
	d := New(cacheDir)
	d.BaseURL = s.URL + "/api/trade2/data"
	return d
}

func TestLeaguesFromSnapshot(t *testing.T) {
	srv := newSnapshotServer(t)
	d := srv.data(t.TempDir())

	got, err := d.Leagues(context.Background())
	if err != nil {
		t.Fatalf("Leagues: %v", err)
	}
	want := []string{"Conquerors of Wraeclast", "HC Conquerors of Wraeclast", "Standard", "Hardcore"}
	if len(got) != len(want) {
		t.Fatalf("got %d leagues %+v, want %d", len(got), got, len(want))
	}
	for i, w := range want {
		if got[i].ID != w || got[i].Text != w {
			t.Errorf("league %d = %+v, want id/text %q", i, got[i], w)
		}
	}
	if ua := srv.ua.Load(); ua != DefaultUserAgent {
		t.Errorf("User-Agent = %q, want %q", ua, DefaultUserAgent)
	}
}

func TestLeaguesUsesMemoryAndDiskCache(t *testing.T) {
	srv := newSnapshotServer(t)
	dir := t.TempDir()
	ctx := context.Background()

	d := srv.data(dir)
	for i := 0; i < 3; i++ {
		if _, err := d.Leagues(ctx); err != nil {
			t.Fatalf("Leagues #%d: %v", i, err)
		}
	}
	// A second process (new Data) must read the disk cache.
	if _, err := srv.data(dir).Leagues(ctx); err != nil {
		t.Fatalf("Leagues from disk cache: %v", err)
	}
	if n := srv.hits["leagues"].Load(); n != 1 {
		t.Errorf("leagues fetched %d times, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "leagues.json")); err != nil {
		t.Errorf("cache file missing: %v", err)
	}
}

func TestLeaguesRefetchAfterSixHours(t *testing.T) {
	srv := newSnapshotServer(t)
	dir := t.TempDir()
	ctx := context.Background()
	if _, err := srv.data(dir).Leagues(ctx); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "data", "leagues.json")

	fresh := time.Now().Add(-5 * time.Hour)
	if err := os.Chtimes(path, fresh, fresh); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.data(dir).Leagues(ctx); err != nil {
		t.Fatal(err)
	}
	if n := srv.hits["leagues"].Load(); n != 1 {
		t.Fatalf("5h old cache: fetched %d times, want 1", n)
	}

	stale := time.Now().Add(-7 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}
	// The old list answers at once; the refetch runs in the background and renews the file for
	// the next check.
	d := srv.data(dir)
	if _, err := d.Leagues(ctx); err != nil {
		t.Fatal(err)
	}
	d.refresh.Wait()
	if n := srv.hits["leagues"].Load(); n != 2 {
		t.Errorf("7h old cache: fetched %d times in total, want 2", n)
	}
	if fi, err := os.Stat(path); err != nil || time.Since(fi.ModTime()) > time.Hour {
		t.Errorf("7h old cache not renewed: %v", err)
	}
}

func TestLeaguesFallsBackToStaleCacheWhenFetchFails(t *testing.T) {
	srv := newSnapshotServer(t)
	dir := t.TempDir()
	ctx := context.Background()
	if _, err := srv.data(dir).Leagues(ctx); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	path := filepath.Join(dir, "data", "leagues.json")
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}
	srv.failing.Store(true)

	got, err := srv.data(dir).Leagues(ctx)
	if err != nil {
		t.Fatalf("Leagues with stale cache and failing server: %v", err)
	}
	if len(got) != 4 {
		t.Errorf("got %d leagues, want 4 from the stale cache", len(got))
	}
}

func TestLeaguesErrorWithoutCache(t *testing.T) {
	srv := newSnapshotServer(t)
	srv.failing.Store(true)
	if _, err := srv.data(t.TempDir()).Leagues(context.Background()); err == nil {
		t.Fatal("expected an error when the server fails and nothing is cached")
	}
}

func TestDefaultLeague(t *testing.T) {
	tests := []struct {
		name    string
		leagues []League
		want    string
	}{
		{"snapshot order", []League{{ID: "Conquerors of Wraeclast"}, {ID: "HC Conquerors of Wraeclast"}, {ID: "Standard"}, {ID: "Hardcore"}}, "Conquerors of Wraeclast"},
		{"permanent leagues first", []League{{ID: "Standard"}, {ID: "Hardcore"}, {ID: "HC Dawn"}, {ID: "Dawn"}}, "Dawn"},
		{"skips SSF", []League{{ID: "SSF Dawn"}, {ID: "Dawn SSF"}, {ID: "Dawn"}}, "Dawn"},
		{"skips solo self-found hardcore", []League{{ID: "HC SSF Dawn"}, {ID: "Dawn"}}, "Dawn"},
		{"only permanent leagues", []League{{ID: "Standard"}, {ID: "Hardcore"}}, "Standard"},
		{"empty list", nil, "Standard"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pickDefaultLeague(tt.leagues); got != tt.want {
				t.Errorf("pickDefaultLeague = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDefaultLeagueFromSnapshot(t *testing.T) {
	srv := newSnapshotServer(t)
	got, err := srv.data(t.TempDir()).DefaultLeague(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != "Conquerors of Wraeclast" {
		t.Errorf("DefaultLeague = %q, want Conquerors of Wraeclast", got)
	}
}

func TestExchangeIDFromSnapshot(t *testing.T) {
	srv := newSnapshotServer(t)
	d := srv.data(t.TempDir())
	tests := []struct {
		name, want string
	}{
		{"Exalted Orb", "exalted"},
		{"Divine Orb", "divine"},
		{"Chaos Orb", "chaos"},
		{"Greater Exalted Orb", "greater-exalted-orb"},
		{"Scroll of Wisdom", "wisdom"},
		{"Omen of Refreshment", "omen-of-refreshment"},
		{"Craiceann's Rune of Warding", "craiceanns-rune-of-warding"},
		{"Glacial Rune", "glacial-rune"},
		{"Greater Essence of Command", "greater-essence-of-command"},
		{"Crimson Iron", "crimson-iron"},
		{"Swift Alloy", "swift-alloy"},
		{"Sacred Bloom", "sacred-bloom"},
		{"Uncut Skill Gem (Level 19)", "uncut-skill-gem-19"},
		{"Waystone (Tier 1)", "waystone-1"},
		{"exalted orb", "exalted"}, // case-insensitive fallback
	}
	for _, tt := range tests {
		got, ok := d.ExchangeID(tt.name)
		if !ok || got != tt.want {
			t.Errorf("ExchangeID(%q) = %q, %v; want %q, true", tt.name, got, ok, tt.want)
		}
	}
	for _, name := range []string{"", "Uncut Skill Gems", "Omens", "Mirror of Nonsense"} {
		if got, ok := d.ExchangeID(name); ok {
			t.Errorf("ExchangeID(%q) = %q, true; want not found (separators and unknown names)", name, got)
		}
	}
	if n := srv.hits["static"].Load(); n != 1 {
		t.Errorf("static fetched %d times, want 1", n)
	}
}

func TestCurrencyNameFromSnapshot(t *testing.T) {
	srv := newSnapshotServer(t)
	d := srv.data(t.TempDir())
	tests := map[string]string{
		"exalted":             "Exalted Orb",
		"divine":              "Divine Orb",
		"greater-exalted-orb": "Greater Exalted Orb",
		"omen-of-refreshment": "Omen of Refreshment",
		"no-such-currency":    "no-such-currency",
	}
	for id, want := range tests {
		if got := d.CurrencyName(id); got != want {
			t.Errorf("CurrencyName(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestExchangeCategoryFromSnapshot(t *testing.T) {
	srv := newSnapshotServer(t)
	d := srv.data(t.TempDir())
	tests := map[string]string{
		"exalted":                    "Currency",
		"greater-exalted-orb":        "Currency",
		"greater-essence-of-command": "Essences",
		"omen-of-refreshment":        "Ritual",
		"craiceanns-rune-of-warding": "Runes",
		"crimson-iron":               "Forgemarks",
		"uncut-skill-gem-19":         "UncutGems",
		"waystone-1":                 "Waystones",
		"breachstone":                "Breach",
		"sep":                        "",
		"no-such-currency":           "",
		"":                           "",
	}
	for id, want := range tests {
		if got := d.ExchangeCategory(id); got != want {
			t.Errorf("ExchangeCategory(%q) = %q, want %q", id, got, want)
		}
	}
	if n := srv.hits["static"].Load(); n != 1 {
		t.Errorf("static requested %d times, want 1", n)
	}
}

// Every exchange id belongs to exactly one category, so ExchangeCategory is
// well defined for all of them.
func TestExchangeCategoryCoversEveryID(t *testing.T) {
	b, err := os.ReadFile("testdata/static.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result []struct {
			ID      string `json:"id"`
			Entries []struct {
				ID string `json:"id"`
			} `json:"entries"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatal(err)
	}
	d := newSnapshotServer(t).data(t.TempDir())
	n := 0
	for _, cat := range resp.Result {
		for _, e := range cat.Entries {
			if e.ID == "sep" || e.ID == "" {
				continue
			}
			n++
			if got := d.ExchangeCategory(e.ID); got != cat.ID {
				t.Errorf("ExchangeCategory(%q) = %q, want %q", e.ID, got, cat.ID)
			}
		}
	}
	if n < 500 {
		t.Errorf("only %d exchange ids in the snapshot", n)
	}
}

func TestLoadStaticReportsErrors(t *testing.T) {
	srv := newSnapshotServer(t)
	srv.failing.Store(true)
	d := srv.data(t.TempDir())
	if err := d.LoadStatic(context.Background()); err == nil {
		t.Fatal("LoadStatic: expected an error from a failing server without cache")
	}
	// Lookups still work for the core currencies the pricing code needs.
	for name, want := range map[string]string{"Exalted Orb": "exalted", "Divine Orb": "divine", "Chaos Orb": "chaos"} {
		if got, ok := d.ExchangeID(name); !ok || got != want {
			t.Errorf("offline ExchangeID(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
	if got := d.CurrencyName("divine"); got != "Divine Orb" {
		t.Errorf("offline CurrencyName(divine) = %q", got)
	}
	if got := d.ExchangeCategory("exalted"); got != "Currency" {
		t.Errorf("offline ExchangeCategory(exalted) = %q, want Currency", got)
	}
	// After a failure, lookups must not hit the network again right away.
	if n := srv.hits["static"].Load(); n != 1 {
		t.Errorf("static requested %d times after a failure, want 1", n)
	}
}

func TestNoCacheDirStillWorks(t *testing.T) {
	srv := newSnapshotServer(t)
	d := srv.data("")
	if _, err := d.Leagues(context.Background()); err != nil {
		t.Fatalf("Leagues without cache dir: %v", err)
	}
}
