package trade

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

// Limiter headroom (spec 2026-12-15-hard-stat-fallback-design.md section 3,
// revision 3).
const (
	// LimiterPad lengthens every wait computed from a window: our clock
	// stamps a request when it is sent, the server counts it when it arrives.
	// (A Retry-After or "restricted" lock-out is not padded.)
	LimiterPad = 400 * time.Millisecond
	// fullCountAge: a window is used to its full count while the newest
	// observation of its rule is at most this old and showed no hits that
	// were not ours; otherwise one request of headroom stays.
	fullCountAge = 60 * time.Second
	// maxInFlight: a request without an answer this long after it was sent (its process died)
	// counts as answered then; until then it counts as sent now.
	maxInFlight = 60 * time.Second
)

// Ticket is one request Acquire reserved. Observe takes it with the response
// (or with no headers when there was none): the request then counts from that
// moment, the latest the server can have counted it. A Ticket with no ID
// stands for no request of ours (an observation alone).
type Ticket struct {
	Policy string
	ID     string
}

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
	// Reserve leaves capacity for interactive price checks during longer scans.
	Reserve int
	// MaxWait is the longest total wait Acquire accepts; longer waits fail
	// fast with a *RateLimitError. NewLimiter sets DefaultMaxWait.
	MaxWait time.Duration

	clock Clock
	store *fileStore    // nil = in-memory only
	mu    sync.Mutex    // serialises access within this process
	mem   *limiterState // used when store is nil or unusable
	// storeErr is why the state went to memory (the store could not be
	// written); nil while it is saved or was never meant to be.
	storeErr error
}

// StoreError is why the limiter's state is no longer saved to the cache directory, so checks in
// other processes do not see this one's requests; nil when it is saved (or there is no cache
// directory).
func (l *Limiter) StoreError() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.storeErr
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
		err := l.store.update(fn)
		if err == nil {
			return
		}
		// Unusable cache dir: fall back to in-memory state for this process,
		// and keep why (StoreError).
		l.store, l.storeErr = nil, err
	}
	fn(l.mem)
}

// Wait returns how long a request under policy would have to wait right now.
func (l *Limiter) Wait(policy string) time.Duration {
	var w time.Duration
	l.update(func(s *limiterState) { w = s.waitWithReserve(policy, l.clock.Now(), l.Reserve) })
	return w
}

// Now is the time on the limiter's clock.
func (l *Limiter) Now() time.Time { return l.clock.Now() }

// Sleep waits d on the limiter's clock; it returns ctx.Err() if ctx ends first.
// Callers that wait for Wait(policy) themselves (longer than MaxWait) use it.
func (l *Limiter) Sleep(ctx context.Context, d time.Duration) error {
	return l.clock.Sleep(ctx, d)
}

// CanAcquireNow reports whether a request under policy could go out right now
// without any wait. It reads the shared state like Acquire (under the same
// lock) but reserves nothing, so callers can skip optional requests rather
// than spend budget the next price check needs.
func (l *Limiter) CanAcquireNow(policy string) bool {
	return l.Wait(policy) <= 0
}

// canFetchPair checks whether the second page would fit with the first in
// flight. Under pressure, fetch the cheaper page first. Both requests still
// need their own Acquire, including when another process uses the same quota.
func (l *Limiter) canFetchPair() bool {
	if l == nil {
		return true
	}
	var ready bool
	l.update(func(s *limiterState) {
		now := l.clock.Now()
		p := s.policy(PolicyFetch)
		log := p.Requests
		p.Requests = append(log, request{At: now})
		ready = s.waitWithReserve(PolicyFetch, now, l.Reserve) <= 0
		p.Requests = log
	})
	return ready
}

// Acquire reserves one request under policy and returns its ticket for
// Observe. It sleeps when the needed wait is at most MaxWait (in total) and
// otherwise returns a *RateLimitError saying how long to wait. It returns
// ctx.Err() if ctx ends while sleeping.
func (l *Limiter) Acquire(ctx context.Context, policy string) (Ticket, error) {
	var waited time.Duration
	for {
		if err := ctx.Err(); err != nil {
			return Ticket{}, err
		}
		var w time.Duration
		t := Ticket{Policy: policy, ID: newTicketID()}
		l.update(func(s *limiterState) {
			now := l.clock.Now()
			w = s.waitWithReserve(policy, now, l.Reserve)
			if w <= 0 {
				s.reserve(policy, t.ID, now)
			}
		})
		if w <= 0 {
			return t, nil
		}
		if waited+w > l.MaxWait {
			return Ticket{}, &RateLimitError{Policy: policy, Wait: w}
		}
		if err := l.clock.Sleep(ctx, w); err != nil {
			return Ticket{}, err
		}
		waited += w
	}
}

// newTicketID is a request id unique across processes.
func newTicketID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Observe records the answer to t's request: it counts from now on, and the
// rate-limit headers of the response (and a 429's Retry-After) are recorded.
// h nil: the request got no response.
func (l *Limiter) Observe(t Ticket, h http.Header, status int) {
	l.update(func(s *limiterState) { s.observe(t, h, status, l.clock.Now()) })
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
	Name  string            `json:"name,omitempty"`
	Rules map[string]string `json:"rules"`
	// Requests is the log of our own requests, oldest first.
	Requests        []request              `json:"log,omitempty"`
	Observed        map[string]observation `json:"observed,omitempty"`
	RestrictedUntil time.Time              `json:"restricted_until,omitempty"`
}

// request is one of our requests: sent at At, answered at Answered (zero
// while in flight).
type request struct {
	ID       string    `json:"id,omitempty"`
	At       time.Time `json:"at"`
	Answered time.Time `json:"answered,omitzero"`
}

// counted is when r counts for the waits: its answer (the latest the server
// can have counted it); while in flight, now (it may arrive any moment), at
// most maxInFlight after it was sent.
func (r request) counted(now time.Time) time.Time {
	if !r.Answered.IsZero() {
		return r.Answered
	}
	if limit := r.At.Add(maxInFlight); now.After(limit) {
		return limit
	}
	return now
}

// observation is the last X-Rate-Limit-{Rule}-State seen for a rule. Extra[i]
// is how many hits the server counted in window i beyond our own logged
// requests at that moment (other machines, the browser on the same IP).
type observation struct {
	At    time.Time `json:"at"`
	State string    `json:"state"`
	Extra []int     `json:"extra,omitempty"`
}

// limiterStateVersion is the state file's format: 2 logs requests with their answers (version 1
// is migrated on load; a newer version is read for its stable parts and never written, this
// build's state then going to the sidecar ratelimit.v2.json; others are dropped).
const limiterStateVersion = 2

func newLimiterState() *limiterState {
	return &limiterState{Version: limiterStateVersion, Policies: map[string]*policyState{}}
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

// waitWithReserve computes how long until one more request fits every window of policy.
// A window is used to its full count when the newest observation of its rule
// is at most fullCountAge old and counted no hits beyond ours in that window;
// otherwise one request of headroom stays. A wait computed from a window is
// LimiterPad longer.
func (s *limiterState) waitWithReserve(policy string, now time.Time, reserve int) time.Duration {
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
			events := p.countedIn(now.Add(-w.Period), now)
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
			if hasObs && !now.After(obs.At.Add(fullCountAge)) && noForeignHits(states, obs.Extra, w.Period) {
				allowed = w.Max
			}
			allowed = max(1, allowed-max(0, reserve))
			if len(events) >= allowed {
				sort.Slice(events, func(i, j int) bool { return events[i].Before(events[j]) })
				// After events[k] leaves the window, allowed-1 remain and ours fits.
				k := len(events) - allowed
				if d := events[k].Add(w.Period).Sub(now) + LimiterPad; d > wait {
					wait = d
				}
			}
		}
	}
	return wait
}

// noForeignHits reports whether an observation's states have a window of
// period whose hits were all ours (Extra 0).
func noForeignHits(states []WindowState, extra []int, period time.Duration) bool {
	for i, st := range states {
		if st.Period == period && i < len(extra) {
			return extra[i] == 0
		}
	}
	return false
}

// countedIn returns when our requests count (request.counted) for those
// counted with from < t <= now.
func (p *policyState) countedIn(from, now time.Time) []time.Time {
	var out []time.Time
	for _, r := range p.Requests {
		if t := r.counted(now); t.After(from) && !t.After(now) {
			out = append(out, t)
		}
	}
	return out
}

// A successful request counts in its own response header even when its
// round trip exceeds the window. It is also in our log at response time.
// Only subtract other requests sent within the window and answered before
// this one started. Overlapping requests can arrive in either order.
func (p *policyState) answeredIn(from, to time.Time, id string, success bool) int {
	sent := to
	if id != "" {
		for _, r := range p.Requests {
			if r.ID == id {
				sent = r.At
			}
		}
	}
	n := 0
	for _, r := range p.Requests {
		mine := id != "" && r.ID == id
		before := !r.Answered.IsZero() && !r.Answered.After(sent)
		at := r.At
		if mine && success {
			at = to
		}
		if (mine || before) && at.After(from) && !at.After(to) {
			n++
		}
	}
	return n
}

func (s *limiterState) reserve(policy, id string, now time.Time) {
	p := s.policy(policy)
	p.Requests = append(p.Requests, request{ID: id, At: now})
	s.prune(now)
}

// prune drops requests and observations older than every window.
func (s *limiterState) prune(now time.Time) {
	for _, p := range s.Policies {
		cut := now.Add(-p.maxPeriod())
		kept := p.Requests[:0]
		for _, r := range p.Requests {
			if r.counted(now).After(cut) {
				kept = append(kept, r)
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

func (s *limiterState) observe(t Ticket, h http.Header, status int, now time.Time) {
	p := s.policy(t.Policy)
	if h == nil {
		h = http.Header{}
	}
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
				ours := p.answeredIn(now.Add(-ws.Period), now, t.ID, status == http.StatusOK)
				obs.Extra[i] = max(0, ws.Hits-ours)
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
	// The request counts from its answer from now on.
	for i := range p.Requests {
		if t.ID != "" && p.Requests[i].ID == t.ID && p.Requests[i].Answered.IsZero() {
			p.Requests[i].Answered = now
		}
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
