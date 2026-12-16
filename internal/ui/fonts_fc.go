//go:build !windows

package ui

/*
#cgo pkg-config: fontconfig
#include <stdlib.h>
#include <fontconfig/fontconfig.h>
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// addAppFontDir adds the fonts in dir to fontconfig's current configuration
// as application fonts (FcConfigAppFontAddDir), so Pango finds them. Call it
// before GTK initialises.
func addAppFontDir(dir string) error {
	cdir := C.CString(dir)
	defer C.free(unsafe.Pointer(cdir))
	if C.FcConfigAppFontAddDir(nil, (*C.FcChar8)(unsafe.Pointer(cdir))) == C.FcFalse {
		return fmt.Errorf("fontconfig could not add %s", dir)
	}
	return nil
}
