// Package engine - the recording itself, without a window and without Windows: the sources mixed by the clock (track.go),
// coded and written (LOGIC Л7-Л10). What captures sound is given to it as a Source: WASAPI here, Android's later.
package engine

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"time"

	"aidevance-recorder/lang"
	"aidevance-recorder/oggopus"
	"aidevance-recorder/opus"
)

// Block - sound that came from a source: At - the moment of its first sample by the clock (Clock).
type Block struct {
	At  time.Duration
	PCM []float32 // mono, Rate
}

// State of a source, said to the person in words.
type State struct {
	Device string // the device in use
	Err    error  // it cannot be heard now; the source tries again by itself
	Muted  bool   // muted in Windows
}

// Source - a microphone or the computer's own sound. Run calls got for every block and state for every change until stop
// is closed; it reopens the device by itself.
type Source interface {
	Run(stop <-chan struct{}, got func(Block), state func(State))
}

// Kind of a source: its place in a file with both.
type Kind int

const (
	Mic      Kind = iota // the left channel
	Computer             // the right channel
	kinds
)

const (
	frame     = Rate / 50              // 20 ms
	late      = 300 * time.Millisecond // how long a block may be on its way
	sleepGap  = 30 * time.Second       // the clock jumped this much between two steps: the computer slept (Л10)
	syncEvery = 5 * time.Second
)

// Info - what the window shows.
type Info struct {
	State
	On     bool          // it is listened to
	Peak   float64       // the highest sample since the last look, 0..1
	Silent time.Duration // how long it has been quiet
	Dead   time.Duration // how long there has been nothing at all, not even noise
	Heard  bool          // any block came since it was turned on
}

type input struct {
	src   Source
	stop  chan struct{}
	meter Meter
	state State
	heard bool
	tr    track
}

// Engine - the sources that are listened to and the recording being made.
type Engine struct {
	clock func() time.Duration
	mu    sync.Mutex
	in    [kinds]*input // nil - off
	src   [kinds]Source
	rec   *recording
	tap   func(packet []byte)
}

type recording struct {
	path    string
	f       *os.File
	enc     *opus.Encoder
	ogg     *oggopus.Writer
	use     []Kind
	origin  time.Duration // the clock's moment of sample 0
	written int64         // samples taken into the recording
	queue   [][]float32   // frames taken, not coded yet
	paused  bool
	last    time.Duration // the last step
	synced  time.Duration
	err     error // it could not be written on (Л12)
	tap     func(packet []byte)
	stop    chan struct{}
	done    chan struct{}
}

// New - clock is the one the blocks' At is given by.
func New(clock func() time.Duration, mic, computer Source) *Engine {
	return &Engine{clock: clock, src: [kinds]Source{mic, computer}}
}

// Listen turns a source on or off (Л4). Not while recording (Л2).
func (e *Engine) Listen(k Kind, on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rec != nil || on == (e.in[k] != nil) {
		return
	}
	if !on {
		close(e.in[k].stop)
		e.in[k] = nil
		return
	}
	in := &input{src: e.src[k], stop: make(chan struct{})}
	e.in[k] = in
	go in.src.Run(in.stop,
		func(b Block) {
			e.mu.Lock()
			defer e.mu.Unlock()
			in.heard = true
			in.meter.add(b.PCM)
			if r := e.rec; r != nil && !r.paused {
				in.tr.put(int64((b.At-r.origin).Seconds()*Rate), b.PCM)
			}
		},
		func(s State) {
			e.mu.Lock()
			in.state = s
			e.mu.Unlock()
		})
}

// Look at a source; its peak is taken anew.
func (e *Engine) Look(k Kind) Info {
	e.mu.Lock()
	defer e.mu.Unlock()
	in := e.in[k]
	if in == nil {
		return Info{}
	}
	i := Info{State: in.state, On: true, Peak: in.meter.peak, Heard: in.heard,
		Silent: time.Duration(in.meter.silent) * time.Second / Rate, Dead: length(in.meter.dead)}
	in.meter.peak = 0
	return i
}

// Status of the recording.
type Status struct {
	On, Paused bool
	Path       string
	Length     time.Duration
	Err        error // the file cannot be written on
}

func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.rec
	if r == nil {
		return Status{}
	}
	n := r.written
	if !r.paused && r.err == nil {
		n = max(n, int64((e.clock()-r.origin).Seconds()*Rate))
	}
	return Status{On: true, Paused: r.paused, Path: r.path, Length: length(n), Err: r.err}
}

func length(n int64) time.Duration { return time.Duration(float64(n) / Rate * float64(time.Second)) }

// Name of a recording begun at t, in the language of the window. The Russian one is as record.py named them: what is done with
// them after does not change (Л7).
func Name(t time.Time) string {
	return lang.T("Meeting", "Встреча") + t.Format(" 2006-01-02 15-04-05.ogg")
}

// Tap - who is given the packets of the next recording as they are written, 20 ms each; nil - nobody. It must not wait.
func (e *Engine) Tap(f func(packet []byte)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tap = f
}

// Start a recording of the sources that are on into a new file of dir.
func (e *Engine) Start(dir string, now time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.rec != nil {
		return lang.E("a recording is on already", "запись уже идёт")
	}
	r := &recording{tap: e.tap, stop: make(chan struct{}), done: make(chan struct{})}
	for k := range kinds {
		if e.in[k] != nil {
			r.use = append(r.use, k)
		}
	}
	if len(r.use) == 0 {
		return lang.E("no source is ticked", "не выбран ни один источник")
	}
	bitrate := 32000
	if len(r.use) == 2 {
		bitrate = 48000
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var err error
	r.path = filepath.Join(dir, Name(now))
	if r.f, err = os.OpenFile(r.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err != nil {
		return err
	}
	if r.enc, err = opus.NewEncoder(len(r.use), bitrate); err == nil {
		what := map[int]string{1: lang.T("one track", "одна дорожка"), 2: lang.T("left - the microphone, right - the sound of the device itself", "слева микрофон, справа звук самого устройства")}[len(r.use)]
		r.ogg, err = oggopus.NewWriter(r.f, rand.Uint32(), len(r.use), r.enc.Lookahead(), "AIDevance Recorder",
			"ENCODER=AIDevance Recorder", "DATE="+now.Format(time.RFC3339), "DESCRIPTION="+what)
	}
	if err == nil {
		err = r.f.Sync()
	}
	if err != nil {
		if r.enc != nil {
			r.enc.Close()
		}
		r.f.Close()
		_ = os.Remove(r.path) // ours, made a moment ago, no sound in it
		return err
	}
	e.begin(r)
	e.rec = r
	go e.run(r)
	return nil
}

// begin - sound is laid from this moment on (a start, the end of a pause, the end of a sleep).
func (e *Engine) begin(r *recording) {
	now := e.clock()
	r.origin = now - length(r.written)
	r.last, r.paused = now, false
	for _, k := range r.use {
		e.in[k].tr = track{base: r.written}
	}
}

// run codes and writes what is taken. Beside the lock: however busy the computer or slow the disk is, the sources give
// their sound without waiting - what is late to the file stands in the queue.
func (e *Engine) run(r *recording) {
	defer close(r.done)
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for more := true; more; {
		select {
		case <-r.stop:
			more = false
		case <-t.C:
		}
		e.mu.Lock()
		if more && e.rec == r {
			e.step(r)
		}
		q, now := r.queue, e.clock()
		r.queue = nil
		bad := r.err != nil
		e.mu.Unlock()
		if bad {
			continue
		}
		var err error
		for _, pcm := range q {
			if err = r.code(pcm); err != nil {
				break
			}
		}
		if err == nil && now-r.synced > syncEvery {
			r.synced = now
			err = r.f.Sync()
		}
		if err != nil {
			e.mu.Lock()
			r.fail(err)
			e.mu.Unlock()
		}
	}
}

func (e *Engine) step(r *recording) {
	now := e.clock()
	if r.paused || r.err != nil {
		return
	}
	if now-r.last > sleepGap {
		e.begin(r)
		return
	}
	r.last = now
	e.take(r, now-late)
}

func (r *recording) fail(err error) {
	if r.err == nil {
		r.err = lang.E("the file cannot be written: %v", "файл не пишется: %v", err)
	}
}

// take whole frames up to the moment into the queue.
func (e *Engine) take(r *recording, upto time.Duration) {
	n := len(r.use)
	for r.err == nil && r.written+frame <= int64((upto-r.origin).Seconds()*Rate) {
		pcm := make([]float32, frame*n)
		for c, k := range r.use {
			for i, x := range e.in[k].tr.take(frame) {
				pcm[i*n+c] = x
			}
		}
		r.queue = append(r.queue, pcm)
		r.written += frame
	}
}

// code a frame and write it.
func (r *recording) code(pcm []float32) error {
	p, err := r.enc.Encode(pcm)
	if err != nil {
		return err
	}
	if err := r.ogg.Packet(p, frame); err != nil {
		return err
	}
	if r.tap != nil {
		r.tap(p)
	}
	return nil
}

// settle - what was said before this moment is waited for and written.
func (e *Engine) settle(r *recording) {
	end := e.clock()
	e.mu.Unlock()
	time.Sleep(late)
	e.mu.Lock()
	if !r.paused {
		e.take(r, end)
	}
}

// Pause and go on.
func (e *Engine) Pause(on bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.rec
	if r == nil || r.paused == on {
		return
	}
	if !on {
		e.begin(r)
		return
	}
	e.settle(r)
	if e.rec == r {
		r.paused = true
	}
}

// Stop ends the recording: its file and length. The error - the file is not whole.
func (e *Engine) Stop() (path string, d time.Duration, err error) {
	e.mu.Lock()
	r := e.rec
	if r == nil {
		e.mu.Unlock()
		return "", 0, nil
	}
	e.settle(r)
	if e.rec != r { // stopped by another call meanwhile
		e.mu.Unlock()
		return "", 0, nil
	}
	e.rec = nil
	e.mu.Unlock()
	close(r.stop)
	<-r.done
	if r.err == nil {
		// the coder is behind by its lookahead: one more frame of silence brings the last sound out
		if err := r.code(make([]float32, frame*len(r.use))); err != nil {
			r.fail(err)
		}
	}
	if err := r.ogg.Close(r.written); err != nil {
		r.fail(err)
	}
	if err := r.f.Sync(); err != nil {
		r.fail(err)
	}
	if err := r.f.Close(); err != nil {
		r.fail(err)
	}
	r.enc.Close()
	return r.path, length(r.written), r.err
}
