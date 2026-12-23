package opus

import (
	"math"
	"testing"
)

// Two sources sounding at once stay in their own channels.
func TestChannelsApart(t *testing.T) {
	e, err := NewEncoder(2, 48000)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	d, err := NewDecoder(2, Rate)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var out []float32
	for f := range 100 {
		pcm := make([]float32, 1920)
		for i := range 960 {
			x := 2 * math.Pi * float64(f*960+i) / Rate
			pcm[2*i], pcm[2*i+1] = float32(0.3*math.Sin(440*x)), float32(0.3*math.Sin(1500*x))
		}
		p, err := e.Encode(pcm)
		if err != nil {
			t.Fatal(err)
		}
		s, err := d.Decode(p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, s...)
	}
	amp := func(ch int, hz float64) float64 {
		var a, b float64
		for i := Rate; i+ch < len(out); i += 2 {
			p := 2 * math.Pi * hz * float64(i/2) / Rate
			a += float64(out[i+ch]) * math.Cos(p)
			b += float64(out[i+ch]) * math.Sin(p)
		}
		return 4 * math.Hypot(a, b) / float64(len(out)-Rate)
	}
	if amp(0, 440) < 0.28 || amp(1, 1500) < 0.28 || amp(0, 1500) > 0.001 || amp(1, 440) > 0.001 {
		t.Errorf("left %.4f (other %.4f), right %.4f (other %.4f)", amp(0, 440), amp(0, 1500), amp(1, 1500), amp(1, 440))
	}
}
