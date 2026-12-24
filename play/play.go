//go:build windows || android

// Package play - a recording heard in the program: from any place of it, both sources in both ears.
package play

/*
#cgo windows LDFLAGS: -lwinmm
#cgo android CFLAGS: -D__ANDROID_UNAVAILABLE_SYMBOLS_ARE_WEAK__
#cgo android LDFLAGS: -laaudio
#include "out.h"
*/
import "C"

import (
	"os"
	"sync"
	"time"
	"unsafe"

	"aidevance-recorder/lang"
	"aidevance-recorder/oggopus"
	"aidevance-recorder/opus"
)

// Player of one recording at a time.
type Player struct {
	mu   sync.Mutex
	path string
	at   time.Duration
	on   bool
	err  error
	stop chan struct{}
	done chan struct{}
}

// Play a recording from a place in it; what was played before stops.
func (p *Player) Play(path string, from time.Duration) {
	p.Stop()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.path, p.at, p.on, p.err = path, from, true, nil
	p.stop, p.done = make(chan struct{}), make(chan struct{})
	go func(stop, done chan struct{}) {
		defer close(done)
		err := p.run(path, from, stop)
		p.mu.Lock()
		p.on, p.err = false, err
		p.mu.Unlock()
	}(p.stop, p.done)
}

// Stop - the place is kept.
func (p *Player) Stop() {
	p.mu.Lock()
	stop, done := p.stop, p.done
	p.stop = nil
	p.mu.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}
}

// State - what is played, where it is, whether the sound goes on, what went wrong.
func (p *Player) State() (path string, at time.Duration, on bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.path, p.at, p.on, p.err
}

const packet = 960 // samples in a packet of a recording: 20 ms

func (p *Player) run(path string, from time.Duration, stop <-chan struct{}) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r, err := oggopus.NewReader(f)
	if err != nil {
		return err
	}
	d, err := opus.NewDecoder(r.Channels, 48000)
	if err != nil {
		return err
	}
	defer d.Close()
	first := int64(from * 48000 / time.Second)
	warm := first - 4*packet // the decoder needs a little before the place to sound right
	at := int64(-r.PreSkip)
	var pcm []int16
	next := func() (bool, error) { // the next packet's sound that is to be heard
		b, err := r.Next()
		if err != nil {
			return false, nil
		}
		was := at
		at += packet
		if at <= warm {
			return true, nil
		}
		s, err := d.Decode(b)
		if err != nil {
			return true, nil // a spoilt packet
		}
		n := len(s) / r.Channels
		for i := range n {
			if was+int64(i) < max(first, 0) {
				continue
			}
			v := s[i*r.Channels]
			if r.Channels == 2 {
				v += s[i*2+1]
			}
			pcm = append(pcm, int16(max(-1, min(1, v))*32767))
		}
		return true, nil
	}
	var code C.int
	o := C.out_open(&code)
	if o == nil {
		return lang.E("the sound does not start (error %d)", "звук не включается (ошибка %d)", int(code))
	}
	defer C.out_close(o)
	place := func() {
		p.mu.Lock()
		p.at = from + time.Duration(C.out_heard(o))*time.Second/48000
		p.mu.Unlock()
	}
	for more := true; more || len(pcm) > 0; {
		for more && len(pcm) < C.out_samples {
			select {
			case <-stop:
				return nil
			default:
			}
			if more, err = next(); err != nil {
				return err
			}
		}
		n := min(len(pcm), C.out_samples)
		if n == 0 {
			break
		}
		select {
		case <-stop:
			place()
			return nil
		default:
		}
		switch C.out_write(o, (*C.short)(unsafe.Pointer(&pcm[0])), C.int(n)) {
		case 1:
			pcm = append(pcm[:0], pcm[n:]...)
		case -1:
			return lang.E("the sound device went away", "устройство звука отключилось")
		}
		place()
	}
	for C.out_busy(o) != 0 {
		select {
		case <-stop:
			place()
			return nil
		case <-time.After(20 * time.Millisecond):
			place()
		}
	}
	p.mu.Lock()
	p.at = 0 // heard to the end: the next time from the start
	p.mu.Unlock()
	return nil
}
