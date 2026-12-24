package main

import (
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"aidevance-recorder/lang"
)

var shFileOperation = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

// recycle files: into the Recycle Bin, where the person can take them back from. Where there is no bin (a stick, a network
// folder) Windows itself asks before they are gone for good.
func recycle(owner uintptr, paths ...string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// whoever has just looked into a file, an antivirus say, lets go of it in a moment; Windows itself waits 2 s each time
	for begun := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		var from []uint16
		for _, p := range paths {
			if _, err := os.Stat(p); err != nil {
				continue // it is in the bin already
			}
			u, err := windows.UTF16FromString(p)
			if err != nil {
				return err
			}
			from = append(from, u...)
		}
		if len(from) == 0 {
			return nil
		}
		from = append(from, 0)
		op := struct {
			hwnd    uintptr
			what    uint32
			from    *uint16
			to      *uint16
			flags   uint16
			aborted int32
			names   uintptr
			title   *uint16
		}{hwnd: owner, what: 3 /* FO_DELETE */, from: &from[0],
			flags: 0x40 | 0x10 | 0x4 | 0x400 | 0x4000} // ALLOWUNDO, NOCONFIRMATION, SILENT, NOERRORUI, WANTNUKEWARNING
		r, _, _ := shFileOperation.Call(uintptr(unsafe.Pointer(&op)))
		runtime.KeepAlive(from)
		if r == 0 && op.aborted != 0 { // Windows asked - no bin there - and the person said no
			return lang.E("cancelled", "отменено")
		}
		if r == 0 {
			return nil
		}
		if time.Since(begun) > 4*time.Second {
			return lang.E("Windows did not let go of the file (%d). It may be open in another program", "Windows не отдала файл (%d). Возможно, он открыт в другой программе", int(r))
		}
	}
}

// clip puts what is in blocks of the clipboard's formats onto it. owner - a window: a clipboard emptied for nobody may refuse
// what is put on it.
func clip(owner uintptr, blocks map[uint32][]byte) error {
	runtime.LockOSThread() // the clipboard belongs to a thread while it is open
	defer runtime.UnlockOSThread()
	k := windows.NewLazySystemDLL("kernel32.dll")
	var ok uintptr
	var err error
	for range 20 { // another program may hold it for a moment
		if ok, _, err = user32.NewProc("OpenClipboard").Call(owner); ok != 0 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if ok == 0 {
		return err
	}
	defer user32.NewProc("CloseClipboard").Call()
	user32.NewProc("EmptyClipboard").Call()
	for format, b := range blocks {
		h, _, err := k.NewProc("GlobalAlloc").Call(2 /* GMEM_MOVEABLE */, uintptr(len(b)))
		if h == 0 {
			return err
		}
		p, _, err := k.NewProc("GlobalLock").Call(h)
		if p == 0 {
			k.NewProc("GlobalFree").Call(h)
			return err
		}
		k.NewProc("RtlMoveMemory").Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		k.NewProc("GlobalUnlock").Call(h)
		if ok, _, err = user32.NewProc("SetClipboardData").Call(uintptr(format), h); ok == 0 {
			k.NewProc("GlobalFree").Call(h)
			return err
		} // the clipboard has the memory now
	}
	return nil
}

func bytesOf(u []uint16) []byte {
	b := make([]byte, 0, 2*len(u))
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	return b
}

// copyFile to the clipboard as Explorer's «Copy» does: Ctrl+V in a messenger or a letter attaches it.
func copyFile(owner uintptr, path string) error {
	u, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	drop := make([]byte, 20) // DROPFILES: the list is after it, in wide letters, with an empty name at its end
	drop[0], drop[16] = 20, 1
	blocks := map[uint32][]byte{15 /* CF_HDROP */ : append(drop, bytesOf(append(u, 0))...)}
	name, _ := windows.UTF16PtrFromString("Preferred DropEffect")
	if id, _, _ := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(name))); id != 0 {
		blocks[uint32(id)] = []byte{1, 0, 0, 0} // copied, not moved
	}
	return clip(owner, blocks)
}
