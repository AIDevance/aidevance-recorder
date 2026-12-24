// Package mic - the source of a recording on Android (LOGIC §5): the phone's microphone. Taken away - by a call, by another
// microphone plugged in - it is opened again by itself.
package mic

/*
#cgo CFLAGS: -D__ANDROID_UNAVAILABLE_SYMBOLS_ARE_WEAK__
#cgo LDFLAGS: -laaudio
#include "mic_android.h"
*/
import "C"

import (
	"time"
	"unsafe"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
)

// Clock - the clock of the blocks: CLOCK_MONOTONIC.
func Clock() time.Duration { return time.Duration(C.mic_now()) }

var (
	ErrDenied = lang.E("the program has no access to the microphone", "программе не разрешён микрофон")
	ErrBusy   = lang.E("another program holds the microphone", "микрофон занят другой программой")
)

type source struct{ allowed func() bool }

// Microphone of the phone. allowed - whether the person lets the program use it.
func Microphone(allowed func() bool) engine.Source { return source{allowed} }

func (s source) Run(stop <-chan struct{}, got func(engine.Block), state func(engine.State)) {
	wait := func(d time.Duration) bool {
		select {
		case <-stop:
			return false
		case <-time.After(d):
			return true
		}
	}
	buf := make([]float32, engine.Rate/10)
	for {
		if !s.allowed() {
			state(engine.State{Err: ErrDenied})
			if !wait(500 * time.Millisecond) {
				return
			}
			continue
		}
		var code C.int
		m := C.mic_open(&code)
		if m == nil {
			err := ErrBusy
			if code != -889 && code != -896 { // DISCONNECTED - UNAVAILABLE
				err = lang.E("the microphone did not open (%d)", "микрофон не открылся (%d)", int(code))
			}
			state(engine.State{Err: err})
			if !wait(time.Second) {
				return
			}
			continue
		}
		state(engine.State{})
		for {
			select {
			case <-stop:
				C.mic_close(m)
				return
			default:
			}
			var t C.int64_t
			n := C.mic_read(m, (*C.float)(unsafe.Pointer(&buf[0])), C.int(len(buf)/5), &t)
			if n < 0 {
				break
			}
			if n > 0 {
				got(engine.Block{At: time.Duration(t), PCM: append([]float32(nil), buf[:n]...)})
			}
		}
		C.mic_close(m)
		if !wait(200 * time.Millisecond) {
			return
		}
	}
}

// None - a source there is nothing to hear from: the phone's own sound, until it is made.
type None struct{}

func (None) Run(stop <-chan struct{}, _ func(engine.Block), _ func(engine.State)) { <-stop }
