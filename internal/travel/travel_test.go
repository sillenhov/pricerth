package travel

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPairingAndSignedLinks(t *testing.T) {
	h := Helper(t.TempDir())
	page := "https://www.pathofexile.com/trade2/search/poe2/Example?q=buy"
	const id = "fictional-item"
	now := time.Now()
	if h.Ready() || h.Link(page, id, now, time.Time{}) != "" {
		t.Fatal("enabled before setup")
	}
	if err := h.Prepare(); err != nil {
		t.Fatal(err)
	}
	seed, err := os.ReadFile(h.seed())
	if err != nil || !h.Ready() {
		t.Fatal(err)
	}
	pub := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	js, err := os.ReadFile(filepath.Join(h.Folder(), "travel.js"))
	if err != nil || !bytes.Contains(js, []byte(base64.StdEncoding.EncodeToString(pub))) || bytes.Contains(js, seed) || bytes.Contains(js, []byte("__PUBLIC_KEY__")) {
		t.Fatal("extension pairing")
	}
	if !json.Valid(manifest) || bytes.Contains(manifest, []byte("permissions")) {
		t.Fatal("unexpected browser access")
	}
	if err := h.Prepare(); err != nil {
		t.Fatal(err)
	}
	for _, life := range []time.Duration{time.Second, time.Minute} {
		link := h.Link(page, id, now, now.Add(life))
		if !strings.HasPrefix(link, page+"#pricerth=") || strings.Contains(link, id) {
			t.Fatal("invalid link")
		}
		at, proof, _ := strings.Cut(strings.TrimPrefix(link, page+"#pricerth="), ".")
		sig, err := base64.RawURLEncoding.DecodeString(proof)
		if err != nil || at != strconv.FormatInt(now.Add(min(life, 15*time.Second)).UnixMilli(), 10) {
			t.Fatal("expiry or encoding")
		}
		verify := func(u, k string) bool { return ed25519.Verify(pub, []byte(at+"|"+u+"|"+k), sig) }
		if !verify(page, id) || verify(page, "similar") || verify(page+"more", id) {
			t.Fatal("wrong listing or page accepted")
		}
	}
	if h.Link(page, id, now, now) != "" || h.Link(page, "", now, time.Time{}) != "" || h.Link("https://example.org", id, now, time.Time{}) != "" {
		t.Fatal("signed invalid request")
	}
	if err := h.Disable(); err != nil || h.Ready() || h.Link(page, id, now, time.Time{}) != "" {
		t.Fatal("disable", err)
	}
	if err := h.Prepare(); err != nil {
		t.Fatal(err)
	}
	if fresh, err := os.ReadFile(h.seed()); err != nil || bytes.Equal(fresh, seed) {
		t.Fatal("reused old pairing")
	}
}

// Set PRICERTH_CHROMIUM to a Chromium test binary with Playwright available
// to Node. Use a disposable profile, never a player's browser or session.
func TestTravelInChromium(t *testing.T) {
	if os.Getenv("PRICERTH_CHROMIUM") == "" {
		t.Skip("optional Chromium replay")
	}
	h := Helper(t.TempDir())
	if err := h.Prepare(); err != nil {
		t.Fatal(err)
	}
	args := []string{"testdata/replay.cjs", t.TempDir(), h.Folder()}
	for i := range 15 {
		page := "https://www.pathofexile.com/trade2/search/poe2/Example?ask=5"
		now := time.Now()
		if i == 11 {
			now = now.Add(-time.Minute)
		}
		args = append(args, h.Link(page, "item"+strconv.Itoa(i), now, time.Time{}))
	}
	if out, err := exec.CommandContext(t.Context(), "node", args...).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
