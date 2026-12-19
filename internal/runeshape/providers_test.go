package runeshape

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"pricerth/config"
	"pricerth/internal/sources"
)

type providerTransport func(*http.Request) (*http.Response, error)

func (f providerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRuneshapeUsesOnlyEnabledPublicOverviews(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		ninja, scout, offline bool
		want                  [4]string
	}{
		{"both", true, true, false, [4]string{"2 ex", "10 ex", "No quote", "No quote"}},
		{"ninja", true, false, false, [4]string{"2 ex", "No quote", "No quote", "No quote"}},
		{"scout", false, true, false, [4]string{"3 ex", "10 ex", "No quote", "No quote"}},
		{"offline", true, true, true, [4]string{"No quote", "No quote", "No quote", "No quote"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{}
			cfg.Sources.PoeNinja, cfg.Sources.Poe2Scout = &tc.ninja, &tc.scout
			var ninja, scout, items atomic.Int32
			transport := providerTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.Scheme != "https" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Error("not a public request", r.URL)
				}
				var body string
				switch {
				case r.URL.Host == "poe.ninja" && tc.ninja:
					ninja.Add(1)
					switch r.URL.Path {
					case "/poe2/api/data/index-state":
						body = `{"economyLeagues":[{"name":"Private","indexed":true,"isPrivate":true},{"name":"HC Test","hardcore":true,"indexed":true},{"name":"Test","indexed":true}]}`
					case "/poe2/api/economy/exchange/current/overview":
						if r.URL.Query().Get("league") != "Test" || len(r.URL.Query()) != 2 {
							t.Error(r.URL)
						}
						switch r.URL.Query().Get("type") {
						case "Currency", "Runes", "LineageSupportGems":
						default:
							t.Error("unexpected category", r.URL)
						}
						body = `{"core":{"primary":"divine","rates":{"exalted":200}},"items":[{"id":"orb","name":"Regal Orb"}],"lines":[{"id":"orb","primaryValue":0.005}]}`
					default:
						t.Error("unexpected Ninja request", r.URL)
					}
				case r.URL.Host == "api.poe2scout.com" && tc.scout:
					scout.Add(1)
					if r.URL.RawQuery != "" {
						t.Error(r.URL)
					}
					switch r.URL.Path {
					case "/poe2/Leagues":
						body = `[{"Value":"HC Test","IsCurrent":true},{"Value":"Test","IsCurrent":true,"DivinePrice":250,"BaseCurrencyApiId":"exalted"}]`
					case "/poe2/Leagues/Test/Items":
						items.Add(1)
						body = `[{"ApiId":"regal","CategoryApiId":"currency","Text":"Regal Orb","CurrentPrice":1.5},
							{"ApiId":"vision","CategoryApiId":"runes","Text":"Vision Rune","CurrentPrice":5},
							{"ApiId":"uncut","CategoryApiId":"uncutgems","Text":"Repulsion (Level 20)","CurrentPrice":500},
							{"ApiId":"lower","CategoryApiId":"skillgems","Text":"Repulsion (Level 19)","CurrentPrice":10},
							{"ApiId":null,"Text":"Concussive Runes","CurrentPrice":100}]`
					default:
						t.Error("unexpected Scout request", r.URL)
					}
				default:
					t.Error("forbidden request", r.URL)
				}
				if tc.offline {
					return nil, fmt.Errorf("offline")
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			m, err := openMarket(t.Context(), cfg, sources.NewFetcher(&http.Client{Transport: transport}, "test", ""))
			if err != nil {
				t.Fatal(err)
			}
			rows := inspect(sample(1385, true, [2]int{230, 0}, [2]int{291, 1}, [2]int{348, 2}, [2]int{405, 3}), 1385).rows
			for range 2 {
				q := m.lookup(t.Context(), rows, []string{"2x Regal Orb", "2x Vision Rune", "Skill Level 20: Repulsion", "Support: Concussive Runes"})
				for i, want := range tc.want {
					if got := q[rows[i].key()].text; got != want {
						t.Errorf("%d got %s want %s", i, got, want)
					}
				}
			}
			if (ninja.Load() > 0) != tc.ninja || (scout.Load() > 0) != tc.scout || items.Load() > 1 {
				t.Error("requests", ninja.Load(), scout.Load(), items.Load())
			}
		})
	}
}

func TestRuneshapeDisabledWithoutProviders(t *testing.T) {
	off := false
	cfg := &config.Config{}
	cfg.Sources.PoeNinja, cfg.Sources.Poe2Scout = &off, &off
	if _, err := openMarket(context.Background(), cfg, nil); err == nil {
		t.Error("expected disabled")
	}
}
