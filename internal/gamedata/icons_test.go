package gamedata

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

type iconRoundTrip func(*http.Request) (*http.Response, error)

func (f iconRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestIconsPublicPathsAndOfflineReuse(t *testing.T) {
	a := NewIcons(t.TempDir())
	var calls int
	a.client.Transport = iconRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected credentials")
		}
		var body io.Reader
		switch r.URL.String() {
		case gameFiles + "base_items.min.json":
			body = strings.NewReader(`{"1":{"name":"Tiara","release_state":"released","visual_identity":{"dds_file":"Art/2DItems/Helmets/Tiara.dds"}},"2":{"name":"Unsafe","release_state":"released","visual_identity":{"dds_file":"Art/2DItems/../../private.dds"}}}`)
		case gameFiles + "Art/2DItems/Helmets/Tiara.png":
			img := image.NewRGBA(image.Rect(0, 0, 1, 1))
			img.SetRGBA(0, 0, color.RGBA{R: 220, A: 255})
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err != nil {
				t.Fatal(err)
			}
			body = &buf
		default:
			t.Fatalf("unexpected request %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(body)}, nil
	})
	if a.Icon(t.Context(), "Unsafe", 30) != nil || a.Icon(t.Context(), "private", 30) != nil {
		t.Fatal("unlisted icon")
	}
	p := a.Icon(t.Context(), "Tiara", 30)
	if len(p) != 3600 || p[2] != 220 || calls != 2 {
		t.Fatal("icon", len(p), calls)
	}
	if !bytes.Equal(p, CachedIcons(a.Dir).Icon(t.Context(), "Tiara", 30)) {
		t.Fatal("cached image changed")
	}
}
