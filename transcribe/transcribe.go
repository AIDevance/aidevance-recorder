// Package transcribe - a recording as text (LOGIC §4а): the file of any length read once, each channel cut at its pauses, the
// pieces recognized on several threads that give way to everything else, the words put together into one text.
package transcribe

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"aidevance-recorder/lang"
	"aidevance-recorder/oggopus"
	"aidevance-recorder/opus"
	"aidevance-recorder/speech"
)

// Voice - the model: speech.Recognizer; the tests have their own.
type Voice interface {
	Recognize(pcm []float32) (words string, missed time.Duration, err error)
	Punctuate(text string) (string, error)
}

// Line of the text: one source speaking, from Start.
type Line struct {
	Start   time.Duration
	Channel int
	Text    string
}

// Hole - a sound that gave no words, from Start.
type Hole struct {
	Start   time.Duration
	Channel int
	Length  time.Duration
}

// Text of a recording.
type Text struct {
	Channels int
	Length   time.Duration
	Lines    []Line
	Holes    []Hole // the long ones: a cough or a knock is not worth a word
}

// Workers - how many pieces are recognized at once: half of the processor is left to the person.
func Workers() int { return max(1, runtime.NumCPU()/2) }

type piece struct {
	n, ch      int
	start, end int64
	pcm        []float32
	words      string
	missed     time.Duration
}

// File - the text of a recording. progress - the part of it that is done, 0..1.
func File(ctx context.Context, path string, v Voice, workers int, progress func(float64)) (Text, error) {
	all, err := oggopus.Duration(path)
	if err != nil {
		return Text{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Text{}, err
	}
	defer f.Close()
	r, err := oggopus.NewReader(f)
	if err != nil {
		return Text{}, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	jobs := make(chan *piece, workers)
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		done []*piece
		far  int64
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runtime.LockOSThread() // not unlocked: the thread of low priority ends with the work
			speech.Background(true)
			for p := range jobs {
				if ctx.Err() != nil {
					continue
				}
				w, missed, err := v.Recognize(speech.Even(p.pcm))
				if err != nil {
					cancel(err)
					continue
				}
				p.words, p.missed, p.pcm = strings.TrimSpace(w), missed, nil
				mu.Lock()
				done = append(done, p)
				far = max(far, p.end)
				if progress != nil && all > 0 {
					progress(min(1, float64(far)*3/float64(all)))
				}
				mu.Unlock()
			}
		}()
	}
	err = read(ctx, r, func(p *piece) error {
		select {
		case jobs <- p:
			return nil
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	})
	close(jobs)
	wg.Wait()
	if err == nil {
		err = context.Cause(ctx)
	}
	if err != nil {
		return Text{}, err
	}
	t := Text{Channels: r.Channels, Length: time.Duration(all) * time.Second / opus.Rate}
	t.Lines, err = lines(done, v)
	t.Holes = holes(done)
	return t, err
}

// read the whole recording, giving out its pieces.
func read(ctx context.Context, r *oggopus.Reader, give func(*piece) error) error {
	d, err := opus.NewDecoder(r.Channels, speech.SampleRate)
	if err != nil {
		return err
	}
	defer d.Close()
	var failed error
	n := 0
	cut := make([]*speech.Cutter, r.Channels)
	for ch := range cut {
		cut[ch] = &speech.Cutter{Out: func(p speech.Piece) {
			if failed == nil {
				failed = give(&piece{n: n, ch: ch, start: p.Start, end: p.Start + int64(len(p.PCM)), pcm: p.PCM})
				n++
			}
		}}
	}
	one := make([]float32, 0, 1920)
	for failed == nil {
		p, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		s, err := d.Decode(p)
		if err != nil {
			continue // a spoilt packet is 20 ms of a recording, not its end
		}
		for ch := range cut {
			one = one[:0]
			for i := ch; i < len(s); i += r.Channels {
				one = append(one, s[i])
			}
			cut[ch].Add(one)
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
	}
	for _, c := range cut {
		c.End()
	}
	return failed
}

const (
	together = 2 * speech.SampleRate // pieces of one source this near are one paragraph
	longHole = 5 * time.Second       // this much sound of one piece without words is told of
	wordsMax = 120                   // a paragraph: enough for the punctuation to see the sense, not too much to read
)

// lines - the pieces in the order of the clock, put into paragraphs, with their punctuation.
func lines(ps []*piece, v Voice) ([]Line, error) {
	var told []*piece
	for _, p := range ps {
		if p.words != "" {
			told = append(told, p)
		}
	}
	sort.Slice(told, func(i, j int) bool {
		a, b := told[i], told[j]
		return a.start < b.start || a.start == b.start && a.ch < b.ch
	})
	var out []Line
	for i := 0; i < len(told); {
		first := told[i]
		words, end := strings.Fields(first.words), first.end
		for i++; i < len(told) && told[i].ch == first.ch && told[i].start-end < together; i++ {
			w := strings.Fields(told[i].words)
			if len(words)+len(w) > wordsMax {
				break
			}
			words, end = append(words, w...), told[i].end
		}
		t, err := v.Punctuate(strings.Join(words, " "))
		if err != nil {
			return nil, err
		}
		out = append(out, Line{time.Duration(first.start) * time.Second / speech.SampleRate, first.ch, t})
	}
	return out, nil
}

// holes - the pieces that gave no words, or not all of them, in the order of the clock.
func holes(ps []*piece) []Hole {
	var out []Hole
	for _, p := range ps {
		if p.missed >= longHole {
			out = append(out, Hole{time.Duration(p.start) * time.Second / speech.SampleRate, p.ch, p.missed})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// Plain - only what was said: for a dictation, to be pasted anywhere.
func (t Text) Plain() string {
	s := make([]string, len(t.Lines))
	for i, l := range t.Lines {
		s[i] = l.Text
	}
	return strings.Join(s, "\n")
}

// Dictation - one short voice (the other source may have been on, but silent): times beside the words would only be in the way.
func (t Text) Dictation() bool {
	for _, l := range t.Lines {
		if l.Channel != t.Lines[0].Channel {
			return false
		}
	}
	return t.Length < 5*time.Minute
}

// String - the text as it is read: the time and, with two sources, who; a dictation - plain. A hole is told of in its place.
func (t Text) String() string {
	type entry struct {
		at    time.Duration
		ch    int
		words string
	}
	var all []entry
	if !t.Dictation() {
		for _, l := range t.Lines {
			all = append(all, entry{l.Start, l.Channel, l.Text})
		}
	}
	for _, h := range t.Holes {
		if t.Dictation() && len(t.Lines) > 0 && h.Channel != t.Lines[0].Channel {
			continue // music beside a dictation
		}
		all = append(all, entry{h.Start, h.Channel, lang.F("(%d s of sound without words: noise, music or speech not made out)", "(%d с звука без слов: шум, музыка или неразобранная речь)", int(h.Length.Seconds()))})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].at < all[j].at })
	var out []string
	if t.Dictation() && len(t.Lines) > 0 {
		out = append(out, t.Plain())
	}
	for _, e := range all {
		s, who := int(e.at/time.Second), ""
		if t.Channels == 2 {
			who = []string{lang.T(" Microphone:", " Микрофон:"), lang.T(" Computer:", " Компьютер:")}[e.ch]
		}
		out = append(out, fmt.Sprintf("[%d:%02d:%02d]%s %s", s/3600, s/60%60, s%60, who, e.words))
	}
	return strings.Join(out, "\n\n")
}

// ErrNothing - no speech was found.
var ErrNothing = lang.E("no speech is heard in the recording", "речи в записи не слышно")
