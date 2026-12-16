package clipboard

import (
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
