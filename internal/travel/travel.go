// Package travel pairs an optional local browser extension with Pricerth.
// Only an explicit click signs a short-lived request for a single listing.
package travel

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed manifest.json
var manifest []byte

//go:embed travel.js
var script string

//go:embed once.js
var worker []byte

type Helper string

func (h Helper) Folder() string { return filepath.Join(string(h), "pricerth-travel") }
func (h Helper) seed() string   { return filepath.Join(string(h), "travel.key") }

func (h Helper) Ready() bool {
	info, err := os.Stat(h.seed())
	return err == nil && info.Mode().IsRegular() && info.Size() == ed25519.SeedSize
}

// Prepare writes only the public key to the extension folder. Loading it
// into the browser is an explicit user action. Updating preserves pairing.
func (h Helper) Prepare() error {
	if err := os.MkdirAll(h.Folder(), 0700); err != nil {
		return err
	}
	seed, err := os.ReadFile(h.seed())
	fresh := errors.Is(err, os.ErrNotExist)
	if fresh {
		_, private, e := ed25519.GenerateKey(nil)
		if e != nil {
			return e
		}
		seed = private.Seed()
	} else if err != nil {
		return err
	}
	if len(seed) != ed25519.SeedSize {
		return errors.New("invalid travel key, turn off travel before setting up again")
	}
	pub := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	js := strings.Replace(script, "__PUBLIC_KEY__", base64.StdEncoding.EncodeToString(pub), 1)
	for file, data := range map[string][]byte{"manifest.json": manifest, "travel.js": []byte(js), "once.js": worker} {
		if err := os.WriteFile(filepath.Join(h.Folder(), file), data, 0600); err != nil {
			return err
		}
	}
	if fresh {
		return os.WriteFile(h.seed(), seed, 0600)
	}
	return nil
}

// Disable leaves browser-managed files alone. New requests will require
// a fresh pairing even if the old extension is still installed.
func (h Helper) Disable() error { return os.Remove(h.seed()) }

// Link does not put a raw listing ID, seller or game credential in the
// browser history. The helper verifies against the IDs on the rendered page.
func (h Helper) Link(page, id string, now, expires time.Time) string {
	if id == "" || !strings.HasPrefix(page, "https://www.pathofexile.com/trade2/search/poe2/") || strings.Contains(page, "#") {
		return ""
	}
	until := now.Add(15 * time.Second)
	if !expires.IsZero() && expires.Before(until) {
		until = expires
	}
	if !until.After(now) {
		return ""
	}
	seed, err := os.ReadFile(h.seed())
	if err != nil || len(seed) != ed25519.SeedSize {
		return ""
	}
	deadline := strconv.FormatInt(until.UnixMilli(), 10)
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), []byte(deadline+"|"+page+"|"+id))
	return page + "#pricerth=" + deadline + "." + base64.RawURLEncoding.EncodeToString(sig)
}
