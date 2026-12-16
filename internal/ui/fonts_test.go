//go:build !windows

package ui

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// Spec §10: the five font files and the three licences are embedded.
func TestEmbeddedFonts(t *testing.T) {
	var names []string
	entries, err := fs.ReadDir(fontFiles, "fonts")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	want := []string{
		"BarlowSemiCondensed-Medium.ttf", "BarlowSemiCondensed-Regular.ttf", "BarlowSemiCondensed-SemiBold.ttf",
		"OFL-BarlowSemiCondensed.txt", "OFL-Vollkorn.txt", "OFL-VollkornSC.txt",
		"VollkornSC-SemiBold.ttf", "Vollkorn[wght].ttf",
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("embedded %q, want %q", names, want)
	}
}

func TestInstallFonts(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fonts")
	if err := installFonts(dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := fs.ReadDir(fontFiles, "fonts")
	for _, e := range entries {
		want, _ := fs.ReadFile(fontFiles, "fonts/"+e.Name())
		st, err := os.Stat(filepath.Join(dir, e.Name()))
		if err != nil || st.Size() != int64(len(want)) {
			t.Errorf("%s: %v size %v, want %d", e.Name(), err, st, len(want))
		}
	}

	// A file of a different size is written again; one of the right size is
	// left alone.
	broken := filepath.Join(dir, "Vollkorn[wght].ttf")
	if err := os.WriteFile(broken, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(dir, "OFL-Vollkorn.txt")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(kept, old, old); err != nil {
		t.Fatal(err)
	}
	if err := installFonts(dir); err != nil {
		t.Fatal(err)
	}
	want, _ := fs.ReadFile(fontFiles, "fonts/Vollkorn[wght].ttf")
	if st, _ := os.Stat(broken); st.Size() != int64(len(want)) {
		t.Errorf("not rewritten: %d bytes", st.Size())
	}
	if st, _ := os.Stat(kept); !st.ModTime().Equal(old) {
		t.Errorf("rewritten although unchanged: %v", st.ModTime())
	}
	// No temporary files are left behind.
	files, _ := os.ReadDir(dir)
	if len(files) != len(entries) {
		t.Errorf("%d files in %s, want %d", len(files), dir, len(entries))
	}
}

func TestInstallFontsFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installFonts(filepath.Join(file, "fonts")); err == nil {
		t.Error("installing under a file must fail")
	}
}

func TestFontsDir(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", "/tmp/cachehome")
	if got := fontsDir(); got != "/tmp/cachehome/pricerth/fonts" {
		t.Errorf("fontsDir = %q", got)
	}
}

// A temp file left by a killed overlay is removed on install; one that a starting overlay is
// writing right now is not.
func TestInstallFontsRemovesStaleTemps(t *testing.T) {
	dir := t.TempDir()
	stale := filepath.Join(dir, ".font-123")
	fresh := filepath.Join(dir, ".font-456")
	for _, p := range []string{stale, fresh} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if err := installFonts(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale temp file kept: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("fresh temp file removed: %v", err)
	}
}
