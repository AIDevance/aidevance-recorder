package speech

import "math"

// Piece of sound with speech in it: where it begins (in samples) and the sound.
type Piece struct {
	Start int64
	PCM   []float32
}

const (
	step     = SampleRate * 30 / 1000 // a level is taken every 30 ms
	pause    = 24                     // steps of quiet that end a piece: 0.72 s
	lead     = 10                     // steps kept before the first sound and after the last: 0.3 s
	longest  = 28 * 1000 / 30         // a piece is at most 28 s: the models are made for phrases
	lookBack = 8 * 1000 / 30          // a longer speech is cut at the quietest place of its last 8 s
	least    = 5                      // steps of sound without which a piece is a knock, not a word
)

// Cutter cuts a recording of any length into pieces at the pauses, never by the clock inside a word if there is any quieter
// place. Silence is not given out: the models would lose time on it, and may invent words.
type Cutter struct {
	Out   func(Piece)
	pos   int64 // samples taken in whole steps
	part  []float32
	floor float64 // the level of the background, dB
	cur   []float32
	lv    []float64
	loud  int // steps of sound in cur
	quiet int // steps since the last sound
	on    bool
}

func level(s []float32) float64 {
	var e float64
	for _, x := range s {
		e += float64(x) * float64(x)
	}
	return 10 * math.Log10(e/float64(len(s))+1e-12)
}

// Add the next sound.
func (c *Cutter) Add(pcm []float32) {
	c.part = append(c.part, pcm...)
	n := len(c.part) / step
	for i := range n {
		c.one(c.part[i*step : (i+1)*step])
	}
	c.part = append(c.part[:0], c.part[n*step:]...)
}

func (c *Cutter) one(s []float32) {
	l := level(s)
	if c.pos == 0 {
		c.floor = -60
	}
	// the background: follows a quieter level at once, a louder one by 0.7 dB a second, and never so high that a clear voice
	// over a noisy background would be taken for it
	c.floor = min(max(l, -75), c.floor+0.02, -48)
	sound := l > max(c.floor+6, -64)
	c.pos += step
	c.cur, c.lv = append(c.cur, s...), append(c.lv, l)
	if !c.on {
		if sound {
			c.on, c.loud, c.quiet = true, 1, 0
		} else if len(c.lv) > lead {
			c.drop(len(c.lv) - lead)
		}
		return
	}
	if sound {
		c.loud++
		c.quiet = 0
	} else {
		c.quiet++
	}
	switch {
	case c.quiet >= pause:
		c.give(len(c.lv) - c.quiet + lead)
		c.on, c.loud = false, 0
		if len(c.lv) > lead {
			c.drop(len(c.lv) - lead)
		}
	case len(c.lv) >= longest:
		at := len(c.lv) - 1
		for i := len(c.lv) - 1; i > len(c.lv)-lookBack; i-- {
			if c.lv[i] < c.lv[at] {
				at = i
			}
		}
		c.give(at)
		c.loud = least // the speech goes on: its end is not a knock
	}
}

// give out the first n steps.
func (c *Cutter) give(n int) {
	if c.loud >= least {
		c.Out(Piece{c.pos - int64(len(c.cur)), append([]float32(nil), c.cur[:n*step]...)})
	}
	c.drop(n)
}

func (c *Cutter) drop(n int) {
	c.cur = append(c.cur[:0], c.cur[n*step:]...)
	c.lv = append(c.lv[:0], c.lv[n:]...)
}

// End - no more sound: what is held is given out.
func (c *Cutter) End() {
	if c.on {
		c.give(len(c.lv))
	}
	c.on = false
}

// Even - a quiet voice made louder for the model: the peak brought to half of the scale, at most 30 times.
func Even(pcm []float32) []float32 {
	var hi float32
	for _, x := range pcm {
		hi = max(hi, x, -x)
	}
	if hi == 0 || hi >= 0.5 {
		return pcm
	}
	g := min(0.5/hi, 30)
	out := make([]float32, len(pcm))
	for i, x := range pcm {
		out[i] = x * g
	}
	return out
}
