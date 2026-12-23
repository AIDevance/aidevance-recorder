package speech

import (
	"fmt"
	"math"
	"testing"
)

func TestSplit(t *testing.T) {
	pcm := make([]float32, 27*SampleRate)
	for i := range pcm {
		pcm[i] = float32(math.Sin(float64(i) / 5))
	}
	quiet := []int{7 * SampleRate, 14 * SampleRate, 21 * SampleRate}
	for _, q := range quiet {
		clear(pcm[q-1600 : q+1600])
	}
	n, k := 0, 0
	for _, p := range split(pcm, englishMost, englishBack) {
		if len(p) > englishMost || len(p) == 0 {
			t.Fatalf("a part of %d samples", len(p))
		}
		n += len(p)
		if n < len(pcm) {
			if d := n - quiet[k]; d < -1600 || d > 1600 {
				t.Fatalf("cut at %d, the quiet is at %d", n, quiet[k])
			}
			k++
		}
	}
	if n != len(pcm) || k != 3 {
		t.Fatalf("%d of %d samples, %d cuts", n, len(pcm), k)
	}
	if p := split(pcm[:SampleRate], englishMost, englishBack); len(p) != 1 || len(p[0]) != SampleRate {
		t.Fatal("a short sound was cut")
	}
}

// What the engine did not hear whole is asked again in halves; silence ends there.
func TestEnglishAsksAgain(t *testing.T) {
	pcm := make([]float32, 20*SampleRate)
	calls := 0
	w, missed, err := english(pcm, func(p []float32) (string, error) {
		calls++
		if len(p) > 5*SampleRate {
			return " ", nil
		}
		return fmt.Sprint("w", calls), nil
	})
	if err != nil || w == "" || missed != 0 {
		t.Fatal(w, missed, err)
	}
	calls = 0
	w, missed, err = english(pcm, func([]float32) (string, error) { calls++; return "", nil })
	if w != "" || missed != len(pcm) || err != nil || calls > 12 {
		t.Fatal(w, missed, err, calls)
	}
	// one part of it is never heard: the rest is given, the hole is counted
	calls = 0
	w, missed, err = english(pcm, func([]float32) (string, error) {
		if calls++; calls <= 3 {
			return "", nil
		}
		return "w", nil
	})
	if w == "" || err != nil || missed < 5*SampleRate || missed > englishMost {
		t.Fatal(w, missed, err)
	}
}
