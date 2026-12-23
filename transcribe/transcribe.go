// Package transcribe - a recording as text (LOGIC §4а): the file of any length read once, each channel cut at its pauses, the
// pieces recognized on several threads that give way to everything else, the words put together into one text.
package transcribe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"aidevance-recorder/oggopus"
	"aidevance-recorder/opus"
	"aidevance-recorder/speech"
)

// Voice - the model: speech.Recognizer; the tests have their own.
type Voice interface {
	Recognize(pcm []float32) (string, error)
	Punctuate(text string) (string, error)
}

// Line of the text: one source speaking, from Start.
type Line struct {
	Start   time.Duration
	Channel int
	Text    string
}

// Text of a recording.
type Text struct {
	Channels int
	Length   time.Duration
	Lines    []Line
}

// Workers - how many pieces are recognized at once: half of the processor is left to the person.
func Workers() int { return max(1, runtime.NumCPU()/2) }

type piece struct {
	n, ch      int
	start, end int64
	pcm        []float32
	words      string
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
				w, err := v.Recognize(speech.Even(p.pcm))
				if err != nil {
					cancel(err)
					continue
				}
				p.words, p.pcm = strings.TrimSpace(w), nil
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

// String - the text as it is read: the time and, with two sources, who; a dictation - plain.
func (t Text) String() string {
	if t.Dictation() {
		return t.Plain()
	}
	var b strings.Builder
	for i, l := range t.Lines {
		if i > 0 {
			b.WriteString("\n\n")
		}
		s := int(l.Start / time.Second)
		fmt.Fprintf(&b, "[%d:%02d:%02d]", s/3600, s/60%60, s%60)
		if t.Channels == 2 {
			b.WriteString([]string{" Микрофон:", " Компьютер:"}[l.Channel])
		}
		b.WriteByte(' ')
		b.WriteString(l.Text)
	}
	return b.String()
}

// ErrNothing - no speech was found.
var ErrNothing = errors.New("речи в записи не слышно")
