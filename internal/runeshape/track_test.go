package runeshape

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"slices"
	"testing"
	"time"

	"pricerth/internal/sources"
)

// Draw synthetic ink on parchment. Use a distinct mask for each stack.
func sample(h int, heading bool, rows ...[2]int) *image.Gray {
	img := image.NewGray(Region(h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{205}), image.Point{}, draw.Src)
	s := func(i int) int { return Scale(h, i) }
	bars := func(start, end, y, step int) {
		for x := start; x < end; x += step {
			draw.Draw(img, image.Rect(s(x), s(y-8), s(x+3), s(y+9)), image.Black, image.Point{}, draw.Src)
		}
	}
	if heading {
		bars(252, 450, 158, 12)
	}
	for _, row := range rows {
		bars(460+row[1], 648, row[0], 13)
	}
	return img
}

func TestVisibleRows(t *testing.T) {
	for _, h := range []int{720, 1080, 1385, 1440, 2160} {
		img := sample(h, true, [2]int{182, 0}, [2]int{255, 0}, [2]int{353, 0}, [2]int{580, 0}, [2]int{810, 0}, [2]int{834, 0})
		// A dark tooltip covers the second reward.
		draw.Draw(img, image.Rect(Scale(h, 370), Scale(h, 330), Scale(h, 655), Scale(h, 375)), image.Black, image.Point{}, draw.Src)
		f := inspect(img, h)
		if f.title.mask == nil || len(f.rows) != 3 {
			t.Fatalf("height %d got %d complete rows", h, len(f.rows))
		}
		for i, y := range []int{255, 580, 810} {
			if d := f.rows[i].y - Scale(h, y); d < -1 || d > 1 {
				t.Errorf("%d: row %d off by %d", h, i, d)
			}
		}
		if sameTitle(f.title, inspect(sample(h, false), h).title) {
			t.Error("absent title matched")
		}
	}
}

func TestHeaderAndWordCoordinates(t *testing.T) {
	for _, s := range []string{"Runeshape Combinations", "Runeshape Cowbinalions", "Runeshape Conbmalions", "Rumeshape  Combinations,"} {
		if !isTitle(s) {
			t.Errorf("missed %q", s)
		}
	}
	for _, s := range []string{"", "Runeshape", "Runeshape Selection", "Map Combinations", "Inventory"} {
		if isTitle(s) {
			t.Errorf("accepted %q", s)
		}
	}
	const tsv = "5\t1\t1\t1\t1\t1\t12\t20\t16\t25\t91\tHeading\n" +
		"bad row\n5\t1\t1\t2\t1\t1\t10\t217\t20\t30\t99\t2x\n" +
		"5\t1\t1\t2\t1\t2\t50\t219\t20\t30\t99\tOrb\n"
	if got := unpack(tsv, 3, 100); !slices.Equal(got, []string{"Heading", "", "2x Orb"}) {
		t.Fatal(got)
	}
}

func TestScrollDuringReadAndClose(t *testing.T) {
	const h = 1385
	first := sample(h, true, [2]int{255, 0}, [2]int{600, 4})
	second := sample(h, true, [2]int{403, 4}, [2]int{633, 8})
	now := first
	inFlight := make(chan struct{})
	scrolled := make(chan struct{})
	calls := 0
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	r := reader{open: fakeMarket, ocr: func(ctx context.Context, lines []strip) ([]string, error) {
		calls++
		if calls == 1 {
			close(inFlight)
			select {
			case <-scrolled:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return []string{"Runeshape Combinations", "1x Divine Orb", "3x Artificer's Orb"}, nil
		}
		if len(lines) != 1 || lines[0].y != 633 {
			t.Errorf("re-read cached row or missed new row")
		}
		return []string{"2x Artificer's Orb"}, nil
	}}
	grab := func(ctx context.Context) (image.Image, error) {
		if now == first {
			select {
			case <-inFlight:
				now = second
				close(scrolled)
			default:
			}
		}
		return now, nil
	}
	var shown []Label
	err := r.track(ctx, h, grab, func(labels []Label) {
		for _, label := range labels {
			if label.Y == 255 || label.Y == 600 {
				t.Errorf("late result on old row: %v", label)
			}
		}
		shown = labels
		if len(labels) == 2 {
			now = sample(h, false, [2]int{633, 8})
		}
	}, time.Millisecond)
	if err != nil || calls != 2 || !slices.Equal(shown, []Label{{403, "3 ex", true}, {633, "2 ex", false}}) {
		t.Fatal(err, calls, shown)
	}
}

func TestCloseCancelsPendingRead(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	r := reader{ocr: func(ctx context.Context, _ []strip) ([]string, error) {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil, ctx.Err()
	}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	grab := func(context.Context) (image.Image, error) {
		select {
		case <-started:
			return sample(1385, false), nil
		default:
			return sample(1385, true), nil
		}
	}
	if err := r.track(ctx, 1385, grab, func([]Label) { t.Error("unexpected labels") }, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("OCR did not stop")
	}
}

func TestUnrelatedScreenNeverLooksUpPrices(t *testing.T) {
	r := reader{ocr: func(context.Context, []strip) ([]string, error) {
		return []string{"Inventory", "3x Artificer's Orb"}, nil
	}}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	err := r.track(ctx, 1385, func(context.Context) (image.Image, error) { return sample(1385, true, [2]int{550, 1}), nil }, func([]Label) { t.Error("unexpected prices") }, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
}

func fakeMarket(context.Context) (*market, error) {
	return &market{league: "Test", byType: map[string]map[string]unit{}, get: func(context.Context, string, string) (*sources.NinjaExchangeOverview, *sources.Response, error) {
		ov := &sources.NinjaExchangeOverview{
			Core:  sources.NinjaCore{Primary: "divine", Rates: map[string]float64{"exalted": 200}, Items: []sources.NinjaItem{{ID: "divine", Name: "Divine Orb"}}},
			Items: []sources.NinjaItem{{ID: "orb", Name: "Artificer's Orb"}},
			Lines: []sources.NinjaExchangeLine{{ID: "orb", PrimaryValue: 0.005}},
		}
		return ov, &sources.Response{}, nil
	}}, nil
}

func TestSmallBackgroundVariationCannotReplaceADigit(t *testing.T) {
	f := inspect(sample(1385, true, [2]int{255, 0}), 1385)
	row := f.rows[0]
	key, w := row.key(), row.mask.Bounds().Dx()
	row.mask.Pix[24] = 0
	if !sameInk(key, row.key(), w) {
		t.Error("small background variation missed")
	}
	for i := range 12 {
		row.mask.Pix[24+w*i] = 0
	}
	if sameInk(key, row.key(), w) {
		t.Error("changed digit read as the previous stack")
	}
}

func TestRapidScrollSuppressesIntermediatePositions(t *testing.T) {
	r := reader{open: fakeMarket, ocr: func(ctx context.Context, lines []strip) ([]string, error) {
		return []string{"Runeshape Combinations", "3x Artificer's Orb"}, nil
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var seen []int
	step := -1
	grab := func(context.Context) (image.Image, error) {
		if step < 0 {
			return sample(1385, true, [2]int{600, 0}), nil
		}
		if step > 4 {
			return nil, nil
		}
		y := []int{550, 490, 450, 403, 403}[step]
		step++
		return sample(1385, true, [2]int{y, 0}), nil
	}
	err := r.track(ctx, 1385, grab, func(labels []Label) {
		if len(labels) == 0 {
			seen = append(seen, 0)
			return
		}
		seen = append(seen, labels[0].Y)
		if step < 0 {
			step = 0
		}
	}, time.Millisecond)
	if err != nil || !slices.Equal(seen, []int{600, 0, 403}) {
		t.Fatal(err, seen)
	}
}
