package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"pricerth/internal/itemstats"
)

// Version-one transfers are checksummed over their original field order.
// Retain their decoding types and validation, never their background jobs.
func (r WatchRule) archived() bool {
	return r.ProjectID != "" || r.Upgrade || r.BelowOthers != 0 || len(r.Basket) > 0 || r.Compare != nil
}

func (b portableData) archivedCount() int {
	n := len(b.Queue) + len(b.Profiles) + len(b.Library.Roadmaps) + len(b.Library.Owned) + len(b.Library.Sales) + len(b.Library.Wealth) + len(b.Library.Rolls) + len(b.Library.Withdrawals)
	for _, w := range b.Watches.Rules {
		if w.archived() {
			n++
		}
	}
	return n
}

// Copy slices before editing so a preview or a recovery backup stays immutable.
func (b portableData) essentials() portableData {
	b.Library = Library{Presets: b.Library.Presets, Revision: b.Library.Revision}
	b.Profiles = map[string]itemstats.Profile{}
	b.Queue = nil
	b.Watches.Rules = slices.DeleteFunc(slices.Clone(b.Watches.Rules), func(w Watch) bool { return w.archived() })
	b.Items = slices.Clone(b.Items)
	for i, w := range b.Items {
		switch w.Page {
		case "Market", "Character", "Build goals", "Opportunities", "Queue", "Inventory", "Evidence", "Decide", "Roll log":
			b.Items[i].Page = "Valuation"
		case "Potential":
			b.Items[i].Page = "Plan"
		}
	}
	return b
}

func (s Store) archive(b portableData) (string, error) {
	b.At = time.Now().UTC()
	path, err := s.writeTransfer("before-cleanup", transferFile{Backup: &b})
	if err != nil {
		return "", err
	}
	data, err := readLimited(path, maxTransfer)
	if err != nil {
		return "", err
	}
	var copy transferFile
	if !strictJSON(data, &copy) || copy.Backup == nil || copy.Project != nil || copy.Checksum != checksum(transferFile{Backup: &b}) || copy.Checksum != checksum(transferFile{Backup: copy.Backup}) {
		return "", errors.New("unable to verify the pre-upgrade backup")
	}
	return path, nil
}

var upgraded sync.Map

// Upgrade runs once per profile and process, before any subscriptions or
// project writes. An archive lives outside the rotating daily backups.
func (s Store) Upgrade(cache string) error {
	if s.Dir == "" {
		return nil
	}
	if _, ok := upgraded.Load(s.Dir); ok {
		return nil
	}
	if _, err := os.Stat(s.Dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	err := s.lockedStores(func() error {
		old, e := s.rawStores()
		if e != nil || len(old) == 0 {
			return e
		}
		b, e := decodeStores(old)
		if e != nil {
			return e
		}
		next := b.essentials()
		if b.archivedCount() == 0 && slices.EqualFunc(b.Items, next.Items, func(a, b WorkItem) bool { return a.Page == b.Page }) {
			return nil
		}
		_, full, e := s.snapshotData(cache)
		if e != nil {
			return e
		}
		path, e := s.archive(full)
		if e != nil {
			return e
		}
		if next.Library.Revision != 0 {
			next.Library.Revision++
			if next.Library.Revision == 0 {
				return errors.New("invalid library revision")
			}
		}
		for i := range next.Items {
			if next.Items[i].Page != b.Items[i].Page {
				next.Items[i].Revision++
			}
		}
		files, e := next.files()
		if e != nil {
			return e
		}
		// Leave the sessions, checkpoints and unrelated databases byte-identical.
		for _, k := range []string{filename, "recovery.json"} {
			delete(files, k)
			delete(old, k)
		}
		for k := range files {
			if _, ok := old[k]; !ok {
				delete(files, k)
			}
		}
		if _, e = decodeStores(files); e != nil {
			return e
		}
		if e = s.applyFiles(old, files); e != nil {
			if undo := s.applyFiles(files, old); undo != nil {
				return fmt.Errorf("%w, rollback failed (%v). Recovery copy %s", e, undo, path)
			}
		}
		return e
	})
	if err == nil {
		upgraded.Store(s.Dir, true)
	}
	return err
}

func (s Store) ArchivePath() string { return filepath.Join(s.Dir, "exports") }
