// Package wasapi - the sources of a recording on Windows (LOGIC Л1, Л3): the default microphone and what the default
// speakers play. A device gone or another one made the default - it is opened again by itself.
package wasapi

/*
#cgo LDFLAGS: -lole32 -loleaut32 -luuid
#include "capture.h"
*/
import "C"

import (
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
)

// Clock - the clock of the blocks: QueryPerformanceCounter.
func Clock() time.Duration { return time.Duration(C.cap_now()) * 100 }

var (
	ErrNoDevice = lang.E("no device found", "устройство не найдено")
	ErrDenied   = lang.E("Windows gives no access", "Windows не даёт доступ")
	ErrBusy     = lang.E("another program holds the device", "устройство занято другой программой")
)

func reason(hr C.long) error {
	switch uint32(hr) {
	case 0x80070490: // E_NOTFOUND
		return ErrNoDevice
	case 0x80070005: // E_ACCESSDENIED
		return ErrDenied
	case 0x8889000A: // AUDCLNT_E_DEVICE_IN_USE
		return ErrBusy
	}
	return lang.E("the device did not open (0x%08x)", "устройство не открылось (0x%08x)", uint32(hr))
}

type source struct{ loopback C.int }

// Microphone - the default one.
func Microphone() engine.Source { return source{0} }

// Computer - what the default speakers play.
func Computer() engine.Source { return source{1} }

func (s source) Run(stop <-chan struct{}, got func(engine.Block), state func(engine.State)) {
	runtime.LockOSThread() // COM belongs to the thread
	defer runtime.UnlockOSThread()
	wait := func(d time.Duration) bool {
		select {
		case <-stop:
			return false
		case <-time.After(d):
			return true
		}
	}
	for {
		var hr C.long
		c := C.cap_open(s.loopback, &hr)
		if c == nil {
			state(engine.State{Err: reason(hr)})
			if !wait(time.Second) {
				return
			}
			continue
		}
		again := s.read(c, wait, got, state)
		C.cap_close(c)
		if !again || !wait(200*time.Millisecond) {
			return
		}
	}
}

// read until the device is to be opened again (true) or the source is stopped.
func (s source) read(c *C.cap, wait func(time.Duration) bool, got func(engine.Block), state func(engine.State)) bool {
	name := make([]uint16, 128)
	C.cap_name(c, (*C.wchar_t)(unsafe.Pointer(&name[0])), 128)
	st := engine.State{Device: syscall.UTF16ToString(name), Muted: C.cap_muted(c) != 0}
	state(st)
	buf := make([]float32, engine.Rate)
	looked := time.Now()
	for {
		for {
			var t C.longlong
			n := C.cap_next(c, (*C.float)(unsafe.Pointer(&buf[0])), C.int(len(buf)), &t)
			if n < 0 {
				return true
			}
			if n == 0 {
				break
			}
			got(engine.Block{At: time.Duration(t) * 100, PCM: append([]float32(nil), buf[:n]...)})
		}
		if time.Since(looked) > time.Second {
			looked = time.Now()
			if C.cap_moved(c) != 0 {
				return true
			}
			if m := C.cap_muted(c) != 0; m != st.Muted {
				st.Muted = m
				state(st)
			}
		}
		if !wait(10 * time.Millisecond) {
			return false
		}
	}
}
