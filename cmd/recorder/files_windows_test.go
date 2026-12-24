package main

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// What is copied is what a chat pastes: a text as a text, a recording as a file. In a window station of the test's own: the
// clipboard of the person at the computer is not touched.
func TestClipboard(t *testing.T) {
	h, _, err := user32.NewProc("CreateWindowStationW").Call(0, 0, 0x37F, 0)
	if h == 0 {
		t.Skip("no window station: ", err)
	}
	if ok, _, err := user32.NewProc("SetProcessWindowStation").Call(h); ok == 0 {
		t.Skip("no window station: ", err)
	}
	get := func(format uintptr, read func(h uintptr)) {
		t.Helper()
		if ok, _, err := user32.NewProc("OpenClipboard").Call(0); ok == 0 {
			t.Fatal(err)
		}
		defer user32.NewProc("CloseClipboard").Call()
		h, _, err := user32.NewProc("GetClipboardData").Call(format)
		if h == 0 {
			t.Fatalf("format %d is not there: %v", format, err)
		}
		read(h)
	}
	if err := copyText(0, "Привет,\nмир"); err != nil {
		t.Fatal(err)
	}
	k := windows.NewLazySystemDLL("kernel32.dll")
	get(13, func(h uintptr) {
		p, _, _ := k.NewProc("GlobalLock").Call(h)
		defer k.NewProc("GlobalUnlock").Call(h)
		if s := windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&p))); s != "Привет,\r\nмир" {
			t.Errorf("%q", s)
		}
	})
	path := filepath.Join(t.TempDir(), "Встреча 2026-12-24 10-18-05.ogg")
	if err := copyFile(0, path); err != nil {
		t.Fatal(err)
	}
	get(15, func(h uintptr) {
		query := windows.NewLazySystemDLL("shell32.dll").NewProc("DragQueryFileW")
		var b [600]uint16
		n, _, _ := query.Call(h, 0xFFFFFFFF, 0, 0)
		query.Call(h, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		if s := windows.UTF16ToString(b[:]); n != 1 || s != path {
			t.Errorf("%d files: %q", n, s)
		}
	})
}

// Into the real Recycle Bin (RECORDER_BIN=folder of the test's own): the files go, one that is held does not.
func TestRecycleLive(t *testing.T) {
	dir := os.Getenv("RECORDER_BIN")
	if dir == "" {
		t.Skip("RECORDER_BIN is not set")
	}
	a, b := filepath.Join(dir, "aidevance-try-1.ogg"), filepath.Join(dir, "aidevance-try-1 — текст (русский).txt")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte("try"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := recycle(0, a); err == nil {
		t.Error("a file that is held was taken")
	} else {
		t.Log(err)
	}
	f.Close()
	if err := recycle(0, a, b); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{a, b} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s is there", p)
		}
	}
}
