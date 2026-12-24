package droid

import (
	"sync/atomic"
	"time"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
)

// The phone's own sound: a video, music, another program (LOGIC §5). Android gives it for one recording at a time, after its
// own question; calls are not given to anybody.

var (
	sounds = make(chan string, 4) // sound-yes, sound-no: the answer; sound-over: Android gives no more
	sink   atomic.Pointer[func([]int16, time.Duration)]
)

var (
	ErrRefused = lang.E("the phone's sound was not allowed. Press “Record” again and agree, or take the tick off “Phone sound”",
		"вы не разрешили записывать звук телефона. Нажмите «Записать» ещё раз и согласитесь или снимите галочку «Звук телефона»")
	ErrNoSound = lang.E("Android did not give it", "Android его не отдал")
	ErrOver    = lang.E("Android gives it no more: the screen was locked or it was stopped in the phone's status bar", "Android больше его не отдаёт: заблокирован экран или запись звука остановлена в строке состояния")
)

// GrantSound - the system's question; waits for the answer. title - for the notification until the recording begins.
func GrantSound(title string) error {
	for len(sounds) > 0 {
		<-sounds
	}
	if err := do("askSound", title+"\n\n-1\n", true); err != nil {
		return err
	}
	end := time.After(2 * time.Minute)
	for {
		select {
		case s := <-sounds:
			switch s {
			case "sound-yes":
				return nil
			case "sound-no":
				return ErrRefused
			}
		case <-end:
			return ErrRefused
		}
	}
}

type phoneSound struct{}

// Sound of the phone. It is there after GrantSound.
func Sound() engine.Source { return phoneSound{} }

func (phoneSound) Run(stop <-chan struct{}, got func(engine.Block), state func(engine.State)) {
	to := func(b []int16, at time.Duration) {
		f := make([]float32, len(b))
		for i, v := range b {
			f[i] = float32(v) / 32768
		}
		got(engine.Block{At: at, PCM: f})
	}
	sink.Store(&to)
	defer sink.Store(nil)
	defer func() { _ = do("stopSound", "", false) }()
	if err := do("startSound", "", false); err != nil {
		println("sound: " + err.Error())
		state(engine.State{Err: ErrNoSound})
		<-stop
		return
	}
	state(engine.State{})
	for {
		select {
		case <-stop:
			return
		case s := <-sounds:
			if s == "sound-over" {
				state(engine.State{Err: ErrOver})
				<-stop
				return
			}
		}
	}
}

// Words - the language of the window, for the button in the phone's shade.
func Words(l string) { _ = do("words", l, false) }
