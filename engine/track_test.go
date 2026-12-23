package engine

import "testing"

func ones(n int) []float32 {
	s := make([]float32, n)
	for i := range s {
		s[i] = 1
	}
	return s
}

func sum(s []float32) (n int) {
	for _, x := range s {
		if x != 0 {
			n++
		}
	}
	return
}

// A gap in a source is silence of the same length: the sound after it stands where the clock says.
func TestGapIsSilence(t *testing.T) {
	var tr track
	tr.put(0, ones(4800))
	tr.put(48000, ones(4800))
	got := tr.take(52800)
	if sum(got[:4800]) != 4800 || sum(got[4800:48000]) != 0 || sum(got[48000:]) != 4800 {
		t.Fatal("the sound after a gap is not in its place")
	}
}

// Small differences of the clocks make no seams; the late and the already taken are dropped, never doubled.
func TestJitterAndLate(t *testing.T) {
	var tr track
	for i := range 100 {
		tr.put(int64(i*480+(i%3-1)*200), ones(480))
	}
	if len(tr.buf) != 48000 {
		t.Fatalf("jitter made seams: %d samples", len(tr.buf))
	}
	tr.take(96000) // 1 s of silence was written in its place
	tr.put(48000, ones(24000))
	if len(tr.buf) != 0 {
		t.Fatal("sound whose place is written already must be dropped")
	}
	tr.put(90000, ones(12000))
	if len(tr.buf) != 6000 {
		t.Fatalf("only the part not yet written is kept: %d", len(tr.buf))
	}
}

// An hour of a sound card 100 ppm faster, and slower, than the computer's clock (0.36 s of difference): the shift never
// exceeds the tolerance.
func TestDrift(t *testing.T) {
	const block = Rate
	s := make([]float32, block)
	for _, ppm := range []float64{100, -100} {
		var tr track
		for i := range 3600 {
			at := int64(float64(i*block) * (1 - ppm*1e-6))
			tr.put(at, s)
			if off := tr.base + int64(len(tr.buf)) - (at + block); off > tolerance || off < -tolerance {
				t.Fatalf("%v ppm, block %d is %d samples off", ppm, i, off)
			}
			tr.take(len(tr.buf))
		}
	}
}
