package project

import (
	"errors"
	"os"
	"path/filepath"
	"pricerth/internal/character"
	"pricerth/internal/price"
	"strings"
	"testing"
	"time"
)

func TestBackupAndRestore(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	dir := t.TempDir()
	x := sample()
	if err := x.Confirm(x.Current, "Divine Orb", 1, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(&x); err != nil {
		t.Fatal(err)
	}
	if e := s.SaveProfile("A", character.Empty()); e != nil {
		t.Fatal(e)
	}
	if _, e := s.Appraise(Appraisal{Item: x.Start, League: "A", Checked: time.Now()}); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SaveItem(WorkItem{Item: x.Start, League: "A"}); e != nil {
		t.Fatal(e)
	}
	if _, e := s.SetAlertHours(AlertHours{Enabled: true, Start: 22, End: 8}); e != nil {
		t.Fatal(e)
	}
	if e := s.SaveCheckpoint(Checkpoint{Steps: 12}); e != nil {
		t.Fatal(e)
	}
	lib := Library{Sales: []Sale{{Name: "Cap", League: "A", Received: 2}}}
	if e := s.SaveLibrary(&lib); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(s.Dir, "tokens.json"), []byte("private secret"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := price.ReplaceSamples(dir, nil, []price.HistorySample{{Key: strings.Repeat("a", 32), Time: time.Now().Unix(), Divine: 4}}); e != nil {
		t.Fatal(e)
	}
	path, e := s.Backup(dir)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "private") {
		t.Fatal("leaked private data")
	}
	tr, e := s.PreviewTransfer(path, dir)
	if e != nil || tr.Single() {
		t.Fatal(e)
	}
	if err := s.Delete(x.ID); err != nil {
		t.Fatal(err)
	}
	if _, e = s.Restore(tr, dir); e == nil {
		t.Fatal("restore without conflict check")
	}
	if e := price.ClearHistory(dir); e != nil {
		t.Fatal(e)
	}
	tr, e = s.PreviewTransfer(path, dir)
	if e != nil {
		t.Fatal(e)
	}
	recovery, e := s.Restore(tr, dir)
	if e != nil || recovery == "" {
		t.Fatal(e)
	}
	if _, e = s.PreviewTransfer(recovery, dir); e != nil {
		t.Fatal(e)
	}
	restored, e := s.List()
	if e != nil || len(restored) != 1 || len(restored[0].History) != 1 {
		t.Fatal(e)
	}
	if e = s.SaveLibrary(&lib); !errors.Is(e, ErrLibraryStale) {
		t.Fatal("stale writer", e)
	}
	if data, _ := os.ReadFile(filepath.Join(s.Dir, "tokens.json")); string(data) != "private secret" {
		t.Fatal("unrelated file changed")
	}
	if rows, err := price.HistorySamples(dir); err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if q, e := s.Appraisals(); e != nil || len(q) != 1 {
		t.Fatal(q, e)
	}
	other := Store{Dir: t.TempDir()}
	p, e := s.ExportProject(restored[0])
	if e != nil {
		t.Fatal(e)
	}
	tr, e = other.PreviewTransfer(p, "")
	if e != nil || !tr.Single() {
		t.Fatal(e)
	}
	if _, e = other.Restore(tr, ""); e != nil {
		t.Fatal(e)
	}
	got, e := other.List()
	if e != nil || len(got) != 1 || got[0].ID == x.ID || got[0].Status != Paused || len(got[0].History) != 1 {
		t.Fatal(got, e)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), "Bramble", "Changed", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e = other.PreviewTransfer(path, dir); e == nil {
		t.Fatal("altered backup accepted")
	}
}
func TestQueueTagAndRefresh(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	it := snapshot(sample().Start)
	q := Appraisal{League: "A", Item: it, Checked: time.Now()}
	list, e := s.Appraise(q)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.TagAppraisal(list[0].ID, "Sell"); e != nil {
		t.Fatal(e)
	}
	q.Checked = q.Checked.Add(time.Hour)
	list, e = s.Appraise(q)
	if e != nil || len(list) != 1 || list[0].Tag != "Sell" {
		t.Fatal(list, e)
	}
	if err := s.ClearAppraisals(); err != nil {
		t.Fatal(err)
	}
	list, e = s.Appraisals()
	if e != nil || len(list) != 0 {
		t.Fatal(e)
	}
}
func TestAlertHours(t *testing.T) {
	a := AlertHours{Start: 22, End: 7, Enabled: true}
	for h := range 24 {
		if a.allows(Watch{}, time.Date(2026, 1, 1, h, 0, 0, 0, time.Local)) != (h >= 7 && h < 22) {
			t.Fatal(h)
		}
	}
	a.Enabled = false
	a.MuteGear = true
	if a.allows(Watch{WatchRule: WatchRule{Offer: &price.OfferRule{}}}, time.Now()) || !a.allows(Watch{}, time.Now()) {
		t.Fatal(a)
	}
}
