package main

import (
	"sync/atomic"
	"time"

	"aidevance-recorder/tray"
	"aidevance-recorder/ui"
)

// window - the program's window and its icon beside the clock: closed, the window is only hidden (Л18).
type window struct {
	hwnd atomic.Uintptr
	icon *tray.Icon
}

func (w *window) set(h uintptr)   { w.hwnd.Store(h) }
func (w *window) handle() uintptr { return w.hwnd.Load() }
func (w *window) inTray() bool    { return w.icon != nil && w.icon.Shown() }

func (w *window) say(s string) {
	if w.inTray() {
		w.icon.Say(ui.Title, s)
	}
}

func (w *window) hide() { user32.NewProc("ShowWindow").Call(w.handle(), 0 /* SW_HIDE */) }

// show the window over the others, wherever it was.
func (w *window) show() {
	h := w.handle()
	if h == 0 {
		return
	}
	how := uintptr(5) // SW_SHOW
	if r, _, _ := user32.NewProc("IsIconic").Call(h); r != 0 {
		how = 9 // SW_RESTORE
	}
	user32.NewProc("ShowWindow").Call(h, how)
	user32.NewProc("SetForegroundWindow").Call(h)
}

// the pictures of the icon: recorder.rc
const (
	picIdle = iota + 1
	picRecording
	picPaused
)

// follow - the icon says whether a recording is on.
func (w *window) follow(u *ui.UI) {
	if w.icon == nil {
		return
	}
	for range time.Tick(500 * time.Millisecond) {
		pic, tip := uint16(picIdle), ui.Title+" — запись не идёт"
		on, paused, long := u.Recording()
		switch {
		case paused:
			pic, tip = picPaused, ui.Title+" — запись на паузе, "+ui.Clock(long)
		case on:
			pic, tip = picRecording, ui.Title+" — идёт запись, "+ui.Clock(long)
		}
		w.icon.Set(pic, tip)
	}
}

func trayMenu(u *ui.UI, w *window) []tray.Item {
	on, paused, long := u.Recording()
	items := []tray.Item{{Text: "Открыть " + ui.Title, Bold: true, Do: w.show}}
	if on {
		what := "Идёт запись: "
		if paused {
			what = "Запись на паузе: "
		}
		items = append(items, tray.Item{Text: what + ui.Clock(long), Off: true})
	}
	items = append(items, tray.Item{})
	for _, l := range u.LangStates() {
		items = append(items, tray.Item{Text: l.Name, Tick: l.On, Do: l.Do})
	}
	return append(items, tray.Item{}, tray.Item{Text: "Закрыть программу", Do: u.Quit})
}
