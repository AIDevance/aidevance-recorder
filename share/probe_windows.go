package share

// #include "share.h"
import "C"

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// probe - what the share window would be given.
func probe(title, text, path string) (words, files bool, name string, err error) {
	t, x, file, err := open(title, text, path)
	if err != nil {
		return
	}
	var a, b C.int
	var n [600]uint16
	if hr := C.share_probe(t, x, file, &a, &b, (*C.wchar_t)(unsafe.Pointer(&n[0])), C.int(len(n))); hr < 0 {
		return false, false, "", failed(hr)
	}
	return a != 0, b != 0, windows.UTF16ToString(n[:]), nil
}

// asked - how many times a share window has taken what is shared from us, and what came of the last time.
func asked() (n int, err error) {
	var hr C.HRESULT
	if n = int(C.share_asked(&hr)); hr < 0 {
		err = failed(hr)
	}
	return
}
