package project

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

var dailyName = regexp.MustCompile("^daily-[0-9]{4}-[0-9]{2}-[0-9]{2}[.]json$")

func (s Store) DailyBackups() []string {
	dir := filepath.Join(s.Dir, "rotating")
	entries, _ := os.ReadDir(dir)
	var paths []string
	for _, f := range entries {
		if f.Type().IsRegular() && dailyName.MatchString(f.Name()) {
			paths = append(paths, filepath.Join(dir, f.Name()))
		}
	}
	slices.Reverse(paths)
	return paths
}

// Keep manual exports and automatic snapshots in different directories.
// Publish the new snapshot atomically before considering older ones.
func (s Store) RotateBackup(cache string, keep int, now time.Time) error {
	if keep != 3 && keep != 7 {
		return errors.New("select three or seven backups")
	}
	dir := filepath.Join(s.Dir, "rotating")
	path := filepath.Join(dir, "daily-"+now.Format(time.DateOnly)+".json")
	if s.Dir == "" || cache == "" {
		return errors.New("missing data folder")
	}
	if info, err := os.Lstat(dir); err == nil && !info.IsDir() {
		return errors.New("invalid backup folder")
	}
	if info, e := os.Lstat(path); e == nil && info.Mode().IsRegular() && len(s.DailyBackups()) <= keep {
		return nil
	}
	return s.lockedStores(func() error {
		if _, e := os.Lstat(path); os.IsNotExist(e) {
			_, b, e := s.snapshotData(cache)
			if e != nil {
				return e
			}
			b.At = now.UTC()
			t := transferFile{Backup: &b}
			t.Checksum = checksum(t)
			if data, e := json.Marshal(t); e != nil || len(data) > maxTransfer {
				return errors.New("automatic backup exceeds 96 MiB")
			}
			if e = saveLocal(path, t); e != nil {
				return e
			}
		} else if e != nil {
			return e
		}
		paths := s.DailyBackups()
		if len(paths) > keep {
			data, e := readLimited(path, maxTransfer)
			if e != nil {
				return e
			}
			var t transferFile
			if json.Unmarshal(data, &t) != nil || t.Backup == nil {
				return errors.New("invalid daily backup")
			}
			want := t.Checksum
			t.Checksum = [32]byte{}
			if checksum(t) != want {
				return errors.New("invalid backup checksum")
			}
			for _, p := range paths[keep:] {
				if p != path {
					if e := os.Remove(p); e != nil {
						return e
					}
				}
			}
		}
		return nil
	})
}
