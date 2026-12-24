// Package ui - the recorder's window (LOGIC-V1 §1-§3), on Gio as Pulsar Direct's and Waykey's. It knows the engine and
// nothing of Windows: what only the system can do is given to it (Config).
package ui

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
	"gioui.org/io/event"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
	"aidevance-recorder/oggopus"
	"aidevance-recorder/speech"
)

// Title of the window.
const Title = "AIDevance Recorder"

// Config - the engine and what the system does for the window.
type Config struct {
	Engine        *engine.Engine
	Version       string
	Folder        string // where the recordings go
	Usual         string // the folder of a new installation: it is made by the program itself
	SaveFolder    func(string)
	FolderName    func(string) string              // a folder as a person calls it
	PickFolder    func(now string) (string, error) // the system's window for it; "" - given up
	Player        Player                           // the sound of a recording; nil - not on this system
	Tell          func(string)                     // words beside the tray's icon
	Show          func()                           // the window comes out of the tray
	Mic, Computer bool                             // the ticks of the last time
	Denied        error                            // the source error that means «Windows gives no access»
	Fonts         [][]byte
	Save          func(mic, computer bool)              // the ticks changed
	Open          func(path string) error               // a recording or the folder, in what the system opens it with
	Recording     func(on bool)                         // the computer is kept awake; an installer waits
	Copy          func(string) error                    // to the clipboard
	CopyFile      func(path string) error               // a file, to be pasted into a chat; nil - not on this system
	Share         func(title, words, path string) error // the system's share window: a file, or else the words
	Recycle       func(paths ...string) error           // files into the Recycle Bin
	SaveLang      func(string)                          // the language of the window: "en", "ru"
	Speech        Speech                                // speech to text; nil - not on this system
	Lang          speech.Lang                           // the text wanted after a recording
	Langs         map[speech.Lang]bool                  // the ticks of the languages; no entry - the person has not chosen
	SaveText      func(lang speech.Lang, on map[speech.Lang]bool)
	Now           bool // the text is made while the recording goes on; else by its button only
	SaveNow       func(bool)
	Hidden        bool              // in the tray: there is no window until it is shown
	View          func(event.Event) // the window's handle came
	Updates       Updates           // new versions; nil - not in this program
	SaveAuto      func(bool)
	Phone         bool         // a phone: one page at a time, and what is deleted is gone
	Allow         func()       // the system's question about the microphone
	Grant         func() error // the system's yes to the sound of other programs, before every recording of it; waits. nil - not needed
}

var (
	colSide     = color.NRGBA{R: 0xea, G: 0xf0, B: 0xf8, A: 0xff} // Pulsar Direct's panel, its selection and bubbles
	colSelected = color.NRGBA{R: 0xd3, G: 0xe3, B: 0xfa, A: 0xff}
	colOwn      = color.NRGBA{R: 0xdc, G: 0xeb, B: 0xff, A: 0xff}
	colPeer     = color.NRGBA{R: 0xef, G: 0xef, B: 0xef, A: 0xff}
	colPage     = color.NRGBA{R: 0xf9, G: 0xf9, B: 0xf9, A: 0xff}
	colCard     = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	colAccent   = color.NRGBA{R: 0x00, G: 0x5f, B: 0xb8, A: 0xff}
	colBorder   = color.NRGBA{R: 0xe5, G: 0xe5, B: 0xe5, A: 0xff}
	colLine     = color.NRGBA{R: 0xd9, G: 0xe1, B: 0xec, A: 0xff} // around a block of the panel
	colEmpty    = color.NRGBA{R: 0xb3, G: 0xbd, B: 0xcb, A: 0xff} // a tick or a button of what is not on
	colText     = color.NRGBA{R: 0x1a, G: 0x1a, B: 0x1a, A: 0xff}
	colMuted    = color.NRGBA{R: 0x5b, G: 0x64, B: 0x72, A: 0xff}
	colOK       = color.NRGBA{R: 0x1e, G: 0x8e, B: 0x3e, A: 0xff}
	colWarn     = color.NRGBA{R: 0x9a, G: 0x5b, B: 0x00, A: 0xff}
	colRed      = color.NRGBA{R: 0xc4, G: 0x2b, B: 0x1c, A: 0xff}
	colBanner   = color.NRGBA{R: 0xff, G: 0xf3, B: 0xc4, A: 0xff}
	colWhite    = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	colScrim    = color.NRGBA{A: 0x66}
)

type file struct {
	name, path string
	length     time.Duration
	size       int64
	when       time.Time
	text       bool // turned into text
}

// UI - the one window.
type UI struct {
	c  Config
	w  atomic.Pointer[app.Window] // on a phone a new one each time the program is opened
	th *material.Theme

	redraw, shut func()        // the window drawn anew, closed (tests have none)
	shown, gone  chan struct{} // the first time it is shown; closed for good before that
	once         sync.Once

	tick       [2]widget.Bool
	want       [2]atomic.Bool // the same, for those who do not draw: the tray, a phone's shade
	starting   atomic.Bool    // a recording is about to begin: the sources are not touched
	rec, pause widget.Clickable
	folder     widget.Clickable
	site       widget.Clickable
	scrim      widget.Clickable
	hide       widget.Clickable
	dots, away widget.Clickable
	pop        *popup      // a menu that is open
	pressed    image.Point // where a button of the mouse was pressed last; px
	share, del widget.Clickable
	tongue     [2]widget.Clickable // English, Russian
	sound      sound
	upd        widget.Clickable // «update», in the panel and in the settings
	auto       widget.Bool
	toUpdates  bool             // the settings open at their card
	pick, back widget.Clickable // the folder: another one, the usual one
	list       widget.List
	rows       map[string]*row
	level      [2]float64
	front      atomic.Bool // the window is the active one
	scanning   sync.Mutex
	calm       atomic.Bool // nothing moves in the window: it is drawn once a second, not ten times
	left       time.Time   // since when it is not

	mu    sync.Mutex
	dir   string   // where the recordings go
	sel   string   // the recording shown at the right
	asked []func() // what the tray asks for; done by the next frame
	files []file
	note  string // what went wrong or was done
	bad   bool
	busy  bool // a stop or a pause is being made
	dlg   *dialog
	leave bool // it may close

	text textState

	inside bool // on a phone: a recording is open, not the list
	allow  widget.Clickable
	leaveB widget.Clickable // the arrow back
}

// New - Run shows it.
func New(c Config) *UI {
	u := &UI{c: c, th: material.NewTheme(), rows: map[string]*row{}, shown: make(chan struct{}), gone: make(chan struct{}, 1)}
	u.w.Store(new(app.Window))
	if !c.Hidden {
		u.Show()
	}
	u.redraw, u.shut = func() { u.w.Load().Invalidate() }, func() { u.w.Load().Perform(system.ActionClose) }
	u.tick[0].Value, u.tick[1].Value = c.Mic, c.Computer
	u.want[0].Store(c.Mic)
	u.want[1].Store(c.Computer)
	u.front.Store(!c.Hidden && !c.Phone)
	u.text = newTextState(c)
	u.dir = c.Folder
	if c.Updates != nil {
		u.auto.Value = c.Updates.Auto()
	}
	u.list.Axis = layout.Vertical
	u.th.Shaper = shaper(c.Fonts)
	u.th.Palette = material.Palette{Bg: colPage, Fg: colText, ContrastBg: colAccent, ContrastFg: colWhite}
	return u
}

// shaper of the fonts given; none of them can be read - Gio's own.
func shaper(fonts [][]byte) *text.Shaper {
	var faces []font.FontFace
	for _, b := range fonts {
		if f, err := opentype.ParseCollection(b); err == nil {
			faces = append(faces, f...)
		}
	}
	if len(faces) == 0 {
		faces = gofont.Collection()
	}
	return text.NewShaper(text.NoSystemFonts(), text.WithCollection(faces))
}

// Redraw - something outside the window has changed.
func (u *UI) Redraw() { u.redraw() }

// OnWindow runs f on the window's own thread and waits for it; not to be called from there.
func (u *UI) OnWindow(f func()) { u.w.Load().Run(f) }

// Show the window for the first time.
func (u *UI) Show() { u.once.Do(func() { close(u.shown) }) }

func (u *UI) wasShown() bool {
	select {
	case <-u.shown:
		return true
	default:
		return false
	}
}

// Close the window as the person would.
func (u *UI) Close() {
	if u.wasShown() {
		u.shut()
		return
	}
	select {
	case u.gone <- struct{}{}:
	default:
	}
}

// Quit the program: at once, or after the question it has to ask.
func (u *UI) Quit() {
	if u.MayClose() {
		u.mu.Lock()
		u.leave = true
		u.mu.Unlock()
		u.Close()
	} else if u.c.Show != nil {
		u.c.Show()
	}
}

// Leaving - it was asked to close for good; else the window only goes to the tray.
func (u *UI) Leaving() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.leave
}

// do in the next frame: the widgets belong to its goroutine.
func (u *UI) later(f func()) {
	if !u.wasShown() { // no window, no frames
		f()
		return
	}
	u.mu.Lock()
	u.asked = append(u.asked, f)
	u.mu.Unlock()
	u.redraw()
}

// where the recordings go.
func (u *UI) where() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.dir
}

// MayClose - asked by the system's «close»: false - a recording is on, or a text is being made, and the window asks about it
// itself (Л11).
func (u *UI) MayClose() bool {
	on := u.c.Engine.Status().On
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.leave || !on && len(u.text.jobs) == 0 {
		return true
	}
	d := &dialog{title: T("A recording is on", "Идёт запись"), text: T("If you close the program, the recording stops and is saved.", "Если закрыть программу, запись остановится и сохранится."),
		still: func() bool { return u.c.Engine.Status().On }}
	yes := T("Stop and close", "Остановить и закрыть")
	if on {
		d.add(T("Keep recording", "Продолжить запись"), colAccent, nil)
	} else {
		d.title, d.text, yes = T("A text is being made", "Идёт расшифровка"), T("If you close the program, the text of this recording will not be finished. The recording itself stays.", "Если закрыть программу, текст этой записи не будет закончен. Сама запись останется."), T("Interrupt and close", "Прервать и закрыть")
		d.still = func() bool { u.mu.Lock(); defer u.mu.Unlock(); return len(u.text.jobs) > 0 }
		d.add(T("Wait for the text", "Дождаться текста"), colAccent, nil)
	}
	d.add(yes, colMuted, func() {
		u.do(func() {
			ok := !on || u.stop(false)
			u.mu.Lock()
			u.leave = ok // an error is to be read first
			u.mu.Unlock()
			if ok {
				u.Close()
			}
		})
	})
	u.dlg = d
	u.redraw()
	return false
}

// Run the window until it is closed.
func (u *UI) Run() {
	select {
	case <-u.shown:
	case <-u.gone:
		return
	}
	w := u.w.Load()
	if !u.c.Phone {
		w.Option(app.Title(u.windowTitle(engine.Status{})), app.Size(unit.Dp(1060), unit.Dp(680)), app.MinSize(unit.Dp(760), unit.Dp(540)))
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			if i%50 == 0 {
				u.look()
				u.scan()
			}
			select {
			case <-done:
				return
			case <-t.C:
				if i%10 == 0 || !u.calm.Load() {
					u.redraw()
				}
			}
		}
	}()
	var ops op.Ops
	title := ""
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if u.c.Phone { // the window alone is gone: a recording and a text go on, the service of the system keeps them
				u.w.Store(new(app.Window))
				u.front.Store(false)
				u.hush()
				return
			}
			if u.c.Engine.Status().On { // closed past the question (the end of the Windows session)
				u.c.Engine.Stop()
				u.c.Recording(false)
			}
			return
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			s := u.c.Engine.Status()
			u.update(gtx, s)
			u.frame(gtx, u.c.Engine.Status())
			e.Frame(gtx.Ops)
			if t := u.windowTitle(s); t != title { // seen in the taskbar while the window is behind the webinar
				title = t
				w.Option(app.Title(t))
			}
		case app.ConfigEvent:
			if u.front.Load() && !e.Config.Focused {
				u.left = time.Now()
			}
			u.front.Store(e.Config.Focused)
			if u.c.Phone && !e.Config.Focused { // no more frames come to do it
				u.hush()
			}
		default:
			if e != nil {
				u.c.View(e)
			}
		}
	}
}

// hush the sources that were open only to show their level.
func (u *UI) hush() {
	if u.c.Engine.Status().On || u.starting.Load() {
		return
	}
	for k := range u.want {
		u.c.Engine.Listen(engine.Kind(k), false)
	}
}

// windowTitle - the program and its version; while recording, the clock first: it is what a taskbar has room for.
func (u *UI) windowTitle(s engine.Status) string {
	name := strings.TrimSpace(Title + " " + u.c.Version)
	switch {
	case s.Err != nil:
		return T("Recording error — ", "Ошибка записи — ") + name
	case s.Paused:
		return T("Paused ", "Пауза ") + Clock(s.Length) + " — " + name
	case s.On:
		return "● " + Clock(s.Length) + " — " + name
	}
	return name
}

// Clock - «1:02:03».
func Clock(d time.Duration) string {
	s := int(d / time.Second)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

func (u *UI) say(bad bool, s string) {
	u.mu.Lock()
	u.note, u.bad = s, bad
	u.mu.Unlock()
	u.redraw()
}

// do - a stop or a pause: it takes a moment, the window does not wait.
func (u *UI) do(what func()) {
	u.mu.Lock()
	if u.busy {
		u.mu.Unlock()
		return
	}
	u.busy = true
	u.mu.Unlock()
	go func() {
		what()
		u.mu.Lock()
		u.busy = false
		u.mu.Unlock()
		u.redraw()
	}()
}

// begin the recording of what is ticked. The window may be closed or behind the others: what goes wrong is told there too.
func (u *UI) begin() {
	u.do(func() {
		if u.c.Engine.Status().On {
			return
		}
		fail := func(err error) {
			s := T("The recording did not start: ", "Запись не началась: ") + err.Error()
			u.say(true, s)
			u.tell(s)
		}
		u.starting.Store(true)
		defer u.starting.Store(false)
		if u.want[engine.Computer].Load() && u.c.Grant != nil {
			if err := u.c.Grant(); err != nil {
				fail(err)
				return
			}
		}
		n := 0
		for k := range u.want {
			if u.c.Engine.Listen(engine.Kind(k), u.want[k].Load()); u.want[k].Load() {
				n++
			}
		}
		live := u.liveText(n)
		if err := u.c.Engine.Start(u.where(), time.Now()); err != nil {
			live.drop()
			fail(err)
			return
		}
		u.liveBegun(live)
		u.c.Recording(true)
		u.say(false, "")
	})
}

// PressRecord, PressPause, PressStop - from the icon beside the clock, from a phone's shade: the window is not needed for them.
func (u *UI) PressRecord() {
	if u.want[0].Load() || u.want[1].Load() {
		u.begin()
		return
	}
	u.say(true, T("Tick what to record.", "Отметьте, что записывать."))
	if u.c.Show != nil {
		u.c.Show()
	}
}

func (u *UI) PressPause() {
	if s := u.c.Engine.Status(); s.On {
		u.do(func() { u.c.Engine.Pause(!s.Paused) })
	}
}

func (u *UI) PressStop() {
	if u.c.Engine.Status().On {
		u.do(func() { u.stop(true) })
	}
}

// stop the recording; text - it is turned into text if a language is chosen.
func (u *UI) stop(text bool) (ok bool) {
	path, d, err := u.c.Engine.Stop()
	u.c.Recording(false)
	live := u.liveOver()
	if !u.front.Load() { // no frame may come to do it
		u.hush()
	}
	if path != "" {
		defer u.opened()
		defer u.choose(path)
	}
	name := strings.TrimSuffix(filepath.Base(path), ".ogg")
	if err != nil {
		live.drop()
		u.say(true, F("The recording stopped with an error: %v. What was recorded before it is in the file “%s”.", "Запись остановлена с ошибкой: %v. Записанное до ошибки осталось в файле «%s».", err, name))
	} else {
		u.say(false, F("Saved: %s, %s", "Сохранено: %s, %s", name, Clock(d)))
		u.mu.Lock()
		l := u.text.lang
		text = text && u.text.now && u.canUse(l)
		u.mu.Unlock()
		if live != nil && (!text || live.lang != l) { // changed while it was recorded
			live.drop()
			live = nil
		}
		if text {
			u.toText(path, l, true, live)
		}
	}
	u.scan()
	return err == nil
}

// listen to the ticked sources: always while recording, else while the window is the active one (Л4) - Windows spends
// much of a processor core on a microphone that is open.
func (u *UI) listen(s engine.Status) {
	if s.On || u.starting.Load() {
		u.calm.Store(false)
		return
	}
	on := u.front.Load() || !u.c.Phone && time.Since(u.left) < 5*time.Second
	playing := false
	if u.c.Player != nil {
		_, _, playing, _ = u.c.Player.State()
	}
	u.calm.Store(!on && !playing)
	for k := range u.tick {
		of := on && u.tick[k].Value
		if u.c.Phone && engine.Kind(k) == engine.Computer { // Android gives it for a recording only, with its question each time
			of = false
		}
		u.c.Engine.Listen(engine.Kind(k), of)
	}
}

func (u *UI) update(gtx layout.Context, s engine.Status) {
	u.mu.Lock()
	asked := u.asked
	u.asked = nil
	u.mu.Unlock()
	for _, f := range asked {
		f()
	}
	for k := range u.tick {
		if u.tick[k].Update(gtx) {
			if s.On {
				u.tick[k].Value = !u.tick[k].Value
				continue
			}
			u.want[k].Store(u.tick[k].Value)
			u.c.Save(u.tick[0].Value, u.tick[1].Value)
		}
	}
	u.listen(s)
	for u.rec.Clicked(gtx) {
		if s.On {
			u.do(func() { u.stop(true) })
		} else if u.denied() { // nothing to record with yet
			u.c.Allow()
		} else if u.tick[0].Value || u.tick[1].Value {
			u.begin()
		}
	}
	for u.pause.Clicked(gtx) {
		if s.On {
			u.do(func() { u.c.Engine.Pause(!s.Paused) })
		}
	}
	for u.folder.Clicked(gtx) {
		u.openFolder()
	}
	for u.pick.Clicked(gtx) {
		u.pickFolder()
	}
	for u.back.Clicked(gtx) {
		u.setFolder(u.c.Usual)
	}
	for u.upd.Clicked(gtx) {
		go u.c.Updates.Update()
	}
	if u.auto.Update(gtx) {
		u.c.Updates.SetAuto(u.auto.Value)
		u.c.SaveAuto(u.auto.Value)
	}
	u.updateMenus(gtx)
	u.updatePhone(gtx)
	for i, l := range []string{"en", "ru"} {
		for u.tongue[i].Clicked(gtx) {
			u.setLang(l)
		}
	}
	for u.site.Clicked(gtx) {
		if err := u.c.Open(Site()); err != nil {
			u.say(true, T("The website did not open: ", "Сайт не открылся: ")+err.Error())
		}
	}
	for u.hide.Clicked(gtx) {
		u.say(false, "")
	}
	u.mu.Lock()
	d := u.dlg
	u.mu.Unlock()
	if d != nil {
		gone := d.still != nil && !d.still()
		for _, a := range d.buttons {
			for a.b.Clicked(gtx) && !gone {
				gone = true
				if a.do != nil {
					a.do()
				}
			}
		}
		if gone {
			u.mu.Lock()
			if u.dlg == d { // the answer may have asked another
				u.dlg = nil
			}
			u.mu.Unlock()
		}
	}
	u.updateSound(gtx)
	u.updateText(gtx)
}

// scan the folder for the list of recordings (Л14).
func (u *UI) scan() {
	u.scanning.Lock() // one after another: a text may be ready while the end of its recording is still being listed
	defer u.scanning.Unlock()
	dir := u.where()
	ents, _ := os.ReadDir(dir)
	now := u.c.Engine.Status().Path
	var fs []file
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if e.IsDir() || !strings.EqualFold(filepath.Ext(p), ".ogg") || p == now {
			continue
		}
		if st, err := e.Info(); err == nil {
			fs = append(fs, file{name: strings.TrimSuffix(e.Name(), filepath.Ext(p)), path: p, size: st.Size(), when: st.ModTime(),
				text: textOf(p) != ""})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].when.After(fs[j].when) })
	if len(fs) > 500 {
		fs = fs[:500]
	}
	other := others(dir, fs)
	for i := range fs {
		fs[i].text = fs[i].text || other[fs[i].path] != ""
	}
	u.mu.Lock()
	had := map[string]file{}
	for _, f := range u.files {
		had[f.path] = f
	}
	u.mu.Unlock()
	for i, f := range fs {
		if h, ok := had[f.path]; ok && h.size == f.size {
			fs[i].length = h.length
		} else if n, err := oggopus.Duration(f.path); err == nil {
			fs[i].length = time.Duration(n) * time.Second / engine.Rate
		}
	}
	u.mu.Lock()
	u.files, u.text.others = fs, other
	there := false
	for _, f := range fs {
		there = there || f.path == u.sel
	}
	there = there || u.text.live != nil && u.text.live.path == u.sel // still being recorded
	if !there {                                                      // at the start, or it was erased or lies in another folder
		u.sel, u.text.doc = "", nil
		if len(fs) > 0 {
			u.sel = fs[0].path
		}
	}
	u.mu.Unlock()
	u.load()
}

// ---------- the frame ----------

func (u *UI) label(s string, size float32, c color.NRGBA, weight font.Weight) layout.Widget {
	l := material.Label(u.th, unit.Sp(size), s)
	l.Color, l.Font.Weight = c, weight
	return l.Layout
}

func gap(dp float32) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Height: unit.Dp(dp), Width: unit.Dp(dp)}.Layout)
}

// box - w on a rounded ground with a border.
func box(gtx layout.Context, ground, border color.NRGBA, in unit.Dp, w layout.Widget) layout.Dimensions {
	m := op.Record(gtx.Ops)
	d := layout.UniformInset(in).Layout(gtx, w)
	c := m.Stop()
	r := gtx.Dp(8)
	paint.FillShape(gtx.Ops, border, clip.UniformRRect(image.Rectangle{Max: d.Size}, r).Op(gtx.Ops))
	px := gtx.Dp(1)
	paint.FillShape(gtx.Ops, ground, clip.UniformRRect(image.Rectangle{Max: d.Size}.Inset(px), r-px).Op(gtx.Ops))
	c.Add(gtx.Ops)
	return d
}

func full(w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return w(gtx)
	}
}

func centre(w layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Center.Layout(gtx, w)
	}
}

func (u *UI) frame(gtx layout.Context, s engine.Status) {
	paint.Fill(gtx.Ops, colPage)
	u.mu.Lock()
	note, bad, busy, dlg, files := u.note, u.bad, u.busy, u.dlg, u.files
	u.mu.Unlock()
	if s.Err != nil {
		note, bad = s.Err.Error()+T(". Stop the recording: what was recorded before the error stays in the file.", ". Остановите запись: записанное до ошибки останется в файле."), true
	}
	page := gtx
	if dlg != nil {
		page = page.Disabled()
	}
	if u.c.Phone {
		u.phone(page, s, note, bad, busy, files)
	} else {
		layout.Flex{}.Layout(page,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints = layout.Exact(image.Pt(min(gtx.Dp(sideWidth), gtx.Constraints.Max.X*45/100), gtx.Constraints.Max.Y))
				return u.side(gtx, s, note, bad, busy, files)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := image.Pt(max(1, gtx.Dp(1)), gtx.Constraints.Max.Y)
				paint.FillShape(gtx.Ops, colBorder, clip.Rect{Max: size}.Op())
				return layout.Dimensions{Size: size}
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = gtx.Constraints.Max
				if u.text.page == "settings" {
					return u.settings(gtx)
				}
				return u.meeting(gtx)
			}))
	}
	if u.pop != nil && dlg == nil {
		u.menuOver(gtx, u.pop)
	}
	if dlg != nil {
		u.question(gtx, dlg)
	}
	u.mouseOver(gtx)
}

// words about a source (Л5): what and in which colour.
func (u *UI) words(k engine.Kind, i engine.Info) (string, color.NRGBA) {
	mic := k == engine.Mic
	switch {
	case !i.On:
		return T("Not recorded", "Не записывается"), colMuted
	case u.c.Phone && mic && i.Err != nil && i.Err == u.c.Denied:
		return T("The phone does not let the program hear", "Телефон не даёт программе микрофон"), colRed
	case u.c.Phone && mic && i.Dead > 5*time.Second:
		return T("Silence. During a call the phone gives the microphone to the call only", "Тишина. Во время звонка телефон отдаёт микрофон только звонку"), colWarn
	case u.c.Phone && !mic && i.Err != nil:
		return T("Phone sound: ", "Звук телефона: ") + i.Err.Error(), colRed
	case u.c.Phone && !mic && (!i.Heard || i.Silent > 3*time.Second):
		return T("Quiet: nothing is playing, or that program does not let its sound be recorded", "Тихо: ничего не играет, или та программа не даёт записывать свой звук"), colMuted
	case i.Err != nil && u.c.Denied != nil && i.Err == u.c.Denied && mic:
		return T("No access. Turn it on: Windows Settings → Privacy → Microphone", "Нет доступа. Включите: Параметры Windows → Конфиденциальность → Микрофон"), colRed
	case i.Err != nil && mic:
		return T("Microphone: ", "Микрофон: ") + i.Err.Error(), colRed
	case i.Err != nil:
		return T("Computer sound: ", "Звук компьютера: ") + i.Err.Error(), colRed
	case i.Muted && mic:
		return T("The microphone is muted in Windows", "Микрофон выключен в Windows"), colRed
	case mic && i.Dead > 5*time.Second:
		return T("The microphone gives no sound. Check that it is on", "Микрофон не даёт звука. Проверьте, что он включён"), colWarn
	case mic && i.Silent > 3*time.Second:
		return T("Quiet. Say something: the bar should move", "Тихо. Скажите что-нибудь: полоска должна сдвинуться"), colMuted
	case !mic && (!i.Heard || i.Silent > 3*time.Second):
		return T("The computer is playing nothing now", "Сейчас компьютер ничего не играет"), colMuted
	case !i.Heard:
		return T("Connecting…", "Подключаюсь…"), colMuted
	}
	return T("There is sound", "Звук есть"), colOK
}

// bar - a peak as the length of the bar: -60 dB … 0 dB.
func bar(peak float64) float64 {
	if peak <= 0 {
		return 0
	}
	return min(1, max(0, 1+math.Log10(peak)/3))
}

func meter(gtx layout.Context, v float64, c color.NRGBA) layout.Dimensions {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(8))
	r := size.Y / 2
	defer clip.UniformRRect(image.Rectangle{Max: size}, r).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, colBorder)
	if v > 0.98 { // at the very top: the sound is cut
		c = colRed
	}
	paint.FillShape(gtx.Ops, c, clip.Rect{Max: image.Pt(int(float64(size.X)*v), size.Y)}.Op())
	return layout.Dimensions{Size: size}
}

func (u *UI) said(gtx layout.Context, note string, bad bool) layout.Dimensions {
	if note == "" {
		return layout.Dimensions{}
	}
	ground, c := color.NRGBA{R: 0xe6, G: 0xf4, B: 0xea, A: 0xff}, colText
	if bad {
		ground = colBanner
	}
	return layout.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return box(gtx, ground, ground, 8, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, full(u.label(note, 14, c, font.Normal))),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.hide, T("Hide", "Скрыть")) }))
		})
	})
}

func about(f file) string {
	if f.length == 0 {
		return T("empty", "пусто")
	}
	size := F("%d KB", "%d КБ", (f.size+999)/1000)
	if f.size >= 1e6 {
		size = F("%.1f MB", "%.1f МБ", float64(f.size)/1e6)
		if lang.Now() == "ru" {
			size = strings.Replace(size, ".", ",", 1)
		}
	}
	return Clock(f.length) + "  ·  " + size
}

// question over the window, one at a time.
func (u *UI) question(gtx layout.Context, d *dialog) {
	paint.FillShape(gtx.Ops, colScrim, beyond(gtx)) // under the phone's own bars too: beside the button, which is cut to its size
	u.scrim.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Max} })
	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X-gtx.Dp(32), gtx.Dp(380))
		return box(gtx, colCard, colBorder, 18, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			in := []layout.FlexChild{layout.Rigid(u.label(d.title, 18, colText, font.SemiBold)), gap(6),
				layout.Rigid(u.label(d.text, 14, colText, font.Normal)), gap(8)}
			for _, a := range d.buttons {
				in = append(in, gap(8), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					ink := a.c
					if ink == colMuted {
						ink = colText
					} else if !a.line {
						return u.button(gtx, &a.b, a.name, a.c, true)
					}
					return u.plain(gtx, &a.b, a.name, 15, image.Pt(gtx.Constraints.Max.X, gtx.Dp(40)), ink, false)
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
		})
	})
}
