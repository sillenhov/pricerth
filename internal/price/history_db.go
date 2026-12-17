package price

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
	"pricerth/internal/filelock"
)

const (
	historyFile        = "history-v2.db"
	legacyHistory      = "history-v1.json"
	historyLimit       = 16384
	DefaultHistoryDays = 30
)

type HistoryStats struct {
	Estimates, Searches int
	Oldest, Newest      time.Time
	Bytes               int64
}

func historyDays(n int) int {
	if n < 1 || n > 365 {
		return DefaultHistoryDays
	}
	return n
}

// All file operations share the old history lock, including the migration
// and deletion paths. Release the database between checks and across windows.
func historyLock(dir string, fn func() error) error {
	if dir == "" {
		return fmt.Errorf("no local data directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, legacyHistory+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = filelock.Exclusive(f); err != nil {
		return err
	}
	defer filelock.Unlock(f)
	return fn()
}

func historyDB(dir string, write bool, fn func(*bolt.Bucket) error) error {
	return historyLock(dir, func() error {
		name := filepath.Join(dir, historyFile)
		legacy := filepath.Join(dir, legacyHistory)
		data, err := os.ReadFile(legacy)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if !write && len(data) == 0 {
			if _, err := os.Stat(name); os.IsNotExist(err) {
				return nil
			}
		}
		var old []observation
		if len(data) > 0 {
			if err = json.Unmarshal(data, &old); err != nil {
				return fmt.Errorf("cannot import the previous price history")
			}
		}
		db, err := bolt.Open(name, 0600, &bolt.Options{Timeout: time.Second})
		if err != nil {
			return err
		}
		defer db.Close()
		points := []byte("prices")
		if len(data) > 0 {
			// Only delete the legacy file after a durable commit. Replaying a
			// migration after an interruption overwrites identical timestamp keys.
			if err = db.Update(func(tx *bolt.Tx) error {
				b, e := tx.CreateBucketIfNotExists(points)
				if e != nil {
					return e
				}
				for _, v := range old {
					if v.Time > 0 && validPrice(v.Divine) {
						if e := putPoint(b, v); e != nil {
							return e
						}
					}
				}
				return nil
			}); err != nil {
				return err
			}
			if err = os.Remove(legacy); err != nil {
				return err
			}
		}
		if write {
			return db.Update(func(tx *bolt.Tx) error {
				b, err := tx.CreateBucketIfNotExists(points)
				if err != nil {
					return err
				}
				return fn(b)
			})
		}
		return db.View(func(tx *bolt.Tx) error {
			if b := tx.Bucket(points); b != nil {
				return fn(b)
			}
			return nil
		})
	})
}

// Chronological keys support range scans and oldest-first eviction.
// Store only a 128-bit fingerprint, UTC time, per-unit price and seller
// count. A nonzero count denotes the median of an independent search.
func putPoint(b *bolt.Bucket, v observation) error {
	id, err := hex.DecodeString(v.Key)
	if err != nil || len(id) != 16 || !validPrice(v.Divine) || v.Time <= 0 {
		return fmt.Errorf("invalid history sample")
	}
	k := binary.BigEndian.AppendUint64(nil, uint64(v.Time))
	k = append(k, id...)
	value := binary.BigEndian.AppendUint64(nil, math.Float64bits(v.Divine))
	value = binary.BigEndian.AppendUint32(value, uint32(v.Sellers))
	if v.Search != "" {
		query, err := hex.DecodeString(v.Search)
		if err != nil || len(query) != 16 {
			return fmt.Errorf("invalid history search key")
		}
		value = append(value, query...)
	}
	return b.Put(k, value)
}

func unpackPoint(k, v []byte) (observation, error) {
	if len(k) != 24 || (len(v) != 12 && len(v) != 28) {
		return observation{}, fmt.Errorf("invalid price history data")
	}
	o := observation{Time: int64(binary.BigEndian.Uint64(k)), Key: hex.EncodeToString(k[8:]), Divine: math.Float64frombits(binary.BigEndian.Uint64(v)), Sellers: int(binary.BigEndian.Uint32(v[8:]))}
	if len(v) == 28 {
		o.Search = hex.EncodeToString(v[12:])
	}
	if o.Time <= 0 || !validPrice(o.Divine) {
		return observation{}, fmt.Errorf("invalid price history data")
	}
	return o, nil
}

func scanPoints(b *bolt.Bucket, since int64, visit func(observation)) error {
	cursor := b.Cursor()
	for k, v := cursor.Last(); k != nil; k, v = cursor.Prev() {
		o, err := unpackPoint(k, v)
		if err != nil {
			return err
		}
		if o.Time < since {
			break
		}
		visit(o)
	}
	return nil
}

func prunePoints(b *bolt.Bucket, cutoff int64) (int, error) {
	n := 0
	cursor := b.Cursor()
	// Statistics reflect committed pages and omit this transaction's inserts.
	excess := -historyLimit
	for k, _ := cursor.First(); k != nil; k, _ = cursor.Next() {
		excess++
	}
	for k, v := cursor.First(); k != nil; k, v = cursor.First() {
		o, err := unpackPoint(k, v)
		if err != nil {
			return n, err
		}
		if n >= excess && o.Time >= cutoff {
			break
		}
		if err = cursor.Delete(); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func HistoryUsage(dir string) (HistoryStats, error) {
	var s HistoryStats
	err := historyDB(dir, false, func(b *bolt.Bucket) error {
		if info, err := os.Stat(filepath.Join(dir, historyFile)); err == nil {
			s.Bytes = info.Size()
		}
		return scanPoints(b, 0, func(o observation) {
			if o.Sellers > 0 {
				s.Searches++
			} else {
				s.Estimates++
			}
			s.Oldest = time.Unix(o.Time, 0)
			if s.Newest.IsZero() {
				s.Newest = s.Oldest
			}
		})
	})
	return s, err
}

func PruneHistory(dir string, before time.Time) (int, error) {
	n := 0
	if before.IsZero() {
		return 0, fmt.Errorf("select a cutoff first")
	}
	err := historyDB(dir, true, func(b *bolt.Bucket) error {
		var err error
		n, err = prunePoints(b, before.Unix())
		return err
	})
	return n, err
}

func ClearHistory(dir string) error {
	return historyLock(dir, func() error {
		for _, name := range []string{legacyHistory, historyFile} {
			path := filepath.Join(dir, name)
			info, err := os.Lstat(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("unexpected price history file type")
			}
			if err = os.Remove(path); err != nil {
				return err
			}
		}
		return nil
	})
}

// SearchCache operates only on the current version's hashed trade results.
// Rate limits, source data, authentication and saved projects are separate.
func SearchCache(dir string, remove bool) (count int, bytes int64, err error) {
	if dir == "" {
		return 0, 0, fmt.Errorf("no cache directory")
	}
	path := filepath.Join(dir, "results")
	entries, err := os.ReadDir(path)
	if os.IsNotExist(err) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	for _, f := range entries {
		name := f.Name()
		if len(name) != len(resultFilePrefix())+32+5 || !strings.HasPrefix(name, resultFilePrefix()) || !strings.HasSuffix(name, ".json") {
			continue
		}
		if _, e := hex.DecodeString(name[len(resultFilePrefix()) : len(name)-5]); e != nil {
			continue
		}
		info, e := f.Info()
		if e != nil || !info.Mode().IsRegular() {
			continue
		}
		if remove {
			if e = os.Remove(filepath.Join(path, name)); e != nil && !os.IsNotExist(e) {
				return count, bytes, e
			}
		}
		count++
		bytes += info.Size()
	}
	return count, bytes, nil
}
