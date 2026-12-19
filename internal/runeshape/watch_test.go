package runeshape

import (
	"context"
	"image"
	"image/draw"
	"slices"
	"strconv"
	"testing"
	"time"
)

func probeImage(src image.Image, h int) image.Image {
	r := headerRegion(h)
	img := image.NewGray(r)
	draw.Draw(img, r, image.White, image.Point{}, draw.Src)
	draw.Draw(img, r, src, r.Min, draw.Src)
	return img
}

// Script a menu opening, closing and reopening. The detector must recognize
// the heading alone before requesting pixels from the reward list.
func TestAutomaticReopen(t *testing.T) {
	for _, h := range []int{720, 1080, 1385, 2160} {
		t.Run(strconv.Itoa(h), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			open := sample(h, true, [2]int{600, 0})
			closed := sample(h, false)
			bounds := image.Rect(10, 25, 10+h*2, 25+h)
			heading := headerRegion(h)
			headers, lists := 0, 0
			d := detector{interval: time.Millisecond, open: fakeMarket, ocr: func(_ context.Context, s []strip) ([]string, error) {
				if len(s) != 1 {
					t.Errorf("unexpected line count %d", len(s))
				}
				if s[0].y == Scale(h, 158) {
					headers++
					return []string{"Runeshape Combinations"}, nil
				}
				lists++
				return []string{"3x Artificer's Orb"}, nil
			}}
			var events []string
			var shown bool
			var areas []image.Rectangle
			client := Game{Bounds: bounds, Grab: func(_ context.Context, rect image.Rectangle) (image.Image, error) {
				areas = append(areas, rect)
				if rect == heading {
					return probeImage(open, h), nil
				}
				if rect != Region(h) {
					t.Fatal("unexpected capture area", rect)
				}
				if shown {
					return closed, nil
				}
				return open, nil
			}}
			for range 2 {
				shown = false
				areas = nil
				err := d.inspectGame(ctx, client, func(area Panel, labels []Label) {
					if area.Height == 0 {
						events = append(events, "closed")
						return
					}
					if area.Origin != bounds.Min || area.Height != h || len(labels) != 1 {
						t.Fatal(area, labels)
					}
					shown = true
					events = append(events, labels[0].Text)
				})
				if err != nil || len(areas) < 3 || areas[0] != heading {
					t.Fatal(err, areas)
				}
			}
			if !slices.Equal(events, []string{"3 ex", "closed", "3 ex", "closed"}) || headers != 1 || lists != 2 {
				t.Fatal(events, headers, lists)
			}
		})
	}
}

func TestDismissAndRejectOtherMenus(t *testing.T) {
	const h = 1385
	menu := sample(h, true)
	heading := headerRegion(h)
	checks, reads := 0, 0
	game := Game{Bounds: image.Rect(0, 0, 1800, h), Grab: func(ctx context.Context, r image.Rectangle) (image.Image, error) {
		if r != heading {
			t.Fatal("read outside header", r)
		}
		checks++
		return probeImage(menu, h), nil
	}}
	d := detector{mode: Dismissed, ocr: func(context.Context, []strip) ([]string, error) {
		reads++
		return []string{"Different Menu"}, nil
	}}
	probe := func(g Game) {
		t.Helper()
		err := d.inspectGame(t.Context(), g, func(Panel, []Label) { t.Error("unexpected display") })
		if err != nil {
			t.Fatal(err)
		}
	}
	probe(game)
	probe(game)
	if d.mode != Dismissed || checks != 2 || reads != 0 {
		t.Fatal("dismissed panel reopened", d.mode, checks, reads)
	}
	menu = sample(h, false)
	probe(game)
	if d.mode != Automatic || reads != 0 {
		t.Fatal("closing did not re-arm detection")
	}
	menu = sample(h, true)
	probe(game)
	probe(game)
	if checks != 5 || reads != 1 {
		t.Fatal("unexpected repeat OCR", checks, reads)
	}
	d.mode = Dismissed
	probe(Game{})
	if d.mode != Automatic || checks != 5 || reads != 1 {
		t.Fatal("inactive game was sampled")
	}
}

func TestTitleMustStillMatchBeforeFirstRewardRead(t *testing.T) {
	const h = 1385
	before := sample(h, true, [2]int{255, 0})
	after := sample(h, false, [2]int{255, 0})
	d := detector{interval: time.Millisecond, ocr: func(_ context.Context, lines []strip) ([]string, error) {
		if len(lines) != 1 || lines[0].y != 158 {
			t.Error("unexpected OCR")
		}
		return []string{"Runeshape Combinations"}, nil
	}}
	g := Game{Bounds: image.Rect(0, 0, 1800, h), Grab: func(ctx context.Context, r image.Rectangle) (image.Image, error) {
		if r == headerRegion(h) {
			return probeImage(before, h), nil
		}
		return after, nil
	}}
	err := d.inspectGame(t.Context(), g, func(Panel, []Label) { t.Error("stale overlay") })
	if err != nil {
		t.Fatal(err)
	}
}

// A game's parchment can scale independently of the client. Render a
// dimmed menu at a different scale and return zero-based capture buffers
// as both native backends do.
func TestPanelScaleFollowsHeadingAcrossGameWindows(t *testing.T) {
	for _, tc := range []struct {
		width, height, layout int
		origin                image.Point
	}{
		{1280, 720, 760, image.Pt(50, 90)},
		{1440, 1080, 925, image.Pt(-1500, -120)},
		{1920, 1080, 1143, image.Pt(0, 0)},
		{2560, 1440, 1525, image.Pt(0, 0)},
		{3440, 1440, 1385, image.Pt(2560, 0)},
		{3840, 2160, 2289, image.Pt(-3840, 0)},
		{1080, 1280, 1472, image.Pt(200, 20)},
	} {
		t.Run(strconv.Itoa(tc.width)+"x"+strconv.Itoa(tc.height), func(t *testing.T) {
			s := func(i int) int { return Scale(tc.layout, i) }
			menu := sample(tc.layout, true, [2]int{255, 0})
			for _, x := range []int{249, 452} {
				draw.Draw(menu, image.Rect(s(x), s(150), s(x+3), s(167)), image.Black, image.Point{}, draw.Src)
			}
			for i, gray := range menu.Pix {
				if gray != 0 {
					menu.Pix[i] = 122
				}
			}
			client := image.Rect(0, 0, tc.width, tc.height)
			for _, mode := range []Mode{Automatic, Manual} {
				var calls int
				d := detector{mode: mode, interval: time.Millisecond, open: fakeMarket, ocr: func(ctx context.Context, lines []strip) ([]string, error) {
					calls++
					if len(lines) != 1 {
						t.Errorf("unexpected line count %d", len(lines))
					}
					if calls == 1 {
						return []string{"Runeshape Combinations"}, nil
					}
					return []string{"3x Artificer's Orb"}, nil
				}}
				shown, closed := false, false
				g := Game{Bounds: client.Add(tc.origin), Grab: func(ctx context.Context, r image.Rectangle) (image.Image, error) {
					if !r.In(client) {
						t.Fatalf("capture %v outside client %v", r, client)
					}
					if shown {
						return nil, nil
					}
					img := image.NewGray(image.Rectangle{Max: r.Size()})
					draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
					draw.Draw(img, img.Rect, menu, r.Min, draw.Src)
					return img, nil
				}}
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				err := d.inspectGame(ctx, g, func(p Panel, labels []Label) {
					if p.Height == 0 {
						closed = true
						return
					}
					if p.Origin != tc.origin || p.Scale(655) < s(655)-2 || p.Scale(655) > s(655)+2 {
						t.Errorf("wrong panel geometry %+v, want origin %v and scale %d", p, tc.origin, tc.layout)
					}
					if len(labels) != 1 || labels[0].Text != "3 ex" || labels[0].Y < s(255)-1 || labels[0].Y > s(255)+1 {
						t.Errorf("wrong labels %v", labels)
					}
					shown = true
				})
				cancel()
				if err != nil || !shown || !closed || calls != 2 {
					t.Fatalf("mode %d: error %v, shown %v, closed %v, OCR calls %d", mode, err, shown, closed, calls)
				}
			}
		})
	}
}

func TestPanelOutsideClientNeverCaptured(t *testing.T) {
	const h = 1385
	d := detector{mode: Manual, ocr: func(context.Context, []strip) ([]string, error) {
		t.Fatal("started OCR for a clipped panel")
		return nil, nil
	}}
	for _, w := range []int{headerRegion(h).Dx(), Region(h).Max.X - 1} {
		client := image.Rect(0, 0, w, h)
		g := Game{Bounds: client, Grab: func(ctx context.Context, r image.Rectangle) (image.Image, error) {
			if !r.In(client) {
				t.Fatalf("capture %v outside client %v", r, client)
			}
			return probeImage(sample(h, true), h), nil
		}}
		if err := d.inspectGame(t.Context(), g, func(Panel, []Label) { t.Error("unexpected overlay") }); err != nil {
			t.Fatal(err)
		}
	}
}
