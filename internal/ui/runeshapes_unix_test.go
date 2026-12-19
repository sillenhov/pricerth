//go:build !windows

package ui

import (
	"image"
	"testing"
)

func TestRunePixelsReadGreenAndRejectWrongCapture(t *testing.T) {
	size := image.Pt(2, 2)
	const header = "P6\n2 2\n255\n"
	const rgb = "\x0a\x23\x20\xff\x00\x88\x10\xff\x00\x01\x45\x03"
	img, err := runePixels([]byte(header+rgb), size)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []byte{0x23, 0, 255, 0x45} {
		if got := img.GrayAt(i%2, i/2).Y; got != want {
			t.Errorf("pixel %d got %d want %d", i, got, want)
		}
	}
	for _, raw := range []string{"", header, header + rgb[:11], header + rgb + "x", "P6\n1 4\n255\n" + rgb, "P5\n2 2\n255\n" + rgb} {
		if _, err := runePixels([]byte(raw), size); err == nil {
			t.Errorf("accepted invalid %d-byte capture", len(raw))
		}
	}
}
