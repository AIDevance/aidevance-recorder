package transcribe

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aidevance-recorder/lang"
	"aidevance-recorder/oggopus"
	"aidevance-recorder/opus"
)

// echo - says how long and how high the sound of a piece is: «low5» - five seconds of the low tone.
type echo struct {
	err  error
	deaf time.Duration // a longer sound gives it no words
}

func (e echo) Recognize(s []float32) (string, time.Duration, error) {
	cross := 0
	for i := 1; i < len(s); i++ {
		if s[i-1] < 0 && s[i] >= 0 {
			cross++
		}
	}
	name := "low"
	if float64(cross)/float64(len(s))*16000 > 600 {
		name = "high"
	}
	if d := time.Duration(len(s)) * time.Second / 16000; e.deaf > 0 && d > e.deaf {
		return "", d, e.err
	}
	return name, 0, e.err
}
func (e echo) Punctuate(t string) (string, error) { return t + ".", nil }

// file of parts: for each channel, where a tone sounds, seconds.
func file(t *testing.T, sec int, sounds ...[][2]float64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.ogg")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ch := len(sounds)
	e, err := opus.NewEncoder(ch, 48000)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	w, err := oggopus.NewWriter(f, 1, ch, e.Lookahead(), "test")
	if err != nil {
		t.Fatal(err)
	}
	hz := []float64{300, 1200}
	for k := range sec * 50 {
		pcm := make([]float32, 960*ch)
		for i := range 960 {
			at := float64(k*960+i) / 48000
			for c := range ch {
				for _, s := range sounds[c] {
					if at >= s[0] && at < s[1] {
						pcm[i*ch+c] = float32(0.2 * math.Sin(2*math.Pi*hz[c]*at))
					}
				}
			}
		}
		p, err := e.Encode(pcm)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Packet(p, 960); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(int64(sec) * 48000); err != nil {
		t.Fatal(err)
	}
	return path
}

// Two sources: each in its own lines, in the order of the clock, at the right time.
func TestTwoSources(t *testing.T) {
	p := file(t, 40, [][2]float64{{2, 5}, {20, 22}, {23, 25}}, [][2]float64{{8, 15}, {30, 33}})
	var last float64
	x, err := File(context.Background(), p, echo{}, 3, func(v float64) { last = v })
	if err != nil {
		t.Fatal(err)
	}
	want := []Line{{2 * time.Second, 0, "low."}, {8 * time.Second, 1, "high."}, {20 * time.Second, 0, "low low."}, {30 * time.Second, 1, "high."}}
	if len(x.Lines) != len(want) {
		t.Fatalf("%+v", x.Lines)
	}
	for i, l := range x.Lines {
		if d := l.Start - want[i].Start; l.Channel != want[i].Channel || l.Text != want[i].Text || d < -time.Second || d > time.Second {
			t.Errorf("%d: %+v, want %+v", i, l, want[i])
		}
	}
	if last < 0.8 || last > 1 {
		t.Errorf("progress ends at %v", last)
	}
	if s := x.String(); !strings.HasPrefix(s, "[0:00:01] Microphone: low.\n\n[0:00:07] Computer: high.") {
		t.Error(s)
	}
	lang.Set("ru")
	defer lang.Set("en")
	if s := x.String(); !strings.HasPrefix(s, "[0:00:01] Микрофон: low.\n\n[0:00:07] Компьютер: high.") {
		t.Error(s)
	}
}

// A dictation is only its words.
func TestDictation(t *testing.T) {
	x, err := File(context.Background(), file(t, 10, [][2]float64{{1, 4}}), echo{}, 1, nil)
	if err != nil || x.String() != "low." {
		t.Errorf("%q, %v", x, err)
	}
	x, err = File(context.Background(), file(t, 10, [][2]float64{{1, 4}}, nil), echo{}, 1, nil)
	if err != nil || x.String() != "low." {
		t.Errorf("the computer was on and silent: %q, %v", x, err)
	}
	x, err = File(context.Background(), file(t, 10, nil), echo{}, 1, nil)
	if err != nil || len(x.Lines) != 0 {
		t.Errorf("silence: %v, %v", x, err)
	}
}

// What gave no words is told of in its place; a short one is not.
func TestHoles(t *testing.T) {
	deaf := echo{deaf: 4 * time.Second}
	p := file(t, 40, [][2]float64{{2, 4}, {8, 18}, {25, 27}}, [][2]float64{{30, 32}})
	x, err := File(context.Background(), p, deaf, 2, nil)
	if err != nil || len(x.Holes) != 1 {
		t.Fatalf("%+v, %v", x, err)
	}
	if s := strings.Split(x.String(), "\n\n"); len(s) != 4 || !strings.HasPrefix(s[1], "[0:00:07] Microphone: (10 s of sound without words") {
		t.Errorf("%q", s)
	}
	x, err = File(context.Background(), file(t, 30, [][2]float64{{1, 3}, {8, 18}}), deaf, 2, nil)
	if s := x.String(); err != nil || !strings.HasPrefix(s, "low.\n\n[0:00:07] (10 s") {
		t.Errorf("a dictation: %q, %v", s, err)
	}
}

func TestStopsAndFails(t *testing.T) {
	p := file(t, 60, [][2]float64{{1, 4}, {6, 9}, {12, 20}, {25, 40}})
	bad := errors.New("the model broke")
	if _, err := File(context.Background(), p, echo{err: bad}, 2, nil); !errors.Is(err, bad) {
		t.Errorf("a failure of the model: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := File(ctx, p, echo{}, 2, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}
