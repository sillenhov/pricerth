package trade

import (
	"context"
	"errors"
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

func TestLimiterSafetyMarginFailsFast(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	ctx := context.Background()
	// search: 5 per 10 s, safety margin of one → 4 allowed back to back.
	for i := 0; i < 4; i++ {
		if err := l.Acquire(ctx, PolicySearch); err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
	}
	err := l.Acquire(ctx, PolicySearch)
	var rl *RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("5th acquire: want RateLimitError, got %v", err)
	}
	if rl.Wait != 10*time.Second {
		t.Errorf("wait = %v, want 10s", rl.Wait)
	}
	if rl.Policy != PolicySearch {
		t.Errorf("policy = %q", rl.Policy)
	}
	if len(clk.slept) != 0 {
		t.Errorf("should not sleep for a long wait, slept %v", clk.slept)
	}
	// Once the window has passed, requests go through again.
	clk.Advance(10 * time.Second)
	if err := l.Acquire(ctx, PolicySearch); err != nil {
		t.Fatalf("after window: %v", err)
	}
}

func TestLimiterShortWaitSleeps(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter(t.TempDir(), clk)
	ctx := context.Background()
	// fetch: 12 per 4 s → 11 allowed.
	for i := 0; i < 11; i++ {
		if err := l.Acquire(ctx, PolicyFetch); err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
	}
	clk.Advance(1500 * time.Millisecond)
	if err := l.Acquire(ctx, PolicyFetch); err != nil {
		t.Fatalf("12th acquire should wait and succeed: %v", err)
	}
	if len(clk.slept) != 1 || clk.slept[0] != 2500*time.Millisecond {
		t.Fatalf("slept %v, want [2.5s]", clk.slept)
	}
}

func TestLimiterSleepRespectsContext(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	for i := 0; i < 11; i++ {
		if err := l.Acquire(context.Background(), PolicyFetch); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	clk.Advance(2 * time.Second)
	if err := l.Acquire(ctx, PolicyFetch); !errors.Is(err, context.Canceled) {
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
	if err := l.Acquire(ctx, PolicySearch); err != nil {
		t.Fatal(err)
	}
	// The server saw 4 hits in the 10 s window (e.g. the user also searched in a browser).
	l.Observe(PolicySearch, hdr(
		"X-Rate-Limit-Policy", "trade-search-request-limit",
		"X-Rate-Limit-Rules", "Ip",
		"X-Rate-Limit-Ip", "5:10:60,15:60:300,30:300:1800",
		"X-Rate-Limit-Ip-State", "4:10:0,4:60:0,4:300:0",
	), http.StatusOK)
	clk.Advance(2 * time.Second)
	if w := l.Wait(PolicySearch); w != 8*time.Second {
		t.Fatalf("wait = %v, want 8s (observed hits expire 10 s after the observation)", w)
	}
	var rl *RateLimitError
	if err := l.Acquire(ctx, PolicySearch); !errors.As(err, &rl) {
		t.Fatalf("want RateLimitError, got %v", err)
	}
}

func TestLimiterRulesFromHeaders(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	l.Observe(PolicyExchange, hdr(
		"X-Rate-Limit-Rules", "Ip,Account",
		"X-Rate-Limit-Ip", "5:15:60",
		"X-Rate-Limit-Ip-State", "0:15:0",
		"X-Rate-Limit-Account", "2:10:60",
		"X-Rate-Limit-Account-State", "0:10:0",
	), http.StatusOK)
	ctx := context.Background()
	// Account allows 2 per 10 s → 1 with the safety margin.
	if err := l.Acquire(ctx, PolicyExchange); err != nil {
		t.Fatal(err)
	}
	if w := l.Wait(PolicyExchange); w != 10*time.Second {
		t.Fatalf("wait = %v, want 10s from the Account rule", w)
	}
}

func TestLimiterRestrictedState(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	l.Observe(PolicySearch, hdr(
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
	l.Observe(PolicySearch, hdr("Retry-After", "382"), http.StatusTooManyRequests)
	err := l.Acquire(context.Background(), PolicySearch)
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
	if err := l.Acquire(context.Background(), PolicySearch); err != nil {
		t.Fatalf("after Retry-After: %v", err)
	}
}

func TestLimiter429WithoutRetryAfterUsesPenalty(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	l.Observe(PolicyExchange, http.Header{}, http.StatusTooManyRequests)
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
		if err := a.Acquire(ctx, PolicySearch); err != nil {
			t.Fatal(err)
		}
		if err := b.Acquire(ctx, PolicySearch); err != nil {
			t.Fatal(err)
		}
	}
	var rl *RateLimitError
	if err := b.Acquire(ctx, PolicySearch); !errors.As(err, &rl) {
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
			if l.Acquire(context.Background(), PolicySearch) == nil {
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
	if err := l.Acquire(context.Background(), PolicySearch); err != nil {
		t.Fatal(err)
	}
}

func TestLimiterPrunesOldRequests(t *testing.T) {
	clk := newFakeClock()
	l := NewLimiter("", clk)
	ctx := context.Background()
	for i := 0; i < 4; i++ {
		if err := l.Acquire(ctx, PolicySearch); err != nil {
			t.Fatal(err)
		}
	}
	clk.Advance(7 * time.Hour) // longer than the longest window (6 h)
	if err := l.Acquire(ctx, PolicySearch); err != nil {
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
		if err := a.Acquire(ctx, PolicySearch); err != nil {
			t.Fatalf("acquire %d: %v", i, err)
		}
	}
	if !b.CanAcquireNow(PolicySearch) {
		t.Fatal("one slot left: want true")
	}
	if err := a.Acquire(ctx, PolicySearch); err != nil {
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
	l.Observe(PolicySearch, h, http.StatusTooManyRequests)
	// A 2 s wait is short enough for Acquire to sleep through, but it is not "now".
	if l.CanAcquireNow(PolicySearch) {
		t.Fatal("within Retry-After: want false")
	}
	clk.Advance(2 * time.Second)
	if !l.CanAcquireNow(PolicySearch) {
		t.Fatal("after Retry-After: want true")
	}
}
