package speech

import (
	"math"
	"math/rand"
	"testing"
)

// sound for sec seconds: a voice-like level or a background of dB.
func sound(sec, db float64) []float32 {
	s := make([]float32, int(sec*SampleRate))
	a := math.Pow(10, db/20) * math.Sqrt(3)
	for i := range s {
		s[i] = float32(a * (2*rand.Float64() - 1))
	}
	return s
}

func cut(parts ...[]float32) (ps []Piece, total int64) {
	c := &Cutter{Out: func(p Piece) { ps = append(ps, p) }}
	for _, s := range parts {
		total += int64(len(s))
		for len(s) > 0 { // as a decoder gives it
			n := min(320, len(s))
			c.Add(s[:n])
			s = s[n:]
		}
	}
	c.End()
	return
}

func near(t *testing.T, what string, got int64, want float64) {
	t.Helper()
	if d := float64(got)/SampleRate - want; d > 0.5 || d < -0.5 {
		t.Errorf("%s at %.2f s, want %.2f", what, float64(got)/SampleRate, want)
	}
}

func TestCutAtPauses(t *testing.T) {
	ps, _ := cut(sound(3, -70), sound(4, -25), sound(2, -70), sound(1, -30), sound(5, -70))
	if len(ps) != 2 {
		t.Fatalf("%d pieces", len(ps))
	}
	near(t, "the first", ps[0].Start, 2.7)
	near(t, "its end", ps[0].Start+int64(len(ps[0].PCM)), 7.3)
	near(t, "the second", ps[1].Start, 8.7)
}

// A speech without a pause: pieces of at most 28 s, cut at the quietest place, nothing lost and nothing twice.
func TestLongSpeech(t *testing.T) {
	var parts [][]float32
	for range 24 { // 2 minutes: five seconds each, with a breath of 0.2 s, too short to be a pause
		parts = append(parts, sound(4.8, -25), sound(0.2, -50))
	}
	ps, total := cut(parts...)
	at := ps[0].Start
	for i, p := range ps {
		if len(p.PCM) > 28*SampleRate {
			t.Errorf("piece %d is %d s", i, len(p.PCM)/SampleRate)
		}
		if p.Start != at {
			t.Errorf("piece %d begins at %d, the one before ended at %d", i, p.Start, at)
		}
		at = p.Start + int64(len(p.PCM))
		if i < len(ps)-1 {
			if into := math.Mod(float64(at)/SampleRate, 5); into < 4.7 {
				t.Errorf("cut %d inside the speech, at %.2f of five seconds", i, into)
			}
		}
	}
	near(t, "the end", at, float64(total)/SampleRate)
}

// Silence, a knock and a steady hum give nothing; a voice over the hum gives itself.
func TestNoSpeech(t *testing.T) {
	if ps, _ := cut(make([]float32, 60*SampleRate)); len(ps) != 0 {
		t.Error("a piece of nothing")
	}
	if ps, _ := cut(sound(5, -70), sound(0.06, -20), sound(5, -70)); len(ps) != 0 {
		t.Error("a knock is a piece")
	}
	hum := sound(60, -52)
	voice := sound(3, -30)
	ps, _ := cut(hum, voice, hum[:20*SampleRate])
	last := ps[len(ps)-1]
	near(t, "the voice over a hum", last.Start, 59.7)
	if got := float64(len(last.PCM)) / SampleRate; got > 4.5 {
		t.Errorf("the hum after the voice is taken for it: %.1f s", got)
	}
}

func TestEven(t *testing.T) {
	q := Even([]float32{0.01, -0.02})
	if q[1] < -0.51 || q[1] > -0.49 {
		t.Error(q)
	}
	if q = Even([]float32{0.0001}); q[0] > 0.0031 {
		t.Error("noise made as loud as a voice")
	}
}
