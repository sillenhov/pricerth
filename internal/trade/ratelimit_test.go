package trade

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu    sync.Mutex
	t     time.Time
	slept []time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
	c.slept = append(c.slept, d)
	return nil
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestParseRules(t *testing.T) {
	got, err := ParseRules("5:10:60,15:60:300, 30:300:1800")
	if err != nil {
		t.Fatal(err)
	}
	want := []Window{
		{Max: 5, Period: 10 * time.Second, Penalty: 60 * time.Second},
		{Max: 15, Period: 60 * time.Second, Penalty: 300 * time.Second},
		{Max: 30, Period: 300 * time.Second, Penalty: 1800 * time.Second},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("window %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	for _, bad := range []string{"", "5:10", "a:b:c", "5:0:60", "-1:10:60"} {
		if _, err := ParseRules(bad); err == nil {
			t.Errorf("ParseRules(%q) want error", bad)
		}
	}
}

func TestParseStates(t *testing.T) {
	got, err := ParseStates("1:4:0,1:12:0,3:300:120")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[2] != (WindowState{Hits: 3, Period: 300 * time.Second, Restricted: 120 * time.Second}) {
		t.Fatalf("got %+v", got)
	}
}

// send acquires a request and observes its answer at once (no headers), as
// a request answered without delay.
func send(l *Limiter, ctx context.Context, policy string) error {
	tk, err := l.Acquire(ctx, policy)
	if err == nil {
		l.Observe(tk, nil, 0)
	}
	return err
}

func TestLimiterSafetyMarginFailsFast(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	ctx := context.Background()
	// search: 5 per 10 s, safety margin of one (no observation yet) → 4
	// allowed back to back; the wait is LimiterPad longer than the window.
	for i := 0; i < 4; i++ {
		if err := send(l, ctx, PolicySearch); err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
	}
	_, err := l.Acquire(ctx, PolicySearch)
	var rl *RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("5th acquire: want RateLimitError, got %v", err)
	}
	if rl.Wait != 10*time.Second+LimiterPad {
		t.Errorf("wait = %v, want 10.4s", rl.Wait)
	}
	if rl.Policy != PolicySearch {
		t.Errorf("policy = %q", rl.Policy)
	}
	if len(clk.slept) != 0 {
		t.Errorf("should not sleep for a long wait, slept %v", clk.slept)
	}
	// Once the window has passed, requests go through again.
	clk.Advance(10*time.Second + LimiterPad)
	if err := send(l, ctx, PolicySearch); err != nil {
		t.Fatalf("after window: %v", err)
	}
}

func TestLimiterSlowFetchCountsSelfOnce(t *testing.T) {
	for _, tc := range []struct {
		state string
		extra int
		pair  bool
	}{
		{"2:4:0", 1, true},  // one other hit, possibly the concurrent page
		{"3:4:0", 2, false}, // a browser hit uses the remaining headroom
	} {
		t.Run(tc.state, func(t *testing.T) {
			clk := newFakeClock()
			dir := t.TempDir()
			a, b := NewLimiter(dir, clk), NewLimiter(dir, clk)
			first, err := a.Acquire(context.Background(), PolicyFetch)
			if err != nil {
				t.Fatal(err)
			}
			second, err := b.Acquire(context.Background(), PolicyFetch)
			if err != nil {
				t.Fatal(err)
			}
			clk.Advance(4500 * time.Millisecond)
			h := http.Header{"X-Rate-Limit-Rules": {"Account"}, "X-Rate-Limit-Account": {"6:4:10"},
				"X-Rate-Limit-Account-State": {tc.state}}
			b.Observe(second, h, http.StatusOK)
			a.Observe(first, h, http.StatusOK)
			b.update(func(s *limiterState) {
				p := s.policy(PolicyFetch)
				if got := p.Observed["Account"].Extra[0]; got != tc.extra || len(p.Requests) != 2 {
					t.Errorf("counted %d additional hits and %d local requests", got, len(p.Requests))
				}
			})
			if b.canFetchPair() != tc.pair || !a.CanAcquireNow(PolicyFetch) {
				t.Fatalf("wrong page allowance for %s", tc.state)
			}
		})
	}
}

func TestLimiterShortWaitSleeps(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	ctx := context.Background()
	// fetch: 12 per 4 s → 11 allowed.
	for i := 0; i < 11; i++ {
		if err := send(l, ctx, PolicyFetch); err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
	}
	clk.Advance(1500 * time.Millisecond)
	if err := send(l, ctx, PolicyFetch); err != nil {
		t.Fatalf("12th acquire should wait and succeed: %v", err)
	}
	if len(clk.slept) != 1 || clk.slept[0] != 2500*time.Millisecond+LimiterPad {
		t.Fatalf("slept %v, want [2.9s]", clk.slept)
	}
}

func TestLimiterSleepRespectsContext(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	for i := 0; i < 11; i++ {
		if _, err := l.Acquire(context.Background(), PolicyFetch); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	clk.Advance(2 * time.Second)
	if _, err := l.Acquire(ctx, PolicyFetch); !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
}

func hdr(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i+1 < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return h
}

func TestLimiterObservesServerState(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	ctx := context.Background()
	tk, err := l.Acquire(ctx, PolicySearch)
	if err != nil {
		t.Fatal(err)
	}
	// The server saw 4 hits in the 10 s window (e.g. the user also searched in a browser).
	l.Observe(tk, hdr(
		"X-Rate-Limit-Policy", "trade-search-request-limit",
		"X-Rate-Limit-Rules", "Ip",
		"X-Rate-Limit-Ip", "5:10:60,15:60:300,30:300:1800",
		"X-Rate-Limit-Ip-State", "4:10:0,4:60:0,4:300:0",
	), http.StatusOK)
	clk.Advance(2 * time.Second)
	if w := l.Wait(PolicySearch); w != 8*time.Second+LimiterPad {
		t.Fatalf("wait = %v, want 8.4s (observed hits expire 10 s after the observation)", w)
	}
	var rl *RateLimitError
	if _, err := l.Acquire(ctx, PolicySearch); !errors.As(err, &rl) {
		t.Fatalf("want RateLimitError, got %v", err)
	}
}

func TestLimiterRulesFromHeaders(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	l.Observe(Ticket{Policy: PolicyExchange}, hdr(
		"X-Rate-Limit-Rules", "Ip,Account",
		"X-Rate-Limit-Ip", "5:15:60",
		"X-Rate-Limit-Ip-State", "0:15:0",
		"X-Rate-Limit-Account", "2:10:60",
		"X-Rate-Limit-Account-State", "0:10:0",
	), http.StatusOK)
	ctx := context.Background()
	// Account allows 2 per 10 s; a fresh observation without foreign hits
	// allows both.
	for range 2 {
		if _, err := l.Acquire(ctx, PolicyExchange); err != nil {
			t.Fatal(err)
		}
	}
	if w := l.Wait(PolicyExchange); w != 10*time.Second+LimiterPad {
		t.Fatalf("wait = %v, want 10.4s from the Account rule", w)
	}
}

func TestLimiterRestrictedState(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	l.Observe(Ticket{Policy: PolicySearch}, hdr(
		"X-Rate-Limit-Rules", "Ip",
		"X-Rate-Limit-Ip", "5:10:60",
		"X-Rate-Limit-Ip-State", "6:10:60",
	), http.StatusOK)
	if w := l.Wait(PolicySearch); w != 60*time.Second {
		t.Fatalf("wait = %v, want 60s restriction", w)
	}
}

func TestLimiterRecords429RetryAfter(t *testing.T) {
	clk := newFakeClock()
	dir := t.TempDir()
	l := NewLimiter(dir, clk)
	// Real 429 from the trade API: no rate-limit headers, only Retry-After.
	l.Observe(Ticket{Policy: PolicySearch}, hdr("Retry-After", "382"), http.StatusTooManyRequests)
	_, err := l.Acquire(context.Background(), PolicySearch)
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Wait != 382*time.Second {
		t.Fatalf("want 382s RateLimitError, got %v", err)
	}
	if got := rl.Error(); got != "trade search rate limited: retry in 6m22s" {
		t.Errorf("Error() = %q", got)
	}
	// Another process sees the restriction too.
	l2 := NewLimiter(dir, clk)
	if w := l2.Wait(PolicySearch); w != 382*time.Second {
		t.Fatalf("second limiter wait = %v", w)
	}
	// Other policies are unaffected.
	if w := l2.Wait(PolicyFetch); w != 0 {
		t.Fatalf("fetch wait = %v", w)
	}
	clk.Advance(382 * time.Second)
	if _, err := l.Acquire(context.Background(), PolicySearch); err != nil {
		t.Fatalf("after Retry-After: %v", err)
	}
}

func TestLimiter429WithoutRetryAfterUsesPenalty(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	l.Observe(Ticket{Policy: PolicyExchange}, http.Header{}, http.StatusTooManyRequests)
	// Largest penalty of the exchange rules is 1800 s.
	if w := l.Wait(PolicyExchange); w != 1800*time.Second {
		t.Fatalf("wait = %v", w)
	}
}

func TestLimiterSharedBetweenProcesses(t *testing.T) {
	clk := newFakeClock()
	dir := t.TempDir()
	a := NewLimiter(dir, clk)
	b := NewLimiter(dir, clk)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := a.Acquire(ctx, PolicySearch); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Acquire(ctx, PolicySearch); err != nil {
			t.Fatal(err)
		}
	}
	var rl *RateLimitError
	if _, err := b.Acquire(ctx, PolicySearch); !errors.As(err, &rl) {
		t.Fatalf("want shared limit to be exhausted, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "ratelimit.json")); err != nil {
		t.Fatalf("state file: %v", err)
	}
}

func TestLimiterConcurrentAcquire(t *testing.T) {
	clk := newFakeClock()
	dir := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l := NewLimiter(dir, clk) // separate limiter = separate "process"
			l.MaxWait = 0
			if _, err := l.Acquire(context.Background(), PolicySearch); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 4 {
		t.Fatalf("%d acquires succeeded, want exactly 4", ok)
	}
}

func TestLimiterCorruptStateFileIsReset(t *testing.T) {
	clk := newFakeClock()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ratelimit.json"), []byte("{garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	l := NewLimiter(dir, clk)
	if _, err := l.Acquire(context.Background(), PolicySearch); err != nil {
		t.Fatal(err)
	}
}

// The state file of the previous build (version 1, our requests as "requests": send times) is
// migrated, not dropped: its requests count as answered at those times, its rules, observations
// and restriction are kept.
func TestLimiterMigratesVersion1(t *testing.T) {
	v1 := func(now time.Time, restricted time.Duration) []byte {
		at := func(d time.Duration) string { return now.Add(d).UTC().Format(time.RFC3339Nano) }
		until := ""
		if restricted > 0 {
			until = fmt.Sprintf(`,"restricted_until":%q`, at(restricted))
		}
		return fmt.Appendf(nil, `{"version":1,"policies":{%q:{"name":"trade-search-request-limit","rules":{"Account":"3:5:60"},`+
			`"requests":[%q,%q,%q],"observed":{"Account":{"at":%q,"state":"3:5:0","extra":[0]}}%s}}}`,
			PolicySearch, at(-2*time.Second), at(-1500*time.Millisecond), at(-time.Second), at(-time.Second), until)
	}
	for _, c := range []struct {
		name       string
		restricted time.Duration
		want       time.Duration
	}{
		// A 429 restriction 50 s long: wait for it.
		{"restricted", 50 * time.Second, 50 * time.Second},
		// Three searches in the last 2 s against Account 3 per 5 s (the
		// observation is fresh and all ours: the full count): wait until the
		// first is 5 s old.
		{"three searches", 0, 3*time.Second + LimiterPad},
	} {
		clk := newFakeClock()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "ratelimit.json"), v1(clk.Now(), c.restricted), 0o600); err != nil {
			t.Fatal(err)
		}
		l := NewLimiter(dir, clk)
		if w := l.Wait(PolicySearch); w != c.want {
			t.Errorf("%s: wait %v, want %v", c.name, w, c.want)
		}
	}
}

// A state file of a newer format (another
// build) is read for what has a stable name — restricted_until, rules,
// observations, each when it parses — and never written over; this
// process's requests are kept in memory for the run.
func TestLimiterNewerStateFile(t *testing.T) {
	clk := newFakeClock()
	at := func(d time.Duration) string { return clk.Now().Add(d).UTC().Format(time.RFC3339Nano) }
	v3 := fmt.Appendf(nil, `{"version":3,"future":{"x":1},"policies":{%q:{"name":"trade-search-request-limit",`+
		`"rules":{"Account":"3:5:60"},"journal":[{"sent":%q}],"requests":[%q],"restricted_until":%q},`+
		`%q:{"rules":{"Ip":"a new format"},"observed":{"Ip":{"at":%q,"state":"7:10:0","extra":"n/a"}},"restricted_until":"later"}}}`,
		PolicySearch, at(-time.Second), at(-time.Second), at(50*time.Second), PolicyFetch, at(-time.Second))
	dir := t.TempDir()
	path := filepath.Join(dir, "ratelimit.json")
	if err := os.WriteFile(path, v3, 0o600); err != nil {
		t.Fatal(err)
	}
	l := NewLimiter(dir, clk)
	if w := l.Wait(PolicySearch); w != 50*time.Second {
		t.Errorf("restricted 50 s by the newer build: wait %v", w)
	}
	// Our own requests count (kept in the sidecar): after the restriction,
	// three searches against Account 3 per 5 s; the fourth waits.
	clk.Advance(50 * time.Second)
	ctx := context.Background()
	for i := range 3 {
		tk, err := l.Acquire(ctx, PolicySearch)
		if err != nil {
			t.Fatalf("search %d: %v", i+1, err)
		}
		observeAccountTicket(l, tk, fmt.Sprintf("%d:5:0", i+1))
	}
	if w := l.Wait(PolicySearch); w <= 0 {
		t.Error("the fourth search does not wait: our requests were lost")
	}
	// The fetch policy's unparsable parts are left out; nothing breaks.
	if w := l.Wait(PolicyFetch); w != 0 {
		t.Errorf("fetch: wait %v", w)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, v3) {
		t.Errorf("the newer build's file was written over:\n%s", b)
	}
	// A second process of this build sees the newer build's restriction (at the start again) and
	// our requests (the sidecar).
	if w := NewLimiter(dir, newFakeClock()).Wait(PolicySearch); w != 50*time.Second {
		t.Errorf("another process at the start: wait %v", w)
	}
	if w, own := NewLimiter(dir, clk).Wait(PolicySearch), l.Wait(PolicySearch); w != own || w <= 0 {
		t.Errorf("another process now: wait %v, this one %v", w, own)
	}
	// An observation of the newer build counts every hit as foreign (its
	// own requests are not in our log): 3 of 3 just now → wait.
	obs := fmt.Appendf(nil, `{"version":3,"policies":{%q:{"rules":{"Account":"3:5:60"},"observed":{"Account":{"at":%q,"state":"3:5:0","extra":[0]}}}}}`,
		PolicySearch, at(-time.Second))
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, "ratelimit.json"), obs, 0o600); err != nil {
		t.Fatal(err)
	}
	if w := NewLimiter(dir2, clk).Wait(PolicySearch); w != 4*time.Second+LimiterPad {
		t.Errorf("observed 3 of 3 a second ago: wait %v, want %v", w, 4*time.Second+LimiterPad)
	}
}

func TestLimiterPrunesOldRequests(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		if _, err := l.Acquire(ctx, PolicySearch); err != nil {
			t.Fatal(err)
		}
	}
	clk.Advance(7 * time.Hour) // longer than the longest window (6 h)
	if _, err := l.Acquire(ctx, PolicySearch); err != nil {
		t.Fatal(err)
	}
	st := l.mem.Policies[PolicySearch]
	if len(st.Requests) != 1 {
		t.Fatalf("requests kept = %d, want 1", len(st.Requests))
	}
}

func TestLimiterCanAcquireNow(t *testing.T) {
	clk := newFakeClock()
	dir := t.TempDir()
	a := NewLimiter(dir, clk)
	b := NewLimiter(dir, clk) // another process sharing the state file
	ctx := context.Background()
	// Checking reserves nothing: the full budget of 4 is still there.
	for i := 0; i < 10; i++ {
		if !a.CanAcquireNow(PolicySearch) {
			t.Fatalf("check %d on a fresh limiter: want true", i)
		}
	}
	for i := 0; i < 3; i++ {
		if err := send(a, ctx, PolicySearch); err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
	}
	if !b.CanAcquireNow(PolicySearch) {
		t.Fatal("one slot left: want true")
	}
	if err := send(a, ctx, PolicySearch); err != nil {
		t.Fatal(err)
	}
	// The other process sees the exhausted budget without sleeping.
	if b.CanAcquireNow(PolicySearch) {
		t.Fatal("budget used up by the other process: want false")
	}
	if len(clk.slept) != 0 {
		t.Errorf("CanAcquireNow must not sleep, slept %v", clk.slept)
	}
	// Other policies are independent.
	if !b.CanAcquireNow(PolicyFetch) {
		t.Error("fetch budget is untouched: want true")
	}
	clk.Advance(10 * time.Second)
	if !b.CanAcquireNow(PolicySearch) {
		t.Fatal("after the window: want true")
	}
}

func TestLimiterCanAcquireNowRespectsRetryAfter(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	h := http.Header{}
	h.Set("Retry-After", "2")
	l.Observe(Ticket{Policy: PolicySearch}, h, http.StatusTooManyRequests)
	// A 2 s wait is short enough for Acquire to sleep through, but it is not "now".
	if l.CanAcquireNow(PolicySearch) {
		t.Fatal("within Retry-After: want false")
	}
	clk.Advance(2 * time.Second)
	if !l.CanAcquireNow(PolicySearch) {
		t.Fatal("after Retry-After: want true")
	}
}

// Limiter headroom (spec section 3, revision 3): a window is used to its full
// count while the newest observation of its rule is at most 60 s old and
// showed no hits that were not ours; every wait computed from a window is
// LimiterPad longer.
func TestLimiterFullCountWithFreshObservation(t *testing.T) {
	if LimiterPad != 400*time.Millisecond {
		t.Fatalf("LimiterPad = %v", LimiterPad)
	}
	clk := newFakeClock()
	l := NewLimiter("", clk)
	ctx := context.Background()
	for i := 1; i <= 3; i++ {
		if w := l.Wait(PolicySearch); w != 0 {
			t.Fatalf("search %d waits %v", i, w)
		}
		tk, err := l.Acquire(ctx, PolicySearch)
		if err != nil {
			t.Fatal(err)
		}
		observeAccountTicket(l, tk, fmt.Sprintf("%d:5:0", i))
		clk.Advance(500 * time.Millisecond)
	}
	// The fourth waits until the first leaves the window (5 s after it, 1.5 s
	// have passed), plus the pad.
	if w := l.Wait(PolicySearch); w != 3500*time.Millisecond+LimiterPad {
		t.Fatalf("fourth waits %v, want 3.9s", w)
	}
	if len(clk.slept) != 0 {
		t.Errorf("slept %v", clk.slept)
	}
}

// A hit that was not ours keeps one request of headroom, as before: after
// our first search the server counted two, so the next search waits for the
// window.
func TestLimiterForeignHitKeepsHeadroom(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	tk, err := l.Acquire(context.Background(), PolicySearch)
	if err != nil {
		t.Fatal(err)
	}
	observeAccountTicket(l, tk, "2:5:0")
	clk.Advance(500 * time.Millisecond)
	if w := l.Wait(PolicySearch); w != 4500*time.Millisecond+LimiterPad {
		t.Fatalf("wait %v, want 4.9s (2 of the 3 allowed, one of them foreign)", w)
	}
}

// An observation older than 60 s keeps one request of headroom: with the rule
// "2:300:60" one request is allowed then, two with a fresh observation.
func TestLimiterOldObservationKeepsHeadroom(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	tk, err := l.Acquire(context.Background(), PolicySearch)
	if err != nil {
		t.Fatal(err)
	}
	l.Observe(tk, hdr("X-Rate-Limit-Rules", "Ip", "X-Rate-Limit-Ip", "2:300:60", "X-Rate-Limit-Ip-State", "1:300:0"), http.StatusOK)
	clk.Advance(10 * time.Second)
	if w := l.Wait(PolicySearch); w != 0 {
		t.Fatalf("fresh observation: wait %v, want 0", w)
	}
	clk.Advance(51 * time.Second) // 61 s after the observation
	if w := l.Wait(PolicySearch); w != 239*time.Second+LimiterPad {
		t.Fatalf("old observation: wait %v, want 239.4s", w)
	}
}

// ---- tickets ----

// arrivals models the trade site's sliding window: hits counted when they
// arrive.
type arrivals struct {
	period time.Duration
	at     []time.Time
}

func (s *arrivals) arrive(t time.Time) int {
	s.at = append(s.at, t)
	n := 0
	for _, a := range s.at {
		if a.After(t.Add(-s.period)) && !a.After(t) {
			n++
		}
	}
	return n
}

// observeAccountTicket records the signed-in search rule "Account 3:5:60"
// with the given state, as the response to tk's request carries it.
func observeAccountTicket(l *Limiter, tk Ticket, state string) {
	l.Observe(tk, hdr(
		"X-Rate-Limit-Policy", "trade-search-request-limit",
		"X-Rate-Limit-Rules", "Account",
		"X-Rate-Limit-Account", "3:5:60",
		"X-Rate-Limit-Account-State", state,
	), http.StatusOK)
}

// Two checks (two limiters on one cache dir); the browser searched 1 s
// earlier. Check 2's search B is in flight when check 1's response arrives:
// the observation's foreign hit must not be cancelled by B, so check 1's next
// search waits (the pre-wave limiter waited 4.9 s; now 5.4 s, since A counts
// from its response) and the server never counts more than 3.
func TestLimiterInFlightDoesNotHideForeignHit(t *testing.T) {
	clk := newFakeClock()
	dir := t.TempDir()
	p1, p2 := NewLimiter(dir, clk), NewLimiter(dir, clk)
	ctx := context.Background()
	t0 := clk.Now()
	srv := &arrivals{period: 5 * time.Second}
	srv.arrive(t0.Add(-time.Second)) // the browser, same account
	a, err := p1.Acquire(ctx, PolicySearch)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(50 * time.Millisecond)
	hitsA := srv.arrive(clk.Now()) // browser + A
	clk.Advance(10 * time.Millisecond)
	if _, err := p2.Acquire(ctx, PolicySearch); err != nil { // B, in flight
		t.Fatal(err)
	}
	clk.Advance(40 * time.Millisecond)
	observeAccountTicket(p1, a, fmt.Sprintf("%d:5:0", hitsA))
	w := p1.Wait(PolicySearch)
	if w != 5*time.Second+LimiterPad {
		t.Errorf("check 1's next search waits %v, want 5.4s", w)
	}
	clk.Advance(10 * time.Millisecond)
	srv.arrive(clk.Now()) // B arrives
	clk.Advance(w - 10*time.Millisecond)
	if _, err := p1.Acquire(ctx, PolicySearch); err != nil {
		t.Fatal(err)
	}
	clk.Advance(50 * time.Millisecond)
	if n := srv.arrive(clk.Now()); n > 3 {
		t.Errorf("the server counts %d hits against a limit of 3", n)
	}
}

// Two checks whose answers come back in the other order than the server counted the requests. A
// search 10 s earlier left a fresh observation without foreign hits; the browser searched at t−1
// s. Check 1 sends A at t (a slow search), check 2 sends B at t+50 ms; B's answer (state 3)
// comes first, A's (state 2: counted before B) at t+400 ms. B was answered after A was sent, so
// A's header may not include it: it must not cancel the browser's hit, or check 1's next search
// goes out as the 4th in 5 s.
func TestLimiterReorderedAnswersDoNotHideForeignHit(t *testing.T) {
	clk := newFakeClock()
	dir := t.TempDir()
	p1, p2 := NewLimiter(dir, clk), NewLimiter(dir, clk)
	ctx := context.Background()
	srv := &arrivals{period: 5 * time.Second}
	ms := time.Millisecond
	earlier, err := p1.Acquire(ctx, PolicySearch)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(50 * ms)
	n := srv.arrive(clk.Now())
	clk.Advance(50 * ms)
	observeAccountTicket(p1, earlier, fmt.Sprintf("%d:5:0", n))
	clk.Advance(9 * time.Second)
	srv.arrive(clk.Now()) // the browser, same account, at t−1 s
	clk.Advance(time.Second)
	a, err := p1.Acquire(ctx, PolicySearch) // A at t
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(50 * ms)
	hitsA := srv.arrive(clk.Now()) // browser + A
	if w := p2.Wait(PolicySearch); w != 0 {
		t.Fatalf("B waits %v; the scenario needs it sent at once", w)
	}
	b, err := p2.Acquire(ctx, PolicySearch) // B at t+50 ms
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(50 * ms)
	hitsB := srv.arrive(clk.Now()) // browser + A + B
	clk.Advance(50 * ms)
	observeAccountTicket(p2, b, fmt.Sprintf("%d:5:0", hitsB)) // B's answer first
	clk.Advance(250 * ms)
	observeAccountTicket(p1, a, fmt.Sprintf("%d:5:0", hitsA)) // then A's
	if hitsA != 2 || hitsB != 3 {
		t.Fatalf("server counts %d, %d", hitsA, hitsB)
	}
	// Check 1's next search C, after the wait the limiter asks for: with the
	// browser's hit kept (assumed at A's answer, the latest it can expire)
	// the window holds B, A and that hit against 2 allowed (one request of
	// headroom), so C waits until A's answer is 5 s old.
	w := p1.Wait(PolicySearch)
	if want := 5*time.Second + LimiterPad; w != want {
		t.Errorf("C waits %v, want %v", w, want)
	}
	clk.Advance(w)
	if _, err := p1.Acquire(ctx, PolicySearch); err != nil {
		t.Fatal(err)
	}
	clk.Advance(50 * ms)
	if n := srv.arrive(clk.Now()); n > 3 {
		t.Errorf("the server counts %d hits against a limit of 3", n)
	}
}

// The first request of a process reaches the server 600 ms after its stamp
// (DNS, TCP, TLS); it counts from its response, so the fourth search waits
// until the server no longer counts it.
func TestLimiterCountsFromTheResponse(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	ctx := context.Background()
	srv := &arrivals{period: 5 * time.Second}
	for i, lat := range []time.Duration{600 * time.Millisecond, 50 * time.Millisecond, 50 * time.Millisecond} {
		clk.Advance(time.Duration(i) * time.Second / 2)
		tk, err := l.Acquire(ctx, PolicySearch)
		if err != nil {
			t.Fatal(err)
		}
		clk.Advance(lat)
		n := srv.arrive(clk.Now())
		clk.Advance(50 * time.Millisecond)
		observeAccountTicket(l, tk, fmt.Sprintf("%d:5:0", n))
	}
	clk.Advance(l.Wait(PolicySearch))
	if _, err := l.Acquire(ctx, PolicySearch); err != nil {
		t.Fatal(err)
	}
	clk.Advance(50 * time.Millisecond)
	if n := srv.arrive(clk.Now()); n > 3 {
		t.Errorf("at the fourth search's arrival the server counts %d hits (max 3)", n)
	}
}

// A request still in flight counts as sent now, so the window it fills ends
// a whole period from now; one that never got an answer (the process died)
// counts from maxInFlight after it was sent.
func TestLimiterInFlightCountsAsNow(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	ctx := context.Background()
	for i := 1; i <= 2; i++ {
		tk, err := l.Acquire(ctx, PolicySearch)
		if err != nil {
			t.Fatal(err)
		}
		observeAccountTicket(l, tk, fmt.Sprintf("%d:5:0", i))
	}
	if _, err := l.Acquire(ctx, PolicySearch); err != nil { // C, never answered
		t.Fatal(err)
	}
	// The first two have left the window (and their observation with it: one
	// request of headroom again, 2 allowed). C still counts, as sent now, so
	// one more fills the window (two if C counted from when it was sent).
	clk.Advance(5200 * time.Millisecond)
	if err := send(l, ctx, PolicySearch); err != nil {
		t.Fatal(err)
	}
	if w := l.Wait(PolicySearch); w != 5*time.Second+LimiterPad {
		t.Errorf("with C in flight: wait %v, want 5.4s", w)
	}
	// C counts from maxInFlight after it was sent; its window is over 5 s
	// later.
	clk.Advance(maxInFlight + 5*time.Second)
	if w := l.Wait(PolicySearch); w != 0 {
		t.Errorf("after maxInFlight: wait %v, want 0", w)
	}
}

// A request that got no response (a network error) is observed without
// headers: it counts from then on, and no observation is made.
func TestLimiterObserveWithoutResponse(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	tk, err := l.Acquire(context.Background(), PolicySearch)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(2 * time.Second)
	l.Observe(tk, nil, 0)
	clk.Advance(time.Second)
	// Default rule Ip 5:10:60 without an observation: 4 allowed.
	for range 3 {
		if _, err := l.Acquire(context.Background(), PolicySearch); err != nil {
			t.Fatal(err)
		}
	}
	if w := l.Wait(PolicySearch); w != 9*time.Second+LimiterPad {
		t.Errorf("wait %v, want 9.4s (the first counts from its failure at +2 s)", w)
	}
}

// Two rules in one response: Account fresh without foreign hits uses its full count; the Ip
// rule's 10 s window has a foreign hit and keeps its headroom, its 60 s window has none.
func TestLimiterTwoRulesSomeForeign(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	tk, err := l.Acquire(context.Background(), PolicySearch)
	if err != nil {
		t.Fatal(err)
	}
	l.Observe(tk, hdr(
		"X-Rate-Limit-Rules", "Account,Ip",
		"X-Rate-Limit-Account", "3:5:60",
		"X-Rate-Limit-Account-State", "1:5:0",
		"X-Rate-Limit-Ip", "3:10:60,4:60:120",
		"X-Rate-Limit-Ip-State", "2:10:0,1:60:0",
	), http.StatusOK)
	// Ip 3:10 with one foreign hit: headroom, 2 allowed; ours and the
	// foreign one are 2 → wait for the window. Account alone would allow two
	// more, Ip 4:60 three more.
	if w := l.Wait(PolicySearch); w != 10*time.Second+LimiterPad {
		t.Errorf("wait %v, want 10.4s from the Ip 10 s window", w)
	}
	// Without the foreign hit in the 10 s window, the next goes out at once,
	// and the one after it waits for the Account window.
	l2 := NewLimiter("", clk)
	tk, _ = l2.Acquire(context.Background(), PolicySearch)
	l2.Observe(tk, hdr(
		"X-Rate-Limit-Rules", "Account,Ip",
		"X-Rate-Limit-Account", "3:5:60",
		"X-Rate-Limit-Account-State", "1:5:0",
		"X-Rate-Limit-Ip", "3:10:60,4:60:120",
		"X-Rate-Limit-Ip-State", "1:10:0,1:60:0",
	), http.StatusOK)
	if w := l2.Wait(PolicySearch); w != 0 {
		t.Errorf("no foreign hit: wait %v, want 0", w)
	}
}

// observeIpTicket answers tk with the search policy's Ip rule 5:10:60 at
// state (hits:10:restricted), with status and Retry-After retry ("" none).
func observeIpTicket(l *Limiter, tk Ticket, state string, status int, retry string) {
	h := http.Header{"X-Rate-Limit-Policy": {PolicySearch}, "X-Rate-Limit-Rules": {"Ip"},
		"X-Rate-Limit-Ip": {"5:10:60"}, "X-Rate-Limit-Ip-State": {state}}
	if retry != "" {
		h.Set("Retry-After", retry)
	}
	l.Observe(tk, h, status)
}

// While the state file is of a newer format, this build's limiters still share their requests
// and lock-outs, through the sidecar ratelimit.v2.json; the newer file is never touched. Once
// the main file is ours again (here: removed), the sidecar is merged into it and removed.
func TestLimiterNewerFileSidecar(t *testing.T) {
	ctx := context.Background()
	newer := []byte(`{"version":3,"policies":{}}`)
	setup := func(t *testing.T) (dir, main, side string, clk *fakeClock) {
		dir = t.TempDir()
		main, side = filepath.Join(dir, "ratelimit.json"), filepath.Join(dir, fmt.Sprintf("ratelimit.v%d.json", limiterStateVersion))
		if err := os.WriteFile(main, newer, 0o600); err != nil {
			t.Fatal(err)
		}
		return dir, main, side, newFakeClock()
	}
	untouched := func(t *testing.T, main string) {
		t.Helper()
		if b, _ := os.ReadFile(main); !bytes.Equal(b, newer) {
			t.Errorf("the newer file was written over: %s", b)
		}
	}

	t.Run("searches", func(t *testing.T) {
		dir, main, side, clk := setup(t)
		a := NewLimiter(dir, clk) // check 1: five searches in 2.5 s
		for i := range 5 {
			tk, err := a.Acquire(ctx, PolicySearch)
			if err != nil {
				t.Fatalf("search %d: %v", i+1, err)
			}
			observeIpTicket(a, tk, fmt.Sprintf("%d:10:0", i+1), http.StatusOK, "")
			clk.Advance(500 * time.Millisecond)
		}
		wa := a.Wait(PolicySearch)
		if wb := NewLimiter(dir, clk).Wait(PolicySearch); wa <= 0 || wb != wa { // check 2
			t.Errorf("check 1 waits %v, check 2 %v", wa, wb)
		}
		untouched(t, main)
		if _, err := os.Stat(side); err != nil {
			t.Errorf("no sidecar: %v", err)
		}
		// The main file is ours again (the newer one removed): the sidecar's
		// log goes into it and the sidecar is removed.
		if err := os.Remove(main); err != nil {
			t.Fatal(err)
		}
		if w := NewLimiter(dir, clk).Wait(PolicySearch); w != wa {
			t.Errorf("after the merge: wait %v, want %v", w, wa)
		}
		if _, err := os.Stat(side); !os.IsNotExist(err) {
			t.Errorf("the sidecar is still there: %v", err)
		}
		var st limiterState
		if b, err := os.ReadFile(main); err != nil || json.Unmarshal(b, &st) != nil || st.Version != limiterStateVersion ||
			st.Policies[PolicySearch] == nil || len(st.Policies[PolicySearch].Requests) != 5 {
			t.Errorf("main file after the merge: %+v, %v", st, err)
		}
	})

	t.Run("429", func(t *testing.T) {
		dir, main, _, clk := setup(t)
		a := NewLimiter(dir, clk)
		tk, err := a.Acquire(ctx, PolicySearch)
		if err != nil {
			t.Fatal(err)
		}
		observeIpTicket(a, tk, "6:10:60", http.StatusTooManyRequests, "60")
		if wa, wb := a.Wait(PolicySearch), NewLimiter(dir, clk).Wait(PolicySearch); wa != 60*time.Second || wb != wa {
			t.Errorf("after a 429: check 1 waits %v, check 2 %v; want 60 s", wa, wb)
		}
		untouched(t, main)
	})
}

// A newer file whose policy changed the shape of its rules or observations still gives that
// policy's restriction.
func TestLimiterNewerReshaped(t *testing.T) {
	clk := newFakeClock()
	until := clk.Now().Add(50 * time.Second).UTC().Format(time.RFC3339Nano)
	for _, pol := range []string{
		`{"rules":["Ip 5:10:60"],"restricted_until":%q}`,
		`{"observed":[{"rule":"Ip","at":"x"}],"restricted_until":%q}`,
		`{"rules":{"Ip":{"max":5}},"restricted_until":%q}`,
		`{"restricted_until":%q,"log":"compressed"}`,
	} {
		body := fmt.Sprintf(`{"version":3,"policies":{%q:`+pol+`}}`, PolicySearch, until)
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "ratelimit.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if w := NewLimiter(dir, clk).Wait(PolicySearch); w != 50*time.Second {
			t.Errorf("%s: wait %v, want 50 s", pol, w)
		}
	}
}

// sidePaths are the main state file and this build's sidecar in dir.
func sidePaths(dir string) (main, side string) {
	return filepath.Join(dir, "ratelimit.json"), filepath.Join(dir, fmt.Sprintf("ratelimit.v%d.json", limiterStateVersion))
}

// searchRequests is how many search requests the state file at path logs
// (-1 when it cannot be read).
func searchRequests(path string) int {
	var st limiterState
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &st) != nil || st.Policies[PolicySearch] == nil {
		return -1
	}
	return len(st.Policies[PolicySearch].Requests)
}

// A crash between writing the main file and removing the sidecar (the sidecar put back) merges
// the sidecar a second time: its requests are in the log once.
func TestLimiterSidecarMergedTwice(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	main, side := sidePaths(dir)
	if err := os.WriteFile(main, []byte(`{"version":3,"policies":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	clk := newFakeClock()
	a := NewLimiter(dir, clk)
	for i := range 5 {
		tk, err := a.Acquire(ctx, PolicySearch)
		if err != nil {
			t.Fatal(err)
		}
		observeIpTicket(a, tk, fmt.Sprintf("%d:10:0", i+1), http.StatusOK, "")
		clk.Advance(500 * time.Millisecond)
	}
	wa := a.Wait(PolicySearch)
	backup, err := os.ReadFile(side)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(main); err != nil { // the main file is ours again
		t.Fatal(err)
	}
	w1 := NewLimiter(dir, clk).Wait(PolicySearch)
	if err := os.WriteFile(side, backup, 0o600); err != nil { // the removal "did not happen"
		t.Fatal(err)
	}
	w2 := NewLimiter(dir, clk).Wait(PolicySearch)
	if n := searchRequests(main); n != 5 || w1 != wa || w2 != wa {
		t.Errorf("merged twice: %d requests (want 5), waits %v and %v (want %v)", n, w1, w2, wa)
	}
	if _, err := os.Stat(side); !os.IsNotExist(err) {
		t.Errorf("the sidecar is still there: %v", err)
	}
}

// A sidecar that cannot be read (garbage, another version, no policies) is removed once the main
// file is ours; while the main file is newer it is replaced by a valid one and the main file is
// not touched.
func TestLimiterBrokenSidecar(t *testing.T) {
	ctx := context.Background()
	newer := []byte(`{"version":3,"policies":{}}`)
	for _, c := range []struct{ name, side string }{
		{"garbage", "{not json"}, {"version 3 inside", `{"version":3,"policies":{}}`}, {"no policies", fmt.Sprintf(`{"version":%d}`, limiterStateVersion)},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			main, side := sidePaths(dir)
			if err := os.WriteFile(side, []byte(c.side), 0o600); err != nil {
				t.Fatal(err)
			}
			if w := NewLimiter(dir, newFakeClock()).Wait(PolicySearch); w != 0 {
				t.Errorf("wait %v", w)
			}
			if _, err := os.Stat(side); !os.IsNotExist(err) {
				t.Errorf("own main file: the unreadable sidecar is still there (%v)", err)
			}
			if searchRequests(main) != 0 {
				t.Errorf("own main file not written: %d", searchRequests(main))
			}

			dir = t.TempDir()
			main, side = sidePaths(dir)
			if err := os.WriteFile(main, newer, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(side, []byte(c.side), 0o600); err != nil {
				t.Fatal(err)
			}
			a := NewLimiter(dir, newFakeClock())
			tk, err := a.Acquire(ctx, PolicySearch)
			if err != nil {
				t.Fatal(err)
			}
			observeIpTicket(a, tk, "1:10:0", http.StatusOK, "")
			if b, _ := os.ReadFile(main); !bytes.Equal(b, newer) {
				t.Errorf("newer main file written over: %s", b)
			}
			if n := searchRequests(side); n != 1 {
				t.Errorf("newer main file: the sidecar logs %d requests, want 1", n)
			}
		})
	}
}

// A main file whose version is present but not an integer at most ours is a newer file: nothing
// of it is read, it is never written, this build's state goes to the sidecar.
func TestLimiterOddVersionIsNewer(t *testing.T) {
	ctx := context.Background()
	for _, body := range []string{
		`{"version":"3","policies":{}}`, `{"version":3.5,"policies":{}}`, `{"version":{"major":3},"policies":{}}`,
		// Null is present and not an integer.
		`{"version":null,"policies":{}}`,
		// A string "2" is not ours either: its restriction is not read.
		`{"version":"2","policies":{"` + PolicySearch + `":{"restricted_until":"2999-01-01T00:00:00Z"}}}`,
	} {
		dir := t.TempDir()
		main, side := sidePaths(dir)
		if err := os.WriteFile(main, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		a := NewLimiter(dir, newFakeClock())
		if w := a.Wait(PolicySearch); w != 0 {
			t.Errorf("%s: wait %v (read from a newer file)", body, w)
		}
		tk, err := a.Acquire(ctx, PolicySearch)
		if err != nil {
			t.Fatal(err)
		}
		observeIpTicket(a, tk, "1:10:0", http.StatusOK, "")
		if b, _ := os.ReadFile(main); string(b) != body {
			t.Errorf("%s: written over: %s", body, b)
		}
		if n := searchRequests(side); n != 1 {
			t.Errorf("%s: the sidecar logs %d requests, want 1", body, n)
		}
	}
}

func TestProfitHeadroom(t *testing.T) {
	dir, clock := t.TempDir(), newFakeClock()
	scan, interactive := NewLimiter(dir, clock), NewLimiter(dir, clock)
	scan.Reserve = 2
	for range 2 {
		if e := send(scan, t.Context(), PolicySearch); e != nil {
			t.Fatal(e)
		}
	}
	var limit *RateLimitError
	if e := send(scan, t.Context(), PolicySearch); !errors.As(e, &limit) {
		t.Fatal("scan used reserved requests", e)
	}
	for range 2 {
		if e := send(interactive, t.Context(), PolicySearch); e != nil {
			t.Fatal(e)
		}
	}
	if e := send(interactive, t.Context(), PolicySearch); !errors.As(e, &limit) {
		t.Fatal("interactive requests bypassed shared limit", e)
	}
}
