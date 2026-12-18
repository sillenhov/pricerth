package gamedata

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

const gameFiles = "https://repoe-fork.github.io/poe2/"

// Icons never sends a clipboard string, cookies or trade credentials. Only
// paths returned by the public game catalogue may reach the image server.
type Icons struct {
	Dir    string
	client *http.Client
	once   sync.Once
	paths  map[string]string
	slots  chan struct{}
}

func NewIcons(cache string) *Icons {
	return &Icons{Dir: cache, client: &http.Client{Timeout: 9 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, slots: make(chan struct{}, 3)}
}

// CachedIcons reads existing thumbnails without opening a network connection.
func CachedIcons(dir string) *Icons { a := NewIcons(dir); a.client = nil; return a }

var artPath = regexp.MustCompile(`^Art/2DItems/([A-Za-z0-9 _-]+/)*[A-Za-z0-9 _-]+\.dds$`)
var tradeArt = regexp.MustCompile(`^/gen/image/[a-zA-Z0-9_-]+/[a-f0-9]+/[a-zA-Z0-9_-]+\.png$`)

func (a *Icons) index(ctx context.Context) {
	a.paths = map[string]string{}
	var trade struct {
		Result []struct {
			Entries []struct{ Text, Image string }
		}
	}
	if b, e := os.ReadFile(filepath.Join(a.Dir, "data", "static.json")); e == nil && json.Unmarshal(b, &trade) == nil {
		for _, r := range trade.Result {
			for _, m := range r.Entries {
				if tradeArt.MatchString(m.Image) {
					a.paths[m.Text] = "https://web.poecdn.com" + m.Image
				}
			}
		}
	}
	var all map[string]struct {
		Name   string
		State  string `json:"release_state"`
		Visual struct {
			File string `json:"dds_file"`
		} `json:"visual_identity"`
	}
	a.read(ctx, gameFiles+"base_items.min.json", 8<<20, 7*24*time.Hour, func(b []byte) bool { return json.Unmarshal(b, &all) == nil && len(all) > 0 })
	for _, m := range all {
		if m.Name == "" || m.State != "released" || !artPath.MatchString(m.Visual.File) {
			continue
		}
		path := gameFiles + strings.TrimSuffix(m.Visual.File, ".dds") + ".png"
		if old := a.paths[m.Name]; old == "" || strings.HasPrefix(old, gameFiles) && path < old {
			a.paths[m.Name] = path
		}
	}
}

func (a *Icons) read(ctx context.Context, url string, limit int64, ttl time.Duration, valid func([]byte) bool) bool {
	path := filepath.Join(a.Dir, "icons", fmt.Sprintf("%x", sha256.Sum256([]byte(url))))
	var cached bool
	if st, e := os.Stat(path); e == nil && st.Mode().IsRegular() && st.Size() <= limit {
		b, e := os.ReadFile(path)
		cached = e == nil && valid(b)
		if cached && time.Since(st.ModTime()) < ttl {
			return true
		}
	}
	if a.client == nil {
		return cached
	}
	req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
	if e != nil {
		return cached
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	res, e := a.client.Do(req)
	if e != nil {
		return cached
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return cached
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if e != nil || int64(len(b)) > limit || !valid(b) {
		return cached
	}
	_ = writeFileAtomic(path, b)
	return true
}

// Icon returns a square BGRA surface for GTK and Win32. Missing art is
// optional. The named tile remains fully usable when offline.
func (a *Icons) Icon(ctx context.Context, name string, n int) []byte {
	if a == nil || a.Dir == "" || name == "" || n < 1 || n > 256 {
		return nil
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	case <-ctx.Done():
		return nil
	}
	a.once.Do(func() { a.index(ctx) })
	path := a.paths[name]
	if path == "" {
		return nil
	}
	var src image.Image
	if !a.read(ctx, path, 1<<20, 30*24*time.Hour, func(b []byte) bool {
		c, e := png.DecodeConfig(bytes.NewReader(b))
		if e != nil || c.Width > 1024 || c.Height > 1024 {
			return false
		}
		img, e := png.Decode(bytes.NewReader(b))
		if e != nil {
			return false
		}
		src = img
		return true
	}) {
		return nil
	}
	d := image.NewRGBA(image.Rect(0, 0, n, n))
	draw.Draw(d, d.Bounds(), image.NewUniform(color.RGBA{30, 35, 41, 255}), image.Point{}, draw.Src)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	w, h = n*w/max(w, h), n*h/max(w, h)
	x, y := (n-w)/2, (n-h)/2
	draw.CatmullRom.Scale(d, image.Rect(x, y, x+w, y+h), src, src.Bounds(), draw.Over, nil)
	for i := 0; i < len(d.Pix); i += 4 {
		d.Pix[i], d.Pix[i+2] = d.Pix[i+2], d.Pix[i]
	}
	return d.Pix
}
