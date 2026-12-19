//go:build !windows

package clipboard

import (
	"errors"
	"slices"
	"testing"
	"time"
)

type fakeX11 struct {
	clip      string
	afterCopy string
	sent      bool
	sendErr   error
	t         time.Time
}

func (f *fakeX11) system() x11System {
	return x11System{
		clear: func() error { f.clip = ""; return nil },
		send: func() error {
			if f.sendErr != nil {
				return f.sendErr
			}
			f.sent = true
			f.clip = f.afterCopy
			return nil
		},
		read:  func() (string, error) { return f.clip, nil },
		now:   func() time.Time { return f.t },
		sleep: func(d time.Duration) { f.t = f.t.Add(d) },
	}
}

func TestCopyX11(t *testing.T) {
	f := &fakeX11{clip: "old text", afterCopy: "Item Class: Rings"}
	got, err := copyX11(f.system())
	if err != nil || got != "Item Class: Rings" {
		t.Fatalf("copyX11 = %q, %v", got, err)
	}

	f = &fakeX11{clip: "old text"}
	if _, err := copyX11(f.system()); !errors.Is(err, ErrNoText) {
		t.Fatalf("nothing copied: err = %v, want ErrNoText (old text must not be priced)", err)
	}

	f = &fakeX11{sendErr: errors.New("no xdotool")}
	var ce *CopyError
	if _, err := copyX11(f.system()); !errors.As(err, &ce) {
		t.Fatalf("send failed: err = %v, want CopyError", err)
	}
}

func TestX11CopyArgsNeverClearModifiers(t *testing.T) {
	if slices.Contains(x11CopyArgs, "--clearmodifiers") {
		t.Fatal("--clearmodifiers leaves Ctrl stuck under XWayland")
	}
	if !slices.Contains(x11CopyArgs, "keyup") || !slices.Contains(x11CopyArgs, "Control_L") {
		t.Fatal("Ctrl must be released after the copy")
	}
}
