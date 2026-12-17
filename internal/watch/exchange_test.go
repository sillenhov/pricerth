package watch

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pricerth/internal/project"
	"pricerth/internal/sources"
)

func TestGroupedExchangeRefreshAndStaleRefusal(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("league") != "Example" || r.URL.Query().Get("type") != "Currency" {
			t.Error("wrong league or type")
		}
		if calls.Add(1) > 1 {
			if r.Header.Get("If-None-Match") == "" {
				t.Error("missing validator")
			}
			w.WriteHeader(503)
			return
		}
		w.Header().Set("ETag", `"example"`)
		fmt.Fprint(w, `{"core":{"primary":"chaos","rates":{"divine":0.1}},"items":[{"id":"orb","name":"Orb"}],"lines":[{"id":"orb","primaryValue":2}]}`)
	}))
	defer server.Close()
	now := time.Now()
	client := sources.NewFetcher(server.Client(), "test", t.TempDir())
	client.Now = func() time.Time { return now }
	load := func() (*sources.Ninja, error) { return &sources.Ninja{Fetcher: client, BaseURL: server.URL}, nil }
	s := project.Store{Dir: t.TempDir()}
	run := func() {
		if err := refresh(context.Background(), s, false, load, now); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if calls.Load() != 0 {
		t.Fatal("opt-in required")
	}
	for _, q := range []int{5, 10} {
		if _, e := s.AddWatch(project.WatchRule{Quantity: q, Target: 1, League: "Example", Category: "Currency", Name: "Orb", ExchangeID: "orb"}); e != nil {
			t.Fatal(e)
		}
	}
	run()
	run()
	l, _ := s.Watches()
	if calls.Load() != 1 || !l.Rules[0].Pending || l.Rules[1].Pending || l.Rules[1].Recent[0].Price != 2 {
		t.Fatal("grouping, quantity or rate", l)
	}
	var messages []string
	notify := func(m Notice) { messages = append(messages, m.Message) }
	alerts(s, notify)
	alerts(s, notify)
	if len(messages) != 1 || !strings.Contains(messages[0], "Orb") {
		t.Fatal("notifications", messages)
	}
	now = now.Add(2 * time.Hour)
	if err := refresh(context.Background(), s, false, load, now); err == nil {
		t.Fatal("expected a stale data warning")
	}
	run()
	l, _ = s.Watches()
	if calls.Load() != 2 || l.Rules[0].Problem == "" || len(l.Rules[0].Recent) != 1 {
		t.Fatal("stale quote", l)
	}
	for _, w := range l.Rules {
		s.ChangeWatch(w, project.PauseWatch)
	}
	now = now.Add(3 * time.Hour)
	run()
	if calls.Load() != 2 {
		t.Fatal("paused rules were queried")
	}
}
