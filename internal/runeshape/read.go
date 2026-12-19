// Package runeshape reads visible rewards from the English Runeshape
// Combinations panel. All geometry is in game client coordinates.
package runeshape

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"golang.org/x/image/draw"
)

// Scale converts a distance in the reference layout into client pixels.
func Scale(height, v int) int { return (v*height + 692) / 1385 }

// headerRegion is the only area sampled until the English panel is recognized.
func headerRegion(h int) image.Rectangle {
	// Cover the possible heading positions in one small capture. The
	// game's UI scale can differ from its window scale.
	return image.Rect(Scale(h, 185), Scale(h, 113), Scale(h, 570), Scale(h, 210))
}

// Region contains the panel title and the reward column.
func Region(height int) image.Rectangle {
	return image.Rect(Scale(height, 240), Scale(height, 138), Scale(height, 655), Scale(height, 837))
}

type strip struct {
	y          int
	mask, gray *image.Gray
}

type frame struct {
	height int
	title  strip
	rows   []strip
}

func inspect(img image.Image, h int) frame {
	if img == nil || h < 540 {
		return frame{}
	}
	area := Region(h)
	headerOnly := img.Bounds().Size() == headerRegion(h).Size()
	if headerOnly {
		area = headerRegion(h)
	}
	if img.Bounds().Size() != area.Size() {
		return frame{}
	}
	offset := img.Bounds().Min.Sub(area.Min)
	green := func(x, y int) uint32 {
		_, g, _, _ := img.At(x+offset.X, y+offset.Y).RGBA()
		return g >> 8
	}
	switch raw := img.(type) {
	case *image.RGBA:
		green = func(x, y int) uint32 { return uint32(raw.RGBAAt(x+offset.X, y+offset.Y).G) }
	case *image.Gray:
		green = func(x, y int) uint32 { return uint32(raw.GrayAt(x+offset.X, y+offset.Y).Y) }
	}
	if headerOnly {
		h = headingScale(h, green)
	}
	s := func(i int) int { return Scale(h, i) }
	cut := func(start, end, y, half, black, contrast int) strip {
		w := end - start
		m := image.NewGray(image.Rect(0, 0, w, half*2+1))
		gray := image.NewGray(m.Rect)
		dark, light := 0, 0
		for row := range m.Rect.Dy() {
			for col := range w {
				i := row*w + col
				g := green(start+col, y-half+row)
				gray.Pix[i] = byte(min(255, max(0, int(g)-black)*contrast))
				if g < 90 {
					dark++
				} else {
					m.Pix[i] = 255
				}
				if g > 110 {
					light++
				}
			}
		}
		// Drop tooltip backgrounds, empty areas and dark game scenes.
		if dark < len(m.Pix)/80 || dark > len(m.Pix)/4 || light < len(m.Pix)/3 {
			return strip{}
		}
		return strip{y, m, gray}
	}
	f := frame{height: h, title: cut(s(245), s(460), s(158), s(14), 65, 4)}
	if headerOnly || f.title.mask == nil {
		return f
	}
	// Project ink near the aligned right edge. Separators span the full row,
	// while letters always have light parchment between them.
	first, last := 0, 0
	for y := s(180); y < s(836); y++ {
		ink, paper := 0, 0
		for x := s(540); x < s(650); x++ {
			g := green(x, y)
			if g < 90 {
				ink++
			} else if g > 110 {
				paper++
			}
		}
		if ink >= s(2) && paper > s(52) {
			if first == 0 {
				first = y
			}
			last = y
		} else if first != 0 && y-last > s(3) {
			// At 720p the body of a word without descenders can be six pixels tall.
			if last-first+1 >= s(11) && last-first+1 <= s(24) && first > s(181) {
				start := rewardStart(h, first, last, green)
				line := cut(start, s(652), (first+last)/2, s(13), 30, 2)
				if line.mask != nil {
					f.rows = append(f.rows, line)
				}
			}
			first = 0
		}
	}
	return f
}

// Rewards are right-aligned. Trace ink back to the gap before the quantity.
// Long names can start left of the usual text column. Stop before the
// rune tiles, whose number and position vary from row to row.
func rewardStart(h, first, last int, green func(x, y int) uint32) int {
	left, edge, gap := 0, Scale(h, 240), Scale(h, 16)
	// A five-tile row can leave less space before a long skill than
	// between words. Only narrow the gap at the edge of the fifth tile
	// so a wide space after "3x" cannot strip the stack quantity.
	tile, tight := Scale(h, 310), Scale(h, 12)
	for x := Scale(h, 650); x >= edge; x-- {
		for y := first; y <= last; y++ {
			if green(x, y) < 90 {
				left = x
				break
			}
		}
		if left-x >= gap || x <= tile && left-x >= tight {
			break
		}
	}
	return max(edge, min(Scale(h, 376), left-Scale(h, 6)))
}

// OCR uses a single in-memory page. Position each word by its actual bounding
// box so a skipped or illegible line cannot shift another price up a row.
func page(lines []strip) ([]byte, int) {
	const width, pitch, height, margin = 900, 100, 62, 16
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "P5\n%d %d\n255\n", width, len(lines)*pitch)
	data := bytes.Repeat([]byte{255}, width*len(lines)*pitch)
	target := &image.Gray{Pix: data, Stride: width, Rect: image.Rect(0, 0, width, len(lines)*pitch)}
	for i, line := range lines {
		b := line.gray.Bounds()
		top := i*pitch + margin
		right := margin + min(width-2*margin, b.Dx()*height/b.Dy())
		draw.CatmullRom.Scale(target, image.Rect(margin, top, right, top+height), line.gray, b, draw.Src, nil)
	}
	buf.Write(data)
	return buf.Bytes(), pitch
}

func read(ctx context.Context, lines []strip) ([]string, error) {
	data, pitch := page(lines)
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := tesseract(ctx, "stdin", "stdout", "-l", "eng", "--psm", "6", "-c", "tessedit_create_tsv=1")
	cmd.Env = append(cmd.Environ(), "OMP_THREAD_LIMIT=1")
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("read Runeshape rewards with English Tesseract: %w", err)
	}
	return unpack(string(out), len(lines), pitch), nil
}

func unpack(tsv string, count, pitch int) []string {
	text := make([]string, count)
	for line := range strings.SplitSeq(tsv, "\n") {
		cols := strings.SplitN(line, "\t", 12)
		if len(cols) != 12 || cols[0] != "5" {
			continue
		}
		top, e1 := strconv.Atoi(cols[7])
		h, e2 := strconv.Atoi(cols[9])
		if e1 != nil || e2 != nil || top < 0 || h <= 0 || h >= pitch {
			continue
		}
		i := (top + h/2) / pitch
		if i < count {
			text[i] = strings.TrimSpace(text[i] + " " + cols[11])
		}
	}
	return text
}
