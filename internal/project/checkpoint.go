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
