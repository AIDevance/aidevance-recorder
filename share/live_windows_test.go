package share

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/app"
	"gioui.org/op"
	"gioui.org/unit"
	"golang.org/x/sys/windows"
)

// The system's window over a real one (SHARE_LIVE=a file, or some words): it comes, and the window under it goes on being
// drawn. It is closed by the end of the test.
func TestLive(t *testing.T) {
	what := os.Getenv("SHARE_LIVE")
	if what == "" {
		t.Skip("SHARE_LIVE is not set")
	}
	w := new(app.Window)
	w.Option(app.Title("AIDevance share try"), app.Size(unit.Dp(900), unit.Dp(560)))
	made := make(chan uintptr, 1)
	frames := make(chan struct{}, 1000)
	go func() {
		var ops op.Ops
		for {
			switch e := w.Event().(type) {
			case app.DestroyEvent:
				return
			case app.Win32ViewEvent:
				if e.HWND != 0 {
					made <- e.HWND
				}
			case app.FrameEvent:
				ops.Reset()
				e.Frame(&ops)
				select {
				case frames <- struct{}{}:
				default:
				}
			}
		}
	}()
	h := <-made
	time.Sleep(time.Second)
	words, path := what, ""
	if _, err := os.Stat(what); err == nil {
		words, path = "", what
	}
	done := make(chan error, 1)
	begun := time.Now()
	go func() { done <- Show(h, w.Run, "AIDevance Recorder", words, path) }()
	select {
	case err := <-done:
		t.Logf("answered in %v: %v", time.Since(begun), err)
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it hangs")
	}
	for len(frames) > 0 {
		<-frames
	}
	given := false
	hold, _ := strconv.Atoi(os.Getenv("SHARE_HOLD")) // seconds it is looked at from outside
	for range 5 * max(hold, 18) {
		w.Invalidate()
		time.Sleep(200 * time.Millisecond)
		if n, err := asked(); n > 0 && !given {
			given = true
			t.Logf("the window took it %v after the call: %v", time.Since(begun), err)
			if err != nil {
				t.Error(err)
			}
		}
	}
	if !given {
		t.Error("the window never asked for what is shared")
	}
	if len(frames) < 10 {
		t.Errorf("%d frames", len(frames))
	}
	var c [256]uint16
	u := windows.NewLazySystemDLL("user32.dll")
	front, _, _ := u.NewProc("GetForegroundWindow").Call()
	_, _ = windows.GetClassName(windows.HWND(front), &c[0], int32(len(c)))
	t.Logf("in front: %s", strings.TrimSpace(windows.UTF16ToString(c[:])))
}
