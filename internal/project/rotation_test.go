package project

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDailyBackups(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	cache := t.TempDir()
	x := sample()
	if e := s.Save(&x); e != nil {
		t.Fatal(e)
	}
	at := time.Now()
	for i := range 5 {
		if e := s.RotateBackup(cache, 3, at.AddDate(0, 0, i)); e != nil {
			t.Fatal(e)
		}
	}
	copies := s.DailyBackups()
	if len(copies) != 3 {
		t.Fatal(copies)
	}
	if _, e := s.PreviewTransfer(copies[1], cache); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(s.Dir, "rotating", "manual.json")
	if e := os.WriteFile(p, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := s.RotateBackup(cache, 3, at.AddDate(0, 0, 5)); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(p); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(copies[2]); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
