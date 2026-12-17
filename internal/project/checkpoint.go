package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"pricerth/internal/craft"
	"pricerth/internal/parser"
)

// A checkpoint records the last completed horizon. Route prices and the
// in-memory search graph are deliberately recalculated on the next run.
type Checkpoint struct {
	Key   [32]byte
	Steps int
}

func RecoveryKey(league string, item *parser.Item, g craft.GoalSet, e craft.Economics) [32]byte {
	data, _ := json.Marshal([]any{"recovery-v1", league, item, g, e})
	return sha256.Sum256(data)
}
func (s Store) SaveCheckpoint(c Checkpoint) error {
	if s.Dir == "" || c.Steps < 1 || c.Steps >= 96 {
		return errors.New("no further search horizon")
	}
	if e := os.MkdirAll(s.Dir, 0700); e != nil {
		return e
	}
	path := filepath.Join(s.Dir, "recovery.json")
	return withDataLock(path, func() error { return saveLocal(path, c) })
}
func (s Store) NextHorizon(key [32]byte) (int, error) {
	if s.Dir == "" {
		return 0, errors.New("no project directory")
	}
	data, err := os.ReadFile(filepath.Join(s.Dir, "recovery.json"))
	var c Checkpoint
	if err != nil || len(data) > 1024 || !strictJSON(data, &c) || c.Key != key || c.Steps < 1 || c.Steps >= 96 {
		return 0, errors.New("no matching checkpoint for this item, league, budget and goals")
	}
	for _, n := range []int{6, 12, 24, 48, 96} {
		if n > c.Steps {
			return n, nil
		}
	}
	return 0, errors.New("no further search horizon")
}

// This replaceable working file has no item text, names, quotes or trade IDs.
type resumeFile struct {
	Key    [32]byte
	Steps  int
	Work   craft.SearchWork
	Digest [32]byte
}

func (s Store) SearchJournal(key [32]byte, steps int) *craft.SearchJournal {
	if s.Dir == "" {
		return nil
	}
	path := filepath.Join(s.Dir, "search-work.json")
	j := &craft.SearchJournal{}
	if data, err := readLimited(path, 13<<20); err == nil {
		var d resumeFile
		if strictJSON(data, &d) && d.Key == key && d.Steps == steps && d.Digest == checksum(d.Work) {
			j.Saved = d.Work
		}
	}
	j.Save = func(w craft.SearchWork) error { return saveLocal(path, resumeFile{key, steps, w, checksum(w)}) }
	return j
}
