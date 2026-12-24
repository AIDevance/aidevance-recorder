//go:build windows || android

package speech

/*
#cgo CFLAGS: -Wno-unused-function
#include <stdlib.h>
#include "engine.h"
*/
import "C"

import (
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"aidevance-recorder/lang"
)

// SampleRate of the sound the models hear: mono, 16 kHz.
const SampleRate = 16000

var (
	loadMu sync.Mutex
	dlls   *C.sp_dlls // once for the process
)

func load(dir string) (*C.sp_dlls, error) {
	loadMu.Lock()
	defer loadMu.Unlock()
	if dlls != nil {
		return dlls, nil
	}
	w := C.CString(dir)
	defer C.free(unsafe.Pointer(w))
	var e [300]C.char
	d := C.sp_load(w, &e[0], C.int(len(e)))
	if d == nil {
		return nil, lang.E("the transcription engine did not load: %s", "движок расшифровки не загрузился: %s", C.GoString(&e[0]))
	}
	dlls = d
	return d, nil
}

// Recognizer - a language's model in memory: loading it takes seconds, so it is kept for the whole of a job, and closed
// after it.
type Recognizer struct {
	Lang  Lang
	r     *C.sp_rec
	punct *punctuator // Russian: its model gives bare words
	held  []io.Closer // its files are in use: no program erases them meanwhile
}

// Open the model of a language from the store; both it and the engine must be there (Installed).
func Open(s Store, l Lang) (*Recognizer, error) {
	if !s.Installed(l) {
		return nil, lang.E("the model of this language is not downloaded", "расшифровка на этом языке не скачана")
	}
	engine := s.path(s.pack(Engine))
	dir := s.path(s.pack(string(l)))
	d, err := load(engine)
	if err != nil {
		return nil, err
	}
	name := C.CString(narrow(dir))
	defer C.free(unsafe.Pointer(name))
	ru := C.int(0)
	if l == Russian {
		ru = 1
	}
	r := &Recognizer{Lang: l}
	for _, id := range needs(l) {
		h, err := hold(filepath.Join(s.path(s.pack(id)), "pack.json"))
		if err != nil {
			r.Close()
			return nil, err
		}
		r.held = append(r.held, h)
	}
	if r.r = C.sp_open(d, name, ru); r.r == nil {
		r.Close()
		return nil, lang.E("the speech model did not open", "модель расшифровки не открылась")
	}
	if l == Russian {
		if r.punct, err = openPunct(d, dir); err != nil {
			r.Close()
			return nil, err
		}
	}
	return r, nil
}

// Recognize the words of one piece of sound (SampleRate, mono, at most half a minute). missed - how much of it gave no words:
// noise, music, or a speech the model did not make out (the engine does not tell which); a long one is worth showing to the
// person, so that a text with a hole is not taken for a whole one. Safe on several threads at once.
func (r *Recognizer) Recognize(pcm []float32) (words string, missed time.Duration, err error) {
	var n int
	if r.Lang == English {
		words, n, err = english(pcm, r.one)
	} else if words, err = r.one(pcm); strings.TrimSpace(words) == "" {
		n = len(pcm)
	}
	return words, time.Duration(n) * time.Second / SampleRate, err
}

func (r *Recognizer) one(pcm []float32) (string, error) {
	if len(pcm) == 0 {
		return "", nil
	}
	t := C.sp_recognize(r.r, (*C.float)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)))
	if t == nil {
		return "", lang.E("the sound cannot be recognized", "звук не распознаётся")
	}
	defer C.free(unsafe.Pointer(t))
	return C.GoString(t), nil
}

// Punctuate up to 200 words: the marks and capitals. English comes with them already.
func (r *Recognizer) Punctuate(text string) (string, error) {
	if r.punct == nil {
		return text, nil
	}
	return r.punct.run(text)
}

// Close - the memory is given back; no Recognize may be running.
func (r *Recognizer) Close() {
	if r.punct != nil {
		C.sp_punct_close(r.punct.p)
		r.punct = nil
	}
	if r.r != nil {
		C.sp_close(r.r)
		r.r = nil
	}
	for _, h := range r.held {
		h.Close()
	}
	r.held = nil
}

// Background - the calling OS thread gives way to everything else (a recording, a call), or not any more.
func Background(on bool) {
	v := C.int(0)
	if on {
		v = 1
	}
	C.sp_background(v)
}

type punctuator struct {
	mu    sync.Mutex
	p     *C.sp_punct
	words wordpiece
	label []string
}

func openPunct(d *C.sp_dlls, dir string) (*punctuator, error) {
	w, label, err := readPunct(dir)
	if err != nil {
		return nil, err
	}
	m := C.CString(filepath.Join(dir, "punct.int8.onnx"))
	defer C.free(unsafe.Pointer(m))
	var e [300]C.char
	p := C.sp_punct_open(d, m, &e[0], C.int(len(e)))
	if p == nil {
		return nil, lang.E("punctuation: %s", "знаки препинания: %s", C.GoString(&e[0]))
	}
	return &punctuator{p: p, words: w, label: label}, nil
}

func (p *punctuator) run(text string) (string, error) {
	ids, words, first := p.words.encode(text)
	if len(words) == 0 {
		return "", nil
	}
	if len(ids) > maxTokens {
		return "", lang.E("punctuation: too long a piece", "знаки препинания: слишком длинный кусок")
	}
	out := make([]int32, len(ids))
	var e [300]C.char
	p.mu.Lock()
	bad := C.sp_punct_run(p.p, (*C.int64_t)(unsafe.Pointer(&ids[0])), C.int(len(ids)), C.int(len(p.label)),
		(*C.int32_t)(unsafe.Pointer(&out[0])), &e[0], C.int(len(e)))
	p.mu.Unlock()
	if bad != 0 {
		return "", lang.E("punctuation: %s", "знаки препинания: %s", C.GoString(&e[0]))
	}
	labels := make([]string, len(words))
	for i, f := range first {
		labels[i] = p.label[out[f]]
	}
	return dress(words, labels), nil
}
