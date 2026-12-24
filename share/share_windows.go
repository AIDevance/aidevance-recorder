// Package share - the system's «Share» window: a recording or its text goes to a program or a phone that Windows knows.
package share

/*
#cgo CFLAGS: -Wno-unused-parameter
#cgo LDFLAGS: -lruntimeobject -lole32 -luuid
#include "share.h"
*/
import "C"

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"aidevance-recorder/lang"
)

func wide(s string) (*C.wchar_t, error) {
	p, err := windows.UTF16PtrFromString(s)
	return (*C.wchar_t)(unsafe.Pointer(p)), err
}

func failed(hr C.HRESULT) error {
	return lang.E("Windows did not open its share window (0x%08x)", "Windows не открыла своё окно «Поделиться» (0x%08x)", uint32(hr))
}

// open what is shared: the words, or the file if there is one.
func open(title, text, path string) (t, x *C.wchar_t, file unsafe.Pointer, err error) {
	if t, err = wide(title); err != nil {
		return
	}
	if path == "" {
		x, err = wide(text)
		return
	}
	p, err := wide(path)
	if err != nil {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var hr C.HRESULT
	if file = C.share_file(p, &hr); file == nil {
		err = failed(hr)
	}
	return
}

// Show the share window over a window: a file, or with none - a text. on runs a function on the thread of that window and
// waits for it; Show itself is not called there.
func Show(window uintptr, on func(func()), title, text, path string) error {
	t, x, file, err := open(title, text, path)
	if err != nil {
		return err
	}
	var hr C.HRESULT
	on(func() { hr = C.share_show(C.ULONG_PTR(window), t, x, file) })
	if hr < 0 {
		return failed(hr)
	}
	return nil
}
