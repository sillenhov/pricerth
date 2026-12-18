package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"pricerth/internal/filelock"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// WorkItem is local to this machine. Only explicit pins, workspaces and
// planner edits are retained. The fingerprint includes the exact rolls.
type WorkItem struct {
	Practice         bool         `json:"-"`
	Review           *WatchOrigin `json:"-"`
	Asks             [2]float64   `json:"-"`
	ID, League, Page string
	Item             *parser.Item
	Quote            price.Amount
	Checked          time.Time
	Favorite         bool
	Draft            *Preset
	Revision         uint64
}

func WorkKey(league string, it *parser.Item) string {
	data, _ := json.Marshal(snapshot(it))
	return itemDigest(league, data)
}

func itemDigest(league string, data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(append(append(data, 0), league...)))
}

const itemLimit = 40

var ErrDraftConflict = errors.New("this draft changed elsewhere. Reopen the item to see the latest version")

func (s Store) Items() ([]WorkItem, error) { return s.items(nil) }
func (s Store) items(edit func(*[]WorkItem) error) ([]WorkItem, error) {
	if s.Dir == "" {
		return nil, errors.New("no project directory configured")
	}
	path := filepath.Join(s.Dir, "workbench.json")
	if edit == nil {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err = filelock.Exclusive(f); err != nil {
		return nil, err
	}
	defer filelock.Unlock(f)
	var list []WorkItem
	b, err := os.ReadFile(path)
	if err == nil {
		if len(b) > 8<<20 || !strictJSON(b, &list) || len(list) > itemLimit {
			return nil, errors.New("cannot read workbench history")
		}
		var stored []struct{ Item json.RawMessage }
		seen := make(map[string]bool, len(list))
		for i := range list {
			w := &list[i]
			if w.Item == nil || !sanitized(w.Item) || w.League == "" || w.Revision == 0 || w.Draft != nil && w.Draft.validate() != nil {
				return nil, errors.New("invalid workbench entry")
			}
			key := WorkKey(w.League, w.Item)
			if w.ID != key {
				// Adding a field to parser.Item can change its serialized
				// zero value. Verify the exact saved snapshot before using
				// the current fingerprint for edits and draft lookups.
				if stored == nil {
					if err := json.Unmarshal(b, &stored); err != nil || len(stored) != len(list) {
						return nil, errors.New("cannot read workbench history")
					}
				}
				if w.ID != itemDigest(w.League, stored[i].Item) {
					return nil, errors.New("invalid workbench entry")
				}
				w.ID = key
			}
			if seen[key] {
				return nil, errors.New("duplicate workbench entry")
			}
			seen[key] = true
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if edit != nil {
		if err = edit(&list); err != nil {
			return nil, err
		}
		if data, e := json.Marshal(list); e != nil || len(data) > 8<<20 {
			return nil, errors.New("workbench history is full")
		}
		err = saveLocal(path, list)
		if err != nil {
			return nil, err
		}
	}
	return list, nil
}

// SaveItem detects stale edits across windows. Favorites survive both
// repricing and eviction. Removing a draft cannot be undone by a stale tab.
func (s Store) SaveItem(w WorkItem) (WorkItem, error) {
	if w.Item == nil || w.League == "" || w.Draft != nil && w.Draft.validate() != nil {
		return w, errors.New("check this item's draft before saving")
	}
	w.Item = snapshot(w.Item)
	w.ID = WorkKey(w.League, w.Item)
	_, err := s.items(func(list *[]WorkItem) error {
		xs := *list
		i := slices.IndexFunc(xs, func(x WorkItem) bool { return x.ID == w.ID })
		if i >= 0 {
			if xs[i].Revision != w.Revision {
				return ErrDraftConflict
			}
			w.Favorite = xs[i].Favorite
			xs = slices.Delete(xs, i, i+1)
		} else if w.Revision != 0 {
			return ErrDraftConflict
		}
		if len(xs) == itemLimit {
			for i = len(xs) - 1; i >= 0; i-- {
				if !xs[i].Favorite && xs[i].Draft == nil {
					break
				}
			}
			if i < 0 {
				return errors.New("remove an old favorite or draft to make room")
			}
			xs = slices.Delete(xs, i, i+1)
		}
		w.Revision++
		*list = append([]WorkItem{w}, xs...)
		return nil
	})
	return w, err
}

func (s Store) EditItem(w WorkItem, remove bool) error {
	_, err := s.items(func(list *[]WorkItem) error {
		for i, x := range *list {
			if x.ID != w.ID {
				continue
			}
			if x.Revision != w.Revision {
				return ErrDraftConflict
			}
			if remove {
				*list = slices.Delete(*list, i, i+1)
			} else {
				(*list)[i].Favorite = !x.Favorite
			}
			return nil
		}
		return ErrDraftConflict
	})
	return err
}
