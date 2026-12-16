package trade

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"pricerth/internal/filelock"
	"slices"
	"time"
)

// fileStore persists limiterState in <dir>/ratelimit.json. Every update holds an
// exclusive flock on <dir>/ratelimit.lock for its read-modify-write and writes
// the new state with an atomic rename, so concurrent pricerth processes see a
// consistent request log.
//
// While ratelimit.json is of a newer format than this build's, it is read for what has a stable
// name and never written, renamed or removed; this build's state goes to the sidecar
// ratelimit.v{N}.json (N = limiterStateVersion) under the same lock, so its processes still see
// each other's requests and lock-outs. Once ratelimit.json is ours again (or gone), the sidecar
// is merged into it and removed.
type fileStore struct {
	path     string
	sidePath string
	lockPath string
}

func newFileStore(dir string) *fileStore {
	return &fileStore{
		path:     filepath.Join(dir, "ratelimit.json"),
		sidePath: filepath.Join(dir, fmt.Sprintf("ratelimit.v%d.json", limiterStateVersion)),
		lockPath: filepath.Join(dir, "ratelimit.lock"),
	}
}

func (s *fileStore) update(fn func(*limiterState)) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	lf, err := os.OpenFile(s.lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := filelock.Exclusive(lf); err != nil {
		return err
	}
	defer filelock.Unlock(lf) //nolint:errcheck

	st, newer := s.load()
	side, hasSide, sideFile := s.loadSide()
	if newer != nil {
		side.adopt(newer)
		fn(side)
		return writeState(s.sidePath, side)
	}
	if hasSide {
		st.merge(side)
	}
	fn(st)
	if err := writeState(s.path, st); err != nil {
		return err
	}
	if sideFile {
		// Merged, or unreadable. Merging again is harmless (requests by id, the later of the
		// rest), so a sidecar that cannot be removed is no error.
		_ = os.Remove(s.sidePath)
	}
	return nil
}

// loadSide reads the sidecar: this build's state while the main file was
// newer; a fresh state and false when there is none (a corrupt sidecar or
// one of another version counts as none). exists reports whether there is
// a sidecar file, readable or not.
func (s *fileStore) loadSide() (st *limiterState, ok, exists bool) {
	b, err := os.ReadFile(s.sidePath)
	if err != nil {
		return newLimiterState(), false, !errors.Is(err, os.ErrNotExist)
	}
	st = newLimiterState()
	if json.Unmarshal(b, st) != nil || st.Policies == nil || st.Version != limiterStateVersion {
		return newLimiterState(), false, true
	}
	return st, true, true
}

// load reads the state; a missing or corrupt file, or one of an unknown older
// version, yields a fresh state. A version-1 file (the previous build) is
// migrated. A file of a newer version is not this build's to write: load
// returns what of it has a stable name as newer (readNewer), st nil. A file
// whose "version" is there but not an integer is newer too, and nothing of
// it is read (newer is a fresh state).
func (s *fileStore) load() (st, newer *limiterState) {
	b, err := os.ReadFile(s.path)
	if err != nil {
		return newLimiterState(), nil
	}
	var head map[string]json.RawMessage
	if json.Unmarshal(b, &head) == nil {
		if raw, has := head["version"]; has {
			var v int
			switch {
			case json.Unmarshal(raw, &v) != nil, string(bytes.TrimSpace(raw)) == "null":
				// A version that is not an integer (null included: it would decode as 0) is no
				// version of ours: a newer format, of which nothing is read.
				return nil, newLimiterState()
			case v > limiterStateVersion:
				return nil, readNewer(b)
			}
		}
	}
	st = newLimiterState()
	if err := json.Unmarshal(b, st); err != nil || st.Policies == nil {
		return newLimiterState(), nil
	}
	switch st.Version {
	case limiterStateVersion:
		return st, nil
	case 1:
		if migrateV1(st, b) {
			return st, nil
		}
	}
	return newLimiterState(), nil
}

// readNewer reads from a state file of a newer format what has kept its
// name, each part only when it parses: per policy restricted_until, the
// rules, and each rule's observation (time and state). An observation's
// hits all count as foreign: the newer build's own requests are not in our
// log.
func readNewer(b []byte) *limiterState {
	st := newLimiterState()
	var f struct {
		Policies map[string]json.RawMessage `json:"policies"`
	}
	if json.Unmarshal(b, &f) != nil {
		return st
	}
	for name, raw := range f.Policies {
		// Each field on its own: a part whose shape changed is skipped, the others are kept.
		var x map[string]json.RawMessage
		if json.Unmarshal(raw, &x) != nil {
			continue
		}
		var rules, observed map[string]json.RawMessage
		_ = json.Unmarshal(x["rules"], &rules)
		_ = json.Unmarshal(x["observed"], &observed)
		p := &policyState{Name: name, Rules: map[string]string{}, Observed: map[string]observation{}}
		var until time.Time
		if json.Unmarshal(x["restricted_until"], &until) == nil {
			p.RestrictedUntil = until
		}
		for rule, v := range rules {
			var r string
			if json.Unmarshal(v, &r) == nil {
				if _, err := ParseRules(r); err == nil {
					p.Rules[rule] = r
				}
			}
		}
		for rule, v := range observed {
			var o struct {
				At    time.Time `json:"at"`
				State string    `json:"state"`
			}
			if json.Unmarshal(v, &o) != nil || o.At.IsZero() {
				continue
			}
			states, err := ParseStates(o.State)
			if err != nil {
				continue
			}
			obs := observation{At: o.At, State: o.State, Extra: make([]int, len(states))}
			for i, w := range states {
				obs.Extra[i] = w.Hits
			}
			p.Observed[rule] = obs
		}
		st.Policies[name] = p
	}
	return st
}

// adopt takes into s (this process's own state) what newer (a newer build's
// file, readNewer) knows: the later restriction; a rule unless s observed it
// itself more recently (the built-in defaults are not observations); each
// rule's later observation. s's requests stay.
func (s *limiterState) adopt(newer *limiterState) {
	for name, np := range newer.Policies {
		p := s.policy(name)
		if np.RestrictedUntil.After(p.RestrictedUntil) {
			p.RestrictedUntil = np.RestrictedUntil
		}
		if p.Rules == nil {
			p.Rules = map[string]string{}
		}
		for rule, r := range np.Rules {
			mine, seen := p.Observed[rule]
			theirs, theySaw := np.Observed[rule]
			if !seen || theySaw && theirs.At.After(mine.At) {
				p.Rules[rule] = r
			}
		}
		if p.Observed == nil {
			p.Observed = map[string]observation{}
		}
		for rule, o := range np.Observed {
			if mine, ok := p.Observed[rule]; !ok || o.At.After(mine.At) {
				p.Observed[rule] = o
			}
		}
	}
}

// merge takes into s (the main file's state) the sidecar's (side, this
// build's state while the main file was newer): its requests not in s's log
// (by id), oldest first, and what adopt takes (the later restriction, rules
// and observations).
func (s *limiterState) merge(side *limiterState) {
	s.adopt(side)
	for name, sp := range side.Policies {
		p := s.policy(name)
		have := map[string]bool{}
		for _, r := range p.Requests {
			if r.ID != "" {
				have[r.ID] = true
			}
		}
		for _, r := range sp.Requests {
			if r.ID == "" || !have[r.ID] {
				p.Requests = append(p.Requests, r)
			}
		}
		slices.SortStableFunc(p.Requests, func(a, b request) int { return a.At.Compare(b.At) })
	}
}

// migrateV1 turns a version-1 state (read into st; its own requests are b's "requests", the
// times they were sent) into the current one: each request is answered at that time; rules,
// observations and restriction stay. A version-1 build reads only "requests", so it does not see
// this build's requests; one build is installed at a time.
func migrateV1(st *limiterState, b []byte) bool {
	var v1 struct {
		Policies map[string]struct {
			Requests []time.Time `json:"requests"`
		} `json:"policies"`
	}
	if err := json.Unmarshal(b, &v1); err != nil {
		return false
	}
	for name, p := range st.Policies {
		if p == nil {
			delete(st.Policies, name)
			continue
		}
		p.Requests = nil
		for _, at := range v1.Policies[name].Requests {
			p.Requests = append(p.Requests, request{At: at, Answered: at})
		}
	}
	st.Version = limiterStateVersion
	return true
}

// writeState writes st to path atomically.
func writeState(path string, st *limiterState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b)
}

// writeFileAtomic writes data to a temp file next to path and renames it.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
