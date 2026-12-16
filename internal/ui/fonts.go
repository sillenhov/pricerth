//go:build !windows

package ui

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The overlay's two font families are bundled (overlay spec §10): Vollkorn
// (with Vollkorn SC) and Barlow Semi Condensed, under the SIL Open Font
// License (the OFL-*.txt files next to them).
//
//go:embed fonts/*
var fontFiles embed.FS

// fontsDir is where the fonts are written for fontconfig:
// <user cache dir>/pricerth/fonts; "" when there is no cache dir.
func fontsDir() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "pricerth", "fonts")
}

// installFonts writes the embedded font files to dir when missing or of a
// different size. Each file is written to a temporary name and renamed, so a
// second overlay starting at the same time never reads half a font.
func installFonts(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	removeStaleTemps(dir, time.Now())
	entries, err := fs.ReadDir(fontFiles, "fonts")
	if err != nil {
		return err
	}
	for _, e := range entries {
		data, err := fs.ReadFile(fontFiles, "fonts/"+e.Name())
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, e.Name())
		if st, err := os.Stat(dst); err == nil && st.Size() == int64(len(data)) {
			continue
		}
		tmp, err := os.CreateTemp(dir, ".font-*")
		if err != nil {
			return err
		}
		_, werr := tmp.Write(data)
		cerr := tmp.Close()
		if werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Rename(tmp.Name(), dst)
		}
		if werr != nil {
			os.Remove(tmp.Name())
			return werr
		}
	}
	return nil
}

// staleTempAge is how old a temporary font file must be before it is taken
// for one left behind by an overlay that was killed while writing.
const staleTempAge = time.Minute

// removeStaleTemps deletes temporary font files (".font-*") older than
// staleTempAge; younger ones may belong to an overlay starting right now.
func removeStaleTemps(dir string, now time.Time) {
	matches, _ := filepath.Glob(filepath.Join(dir, ".font-*"))
	for _, m := range matches {
		if st, err := os.Stat(m); err == nil && now.Sub(st.ModTime()) > staleTempAge {
			os.Remove(m)
		}
	}
}

var fontsOnce sync.Once

// registerFonts makes the bundled fonts available to GTK: written to the
// cache dir and added to fontconfig as application fonts. It must run before
// GTK starts. A failure is only reported (with debug): the CSS's fallback
// fonts apply.
func registerFonts(debug bool) {
	fontsOnce.Do(func() {
		dir := fontsDir()
		err := fmt.Errorf("no user cache dir")
		if dir != "" {
			if err = installFonts(dir); err == nil {
				err = addAppFontDir(dir)
			}
		}
		if err != nil && debug {
			fmt.Fprintln(os.Stderr, "pricerth/ui: bundled fonts not used:", err)
		}
	})
}
