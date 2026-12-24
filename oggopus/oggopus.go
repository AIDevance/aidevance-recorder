// Package oggopus - Opus packets in an Ogg file (RFC 3533, RFC 7845). Written page by page, a page a second: a file cut
// at any moment (the program killed, the power gone) opens and plays up to its last whole page.
package oggopus

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"

	"aidevance-recorder/lang"
)

const (
	pageSamples = 48000 // a page a second
	maxSegments = 255
)

var crcTable = func() (t [256]uint32) {
	for i := range t {
		r := uint32(i) << 24
		for range 8 {
			if r&0x80000000 != 0 {
				r = r<<1 ^ 0x04c11db7
			} else {
				r <<= 1
			}
		}
		t[i] = r
	}
	return
}()

func crc(b []byte) (c uint32) {
	for _, x := range b {
		c = c<<8 ^ crcTable[byte(c>>24)^x]
	}
	return
}

// Writer - one recording.
type Writer struct {
	w       io.Writer
	serial  uint32
	seq     uint32
	preSkip int
	coded   int64 // samples in all the packets given
	paged   int64 // samples in the pages written
	segs    []byte
	body    []byte
}

// NewWriter writes the two header pages.
func NewWriter(w io.Writer, serial uint32, channels, preSkip int, vendor string, comments ...string) (*Writer, error) {
	o := &Writer{w: w, serial: serial, preSkip: preSkip}
	h := []byte("OpusHead\x01")
	h = append(h, byte(channels))
	h = binary.LittleEndian.AppendUint16(h, uint16(preSkip))
	h = binary.LittleEndian.AppendUint32(h, 48000)
	h = append(h, 0, 0, 0) // gain 0, mapping family 0
	if err := o.page(2, 0, lacing(len(h)), h); err != nil {
		return nil, err
	}
	t := []byte("OpusTags")
	str := func(s string) {
		t = binary.LittleEndian.AppendUint32(t, uint32(len(s)))
		t = append(t, s...)
	}
	str(vendor)
	t = binary.LittleEndian.AppendUint32(t, uint32(len(comments)))
	for _, c := range comments {
		str(c)
	}
	return o, o.page(0, 0, lacing(len(t)), t)
}

func lacing(n int) []byte {
	return append(bytes.Repeat([]byte{255}, n/255), byte(n%255))
}

func (o *Writer) page(flags byte, granule int64, segs, body []byte) error {
	p := make([]byte, 0, 27+len(segs)+len(body))
	p = append(p, 'O', 'g', 'g', 'S', 0, flags)
	p = binary.LittleEndian.AppendUint64(p, uint64(granule))
	p = binary.LittleEndian.AppendUint32(p, o.serial)
	p = binary.LittleEndian.AppendUint32(p, o.seq)
	p = append(p, 0, 0, 0, 0, byte(len(segs)))
	p = append(append(p, segs...), body...)
	binary.LittleEndian.PutUint32(p[22:], crc(p))
	o.seq++
	_, err := o.w.Write(p) // one write a page: a page is whole or not there
	return err
}

// Packet adds one packet of samples (per channel). A full page is written out.
func (o *Writer) Packet(p []byte, samples int) error {
	l := lacing(len(p))
	if len(o.segs)+len(l) > maxSegments {
		if err := o.flush(0, o.coded); err != nil {
			return err
		}
	}
	o.segs = append(o.segs, l...)
	o.body = append(o.body, p...)
	o.coded += int64(samples)
	if o.coded-o.paged >= pageSamples {
		return o.flush(0, o.coded)
	}
	return nil
}

func (o *Writer) flush(flags byte, granule int64) error {
	err := o.page(flags, granule, o.segs, o.body)
	o.segs, o.body, o.paged = o.segs[:0], o.body[:0], o.coded
	return err
}

// Close writes the last page; samples - how many (per channel) the recording really has: the padding of the last
// frame is cut by it.
func (o *Writer) Close(samples int64) error {
	return o.flush(4, min(o.coded, samples+int64(o.preSkip)))
}

// Duration of an Ogg Opus file in samples of 48 kHz, by the granule of its last whole page. It reads only the two ends of the file.
func Duration(path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	head := make([]byte, 47)
	if _, err := io.ReadFull(f, head); err != nil || string(head[:4]) != "OggS" || string(head[28:36]) != "OpusHead" {
		return 0, errors.New("not an Ogg Opus file")
	}
	pre := int64(binary.LittleEndian.Uint16(head[38:]))
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	const tail = 128 << 10 // a page is at most 65 KiB
	off := max(0, st.Size()-tail)
	b := make([]byte, st.Size()-off)
	if _, err := f.ReadAt(b, off); err != nil && err != io.EOF {
		return 0, err
	}
	for i := len(b); ; {
		i = bytes.LastIndex(b[:i], []byte("OggS"))
		if i < 0 {
			return 0, nil // the headers only
		}
		if n := wholePage(b[i:]); n == 0 {
			continue
		}
		if g := int64(binary.LittleEndian.Uint64(b[i+6:])); g >= 0 {
			return max(0, g-pre), nil
		}
	}
}

// wholePage - the length of the page at the start of b, 0 if it is cut or not a page.
func wholePage(b []byte) int {
	if len(b) < 27 || string(b[:4]) != "OggS" || len(b) < 27+int(b[26]) {
		return 0
	}
	n := 27 + int(b[26])
	for _, s := range b[27:n] {
		n += int(s)
	}
	if len(b) < n {
		return 0
	}
	p := bytes.Clone(b[:n])
	want := binary.LittleEndian.Uint32(p[22:])
	clear(p[22:26])
	if crc(p) != want {
		return 0
	}
	return n
}

// Packets of a file (for the tests): the audio packets of its whole pages, its channels.
func Packets(b []byte) (channels int, packets [][]byte) {
	var cur []byte
	k := 0
	for len(b) > 0 {
		n := wholePage(b)
		if n == 0 {
			return
		}
		segs := b[27 : 27+int(b[26])]
		at := 27 + len(segs)
		for _, s := range segs {
			cur = append(cur, b[at:at+int(s)]...)
			at += int(s)
			if s < 255 {
				if k == 0 {
					channels = int(cur[9])
				} else if k > 1 {
					packets = append(packets, cur)
				}
				k++
				cur = nil
			}
		}
		b = b[n:]
	}
	return
}

// Reader of the audio packets of a file, one page in memory at a time.
type Reader struct {
	r        *bufio.Reader
	Channels int
	PreSkip  int
	queue    [][]byte
	cur      []byte
	heads    int
}

// NewReader reads the headers.
func NewReader(r io.Reader) (*Reader, error) {
	o := &Reader{r: bufio.NewReaderSize(r, 128<<10)}
	for o.heads < 2 {
		if err := o.page(); err != nil {
			return nil, lang.E("this is not an Ogg Opus recording", "это не запись Ogg Opus")
		}
	}
	if o.Channels < 1 || o.Channels > 2 {
		return nil, lang.E("the recording has neither one nor two channels", "в записи не один и не два канала")
	}
	return o, nil
}

// Next packet; io.EOF after the last whole page (a torn end of a file is not an error).
func (o *Reader) Next() ([]byte, error) {
	for len(o.queue) == 0 {
		if err := o.page(); err != nil {
			return nil, err
		}
	}
	p := o.queue[0]
	o.queue = o.queue[1:]
	return p, nil
}

func (o *Reader) page() error {
	head := make([]byte, 27, 27+255)
	if _, err := io.ReadFull(o.r, head); err != nil {
		return io.EOF
	}
	if string(head[:4]) != "OggS" {
		return io.EOF
	}
	head = head[:27+int(head[26])]
	if _, err := io.ReadFull(o.r, head[27:]); err != nil {
		return io.EOF
	}
	for _, s := range head[27:] {
		n := len(o.cur)
		o.cur = append(o.cur, make([]byte, s)...)
		if _, err := io.ReadFull(o.r, o.cur[n:]); err != nil {
			return io.EOF
		}
		if s == 255 {
			continue
		}
		p := o.cur
		o.cur = nil
		switch o.heads {
		case 0:
			if len(p) < 19 || string(p[:8]) != "OpusHead" {
				return errors.New("not Opus")
			}
			o.Channels, o.PreSkip = int(p[9]), int(binary.LittleEndian.Uint16(p[10:]))
			o.heads++
		case 1:
			o.heads++
		default:
			o.queue = append(o.queue, p)
		}
	}
	return nil
}
