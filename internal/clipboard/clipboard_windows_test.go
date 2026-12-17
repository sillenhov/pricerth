package clipboard

import (
	"context"
	"errors"
	"testing"
	"unsafe"
)

func TestGameTitle(t *testing.T) {
	for title, want := range map[string]bool{
		"Path of Exile 2": true, "  path of exile 2  ": true,
		"": false, "Path of Exile": false, "Path of Exile 2 - Browser": false,
		"Guide to Path of Exile 2": false,
	} {
		if gameTitle(title) != want {
			t.Errorf("unexpected title check for %q", title)
		}
	}
}

func TestInputLayout(t *testing.T) {
	// SendInput's INPUT has a 32-byte union after the type and padding.
	var k keyInput
	if unsafe.Sizeof(k) != 40 || unsafe.Offsetof(k.Key) != 8 || unsafe.Offsetof(k.Flags) != 12 || unsafe.Offsetof(k.Extra) != 24 {
		t.Fatal("input layout does not match Win64")
	}
}

func TestOneReadPerFreshCopy(t *testing.T) {
	bad := errors.New("busy")
	for _, tc := range []struct {
		name, text       string
		readErr, wantErr error
	}{
		{"empty", "", nil, ErrNoText},
		{"non-item", "not an item", nil, ErrNoText},
		{"busy", "", bad, bad},
		{"item", "Item Class: Rings", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			polls, reads := 0, 0
			text, err := waitForItem(t.Context(), func() (bool, bool) {
				polls++
				return polls > 1, true
			}, func() (string, error) {
				reads++
				return tc.text, tc.readErr
			})
			if polls != 2 || reads != 1 || err != tc.wantErr || (err == nil && text != tc.text) || (err != nil && text != "") {
				t.Fatalf("polls %d, reads %d, text %q, err %v", polls, reads, text, err)
			}
		})
	}
}

func TestCopyAbandonedBeforeReading(t *testing.T) {
	for _, focused := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		if focused {
			cancel()
		}
		_, err := waitForItem(ctx, func() (bool, bool) { return true, focused }, func() (string, error) {
			t.Error("read after supersession or focus change")
			return "", nil
		})
		cancel()
		if err != context.Canceled {
			t.Fatalf("focus %v, got %v", focused, err)
		}
	}
}
