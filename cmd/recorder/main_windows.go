// AIDevance Recorder for Windows. The one file is both the program and its installer (LOGIC Л15): started from anywhere
// but its install folder it offers to install itself.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"gioui.org/app"
	"gioui.org/io/event"
	"golang.org/x/sys/windows"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
	"aidevance-recorder/play"
	"aidevance-recorder/share"
	"aidevance-recorder/speech"
	"aidevance-recorder/tray"
	"aidevance-recorder/ui"
	"aidevance-recorder/update"
	"aidevance-recorder/wasapi"
)

var version = "dev" // the VERSION file, by build.sh

type settings struct {
	Mic      bool                 `json:"mic"`
	Computer bool                 `json:"computer"`
	Folder   string               `json:"folder,omitempty"`        // "" - the usual one
	Window   string               `json:"window,omitempty"`        // the language of the window: "en", "ru"
	Text     speech.Lang          `json:"text"`                    // the text wanted after a recording: "ru", "en", ""
	Langs    map[speech.Lang]bool `json:"langs,omitempty"`         // the languages used here
	Manual   bool                 `json:"manualUpdates,omitempty"` // new versions do not come by themselves
	Told     bool                 `json:"told,omitempty"`          // that a closed window is in the tray
}

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	setWindowLong   = user32.NewProc("SetWindowLongPtrW")
	callWindowProc  = user32.NewProc("CallWindowProcW")
	allowForeground = user32.NewProc("AllowSetForegroundWindow")
	threadState     = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
)

func main() {
	data := flag.String("dir", "", "the data folder (tests)")
	portable := flag.Bool("portable", false, "run from here, do not install")
	uninstall := flag.Bool("uninstall", false, "remove the program")
	yes := flag.Bool("yes", false, "install or uninstall without questions")
	hidden := flag.Bool("hidden", false, "start in the tray")
	releases := flag.String("releases", update.Releases, "where new versions are looked for (tests)")
	flag.Parse()
	dir := *data
	if dir == "" {
		dir = filepath.Join(os.Getenv("LOCALAPPDATA"), ui.Title)
	}
	set := readSettings(dir)
	lang.Set(set.Window)
	self, _ := os.Executable()
	in := newInstaller(dir, self, *data == "", *yes)
	in.hidden = *hidden
	switch {
	case *uninstall:
		in.uninstall()
		return
	case !*portable && !in.installed():
		in.install()
		return
	}
	run(dir, set, *hidden, *releases, *data == "", in.installed())
}

func settingsFile(dir string) string { return filepath.Join(dir, "settings.json") }

// readSettings of the data folder. The window is in English until the person says otherwise; one that was used before 0.3.2,
// when there was only Russian, stays Russian.
func readSettings(dir string) settings {
	set := settings{Mic: true, Computer: true}
	b, err := os.ReadFile(settingsFile(dir))
	if err == nil {
		_ = json.Unmarshal(b, &set)
	}
	if set.Window == "" {
		if set.Window = "en"; err == nil {
			set.Window = "ru"
		}
	}
	return set
}

func run(dir string, set settings, hidden bool, releases string, real, installed bool) {
	one := newInstance(dir)
	if !one.first {
		allowForeground.Call(^uintptr(0)) // the running one may come to the front
		one.signal("open")
		return
	}
	crashFile(dir)
	file := settingsFile(dir)
	usual := usualFolder()
	folder := set.Folder
	if folder == "" {
		if folder = oldFolder(); folder == "" { // the recordings of an earlier version stay in sight
			folder = usual
		}
		_ = os.MkdirAll(folder, 0o755) // a failure is told of when a recording begins
	}
	var fonts [][]byte
	for _, n := range []string{"segoeui.ttf", "seguisb.ttf"} {
		if b, err := os.ReadFile(filepath.Join(os.Getenv("WINDIR"), "Fonts", n)); err == nil {
			fonts = append(fonts, b)
		}
	}
	awake := keepAwake()
	var mu sync.Mutex
	save := func(change func()) {
		mu.Lock()
		defer mu.Unlock()
		change()
		if b, err := json.MarshalIndent(set, "", "  "); err == nil && os.MkdirAll(dir, 0o700) == nil {
			_ = os.WriteFile(file, b, 0o600)
		}
	}
	store := speech.Shared()
	go store.Sweep()
	var u *ui.UI
	win := &window{}
	upd := &update.Updater{URL: releases, Version: version, Dir: filepath.Join(dir, "update"), Client: speech.Client,
		Quiet:   func(asked bool) bool { return !u.Busy() && (asked || win.quiet()) },
		Install: func(path string) error { return win.install(path, dir, real) }, Changed: func() { u.Redraw() }}
	upd.SetAuto(!set.Manual)
	if releases != update.Releases { // a test does not wait
		upd.First = 10 * time.Second
	}
	u = ui.New(ui.Config{
		Hidden: hidden,
		Engine: engine.New(wasapi.Clock, wasapi.Microphone(), wasapi.Computer()), Version: version, Folder: folder,
		Mic: set.Mic, Computer: set.Computer, Denied: wasapi.ErrDenied, Fonts: fonts,
		Save: func(mic, computer bool) {
			save(func() { set.Mic, set.Computer = mic, computer })
		},
		Usual: usual, FolderName: folderName, SaveFolder: func(dir string) {
			save(func() { set.Folder = dir })
		},
		PickFolder: func(now string) (string, error) { return pickFolder(win.handle(), now) },
		Player:     &play.Player{}, Show: win.show, Tell: func(s string) { win.say(s) },
		Updates: upd, SaveAuto: func(on bool) { save(func() { set.Manual = !on }) },
		Copy: func(s string) error { return copyText(win.handle(), s) }, CopyFile: func(p string) error { return copyFile(win.handle(), p) },
		Share: func(title, words, path string) error {
			return share.Show(win.handle(), u.OnWindow, title, words, path)
		},
		Recycle:  func(paths ...string) error { return recycle(win.handle(), paths...) },
		SaveLang: func(l string) { save(func() { set.Window = l }) },
		Speech:   models{store}, Lang: set.Text, Langs: set.Langs,
		SaveText: func(l speech.Lang, on map[speech.Lang]bool) { save(func() { set.Text, set.Langs = l, on }) },
		Open: func(path string) error {
			p, err := windows.UTF16PtrFromString(path)
			if err != nil {
				return err
			}
			return windows.ShellExecute(0, nil, p, nil, nil, windows.SW_SHOWNORMAL)
		},
		Recording: func(on bool) {
			awake <- on
			one.recording(on)
		},
		View: func(e event.Event) {
			if v, ok := e.(app.Win32ViewEvent); ok && v.HWND != 0 {
				win.set(v.HWND)
				guard(v.HWND, func() bool {
					if u.Leaving() || !win.inTray() {
						return u.MayClose()
					}
					win.hide()
					save(func() {
						if !set.Told {
							win.say(lang.T("The program stays here. A click on the icon opens the window, the right button - a menu.", "Программа осталась здесь. Щелчок по значку откроет окно, правая кнопка — меню."))
						}
						set.Told = true
					})
					return false
				})
			}
		},
	})
	win.open = u.Show
	win.icon, _ = tray.New(1, ui.Title+" "+version, win.show, func() []tray.Item { return trayMenu(u, win) })
	if !win.inTray() { // no icon to open it by
		u.Show()
	}
	go win.follow(u)
	if number := strings.Trim(version, "0123456789.") == ""; number && installed { // a build without a version has nothing to compare, one run from anywhere is not replaced by itself
		go upd.Run(context.Background())
	}
	go one.on("open", win.show)
	go one.on("quit", u.Quit) // an installer of a new version
	go func() {
		u.Run()
		if win.icon != nil {
			win.icon.Remove()
		}
		os.Exit(0)
	}()
	app.Main()
}

// crashFile - a program with no console would fall silently: why it fell is written beside its settings.
func crashFile(dir string) {
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	name := filepath.Join(dir, "crash.txt")
	if st, err := os.Stat(name); err == nil && st.Size() > 0 { // the last one is kept
		_ = os.Rename(name, filepath.Join(dir, "crash-before.txt"))
	}
	if f, err := os.Create(name); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close()
	}
}

// guard the window: WM_CLOSE is asked about first (Л11) - Gio itself does not.
func guard(hwnd uintptr, may func() bool) {
	const wmClose, wndProc = 0x0010, ^uintptr(3) // GWLP_WNDPROC = -4
	var old uintptr
	ready := make(chan struct{})
	cb := syscall.NewCallback(func(h, msg, w, l uintptr) uintptr {
		<-ready
		if msg == wmClose && !may() {
			return 0
		}
		r, _, _ := callWindowProc.Call(old, h, msg, w, l)
		return r
	})
	old, _, _ = setWindowLong.Call(hwnd, wndProc, cb)
	close(ready)
}

// keepAwake - the computer does not fall asleep by itself while true was sent last (Л10). The state belongs to a thread.
func keepAwake() chan<- bool {
	c := make(chan bool, 4)
	go func() {
		runtime.LockOSThread()
		for on := range c {
			state := uintptr(0x80000000) // ES_CONTINUOUS
			if on {
				state |= 1 // ES_SYSTEM_REQUIRED
			}
			threadState.Call(state)
		}
	}()
	return c
}

// ---------- one running program, and what others may ask of it ----------

type instance struct {
	first bool
	name  string
	rec   windows.Handle
}

func objectName(dir, what string) *uint16 {
	s := []byte("AIDevanceRecorder-" + what + "-" + dir)
	for i, b := range s {
		if b == '\\' {
			s[i] = '/'
		}
	}
	p, _ := windows.UTF16PtrFromString("Local\\" + string(s))
	return p
}

func newInstance(dir string) *instance {
	i := &instance{name: dir}
	_, err := windows.CreateMutex(nil, false, objectName(dir, "run")) // held for the life of the process
	i.first = err != windows.ERROR_ALREADY_EXISTS
	return i
}

// exists - a mutex of the running program: «run» or «recording».
func exists(dir, what string) bool {
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, objectName(dir, what))
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

func (i *instance) recording(on bool) {
	if on && i.rec == 0 {
		i.rec, _ = windows.CreateMutex(nil, false, objectName(i.name, "recording"))
	} else if !on && i.rec != 0 {
		windows.CloseHandle(i.rec)
		i.rec = 0
	}
}

func (i *instance) signal(what string) { signal(i.name, what) }

func signal(dir, what string) {
	if h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, objectName(dir, what)); err == nil {
		_ = windows.SetEvent(h)
		windows.CloseHandle(h)
	}
}

func (i *instance) on(what string, do func()) {
	h, err := windows.CreateEvent(nil, 0, 0, objectName(i.name, what))
	if err != nil {
		return
	}
	for {
		if r, err := windows.WaitForSingleObject(h, windows.INFINITE); err != nil || r != windows.WAIT_OBJECT_0 {
			return
		}
		do()
	}
}

// models - the store as the window sees it.
type models struct{ speech.Store }

func (m models) Open(l speech.Lang) (ui.Voice, error) { return speech.Open(m.Store, l) }

// copyText to the clipboard.
func copyText(owner uintptr, s string) error {
	u, err := windows.UTF16FromString(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\n", "\r\n"))
	if err != nil {
		return err
	}
	return clip(owner, map[uint32][]byte{13 /* CF_UNICODETEXT */ : bytesOf(u)})
}
