package trade

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// fileStore persists limiterState in <dir>/ratelimit.json. Every update holds an
// exclusive flock on <dir>/ratelimit.lock for its read-modify-write and writes
// the new state with an atomic rename, so concurrent pricerth processes see a
// consistent request log.
type fileStore struct {
	path     string
	lockPath string
}

func newFileStore(dir string) *fileStore {
	return &fileStore{
		path:     filepath.Join(dir, "ratelimit.json"),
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
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lf.Fd()), syscall.LOCK_UN) //nolint:errcheck

	st := s.load()
	fn(st)
	return s.save(st)
}

// load reads the state; a missing or corrupt file yields a fresh state.
func (s *fileStore) load() *limiterState {
	st := newLimiterState()
	b, err := os.ReadFile(s.path)
	if err != nil {
		return st
	}
	if err := json.Unmarshal(b, st); err != nil || st.Policies == nil {
		return newLimiterState()
	}
	return st
}

func (s *fileStore) save(st *limiterState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, b)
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
