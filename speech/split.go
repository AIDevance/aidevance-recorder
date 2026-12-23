package speech

import "strings"

// The English model hears at most 10 s at once: on a longer sound its decoder fails, and the engine only prints that and
// gives an empty text. So a longer piece goes to it in parts, cut at the quietest place.
const (
	englishMost = 9 * SampleRate
	englishBack = 4 * SampleRate // the place is looked for in the last 4 s of a part
	englishLess = 2 * SampleRate // a part this short with no words in it is not tried again
)

// split the sound into parts not longer than most; every sample is in one of them.
func split(pcm []float32, most, back int) [][]float32 {
	var out [][]float32
	for len(pcm) > most {
		at := quietest(pcm, most-back, most)
		out = append(out, pcm[:at])
		pcm = pcm[at:]
	}
	return append(out, pcm)
}

// quietest place of pcm[from:to]: the middle of its quietest 90 ms.
func quietest(pcm []float32, from, to int) int {
	at, low := to, 1e9
	for i := from; i+3*step <= to; i += step {
		if l := level(pcm[i : i+3*step]); l < low {
			at, low = i+3*step/2, l
		}
	}
	return at
}

// english - the text of a sound of any length. A part that came out empty is tried once more in halves: the engine does not
// tell a failure from silence, and lost words must not pass for silence. What is still empty is counted: samples missed.
func english(pcm []float32, one func([]float32) (string, error)) (text string, missed int, err error) {
	var words []string
	add := func(p []float32) (bool, error) {
		w, err := one(p)
		if w = strings.TrimSpace(w); w != "" {
			words = append(words, w)
		}
		return w != "", err
	}
	for _, p := range split(pcm, englishMost, englishBack) {
		ok, err := add(p)
		if err != nil {
			return "", 0, err
		}
		if ok {
			continue
		}
		if len(p) <= englishLess {
			missed += len(p)
			continue
		}
		at := quietest(p, len(p)/3, len(p)*2/3)
		for _, h := range [][]float32{p[:at], p[at:]} {
			ok, err := add(h)
			if err != nil {
				return "", 0, err
			}
			if !ok {
				missed += len(h)
			}
		}
	}
	return strings.Join(words, " "), missed, nil
}
