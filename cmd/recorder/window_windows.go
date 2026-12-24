package main

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"sync/atomic"
	"time"

	"aidevance-recorder/lang"
	"aidevance-recorder/tray"
	"aidevance-recorder/ui"
)

// window - the program's window and its icon beside the clock: closed, the window is only hidden (Л18).
type window struct {
	hwnd atomic.Uintptr
	icon *tray.Icon
	open func() // makes the window: started in the tray, it has none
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
	w.open()
	h := w.handle()
	if h == 0 { // it is being made, and comes out by itself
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
	name := ui.Title + " " + version
	for range time.Tick(500 * time.Millisecond) {
		pic, tip := uint16(picIdle), name+lang.T(" — not recording", " — запись не идёт")
		on, paused, long := u.Recording()
		switch {
		case paused:
			pic, tip = picPaused, name+lang.T(" — recording paused, ", " — запись на паузе, ")+ui.Clock(long)
		case on:
			pic, tip = picRecording, name+lang.T(" — recording, ", " — идёт запись, ")+ui.Clock(long)
		}
		w.icon.Set(pic, tip)
	}
}

func trayMenu(u *ui.UI, w *window) []tray.Item {
	on, paused, long := u.Recording()
	items := []tray.Item{{Text: lang.T("Open ", "Открыть ") + ui.Title + " " + version, Bold: true, Do: w.show}}
	if on {
		what, pause := lang.T("Recording: ", "Идёт запись: "), lang.T("Pause", "Пауза")
		if paused {
			what, pause = lang.T("Recording paused: ", "Запись на паузе: "), lang.T("Resume", "Продолжить")
		}
		items = append(items, tray.Item{}, tray.Item{Text: what + ui.Clock(long), Off: true}, tray.Item{Text: pause, Do: u.PressPause},
			tray.Item{Text: lang.T("Stop recording", "Остановить запись"), Do: u.PressStop})
	} else { // the window stays where it is (the owner 24.12)
		items = append(items, tray.Item{}, tray.Item{Text: lang.T("Start recording", "Начать запись"), Do: u.PressRecord})
	}
	items = append(items, tray.Item{})
	for _, l := range u.LangStates() {
		items = append(items, tray.Item{Text: l.Name, Tick: l.On, Do: l.Do})
	}
	return append(items, tray.Item{}, tray.Item{Text: u.UpdateName(), Do: func() { w.show(); u.UpdateByHand() }},
		tray.Item{Text: lang.T("Close the program", "Закрыть программу"), Do: u.Quit})
}

// quiet - nobody looks at the window: it is hidden, minimized or behind others, or the computer is left alone for 2 min.
func (w *window) quiet() bool {
	h := w.handle()
	if front, _, _ := user32.NewProc("GetForegroundWindow").Call(); front != h || !w.seen() {
		return true
	}
	in := struct{ size, tick uint32 }{size: 8}
	if r, _, _ := user32.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&in))); r == 0 {
		return false
	}
	now, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount").Call()
	return uint32(now)-in.tick > 2*60*1000
}

// seen - the window is on the screen, not in the tray nor minimized.
func (w *window) seen() bool {
	r, _, _ := user32.NewProc("IsWindowVisible").Call(w.handle())
	m, _, _ := user32.NewProc("IsIconic").Call(w.handle())
	return r != 0 && m == 0
}

// install a new version: its file is its own installer; it closes this program and starts the new one, which shows its
// window only if this one's was seen.
func (w *window) install(path, dir string, real bool) error {
	args := []string{"-yes"}
	if !w.seen() {
		args = append(args, "-hidden")
	}
	if !real {
		args = append(args, "-dir", dir)
	}
	c := exec.Command(path, args...)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_BREAKAWAY_FROM_JOB}
	if err := c.Start(); err != nil {
		c = exec.Command(path, args...) // a job that lets nobody out
		if err := c.Start(); err != nil {
			return err
		}
	}
	_ = c.Wait() // this program is closed before the installer ends; still here - it has refused
	return lang.E("the installer did not finish", "установщик не закончил работу")
}
