// AIDevance Recorder for Windows. The one file is both the program and its installer (LOGIC Л15): started from anywhere
// but its install folder it offers to install itself.
package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"syscall"

	"gioui.org/app"
	"gioui.org/io/event"
	"golang.org/x/sys/windows"

	"aidevance-recorder/engine"
	"aidevance-recorder/ui"
	"aidevance-recorder/wasapi"
)

var version = "dev" // the VERSION file, by build.sh

type settings struct {
	Mic      bool   `json:"mic"`
	Computer bool   `json:"computer"`
	Folder   string `json:"folder,omitempty"` // "" - Desktop\Записи встреч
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
	flag.Parse()
	dir := *data
	if dir == "" {
		dir = filepath.Join(os.Getenv("LOCALAPPDATA"), ui.Title)
	}
	self, _ := os.Executable()
	in := newInstaller(dir, self, *data == "", *yes)
	switch {
	case *uninstall:
		in.uninstall()
		return
	case !*portable && !in.installed():
		in.install()
		return
	}
	run(dir)
}

func run(dir string) {
	one := newInstance(dir)
	if !one.first {
		allowForeground.Call(^uintptr(0)) // the running one may come to the front
		one.signal("open")
		return
	}
	set := settings{Mic: true, Computer: true}
	file := filepath.Join(dir, "settings.json")
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &set)
	}
	folder := set.Folder
	if folder == "" {
		folder = filepath.Join(desktop(), "Записи встреч")
	}
	var fonts [][]byte
	for _, n := range []string{"segoeui.ttf", "seguisb.ttf"} {
		if b, err := os.ReadFile(filepath.Join(os.Getenv("WINDIR"), "Fonts", n)); err == nil {
			fonts = append(fonts, b)
		}
	}
	awake := keepAwake()
	var u *ui.UI
	u = ui.New(ui.Config{
		Engine: engine.New(wasapi.Clock, wasapi.Microphone(), wasapi.Computer()), Version: version, Folder: folder,
		Mic: set.Mic, Computer: set.Computer, Denied: wasapi.ErrDenied, Fonts: fonts,
		Save: func(mic, computer bool) {
			set.Mic, set.Computer = mic, computer
			if b, err := json.MarshalIndent(set, "", "  "); err == nil && os.MkdirAll(dir, 0o700) == nil {
				_ = os.WriteFile(file, b, 0o600)
			}
		},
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
				guardClose(v.HWND, u.MayClose)
			}
		},
	})
	go one.on("open", u.Raise)
	go one.on("quit", func() { // an installer of a new version
		if u.MayClose() {
			u.Close()
		}
	})
	go func() {
		u.Run()
		os.Exit(0)
	}()
	app.Main()
}

func desktop() string {
	if d, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0); err == nil {
		return d
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "Desktop")
}

// guardClose - WM_CLOSE is asked about first (Л11): Gio itself has no «may it close».
func guardClose(hwnd uintptr, may func() bool) {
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
