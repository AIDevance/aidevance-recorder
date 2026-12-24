package play

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aidevance-recorder/oggopus"
	"aidevance-recorder/opus"
)

// Played from the middle of a recording: the place goes on with the clock, stays at a stop, comes to the start at the end.
// The sound is of no loudness: nobody is to hear a test.
func TestPlay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.ogg")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	e, err := opus.NewEncoder(2, 48000)
	if err != nil {
		t.Fatal(err)
	}
	w, err := oggopus.NewWriter(f, 1, 2, e.Lookahead(), "test")
	if err != nil {
		t.Fatal(err)
	}
	pcm := make([]float32, 1920)
	for i := range pcm {
		pcm[i] = float32(math.Sin(float64(i)/20)) * 1e-5
	}
	for range 200 { // 4 s
		p, err := e.Encode(pcm)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Packet(p, 960); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(200 * 960); err != nil {
		t.Fatal(err)
	}
	f.Close()
	e.Close()
	var p Player
	p.Play(path, 2*time.Second)
	var at time.Duration
	var on bool
	for range 200 { // a loaded computer opens its sound slowly
		if _, at, on, err = p.State(); err != nil {
			t.Skip("no sound device: ", err)
		}
		if at > 2*time.Second {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	from, began := at, time.Now()
	for time.Since(began) < 10*time.Second && at-from < 400*time.Millisecond && on { // goes on, however unevenly
		time.Sleep(50 * time.Millisecond)
		_, at, on, _ = p.State()
	}
	if went, d := at-from, time.Since(began); !on || went < 400*time.Millisecond || went > d+150*time.Millisecond {
		t.Errorf("in %v the place went %v, %v", d, went, on)
	}
	p.Stop()
	_, was, on, _ := p.State()
	time.Sleep(100 * time.Millisecond)
	if _, at, _, _ = p.State(); on || at != was || at < 2*time.Second {
		t.Errorf("stopped at %v, then %v, %v", was, at, on)
	}
	p.Play(path, 3500*time.Millisecond)
	for range 100 {
		if _, at, on, err = p.State(); !on {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if on || at != 0 || err != nil {
		t.Errorf("at the end: %v, %v, %v", at, on, err)
	}
	p.Play(filepath.Join(t.TempDir(), "none.ogg"), 0)
	p.Stop()
	if _, _, _, err := p.State(); err == nil {
		t.Error("a lost file is played")
	}
}
