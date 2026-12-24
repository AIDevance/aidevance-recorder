//go:build ignore

// The icon: an orange microphone on AIDevance's black tile -> brand/recorder.ico and brand/recorder-512.png; for the tray
// the microphone is green while a recording is on (brand/recording.ico; the owner 24.12), a pause on amber (brand/paused.ico).
// go run tools/icon.go
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

// rr - the distance outside a rounded rectangle (< 0 inside), in a 100x100 square.
func rr(x, y, cx, cy, hw, hh, r float64) float64 {
	dx, dy := math.Abs(x-cx)-hw+r, math.Abs(y-cy)-hh+r
	return math.Hypot(max(dx, 0), max(dy, 0)) + min(max(dx, dy), 0) - r
}

// look of a tile: its ground, what is drawn on it, whether that is the sign of a pause.
type look struct {
	ground, sign [3]float64
	pause        bool
}

var (
	plain     = look{[3]float64{0x0b, 0x0b, 0x0b}, [3]float64{0xff, 0x86, 0}, false}
	recording = look{[3]float64{0x0b, 0x0b, 0x0b}, [3]float64{0x2f, 0xd6, 0x5a}, false}
	paused    = look{[3]float64{0xff, 0xb3, 0}, [3]float64{0x0b, 0x0b, 0x0b}, true}
)

func draw(n int, l look) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, n, n))
	s := float64(n) / 100
	cover := func(d float64) float64 { return min(1, max(0, 0.5-d*s)) }
	for py := range n {
		for px := range n {
			x, y := (float64(px)+0.5)/s, (float64(py)+0.5)/s
			tile := cover(rr(x, y, 50, 50, 48, 48, 21))
			mic := rr(x, y, 50, 37, 12, 20, 12)
			arc := math.Abs(math.Hypot(x-50, y-44)-22) - 3
			if y < 44 {
				arc = min(math.Hypot(x-28, y-44), math.Hypot(x-72, y-44)) - 3
			}
			stem := rr(x, y, 50, 72, 3, 8, 1)
			foot := rr(x, y, 50, 81, 13, 3, 3)
			o := cover(min(mic, arc, stem, foot))
			if l.pause {
				o = cover(min(rr(x, y, 35, 50, 9, 26, 3), rr(x, y, 65, 50, 9, 26, 3)))
			}
			c := func(k int) uint8 { return uint8(l.ground[k] + (l.sign[k]-l.ground[k])*o + 0.5) }
			m.SetNRGBA(px, py, color.NRGBA{c(0), c(1), c(2), uint8(tile*255 + 0.5)})
		}
	}
	return m
}

func enc(n int, l look) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, draw(n, l)); err != nil {
		panic(err)
	}
	return b.Bytes()
}

func ico(l look) []byte {
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	head := binary.LittleEndian.AppendUint16(nil, 0)
	head = binary.LittleEndian.AppendUint16(head, 1)
	head = binary.LittleEndian.AppendUint16(head, uint16(len(sizes)))
	var body []byte
	for _, n := range sizes {
		p := enc(n, l)
		head = append(head, byte(n), byte(n), 0, 0, 1, 0, 32, 0)
		head = binary.LittleEndian.AppendUint32(head, uint32(len(p)))
		head = binary.LittleEndian.AppendUint32(head, uint32(6+16*len(sizes)+len(body)))
		body = append(body, p...)
	}
	return append(head, body...)
}

func main() {
	for f, b := range map[string][]byte{"brand/recorder.ico": ico(plain), "brand/recorder-512.png": enc(512, plain),
		"brand/recording.ico": ico(recording), "brand/paused.ico": ico(paused)} {
		if err := os.WriteFile(f, b, 0o644); err != nil {
			panic(err)
		}
	}
}
