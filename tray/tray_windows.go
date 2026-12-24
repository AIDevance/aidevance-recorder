// Package tray - the program's icon beside the clock: its state, a click, a menu.
package tray

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Item of the menu; an empty one is a line between the others.
type Item struct {
	Text string
	Tick bool
	Off  bool // seen, but not to be chosen
	Bold bool // what a click on the icon does
	Do   func()
}

// Icon of the program.
type Icon struct {
	click func()
	menu  func() []Item
	wnd   uintptr
	again uint32 // «TaskbarCreated»: Explorer was started anew and has forgotten the icons

	mu    sync.Mutex
	shown bool
	res   uint16
	tip   string
	pics  map[uint16]uintptr
}

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmNull        = 0x0000
	wmContextMenu = 0x007b
	wmTray        = 0x8001
	ninSelect     = 0x0400
	ninKeySelect  = 0x0401

	nimAdd, nimModify, nimDelete, nimSetVersion = 0, 1, 2, 4
	nifMessage, nifIcon, nifTip, nifInfo        = 0x01, 0x02, 0x04, 0x10
	nifShowTip                                  = 0x80
)

type notifyIconData struct {
	size             uint32
	wnd              uintptr
	id, flags, msg   uint32
	icon             uintptr
	tip              [128]uint16
	state, stateMask uint32
	info             [256]uint16
	version          uint32
	title            [64]uint16
	infoFlags        uint32
	guid             windows.GUID
	balloon          uintptr
}

type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	iconSm                             uintptr
}

var (
	user32  = windows.NewLazySystemDLL("user32.dll")
	notify  = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	module  = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW")
	defProc = user32.NewProc("DefWindowProcW")
)

func call(name string, a ...uintptr) uintptr { r, _, _ := user32.NewProc(name).Call(a...); return r }

func str(s string) uintptr {
	p, _ := windows.UTF16PtrFromString(s)
	return uintptr(unsafe.Pointer(p))
}

// New icon with the picture of resource res and the words tip. click and what the menu does are called on their own
// goroutines; menu is asked for every time it opens.
func New(res uint16, tip string, click func(), menu func() []Item) (*Icon, error) {
	i := &Icon{click: click, menu: menu, res: res, tip: tip, pics: map[uint16]uintptr{}}
	ready := make(chan error, 1)
	go i.run(ready)
	return i, <-ready
}

func (i *Icon) run(ready chan<- error) {
	runtime.LockOSThread()
	name, _ := windows.UTF16PtrFromString("AIDevanceTray")
	inst, _, _ := module.Call(0)
	c := wndClass{proc: syscall.NewCallback(i.proc), instance: inst, name: name}
	c.size = uint32(unsafe.Sizeof(c))
	call("RegisterClassExW", uintptr(unsafe.Pointer(&c)))
	i.again = uint32(call("RegisterWindowMessageW", str("TaskbarCreated")))
	i.wnd = call("CreateWindowExW", 0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if i.wnd == 0 {
		ready <- errors.New("no window for the tray icon")
		return
	}
	if !i.add() {
		call("DestroyWindow", i.wnd)
		ready <- errors.New("no tray here")
		return
	}
	ready <- nil
	var m struct {
		wnd    uintptr
		msg    uint32
		w, l   uintptr
		time   uint32
		x, y   int32
		hidden uint32
	}
	for int32(call("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		call("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}

func (i *Icon) proc(h, msg, w, l uintptr) uintptr {
	switch {
	case msg == wmTray:
		switch uint32(l & 0xffff) {
		case ninSelect, ninKeySelect:
			go i.click()
		case wmContextMenu:
			i.open(int32(int16(w)), int32(int16(w>>16)))
		}
		return 0
	case i.again != 0 && uint32(msg) == i.again:
		i.add()
		return 0
	}
	r, _, _ := defProc.Call(h, msg, w, l)
	return r
}

// data of the icon as it is now. Under mu.
func (i *Icon) data(flags uint32) *notifyIconData {
	d := &notifyIconData{wnd: i.wnd, id: 1, flags: flags, msg: wmTray}
	d.size = uint32(unsafe.Sizeof(*d))
	if i.pics[i.res] == 0 {
		inst, _, _ := module.Call(0)
		n := call("GetSystemMetrics", 49 /* SM_CXSMICON */)
		i.pics[i.res] = call("LoadImageW", inst, uintptr(i.res), 1 /* IMAGE_ICON */, n, n, 0)
	}
	d.icon = i.pics[i.res]
	put(d.tip[:], i.tip)
	return d
}

func put(to []uint16, s string) {
	u, err := windows.UTF16FromString(s)
	if err == nil {
		copy(to[:len(to)-1], u)
	}
}

func tell(what uintptr, d *notifyIconData) bool {
	r, _, _ := notify.Call(what, uintptr(unsafe.Pointer(d)))
	return r != 0
}

func (i *Icon) add() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	d := i.data(nifMessage | nifIcon | nifTip | nifShowTip)
	i.shown = tell(nimAdd, d) || tell(nimModify, d)
	d.version = 4
	tell(nimSetVersion, d)
	return i.shown
}

// Shown - the icon is there: the program may hide its window.
func (i *Icon) Shown() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.shown
}

// Set the picture and the words, if they are others.
func (i *Icon) Set(res uint16, tip string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.shown && (res != i.res || tip != i.tip) {
		i.res, i.tip = res, tip
		tell(nimModify, i.data(nifIcon|nifTip|nifShowTip))
	}
}

// Say something beside the icon, once.
func (i *Icon) Say(title, text string) {
	i.mu.Lock()
	defer i.mu.Unlock()
	d := i.data(nifInfo)
	put(d.title[:], title)
	put(d.info[:], text)
	tell(nimModify, d)
}

// Remove - before the program ends: Windows would keep a dead icon until the mouse comes to it.
func (i *Icon) Remove() {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.shown {
		tell(nimDelete, i.data(0))
		i.shown = false
	}
}

// open the menu at a point. On the window's thread.
func (i *Icon) open(x, y int32) {
	items := i.menu()
	m := call("CreatePopupMenu")
	defer call("DestroyMenu", m)
	for k, it := range items {
		if it.Text == "" {
			call("AppendMenuW", m, 0x800 /* MF_SEPARATOR */, 0, 0)
			continue
		}
		f := uintptr(0)
		if it.Tick {
			f |= 0x8
		}
		if it.Off {
			f |= 0x1
		}
		call("AppendMenuW", m, f, uintptr(k+1), str(it.Text))
		if it.Bold {
			call("SetMenuDefaultItem", m, uintptr(k+1), 0)
		}
	}
	call("SetForegroundWindow", i.wnd) // without it the menu does not close when one clicks elsewhere
	n := call("TrackPopupMenuEx", m, 0x100|0x80|0x2 /* RETURNCMD NONOTIFY RIGHTBUTTON */, uintptr(x), uintptr(y), i.wnd, 0)
	call("PostMessageW", i.wnd, wmNull, 0, 0)
	if n > 0 && int(n) <= len(items) && items[n-1].Do != nil {
		go items[n-1].Do()
	}
}
