package engine

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aidevance-recorder/oggopus"
	"aidevance-recorder/opus"
)

var t0 = time.Now()

func clock() time.Duration { return time.Since(t0) }

// tone - a source playing hz; it is silent (gives nothing at all, as loopback does) while quiet says so.
type tone struct {
	hz    float64
	quiet func() bool
}

func (s tone) Run(stop <-chan struct{}, got func(Block), state func(State)) {
	state(State{Device: "test"})
	at := clock()
	n := 0
	for {
		select {
		case <-stop:
			return
		case <-time.After(10 * time.Millisecond):
		}
		for clock()-at > 10*time.Millisecond {
			b := make([]float32, 480)
			for i := range b {
				b[i] = float32(0.3 * math.Sin(2*math.Pi*s.hz*float64(n)/Rate))
				n++
			}
			if s.quiet == nil || !s.quiet() {
				got(Block{at, b})
			}
			at += 10 * time.Millisecond
		}
	}
}

func decode(t *testing.T, path string) (ch int, pcm [][]float32) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ch, ps := oggopus.Packets(b)
	d, err := opus.NewDecoder(ch, Rate)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	pcm = make([][]float32, ch)
	for _, p := range ps {
		s, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		for i, x := range s {
			pcm[i%ch] = append(pcm[i%ch], x)
		}
	}
	return
}

// power of one frequency in s (Goertzel), 0..1 of a full-scale sine.
func power(s []float32, hz float64) float64 {
	var a, b float64
	for i, x := range s {
		p := 2 * math.Pi * hz * float64(i) / Rate
		a += float64(x) * math.Cos(p)
		b += float64(x) * math.Sin(p)
	}
	return 2 * math.Hypot(a, b) / float64(len(s))
}

func record(t *testing.T, e *Engine, d time.Duration) (string, time.Duration) {
	t.Helper()
	if err := e.Start(t.TempDir(), time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(d)
	p, n, err := e.Stop()
	if err != nil {
		t.Fatal(err)
	}
	return p, n
}

// Л1, Л7: each choice of sources gives its own file: one channel for one, left mic and right computer for both.
func TestThreeChoices(t *testing.T) {
	for _, c := range []struct {
		name     string
		mic, pc  bool
		channels int
	}{{"mic", true, false, 1}, {"computer", false, true, 1}, {"both", true, true, 2}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := New(clock, tone{hz: 440}, tone{hz: 1500})
			e.Listen(Mic, c.mic)
			e.Listen(Computer, c.pc)
			time.Sleep(200 * time.Millisecond)
			path, n := record(t, e, 2*time.Second)
			ch, pcm := decode(t, path)
			if ch != c.channels {
				t.Fatalf("%d channels", ch)
			}
			want := []float64{}
			if c.mic {
				want = append(want, 440)
			}
			if c.pc {
				want = append(want, 1500)
			}
			for i, hz := range want {
				mid := pcm[i][Rate/2 : Rate*3/2]
				if p := power(mid, hz); p < 0.2 {
					t.Errorf("channel %d: its own sound is %.3f", i, p)
				}
				if p := power(mid, 1940-hz); p > 0.02 {
					t.Errorf("channel %d: the other source is heard in it, %.3f", i, p)
				}
			}
			got, err := oggopus.Duration(path)
			if err != nil || length(got) != n || n < 1900*time.Millisecond || n > 2200*time.Millisecond {
				t.Errorf("length %v, by the file %v, %v", n, length(got), err)
			}
		})
	}
}

// Л8: the computer says nothing for the first second - its sound still stands where it was heard.
func TestSilentSourceKeepsPlace(t *testing.T) {
	t.Parallel()
	from := time.Duration(math.MaxInt64)
	e := New(clock, tone{hz: 440}, tone{hz: 1500, quiet: func() bool { return clock() < from }})
	e.Listen(Mic, true)
	e.Listen(Computer, true)
	time.Sleep(100 * time.Millisecond)
	e.mu.Lock()
	from = clock() + time.Second
	e.mu.Unlock()
	path, _ := record(t, e, 2*time.Second)
	_, pcm := decode(t, path)
	if p := power(pcm[1][:Rate*8/10], 1500); p > 0.01 {
		t.Errorf("sound before its time: %.3f", p)
	}
	if p := power(pcm[1][Rate*12/10:Rate*18/10], 1500); p < 0.2 {
		t.Errorf("no sound in its place: %.3f", p)
	}
}

// Л6: the time of a pause is not in the file, the sound goes on after it.
func TestPause(t *testing.T) {
	t.Parallel()
	e := New(clock, tone{hz: 440}, nil)
	e.Listen(Mic, true)
	if err := e.Start(t.TempDir(), time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	e.Pause(true)
	at := e.Status().Length
	time.Sleep(1500 * time.Millisecond)
	if s := e.Status(); !s.Paused || s.Length != at {
		t.Errorf("the time goes on in a pause: %v, %v", at, s)
	}
	e.Pause(false)
	time.Sleep(time.Second)
	path, n, err := e.Stop()
	if err != nil || n < 1900*time.Millisecond || n > 2200*time.Millisecond {
		t.Fatalf("%v, %v", n, err)
	}
	_, pcm := decode(t, path)
	if p := power(pcm[0][Rate*14/10:Rate*18/10], 440); p < 0.2 {
		t.Errorf("no sound after the pause: %.3f", p)
	}
}

// Л9: what is on the disk while recording is a whole file already.
func TestCutFileOpens(t *testing.T) {
	t.Parallel()
	e := New(clock, tone{hz: 440}, nil)
	e.Listen(Mic, true)
	if err := e.Start(t.TempDir(), time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3500 * time.Millisecond)
	b, err := os.ReadFile(e.Status().Path)
	if err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(t.TempDir(), "cut.ogg")
	if err := os.WriteFile(cut, b[:len(b)-100], 0o600); err != nil { // the last page torn
		t.Fatal(err)
	}
	if n, err := oggopus.Duration(cut); err != nil || length(n) < 1900*time.Millisecond {
		t.Errorf("a cut file: %v, %v", length(n), err)
	}
	e.Stop()
}

// Л10: the clock jumped (the computer slept) - the sleep is not in the file.
func TestSleep(t *testing.T) {
	t.Parallel()
	var jump time.Duration
	var e *Engine
	c := func() time.Duration { return clock() + jump }
	e = New(c, tone{hz: 440}, nil)
	e.Listen(Mic, true)
	if err := e.Start(t.TempDir(), time.Now()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	e.mu.Lock()
	jump = time.Hour
	e.mu.Unlock()
	time.Sleep(time.Second)
	_, n, err := e.Stop()
	if err != nil || n > 3*time.Second {
		t.Fatalf("%v, %v", n, err)
	}
}

// Л12: the disk refuses - it is said, and the program goes on.
func TestWriteFails(t *testing.T) {
	t.Parallel()
	e := New(clock, tone{hz: 440}, nil)
	e.Listen(Mic, true)
	if err := e.Start(t.TempDir(), time.Now()); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.rec.f.Close()
	e.mu.Unlock()
	time.Sleep(1700 * time.Millisecond)
	if e.Status().Err == nil {
		t.Error("nothing said about a file that is not written")
	}
	if _, _, err := e.Stop(); err == nil || !strings.Contains(err.Error(), "не пишется") {
		t.Errorf("stop: %v", err)
	}
}

func TestStartRefuses(t *testing.T) {
	e := New(clock, tone{hz: 440}, nil)
	if e.Start(t.TempDir(), time.Now()) == nil {
		t.Error("started with no source")
	}
	e.Listen(Mic, true)
	dir, now := t.TempDir(), time.Now()
	old := filepath.Join(dir, Name(now))
	os.WriteFile(old, []byte("old"), 0o600)
	if err := e.Start(dir, now); !errors.Is(err, os.ErrExist) {
		t.Errorf("a recording there already: %v", err)
	}
	if b, _ := os.ReadFile(old); string(b) != "old" {
		t.Error("a recording there already was changed")
	}
}
