package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"pricerth/internal/filelock"
)

func saveLocal(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".store-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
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

// ProfitScanPath is a single local cache entry, independent of projects
// and their backups. The UI supplies a display-only snapshot.
func (s Store) ProfitScanPath() string { return filepath.Join(s.Dir, "profit-last.json") }

func (s Store) SaveProfitScan(snapshot any) error {
	return saveLocal(s.ProfitScanPath(), snapshot)
}
