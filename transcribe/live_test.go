package transcribe

import (
	"context"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"aidevance-recorder/oggopus"
)

func packets(t *testing.T, path string) (out [][]byte) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r, err := oggopus.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	for {
		p, err := r.Next()
		if err != nil {
			return
		}
		out = append(out, append([]byte(nil), p...))
	}
}

type closing struct {
	echo
	closed *bool
}

func (c closing) Close() { *c.closed = true }

// The text made while a recording goes on is the one File makes of it when it has ended, and its words come before the end.
func TestLiveIsTheSame(t *testing.T) {
	p := file(t, 40, [][2]float64{{2, 5}, {20, 22}, {23, 25}}, [][2]float64{{8, 15}, {30, 33}})
	want, err := File(context.Background(), p, echo{}, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var told []Text
	closed := false
	l := Listen(2, func() (Voice, error) { time.Sleep(50 * time.Millisecond); return closing{echo{}, &closed}, nil }, 2, func(x Text) {
		mu.Lock()
		told = append(told, x)
		mu.Unlock()
	})
	all := packets(t, p)
	for _, b := range all[:len(all)*3/4] {
		l.Packet(b)
	}
	for i := 0; ; i++ {
		mu.Lock()
		n := len(told)
		mu.Unlock()
		if n > 0 {
			break
		}
		if i > 500 {
			t.Fatal("no words before the end")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, b := range all[len(all)*3/4:] {
		l.Packet(b)
	}
	got, err := l.End(context.Background(), nil)
	if err != nil || !closed {
		t.Fatal(err, closed)
	}
	if !reflect.DeepEqual(got.Lines, want.Lines) || !reflect.DeepEqual(got.Holes, want.Holes) || got.Channels != want.Channels {
		t.Errorf("live %+v\nfile %+v", got, want)
	}
	if d := got.Length - want.Length; d < -time.Second || d > time.Second {
		t.Error("length ", got.Length, want.Length)
	}
}

func TestLiveStopsAndFails(t *testing.T) {
	bad := errors.New("no model")
	l := Listen(1, func() (Voice, error) { return nil, bad }, 1, nil)
	l.Packet([]byte{1})
	if _, err := l.End(context.Background(), nil); !errors.Is(err, bad) {
		t.Error(err)
	}
	l = Listen(1, func() (Voice, error) { return echo{}, nil }, 1, nil)
	l.Cancel()
	if _, err := l.End(context.Background(), nil); !errors.Is(err, context.Canceled) {
		t.Error("cancelled: ", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l = Listen(1, func() (Voice, error) { time.Sleep(100 * time.Millisecond); return echo{}, nil }, 1, nil)
	if _, err := l.End(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Error("stopped: ", err)
	}
}
