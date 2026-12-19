package runeshape

import (
	"context"
	"image"
	"os"
	"time"

	"pricerth/config"
)

// Game is a foreground game client. Grab must recheck focus and geometry
// before reading the requested client-relative rectangle.
type Game struct {
	Bounds image.Rectangle
	Grab   func(context.Context, image.Rectangle) (image.Image, error)
}

// Panel uses the game client's screen origin and the measured parchment
// scale. Screen capture and overlay placement must use the same scale.
type Panel struct {
	Origin      image.Point
	Height      int
	ClientWidth int
}

func (p Panel) Scale(v int) int { return Scale(p.Height, v) }

// A zero panel closes the window. Empty labels clear badges during scrolling.
type Display func(Panel, []Label)

type Mode int

const (
	Automatic Mode = iota
	Manual
	Dismissed
)

type detector struct {
	requests <-chan Request
	mode     Mode
	previous strip
	accepted bool
	ocr      recognize
	open     func(context.Context) (*market, error)
	interval time.Duration
}

// Parchment has dark handwriting across the full width of the heading.
// Reject game scenes and blank menus before starting a local OCR process.
func plausible(title strip) bool {
	if title.mask == nil {
		return false
	}
	w := title.mask.Rect.Dx()
	var ink [6]int
	for i, v := range title.mask.Pix {
		if v == 0 {
			ink[(i%w)*len(ink)/w]++
		}
	}
	size := len(title.mask.Pix) / len(ink)
	for _, n := range ink {
		if n < size/18 || n > size/3 {
			return false
		}
	}
	return true
}

func (d *detector) inspectGame(ctx context.Context, g Game, show Display) error {
	h := g.Bounds.Dy()
	mode := d.mode
	d.mode = Automatic
	client := image.Rectangle{Max: g.Bounds.Size()}
	if g.Grab == nil || h < 540 || !headerRegion(h).In(client) {
		return nil
	}
	r := reader{ocr: d.ocr, open: d.open, requests: d.requests}
	img, err := g.Grab(ctx, headerRegion(h))
	if err != nil || img == nil {
		return err
	}
	probe := inspect(img, h)
	title := probe.title
	if title.mask == nil || mode != Manual && !plausible(title) || !Region(probe.height).In(client) {
		return nil
	}
	if mode == Dismissed {
		d.mode = Dismissed
		return nil
	}
	h = probe.height
	if mode == Manual || !sameTitle(d.previous, title) {
		words, err := d.ocr(ctx, []strip{title})
		if err != nil {
			return err
		}
		d.previous = title
		d.accepted = len(words) == 1 && isTitle(words[0])
	}
	if !d.accepted {
		return nil
	}
	r.verifiedTitle = title
	grab := func(ctx context.Context) (image.Image, error) { return g.Grab(ctx, Region(h)) }
	visible := false
	err = r.track(ctx, h, grab, func(labels []Label) {
		visible = true
		show(Panel{Origin: g.Bounds.Min, Height: h, ClientWidth: g.Bounds.Dx()}, labels)
	}, d.interval)
	if visible {
		show(Panel{}, nil)
	}
	return err
}

// Watch belongs to one resident applet. Manual invocation still works when
// automatic discovery is disabled. A dismissed panel stays hidden until it
// closes or the game loses focus.
func Watch(ctx context.Context, mode Mode, foreground func() Game, requests <-chan Request, show Display) {
	cfg, err := config.Load()
	if err != nil || !config.Enabled(cfg.Sources.PoeNinja) {
		return
	}
	auto := config.Enabled(cfg.UI.AutoRuneshapes)
	cmd := tesseract(ctx)
	if cmd.Err != nil {
		return
	}
	if _, err := os.Stat(cmd.Path); err != nil {
		return
	}
	d := detector{mode: mode, requests: requests, ocr: read, open: newMarket, interval: 100 * time.Millisecond}
	for ctx.Err() == nil && (auto || d.mode == Manual) {
		delay := time.Second
		if err := d.inspectGame(ctx, foreground(), show); err != nil {
			delay = 5 * time.Second
		}
		if !auto {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
