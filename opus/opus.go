// Package opus - the encoder of recordings: libopus 1.5.2 (third_party/opus, the build of Pulsar Direct), through cgo.
// The «audio» mode, not «voip»: measured on 23.12.2026, at 48 kbit/s for two channels voip lets a tenth of one channel into the
// other, audio nothing (TestChannelsApart) - who is speaking is told by the channel.
package opus

/*
#cgo CFLAGS: -I${SRCDIR}/../third_party/opus/include
#cgo windows,amd64 LDFLAGS: ${SRCDIR}/../third_party/opus/lib/libopus_windows_amd64.a -lm
#cgo android,arm64 LDFLAGS: ${SRCDIR}/../third_party/opus/lib/libopus_android_arm64.a -lm
#include <opus.h>
static int enc_set(OpusEncoder *e, int req, opus_int32 v) { return opus_encoder_ctl(e, req, v); }
static int enc_get(OpusEncoder *e, int req, opus_int32 *v) { return opus_encoder_ctl(e, req, v); }
static int dec_do(OpusDecoder *d, const unsigned char *p, int n, float *out, int frames) {
	return opus_decode_float(d, p, n, out, frames, 0);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

// Rate - every recording is 48 kHz.
const Rate = 48000

func fail(what string, code C.int) error {
	return fmt.Errorf("opus %s: %s", what, C.GoString(C.opus_strerror(code)))
}

// Encoder - one file. Not safe for concurrent use.
type Encoder struct {
	e  *C.OpusEncoder
	ch int
}

// NewEncoder - channels 1 or 2 at bitrate bit/s.
func NewEncoder(channels, bitrate int) (*Encoder, error) {
	var code C.int
	e := C.opus_encoder_create(Rate, C.int(channels), C.OPUS_APPLICATION_AUDIO, &code)
	if code != C.OPUS_OK || e == nil {
		return nil, fail("encoder", code)
	}
	enc := &Encoder{e: e, ch: channels}
	for _, s := range [][2]int{
		{C.OPUS_SET_BITRATE_REQUEST, bitrate},
		{C.OPUS_SET_COMPLEXITY_REQUEST, 5},
		// the two channels are two sources: a listener or a transcriber that mixes them to one must not lose sound
		{C.OPUS_SET_PHASE_INVERSION_DISABLED_REQUEST, 1},
	} {
		if r := C.enc_set(e, C.int(s[0]), C.opus_int32(s[1])); r != C.OPUS_OK {
			enc.Close()
			return nil, fail("encoder setting", r)
		}
	}
	return enc, nil
}

// Lookahead - the samples a player skips at the start (pre-skip).
func (e *Encoder) Lookahead() int {
	var v C.opus_int32
	C.enc_get(e.e, C.OPUS_GET_LOOKAHEAD_REQUEST, &v)
	return int(v)
}

// Encode one frame of interleaved samples (20 ms: 960 per channel).
func (e *Encoder) Encode(pcm []float32) ([]byte, error) {
	if len(pcm) == 0 {
		return nil, errors.New("opus encode: empty frame")
	}
	out := make([]byte, 1500)
	n := C.opus_encode_float(e.e, (*C.float)(unsafe.Pointer(&pcm[0])), C.int(len(pcm)/e.ch),
		(*C.uchar)(unsafe.Pointer(&out[0])), C.opus_int32(len(out)))
	if n < 0 {
		return nil, fail("encode", C.int(n))
	}
	return out[:n], nil
}

func (e *Encoder) Close() {
	if e.e != nil {
		C.opus_encoder_destroy(e.e)
		e.e = nil
	}
}

// Decoder - a recording heard again: 48 kHz, or 16 kHz for speech to text (libopus gives either).
type Decoder struct {
	d   *C.OpusDecoder
	ch  int
	out []float32
}

func NewDecoder(channels, rate int) (*Decoder, error) {
	var code C.int
	d := C.opus_decoder_create(C.opus_int32(rate), C.int(channels), &code)
	if code != C.OPUS_OK || d == nil {
		return nil, fail("decoder", code)
	}
	return &Decoder{d, channels, make([]float32, 5760*channels)}, nil
}

// Decode a packet to interleaved samples; they are good until the next Decode.
func (d *Decoder) Decode(p []byte) ([]float32, error) {
	if len(p) == 0 {
		return nil, errors.New("opus decode: empty packet")
	}
	n := C.dec_do(d.d, (*C.uchar)(unsafe.Pointer(&p[0])), C.int(len(p)), (*C.float)(unsafe.Pointer(&d.out[0])), 5760)
	if n < 0 {
		return nil, fail("decode", C.int(n))
	}
	return d.out[:int(n)*d.ch], nil
}

func (d *Decoder) Close() { C.opus_decoder_destroy(d.d) }
