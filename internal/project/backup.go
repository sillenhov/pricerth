package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"pricerth/internal/itemstats"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// Only recognized local data stores participate. A portable file can never
// select a destination path or contain a trading session or source cache.
const maxTransfer = 96 << 20

var profileName = regexp.MustCompile("^character-[a-f0-9]{64}\\.json$")
var managed = []string{filename, libraryFile, "workbench.json", watchFile, queueFile, "recovery.json"}

type portableData struct {
	Version    int
	At         time.Time
	Projects   []CraftSession
	Items      []WorkItem
	Library    Library
	Queue      []Appraisal
	Watches    Watchlist
	Profiles   map[string]itemstats.Profile
	Checkpoint *Checkpoint
	History    []price.HistorySample
}
type transferFile struct {
	Backup   *portableData `json:",omitempty"`
	Project  *CraftSession `json:",omitempty"`
	Checksum [32]byte
}
type Transfer struct {
	content  transferFile
	previous [32]byte
}

func (t Transfer) Single() bool { return t.content.Project != nil }
func (t Transfer) Summary() []string {
	if p := t.content.Project; p != nil {
		return []string{p.Name, p.League, fmt.Sprintf("%d actions · %.4g div budget", len(p.History), p.Budget)}
	}
	b := t.content.Backup
	if b == nil {
		return nil
	}
	return []string{b.At.Local().Format("2 Jan 2006 · 15:04"), fmt.Sprintf("%d projects · %d saved items · %d presets", len(b.Projects), len(b.Items), len(b.Library.Presets)), fmt.Sprintf("%d watches · %d price observations", len(b.essentials().Watches.Rules), len(b.History)), fmt.Sprintf("Archived separately · %d retired records", b.archivedCount())}
}
func (s Store) lockedStores(f func() error) error {
	if s.Dir == "" {
		return errors.New("missing project folder")
	}
	if e := os.MkdirAll(s.Dir, 0700); e != nil {
		return e
	}
	var take func(int) error
	take = func(i int) error {
		if i == len(managed) {
			return withDataLock(filepath.Join(s.Dir, "profiles"), f)
		}
		return withDataLock(filepath.Join(s.Dir, managed[i]), func() error { return take(i + 1) })
	}
	return take(0)
}
func readLimited(path string, n int64) ([]byte, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() > n {
		return nil, errors.New("expected a regular local file within the size limit")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, n+1))
	if int64(len(b)) > n {
		return nil, errors.New("backup exceeds the size limit")
	}
	return b, e
}

type localFiles map[string]json.RawMessage

func (s Store) rawStores() (localFiles, error) {
	files := localFiles{}
	entries, e := os.ReadDir(s.Dir)
	if e != nil {
		return nil, e
	}
	left := int64(maxTransfer)
	for _, x := range entries {
		k := x.Name()
		if !slices.Contains(managed, k) && !profileName.MatchString(k) {
			continue
		}
		b, e := readLimited(filepath.Join(s.Dir, k), left)
		if e != nil {
			return nil, e
		}
		files[k] = b
		left -= int64(len(b))
	}
	return files, nil
}
func (b portableData) files() (localFiles, error) {
	f := localFiles{}
	if b.Projects == nil {
		b.Projects = []CraftSession{}
	}
	values := map[string]any{filename: diskState{formatVersion, b.Projects}, "workbench.json": b.Items, watchFile: b.Watches, queueFile: b.Queue}
	if b.Library.Revision > 0 {
		values[libraryFile] = libraryDisk{libraryVersion, &b.Library}
	} else if len(b.Library.Rolls)+len(b.Library.Presets)+len(b.Library.Sales)+len(b.Library.Owned)+len(b.Library.Wealth)+len(b.Library.Withdrawals)+len(b.Library.Roadmaps) > 0 {
		return nil, errors.New("missing library revision")
	}
	if b.Checkpoint != nil {
		if b.Checkpoint.Steps < 1 || b.Checkpoint.Steps >= 96 {
			return nil, errors.New("invalid recovery checkpoint")
		}
		values["recovery.json"] = b.Checkpoint
	}
	for k, p := range b.Profiles {
		if !profileName.MatchString(k) || p.Validate() != nil {
			return nil, errors.New("invalid character profile")
		}
		values[k] = p
	}
	for k, v := range values {
		buf, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		f[k] = buf
	}
	return f, nil
}

func sanitized(it *parser.Item) bool {
	if it == nil {
		return true
	}
	if it.Raw != "" || it.Note != nil || len(it.Dropped) > 0 {
		return false
	}
	for _, m := range it.Mods {
		if m.Raw != "" {
			return false
		}
	}
	return true
}
func checkSession(p CraftSession) error {
	if !sanitized(p.Start) || !sanitized(p.Current) || p.validate() != nil {
		return errors.New("invalid project item, budget or advice")
	}
	for _, x := range p.History {
		if !sanitized(x.Before) {
			return errors.New("raw item data in project history")
		}
	}
	return nil
}

// Validate a staged copy through the same decoders used by ordinary reads.
func decodeStores(data localFiles) (portableData, error) {
	var b portableData
	tmp, e := os.MkdirTemp("", "pricerth-transfer-*")
	if e != nil {
		return b, e
	}
	defer os.RemoveAll(tmp)
	s := Store{Dir: tmp}
	b.Version = 1
	b.Profiles = map[string]itemstats.Profile{}
	for k, v := range data {
		if profileName.MatchString(k) {
			var p itemstats.Profile
			if !strictJSON(v, &p) || p.Validate() != nil {
				return b, errors.New("invalid profile")
			}
			b.Profiles[k] = p
			continue
		}
		if !slices.Contains(managed, k) {
			return b, errors.New("unexpected store")
		}
		if k == "recovery.json" {
			if !strictJSON(v, &b.Checkpoint) || b.Checkpoint == nil || b.Checkpoint.Steps < 1 || b.Checkpoint.Steps >= 96 {
				return b, errors.New("invalid checkpoint")
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(tmp, k), v, 0600); err != nil {
			return b, err
		}
	}
	if e = s.access(false, func(x *diskState) error { b.Projects = x.Sessions; return nil }); e != nil {
		return b, e
	}
	for _, p := range b.Projects {
		if e = checkSession(p); e != nil {
			return b, e
		}
	}
	if b.Library, e = s.LoadLibrary(); e != nil {
		return b, e
	}
	if b.Items, e = s.Items(); e != nil {
		return b, e
	}
	if b.Queue, e = s.Appraisals(); e != nil {
		return b, e
	}
	if b.Watches, e = s.Watches(); e != nil {
		return b, e
	}
	for _, x := range b.Items {
		if !sanitized(x.Item) {
			return b, errors.New("invalid saved item")
		}
	}
	for _, x := range b.Queue {
		if !sanitized(x.Item) {
			return b, errors.New("invalid queued item")
		}
	}
	for _, x := range b.Library.Owned {
		if !sanitized(x.Item) {
			return b, errors.New("invalid holding")
		}
	}
	return b, nil
}
func (s Store) snapshotData(dir string) (localFiles, portableData, error) {
	f, e := s.rawStores()
	if e != nil {
		return nil, portableData{}, e
	}
	b, e := decodeStores(f)
	if e != nil {
		return nil, b, e
	}
	b.History, e = price.HistorySamples(dir)
	if e == nil {
		e = price.ValidateSamples(b.History)
	}
	return f, b, e
}
func checksum(v any) [32]byte { b, _ := json.Marshal(v); return sha256.Sum256(b) }
func (s Store) writeTransfer(name string, t transferFile) (string, error) {
	t.Checksum = checksum(t)
	data, e := json.Marshal(t)
	if e != nil || len(data) > maxTransfer {
		return "", errors.New("transfer exceeds 96 MiB")
	}
	return s.export(name+"-*.json", data)
}
func (s Store) ExportProject(p CraftSession) (string, error) {
	if e := checkSession(p); e != nil {
		return "", e
	}
	return s.writeTransfer("project", transferFile{Project: &p})
}
func (s Store) Backup(dir string) (path string, err error) {
	err = s.lockedStores(func() error {
		_, b, e := s.snapshotData(dir)
		if e != nil {
			return e
		}
		b.At = time.Now().UTC()
		path, e = s.writeTransfer("backup", transferFile{Backup: &b})
		return e
	})
	return
}
func (s Store) PreviewTransfer(path, dir string) (t Transfer, err error) {
	raw, e := readLimited(path, maxTransfer)
	if e != nil {
		return t, e
	}
	var file transferFile
	if !strictJSON(raw, &file) || (file.Project == nil) == (file.Backup == nil) {
		return t, errors.New("choose a Pricerth backup or full project export")
	}
	sum := file.Checksum
	file.Checksum = [32]byte{}
	if sum != checksum(file) {
		return t, errors.New("backup contents changed or are incomplete")
	}
	if p := file.Project; p != nil {
		if e := checkSession(*p); e != nil {
			return t, e
		}
		t.content = file
		return t, nil
	}
	b := file.Backup
	if b.Version != 1 || b.At.IsZero() || b.Projects == nil || b.Profiles == nil || price.ValidateSamples(b.History) != nil {
		return t, errors.New("unsupported backup or invalid price observations")
	}
	files, e := b.files()
	if e != nil {
		return t, e
	}
	if _, e = decodeStores(files); e != nil {
		return t, e
	}
	err = s.lockedStores(func() error {
		_, current, e := s.snapshotData(dir)
		if e != nil {
			return e
		}
		t.previous = checksum(current)
		t.content = file
		return nil
	})
	return
}
func (s Store) applyFiles(old, next localFiles) error {
	keys := slices.Sorted(maps.Keys(next))
	for k := range old {
		if _, ok := next[k]; !ok {
			keys = append(keys, k)
		}
	}
	for _, k := range keys {
		path := filepath.Join(s.Dir, k)
		if b, ok := next[k]; ok {
			if err := saveLocal(path, b); err != nil {
				return err
			}
		} else if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (s Store) Restore(t Transfer, dir string) (path string, err error) {
	if p := t.content.Project; p != nil {
		x := *p
		x.ID = ""
		x.Revision = 0
		x.Status = Paused
		if e := checkSession(x); e != nil {
			return "", e
		}
		return "", s.Save(&x)
	}
	if t.content.Backup == nil {
		return "", errors.New("preview a backup first")
	}
	err = s.lockedStores(func() error {
		old, cur, e := s.snapshotData(dir)
		if e != nil {
			return e
		}
		if checksum(cur) != t.previous {
			return errors.New("local data changed since preview. Preview again")
		}
		cur.At = time.Now().UTC()
		path, e = s.writeTransfer("before-restore", transferFile{Backup: &cur})
		if e != nil {
			return e
		}
		if t.content.Backup.archivedCount() > 0 {
			if _, e = s.archive(*t.content.Backup); e != nil {
				return e
			}
		}
		next := t.content.Backup.essentials()
		// Invalidate outstanding item and session revisions in other windows.
		next.Library.Revision = max(cur.Library.Revision, next.Library.Revision) + 1
		if next.Library.Revision == 0 {
			return errors.New("cannot update library revision")
		}
		next.Items = slices.Clone(next.Items)
		next.Projects = slices.Clone(next.Projects)
		for i, w := range next.Items {
			for _, other := range cur.Items {
				if w.ID == other.ID {
					w.Revision = max(w.Revision, other.Revision)
				}
			}
			next.Items[i].Revision = w.Revision + 1
		}
		for i, p := range next.Projects {
			for _, other := range cur.Projects {
				if p.ID == other.ID {
					p.Revision = max(p.Revision, other.Revision)
				}
			}
			next.Projects[i].Revision = p.Revision + 1
		}
		next.Watches.Rules = slices.Clone(next.Watches.Rules)
		next.Watches.Sequence = max(cur.Watches.Sequence, next.Watches.Sequence)
		for i := range next.Watches.Rules {
			w := &next.Watches.Rules[i]
			next.Watches.Sequence++
			w.ID = next.Watches.Sequence
			w.Pending = false
		}
		f, e := next.files()
		if e != nil {
			return e
		}
		if _, e = decodeStores(f); e != nil {
			return e
		}
		if e = s.applyFiles(old, f); e == nil {
			e = price.ReplaceSamples(dir, cur.History, next.History)
		}
		if e != nil {
			if undo := s.applyFiles(f, old); undo != nil {
				return fmt.Errorf("restore failed (%v), rollback failed (%v). Recovery copy %s", e, undo, path)
			}
		}
		return e
	})
	return
}
