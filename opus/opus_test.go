package opus

import (
	"math"
	"math/rand"
	"testing"
)

// The cost of coding: ns per 20 ms frame of two channels (20 000 000 - all of one processor core).
func BenchmarkEncode(b *testing.B) {
	pcm := make([]float32, 1920)
	for i := range pcm {
		pcm[i] = float32(0.2*math.Sin(float64(i/2)*0.03)) + 0.05*rand.Float32()
	}
	e, err := NewEncoder(2, 48000)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := e.Encode(pcm); err != nil {
			b.Fatal(err)
		}
	}
}
