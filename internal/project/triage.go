package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"pricerth/internal/filelock"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

const queueFile = "appraisals.json"
const QueueLimit = 100

var Tags = [4]string{"Sell", "Craft", "Keep", "Discard"}

type Appraisal struct {
	Basis           price.Basis
	EstimatedAt     time.Time
	ID, League, Tag string
	Item            *parser.Item
	Price           price.Amount
	Confidence      price.Confidence
	Bound           price.BoundKind
	Checked         time.Time
	Warn            bool
}

func (q Appraisal) valid() bool {
	return q.Item != nil && q.Item.Class != "" && q.League != "" && libraryLabel(q.League) && q.Item.Raw == "" && q.Item.Note == nil && len(q.Item.Dropped) == 0 && q.ID == WorkKey(q.League, q.Item) && money(q.Price.Value) && !q.Checked.IsZero() && (q.Tag == "" || slices.Contains(Tags[:], q.Tag))
}
func withDataLock(path string, fn func() error) error {
	f, e := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if e = filelock.Exclusive(f); e != nil {
		return e
	}
	defer filelock.Unlock(f)
	return fn()
}
func (s Store) queue(edit func([]Appraisal) ([]Appraisal, error)) ([]Appraisal, error) {
	if s.Dir == "" {
		return nil, errors.New("no project directory")
	}
	if err := os.MkdirAll(s.Dir, 0700); err != nil {
		return nil, err
	}
	path := filepath.Join(s.Dir, queueFile)
	var list []Appraisal
	e := withDataLock(path, func() error {
		b, e := os.ReadFile(path)
		if e == nil {
			if len(b) > 16<<20 || !strictJSON(b, &list) || len(list) > QueueLimit {
				return errors.New("unreadable appraisal queue")
			}
			seen := map[string]bool{}
			for _, q := range list {
				if !q.valid() || seen[q.ID] {
					return errors.New("invalid appraisal")
				}
				seen[q.ID] = true
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		if edit == nil {
			return nil
		}
		list, e = edit(list)
		if e != nil {
			return e
		}
		return saveLocal(path, list)
	})
	return list, e
}
func (s Store) Appraisals() ([]Appraisal, error) { return s.queue(nil) }
