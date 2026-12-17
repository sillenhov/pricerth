package project

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestStoreWorkflow(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "projects")
	store := Store{Dir: dir}
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatal("empty store", list, err)
	}
	x := sample()
	orig := x.Start
	if err := x.Confirm(x.Current, "Divine Orb", 1, true); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(&x); err != nil {
		t.Fatal(err)
	}
	if x.ID == "" || x.Revision != 1 || x.CreatedAt.IsZero() || x.UpdatedAt.IsZero() {
		t.Fatal("missing creation metadata", x)
	}
	if orig.Raw == "" || orig.Note == nil || orig.Mods[0].Raw == "" {
		t.Fatal("saving modified the clipboard item")
	}
	path := filepath.Join(dir, filename)
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatal("clipboard data saved", err)
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("state must be private", err)
		}
	}
	list, err := store.List()
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], x) {
		t.Fatalf("round trip failed %v\n%+v / %+v", err, list, x)
	}
	y := sample()
	y.Name = "Other"
	if err := store.Save(&y); err != nil {
		t.Fatal(err)
	}
	if y.ID == x.ID || store.Save(&x) != ErrStale {
		t.Fatal("older active copy was not invalidated")
	}
	list, err = store.List()
	if err != nil || len(list) != 2 || list[0].ID != y.ID || list[0].Status != Active || list[1].Status != Paused || list[1].ID != x.ID {
		t.Fatal("automatic pause failed", list, err)
	}
	paused := list[1]
	paused.Status = Finished
	if err := store.Save(&paused); err != nil {
		t.Fatal(err)
	}
	if list, err := store.List(); err != nil || list[0].ID != y.ID || list[1].Status != Finished {
		t.Fatal("a newer finished craft displaced the active one", list, err)
	}
	y.Status = Paused
	if err := store.Save(&y); err != nil {
		t.Fatal(err)
	}
	if list, err := store.List(); err != nil || list[0].ID != y.ID {
		t.Fatal("newest inactive craft should come first", list, err)
	}
	if err := store.Delete(y.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(&y); !errors.Is(err, ErrStale) {
		t.Fatal("deleted session was recreated by stale save", err)
	}
	if err := store.Delete(paused.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := store.List(); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestStoreDoesNotOverwriteOnError(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	a := sample()
	if err := store.Save(&a); err != nil {
		t.Fatal(err)
	}
	before := a
	a.Budget = 5
	if err := store.Save(&a); err != nil {
		t.Fatal(err)
	}
	before.Budget = 3
	if err := store.Save(&before); err != ErrStale {
		t.Fatal("stale edit", err)
	}
	wrong := a
	wrong.Start = snapshot(wrong.Start)
	wrong.Current = snapshot(wrong.Current)
	wrong.Start.ItemLevel++
	wrong.Current.ItemLevel++
	if err := store.Save(&wrong); err == nil {
		t.Fatal("replaced saved item with a different one")
	}
	bad := sample()
	bad.Current.Properties["Energy Shield"] = math.Inf(1)
	if err := store.Save(&bad); err == nil || bad.ID != "" {
		t.Fatal("failed write changed the caller", err)
	}
	if list, err := store.List(); err != nil || len(list) != 1 || list[0].Status != Active || list[0].Budget != 5 {
		t.Fatal("failed write changed previous state", list, err)
	}
	path := filepath.Join(store.Dir, filename)
	for _, invalid := range []string{"", "{", "null", `{"version":1}`, `{"version":999,"sessions":[]}`} {
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		s := sample()
		if err := store.Save(&s); err == nil {
			t.Fatal("overwrote incompatible file", invalid)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != invalid {
			t.Fatal("changed incompatible file", err)
		}
	}
}

func TestStoreConcurrentProcesses(t *testing.T) {
	const childDir = "PRICERTH_PROJECT_TEST_DIR"
	const writers, perWriter = 4, 3
	if dir := os.Getenv(childDir); dir != "" {
		store := Store{Dir: dir}
		for i := range perWriter {
			s := sample()
			s.Name = fmt.Sprintf("Craft %d-%d", os.Getpid(), i)
			if err := store.Save(&s); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, writers)
	for range writers {
		go func() {
			cmd := exec.Command(exe, "-test.run=^TestStoreConcurrentProcesses$")
			cmd.Env = append(os.Environ(), childDir+"="+dir)
			output, err := cmd.CombinedOutput()
			if err != nil {
				err = fmt.Errorf("%w: %s", err, output)
			}
			results <- err
		}()
	}
	for range writers {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	sessions, err := (Store{Dir: dir}).List()
	if err != nil || len(sessions) != writers*perWriter {
		t.Fatal("lost a concurrent write", len(sessions), err)
	}
	for i, s := range sessions {
		if (i == 0) != (s.Status == Active) {
			t.Fatal("active session is not unique", i, s.Status)
		}
	}
}

func TestIndependentActiveCrafts(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	x, y, z := sample(), sample(), sample()
	y.Start.ItemLevel++
	y.Current.ItemLevel = y.Start.ItemLevel
	z.League = "Another league"
	for _, s := range []*CraftSession{&x, &y, &z} {
		if err := store.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Save(&x); err != nil {
		t.Fatal("unrelated project invalidated", err)
	}
	all, err := store.List()
	if err != nil || len(all) != 3 {
		t.Fatal(all, err)
	}
	for _, s := range all {
		if s.Status != Active {
			t.Fatal("paused unrelated project", s.ID)
		}
	}
}
