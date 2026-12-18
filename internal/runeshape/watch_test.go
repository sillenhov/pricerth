package runeshape

import (
	"context"
	"image"
	"slices"
	"strconv"
	"testing"
	"time"
)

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
					return open.SubImage(heading), nil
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
				err := d.inspectGame(ctx, client, func(area image.Rectangle, labels []Label) {
					if area.Empty() {
						events = append(events, "closed")
						return
					}
					if area != bounds || len(labels) != 1 {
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
		return menu.SubImage(r), nil
	}}
	d := detector{mode: Dismissed, ocr: func(context.Context, []strip) ([]string, error) {
		reads++
		return []string{"Different Menu"}, nil
	}}
	probe := func(g Game) {
		t.Helper()
		err := d.inspectGame(t.Context(), g, func(image.Rectangle, []Label) { t.Error("unexpected display") })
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
			return before.SubImage(r), nil
		}
		return after, nil
	}}
	err := d.inspectGame(t.Context(), g, func(image.Rectangle, []Label) { t.Error("stale overlay") })
	if err != nil {
		t.Fatal(err)
	}
}
