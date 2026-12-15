package trade

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Rate-limit policies of the trade2 API, as named by X-Rate-Limit-Policy.
const (
	PolicySearch   = "trade-search-request-limit"
	PolicyFetch    = "trade-fetch-request-limit"
	PolicyExchange = "trade-exchange-request-limit"
)

// defaultRules seeds each policy before the first response tells us the real
// rules (values observed on 2026-12-13). Headers replace them.
var defaultRules = map[string]map[string]string{
	PolicySearch:   {"Ip": "5:10:60,15:60:300,30:300:1800,600:21600:3600"},
	PolicyFetch:    {"Ip": "12:4:10,16:12:300,50:300:300,1000:21600:1800"},
	PolicyExchange: {"Ip": "5:15:60,10:90:300,30:300:1800"},
}

// DefaultMaxWait is how long Acquire waits for a free slot before failing fast.
const DefaultMaxWait = 3 * time.Second

// Window is one rate-limit window: at most Max requests per Period, or the
// client is locked out for Penalty ("max:period:penalty").
type Window struct {
	Max     int
	Period  time.Duration
	Penalty time.Duration
}

// WindowState is the server's view of one window ("hits:period:restricted").
type WindowState struct {
	Hits       int
	Period     time.Duration
	Restricted time.Duration
}

// ParseRules parses an X-Rate-Limit-{Rule} header value.
func ParseRules(s string) ([]Window, error) {
	triples, err := parseTriples(s)
	if err != nil {
		return nil, err
	}
	out := make([]Window, len(triples))
	for i, t := range triples {
		if t[1] <= 0 {
			return nil, fmt.Errorf("rate limit rule %q: period must be > 0", s)
		}
		out[i] = Window{Max: t[0], Period: secs(t[1]), Penalty: secs(t[2])}
	}
	return out, nil
}

// ParseStates parses an X-Rate-Limit-{Rule}-State header value.
func ParseStates(s string) ([]WindowState, error) {
	triples, err := parseTriples(s)
	if err != nil {
		return nil, err
	}
	out := make([]WindowState, len(triples))
	for i, t := range triples {
		out[i] = WindowState{Hits: t[0], Period: secs(t[1]), Restricted: secs(t[2])}
	}
	return out, nil
}

func parseTriples(s string) ([][3]int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("empty rate limit header")
	}
	var out [][3]int
	for _, part := range strings.Split(s, ",") {
		f := strings.Split(strings.TrimSpace(part), ":")
		if len(f) != 3 {
			return nil, fmt.Errorf("rate limit %q: want a:b:c", part)
		}
		var t [3]int
		for i, x := range f {
			n, err := strconv.Atoi(x)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("rate limit %q: bad number %q", part, x)
			}
			t[i] = n
		}
		out = append(out, t)
	}
	return out, nil
}

func secs(n int) time.Duration { return time.Duration(n) * time.Second }

// Clock abstracts time so tests can use a fake clock.
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Limiter keeps the trade API's rate-limit state per policy and makes callers
// wait (or fail fast) so that no window is exceeded. State is shared between
// pricerth processes through <CacheDir>/ratelimit.json (flock + atomic rename).
type Limiter struct {
	// MaxWait is the longest total wait Acquire accepts; longer waits fail
	// fast with a *RateLimitError. NewLimiter sets DefaultMaxWait.
	MaxWait time.Duration

	clock Clock
	store *fileStore    // nil = in-memory only
	mu    sync.Mutex    // serialises access within this process
	mem   *limiterState // used when store is nil or unusable
}

// NewLimiter returns a limiter persisting to cacheDir/ratelimit.json; an empty
// cacheDir keeps state in memory. clock nil = real time.
func NewLimiter(cacheDir string, clock Clock) *Limiter {
	if clock == nil {
		clock = realClock{}
	}
	l := &Limiter{MaxWait: DefaultMaxWait, clock: clock, mem: newLimiterState()}
	if cacheDir != "" {
		l.store = newFileStore(cacheDir)
	}
	return l
}

// update runs fn on the current state, persisting it if possible.
func (l *Limiter) update(fn func(*limiterState)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store != nil {
		if err := l.store.update(fn); err == nil {
			return
		}
		// Unusable cache dir: fall back to in-memory state for this process.
		l.store = nil
	}
	fn(l.mem)
}

// Wait returns how long a request under policy would have to wait right now.
func (l *Limiter) Wait(policy string) time.Duration {
	var w time.Duration
	l.update(func(s *limiterState) { w = s.wait(policy, l.clock.Now()) })
	return w
}

// CanAcquireNow reports whether a request under policy could go out right now
// without any wait. It reads the shared state like Acquire (under the same
// lock) but reserves nothing, so callers can skip optional requests rather
// than spend budget the next price check needs.
func (l *Limiter) CanAcquireNow(policy string) bool {
	return l.Wait(policy) <= 0
}

// Acquire reserves one request under policy. It sleeps when the needed wait is
// at most MaxWait (in total) and otherwise returns a *RateLimitError saying how
// long to wait. It returns ctx.Err() if ctx ends while sleeping.
func (l *Limiter) Acquire(ctx context.Context, policy string) error {
	var waited time.Duration
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		var w time.Duration
		l.update(func(s *limiterState) {
			now := l.clock.Now()
			w = s.wait(policy, now)
			if w <= 0 {
				s.reserve(policy, now)
			}
		})
		if w <= 0 {
			return nil
		}
		if waited+w > l.MaxWait {
			return &RateLimitError{Policy: policy, Wait: w}
		}
		if err := l.clock.Sleep(ctx, w); err != nil {
			return err
		}
		waited += w
	}
}

// Observe records the rate-limit headers of a response (and a 429's Retry-After).
func (l *Limiter) Observe(policy string, h http.Header, status int) {
	l.update(func(s *limiterState) { s.observe(policy, h, status, l.clock.Now()) })
}

// ---- state ------------------------------------------------------------------

// limiterState is the persisted state of all policies.
type limiterState struct {
	Version  int                     `json:"version"`
	Policies map[string]*policyState `json:"policies"`
}

// policyState is the state of one policy. Rules and observed states are kept
// in their header format ("max:period:penalty", "hits:period:restricted").
type policyState struct {
	Name            string                 `json:"name,omitempty"`
	Rules           map[string]string      `json:"rules"`
	Requests        []time.Time            `json:"requests,omitempty"` // our own requests, oldest first
	Observed        map[string]observation `json:"observed,omitempty"`
	RestrictedUntil time.Time              `json:"restricted_until,omitempty"`
}

// observation is the last X-Rate-Limit-{Rule}-State seen for a rule. Extra[i]
// is how many hits the server counted in window i beyond our own logged
// requests at that moment (other machines, the browser on the same IP).
type observation struct {
	At    time.Time `json:"at"`
	State string    `json:"state"`
	Extra []int     `json:"extra,omitempty"`
}

func newLimiterState() *limiterState {
	return &limiterState{Version: 1, Policies: map[string]*policyState{}}
}

func (s *limiterState) policy(name string) *policyState {
	if s.Policies == nil {
		s.Policies = map[string]*policyState{}
	}
	p := s.Policies[name]
	if p == nil {
		p = &policyState{Rules: map[string]string{}}
		for k, v := range defaultRules[name] {
			p.Rules[k] = v
		}
		s.Policies[name] = p
	}
	if p.Rules == nil {
		p.Rules = map[string]string{}
	}
	return p
}

// windows returns the parsed rules of p by rule name (invalid entries skipped).
func (p *policyState) windows() map[string][]Window {
	out := map[string][]Window{}
	for name, v := range p.Rules {
		if ws, err := ParseRules(v); err == nil {
			out[name] = ws
		}
	}
	return out
}

// maxPeriod is the longest window of p (6 h if unknown).
func (p *policyState) maxPeriod() time.Duration {
	m := time.Duration(0)
	for _, ws := range p.windows() {
		for _, w := range ws {
			if w.Period > m {
				m = w.Period
			}
		}
	}
	if m == 0 {
		m = 6 * time.Hour
	}
	return m
}

// maxPenalty is the longest penalty of p (60 s if unknown).
func (p *policyState) maxPenalty() time.Duration {
	m := time.Duration(0)
	for _, ws := range p.windows() {
		for _, w := range ws {
			if w.Penalty > m {
				m = w.Penalty
			}
		}
	}
	if m == 0 {
		m = time.Minute
	}
	return m
}

// wait computes how long until one more request fits every window of policy,
// keeping one request of headroom per window.
func (s *limiterState) wait(policy string, now time.Time) time.Duration {
	p := s.policy(policy)
	var wait time.Duration
	if p.RestrictedUntil.After(now) {
		wait = p.RestrictedUntil.Sub(now)
	}
	for rule, windows := range p.windows() {
		var states []WindowState
		obs, hasObs := p.Observed[rule]
		if hasObs {
			states, _ = ParseStates(obs.State)
		}
		for _, w := range windows {
			events := p.requestsIn(now.Add(-w.Period), now)
			if hasObs && obs.At.Add(w.Period).After(now) {
				for i, st := range states {
					if st.Period != w.Period || i >= len(obs.Extra) {
						continue
					}
					// Hits we did not send are assumed to have happened at
					// the observation time: the latest they can expire.
					for j := 0; j < obs.Extra[i]; j++ {
						events = append(events, obs.At)
					}
				}
			}
			allowed := w.Max - 1 // safety margin of one request
			if allowed < 1 {
				allowed = 1
			}
			if len(events) >= allowed {
				sort.Slice(events, func(i, j int) bool { return events[i].Before(events[j]) })
				// After events[k] leaves the window, allowed-1 remain and ours fits.
				k := len(events) - allowed
				if d := events[k].Add(w.Period).Sub(now); d > wait {
					wait = d
				}
			}
		}
	}
	return wait
}

// requestsIn returns our requests with from < t <= to.
func (p *policyState) requestsIn(from, to time.Time) []time.Time {
	var out []time.Time
	for _, t := range p.Requests {
		if t.After(from) && !t.After(to) {
			out = append(out, t)
		}
	}
	return out
}

func (s *limiterState) reserve(policy string, now time.Time) {
	p := s.policy(policy)
	p.Requests = append(p.Requests, now)
	s.prune(now)
}

// prune drops requests and observations older than every window.
func (s *limiterState) prune(now time.Time) {
	for _, p := range s.Policies {
		cut := now.Add(-p.maxPeriod())
		kept := p.Requests[:0]
		for _, t := range p.Requests {
			if t.After(cut) {
				kept = append(kept, t)
			}
		}
		p.Requests = kept
		for k, o := range p.Observed {
			if !o.At.After(cut) {
				delete(p.Observed, k)
			}
		}
		if !p.RestrictedUntil.IsZero() && !p.RestrictedUntil.After(now) {
			p.RestrictedUntil = time.Time{}
		}
	}
}

func (s *limiterState) observe(policy string, h http.Header, status int, now time.Time) {
	p := s.policy(policy)
	if name := h.Get("X-Rate-Limit-Policy"); name != "" {
		p.Name = name
	}
	if rulesHdr := h.Get("X-Rate-Limit-Rules"); rulesHdr != "" {
		rules := map[string]string{}
		for _, r := range strings.Split(rulesHdr, ",") {
			r = strings.TrimSpace(r)
			if r == "" {
				continue
			}
			v := h.Get("X-Rate-Limit-" + r)
			if _, err := ParseRules(v); err == nil {
				rules[r] = v
			}
			st := h.Get("X-Rate-Limit-" + r + "-State")
			states, err := ParseStates(st)
			if err != nil {
				continue
			}
			if p.Observed == nil {
				p.Observed = map[string]observation{}
			}
			obs := observation{At: now, State: st, Extra: make([]int, len(states))}
			for i, ws := range states {
				obs.Extra[i] = max(0, ws.Hits-len(p.requestsIn(now.Add(-ws.Period), now)))
				if ws.Restricted > 0 {
					p.restrictUntil(now.Add(ws.Restricted))
				}
			}
			p.Observed[r] = obs
		}
		if len(rules) > 0 {
			p.Rules = rules
		}
	}
	if status == http.StatusTooManyRequests {
		d := parseRetryAfter(h.Get("Retry-After"), now)
		if d <= 0 {
			d = p.maxPenalty()
		}
		p.restrictUntil(now.Add(d))
	}
	s.prune(now)
}

func (p *policyState) restrictUntil(t time.Time) {
	if t.After(p.RestrictedUntil) {
		p.RestrictedUntil = t
	}
}

// parseRetryAfter parses delta-seconds or an HTTP date.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		return secs(n)
	}
	if t, err := http.ParseTime(v); err == nil {
		return t.Sub(now)
	}
	return 0
}
