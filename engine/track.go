package engine

import "math"

// Rate - samples a second of every source and file.
const Rate = 48000

// tolerance - a block that comes this near its place by the clock is joined to the one before it without a seam. A sound
// card's clock and the computer's differ by a little: over hours the difference is corrected in steps of this size.
const tolerance = Rate * 40 / 1000

// track - the sound of one source laid out by the clock (LOGIC Л8): a source that is silent, late or gone leaves silence in
// its own channel and never shifts the other one.
type track struct {
	base int64 // the place of buf[0] in the recording
	buf  []float32
}

// put lays a block at its place at. What is already taken is dropped, a gap is filled with silence.
func (t *track) put(at int64, s []float32) {
	end := t.base + int64(len(t.buf))
	switch d := at - end; {
	case d > tolerance:
		t.buf = append(t.buf, make([]float32, d)...)
	case d < -tolerance:
		if -d >= int64(len(s)) {
			return
		}
		s = s[-d:]
	}
	t.buf = append(t.buf, s...)
}

// take the next n samples; what has not come is silence.
func (t *track) take(n int) []float32 {
	out := make([]float32, n)
	k := copy(out, t.buf)
	t.buf = append(t.buf[:0], t.buf[k:]...)
	t.base += int64(n)
	return out
}

// Meter - the level of one source as the window shows it.
type Meter struct {
	peak   float64 // the highest sample since the last read
	silent int64   // samples since the last one above the silence threshold
	dead   int64   // samples of nothing at all, not even noise: a microphone that is off gives this
}

// silence - below this a source is taken for silent (-66 dB: a working microphone in a quiet room is above it).
const silence = 0.0005

func (m *Meter) add(s []float32) {
	hi := 0.0
	for _, x := range s {
		hi = max(hi, math.Abs(float64(x)))
	}
	m.peak = max(m.peak, hi)
	if hi > 0 {
		m.dead = 0
	} else {
		m.dead += int64(len(s))
	}
	if hi > silence {
		m.silent = 0
	} else {
		m.silent += int64(len(s))
	}
}
