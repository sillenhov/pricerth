package runeshape

import (
	"context"
	"image"
	"slices"
	"strings"
	"time"
)

// Label is centered at Y in client pixels. Best marks the most valuable
// visible stack, independent of its display currency.
type Label struct {
	Y    int
	Text string
	Best bool
}
type quote struct {
	text  string
	value float64
}

func (s strip) key() string { return string(s.mask.Pix) }

func isTitle(text string) bool {
	const title = "runeshapecombinations"
	name := strings.Trim(strings.ToLower(strings.Join(strings.Fields(text), "")), ",.")
	// The handwritten heading often merges adjacent letters at small sizes.
	// Fuzzy matching is confined to this heading, never to rewards or quantities.
	if len(name) < len(title)-4 || len(name) > len(title)+4 {
		return false
	}
	var cost [len(title) + 1]int
	for j := range cost {
		cost[j] = j
	}
	for i := range len(name) {
		prev := cost[0]
		cost[0] = i + 1
		for j := range len(title) {
			change := prev
			if name[i] != title[j] {
				change++
			}
			prev = cost[j+1]
			cost[j+1] = min(change, prev+1, cost[j]+1)
		}
	}
	return cost[len(title)] <= 4
}

// Compare the entire header to the verified title on every frame, including
// while an OCR or exchange request is still in flight.
func sameTitle(a, b strip) bool {
	if a.mask == nil || b.mask == nil || len(a.mask.Pix) != len(b.mask.Pix) {
		return false
	}
	changed := 0
	for i, c := range a.mask.Pix {
		if c != b.mask.Pix[i] {
			changed++
		}
	}
	return changed < len(a.mask.Pix)/24
}

// Parchment brightness can thicken every glyph slightly after scrolling.
// Only reuse a reading when one mask contains the other, and no small
// region (especially a single digit) has changed substantially.
func sameInk(a, b string, width int) bool {
	if len(a) != len(b) || width < 16 {
		return false
	}
	var changes [16]int
	added, lost := 0, 0
	for i := 0; i < len(a); i++ {
		if a[i] == b[i] {
			continue
		}
		if a[i] == 0 {
			added++
		} else {
			lost++
		}
		bin := (i % width) * len(changes) / width
		changes[bin]++
		if added > 0 && lost > 0 || changes[bin] > len(a)/1250 || added+lost > len(a)/300 {
			return false
		}
	}
	return true
}

type readings map[string]quote

func (cache readings) visible(rows []strip) ([]Label, []strip) {
	var labels []Label
	var missing []strip
	best := -1
	bestValue := 0.0
	for _, row := range rows {
		key := row.key()
		q, ok := cache[key]
		if !ok {
			for mask, prev := range cache {
				if prev.value > 0 && sameInk(mask, key, row.mask.Bounds().Dx()) {
					if ok && q != prev {
						ok = false
						break
					}
					q, ok = prev, true
				}
			}
		}
		if !ok {
			missing = append(missing, row)
			continue
		}
		if q.text == "" {
			continue
		}
		if q.value > bestValue {
			best = len(labels)
			bestValue = q.value
		}
		labels = append(labels, Label{Y: row.y, Text: q.text})
	}
	if best >= 0 {
		labels[best].Best = true
	}
	return labels, missing
}

type capture func(context.Context) (image.Image, error)
type recognize func(context.Context, []strip) ([]string, error)

type reader struct {
	ocr    recognize
	open   func(context.Context) (*market, error)
	prices *market
}

type result struct {
	quotes readings
	err    error
}

// Only one batch runs at a time. The first must verify the title before
// looking up a league or making any market requests.
func (r *reader) lookup(ctx context.Context, title strip, rows []strip) result {
	lines := rows
	if r.prices == nil {
		lines = append([]strip{title}, rows...)
	}
	text, err := r.ocr(ctx, lines)
	if err != nil || len(text) != len(lines) {
		return result{err: err}
	}
	if r.prices == nil {
		if !isTitle(text[0]) {
			return result{}
		}
		r.prices, err = r.open(ctx)
		if err != nil {
			return result{err: err}
		}
		text = text[1:]
	}
	return result{quotes: r.prices.lookup(ctx, rows, text)}
}

// Track returns when the panel closes, the game loses focus or the caller
// cancels. The caller owns the lifetime of the click-through window.
func Track(ctx context.Context, height int, grab capture, show func([]Label)) error {
	r := reader{ocr: read, open: newMarket}
	return r.track(ctx, height, grab, show, 100*time.Millisecond)
}

func (r *reader) track(ctx context.Context, height int, grab capture, show func([]Label), interval time.Duration) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var title strip
	ready := make(chan result, 1)
	busy, verified := false, false
	known := make(readings)
	var previous []Label
	var last []strip
	moving := false
	for {
		img, err := grab(ctx)
		if err != nil || img == nil {
			return err
		}
		f := inspect(img, height)
		if title.mask == nil {
			title = f.title
			last = f.rows
		}
		if !sameTitle(title, f.title) {
			return nil
		}
		select {
		case res := <-ready:
			if res.err != nil || res.quotes == nil {
				return res.err
			}
			// Limit memory even if a tooltip produces a stream of unique masks.
			if len(known) > 192 {
				clear(known)
			}
			for k, q := range res.quotes {
				known[k] = q
			}
			busy, verified = false, true
		default:
		}
		// A fast wheel movement passes through intermediate rows. Clear the
		// previous prices immediately, and require two matching positions before
		// drawing again or spending time on OCR. Check faster while moving.
		changed := !slices.EqualFunc(last, f.rows, func(a, b strip) bool { return a.y == b.y })
		last = f.rows
		if changed != moving {
			moving = changed
			if moving {
				ticker.Reset(min(interval, 50*time.Millisecond))
			} else {
				ticker.Reset(interval)
			}
		}
		var labels []Label
		var missing []strip
		if !moving {
			labels, missing = known.visible(f.rows)
		}
		if !slices.Equal(labels, previous) {
			show(labels)
			previous = labels
		}
		if !moving && !busy && (!verified || len(missing) > 0) {
			busy = true
			go func() { ready <- r.lookup(ctx, title, missing) }()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
