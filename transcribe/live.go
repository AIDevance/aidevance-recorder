package transcribe

import (
	"context"
	"sync"
	"time"

	"aidevance-recorder/opus"
	"aidevance-recorder/speech"
)

// Live - the text of a recording that still goes on. Its packets come here as they are written into the file and go the same way
// as those of a finished one (feeder, recognize): the text at the end is the one File would have made.
type Live struct {
	mu         sync.Mutex
	more       *sync.Cond
	queue      [][]byte
	ended      bool
	all, taken int // packets
	ctx        context.Context
	cancel     context.CancelCauseFunc
	done       chan struct{}
	text       Text
	err        error
}

// Listen to a recording of so many channels. open the model - it takes seconds, the packets wait meanwhile; one with Close is
// closed at the end. told - the text so far, after every piece of speech, on a goroutine of its own.
func Listen(channels int, open func() (Voice, error), workers int, told func(Text)) *Live {
	l := &Live{done: make(chan struct{})}
	l.more = sync.NewCond(&l.mu)
	l.ctx, l.cancel = context.WithCancelCause(context.Background())
	context.AfterFunc(l.ctx, func() { l.mu.Lock(); l.more.Broadcast(); l.mu.Unlock() })
	go func() {
		defer close(l.done)
		defer l.cancel(nil)
		l.text, l.err = l.run(channels, open, workers, told)
	}()
	return l
}

// Packet of the recording. It never waits: however slow the words come, the recording goes on.
func (l *Live) Packet(b []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ctx.Err() == nil && !l.ended {
		l.queue = append(l.queue, append([]byte(nil), b...))
		l.all++
		l.more.Signal()
	}
}

// Cancel - the text is not wanted.
func (l *Live) Cancel() { l.cancel(context.Canceled) }

// End of the recording: what has not been recognized yet is, and the whole text is given. progress - the part done, 0..1.
func (l *Live) End(ctx context.Context, progress func(float64)) (Text, error) {
	l.mu.Lock()
	l.ended = true
	l.more.Broadcast()
	l.mu.Unlock()
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-l.done:
			return l.text, l.err
		case <-ctx.Done():
			l.cancel(context.Cause(ctx))
			<-l.done
			return Text{}, context.Cause(ctx)
		case <-t.C:
			l.mu.Lock()
			if progress != nil && l.all > 0 {
				progress(float64(l.taken) / float64(l.all))
			}
			l.mu.Unlock()
		}
	}
}

func (l *Live) next() (q [][]byte, more bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for len(l.queue) == 0 && !l.ended && l.ctx.Err() == nil {
		l.more.Wait()
	}
	q, l.queue = l.queue, nil
	return q, len(q) > 0 && l.ctx.Err() == nil
}

func (l *Live) run(channels int, open func() (Voice, error), workers int, told func(Text)) (Text, error) {
	raw, err := open()
	if err != nil {
		return Text{}, err
	}
	if c, ok := raw.(interface{ Close() }); ok {
		defer c.Close()
	}
	v := &marks{Voice: raw}
	var (
		mu    sync.Mutex
		done  []*piece
		news  = make(chan struct{}, 1)
		quiet sync.WaitGroup
	)
	sofar := func() (Text, error) {
		mu.Lock()
		ps := append([]*piece(nil), done...)
		mu.Unlock()
		l.mu.Lock()
		t := Text{Channels: channels, Length: time.Duration(l.taken) * 20 * time.Millisecond}
		l.mu.Unlock()
		var err error
		t.Lines, err = lines(ps, v)
		t.Holes = holes(ps)
		return t, err
	}
	quiet.Add(1)
	go func() {
		defer quiet.Done()
		for range news {
			if t, err := sofar(); err == nil && told != nil && l.ctx.Err() == nil {
				told(t)
			}
		}
	}()
	jobs, wait := recognize(l.ctx, l.cancel, v, workers, func(p *piece) {
		mu.Lock()
		done = append(done, p)
		mu.Unlock()
		if p.words != "" {
			select {
			case news <- struct{}{}:
			default:
			}
		}
	})
	f, err := feed(channels, func(p *piece) error {
		select {
		case jobs <- p:
			return nil
		case <-l.ctx.Done():
			return context.Cause(l.ctx)
		}
	})
	if err == nil {
		for q, more := l.next(); more; q, more = l.next() {
			for _, b := range q {
				f.packet(b)
				l.mu.Lock()
				l.taken++
				l.mu.Unlock()
			}
		}
		err = f.end()
	}
	close(jobs)
	wait()
	close(news)
	quiet.Wait()
	if err == nil {
		err = context.Cause(l.ctx)
	}
	if err != nil {
		return Text{}, err
	}
	return sofar()
}

// marks - the punctuation of the paragraphs of the last time is kept: only the end of a text that grows is new.
type marks struct {
	Voice
	mu  sync.Mutex
	was map[string]string
}

func (m *marks) Punctuate(s string) (string, error) {
	m.mu.Lock()
	t, ok := m.was[s]
	m.mu.Unlock()
	if ok {
		return t, nil
	}
	t, err := m.Voice.Punctuate(s)
	if err == nil {
		m.mu.Lock()
		if m.was == nil || len(m.was) > 5000 {
			m.was = map[string]string{}
		}
		m.was[s] = t
		m.mu.Unlock()
	}
	return t, err
}

// feeder - packets of a recording cut into pieces of speech, each channel by itself.
type feeder struct {
	d      *opus.Decoder
	ch, n  int
	cut    []*speech.Cutter
	one    []float32
	failed error
}

func feed(channels int, give func(*piece) error) (*feeder, error) {
	d, err := opus.NewDecoder(channels, speech.SampleRate)
	if err != nil {
		return nil, err
	}
	f := &feeder{d: d, ch: channels, one: make([]float32, 0, 1920)}
	for ch := range channels {
		f.cut = append(f.cut, &speech.Cutter{Out: func(p speech.Piece) {
			if f.failed == nil {
				f.failed = give(&piece{n: f.n, ch: ch, start: p.Start, end: p.Start + int64(len(p.PCM)), pcm: p.PCM})
				f.n++
			}
		}})
	}
	return f, nil
}

func (f *feeder) packet(b []byte) {
	s, err := f.d.Decode(b)
	if err != nil {
		return // a spoilt packet is 20 ms of a recording, not its end
	}
	for ch := range f.cut {
		f.one = f.one[:0]
		for i := ch; i < len(s); i += f.ch {
			f.one = append(f.one, s[i])
		}
		f.cut[ch].Add(f.one)
	}
}

func (f *feeder) end() error {
	for _, c := range f.cut {
		c.End()
	}
	f.d.Close()
	return f.failed
}
