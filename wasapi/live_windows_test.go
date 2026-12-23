package wasapi

import (
	"os"
	"testing"
	"time"

	"aidevance-recorder/engine"
)

// Live, on this computer's own devices (RECORDER_LIVE=<folder for the files>): the three choices one after another.
// Something must be playing for the computer's sound to be heard.
func TestLive(t *testing.T) {
	dir := os.Getenv("RECORDER_LIVE")
	if dir == "" {
		t.Skip("RECORDER_LIVE is not set")
	}
	for i, c := range [][2]bool{{true, false}, {false, true}, {true, true}} {
		e := engine.New(Clock, Microphone(), Computer())
		e.Listen(engine.Mic, c[0])
		e.Listen(engine.Computer, c[1])
		time.Sleep(1500 * time.Millisecond)
		if err := e.Start(dir, time.Now().Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(6 * time.Second)
		for k := range engine.Kind(2) {
			t.Logf("%v source %d: %+v", c, k, e.Look(k))
		}
		path, d, err := e.Stop()
		t.Logf("%s %v %v", path, d, err)
		if err != nil {
			t.Error(err)
		}
		e.Listen(engine.Mic, false)
		e.Listen(engine.Computer, false)
	}
}
