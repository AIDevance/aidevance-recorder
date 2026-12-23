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
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
	"gioui.org/io/event"
	"gioui.org/io/semantic"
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
	"aidevance-recorder/oggopus"
)

// Title of the window.
const Title = "AIDevance Recorder"

// Site - the program's page: what it does, new versions, the other programs of AIDevance.
const Site = "https://aidevance.github.io/ru/recorder/"

// Config - the engine and what the system does for the window.
type Config struct {
	Engine        *engine.Engine
	Version       string
	Folder        string // where the recordings go
	Mic, Computer bool   // the ticks of the last time
	Denied        error  // the source error that means «Windows gives no access»
	Fonts         [][]byte
	Save          func(mic, computer bool) // the ticks changed
	Open          func(path string) error  // a recording or the folder, in what the system opens it with
	Recording     func(on bool)            // the computer is kept awake; an installer waits
	View          func(event.Event)        // the window's handle came
}

var (
	colPage   = color.NRGBA{R: 0xf9, G: 0xf9, B: 0xf9, A: 0xff}
	colCard   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	colAccent = color.NRGBA{R: 0x00, G: 0x5f, B: 0xb8, A: 0xff}
	colBorder = color.NRGBA{R: 0xe5, G: 0xe5, B: 0xe5, A: 0xff}
	colText   = color.NRGBA{R: 0x1a, G: 0x1a, B: 0x1a, A: 0xff}
	colMuted  = color.NRGBA{R: 0x5b, G: 0x64, B: 0x72, A: 0xff}
	colOK     = color.NRGBA{R: 0x1e, G: 0x8e, B: 0x3e, A: 0xff}
	colWarn   = color.NRGBA{R: 0x9a, G: 0x5b, B: 0x00, A: 0xff}
	colRed    = color.NRGBA{R: 0xc4, G: 0x2b, B: 0x1c, A: 0xff}
	colBanner = color.NRGBA{R: 0xff, G: 0xf3, B: 0xc4, A: 0xff}
	colWhite  = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	colScrim  = color.NRGBA{A: 0x66}
)

type file struct {
	name, path string
	length     time.Duration
	size       int64
	when       time.Time
}

// UI - the one window.
type UI struct {
	c  Config
	w  *app.Window
	th *material.Theme

	redraw, shut func() // the window drawn anew, closed (tests have none)

	tick       [2]widget.Bool
	rec, pause widget.Clickable
	folder     widget.Clickable
	site       widget.Clickable
	closeYes   widget.Clickable
	closeNo    widget.Clickable
	scrim      widget.Clickable
	hide       widget.Clickable
	list       widget.List
	rows       map[string]*widget.Clickable
	level      [2]float64
	front      bool      // the window is the active one
	left       time.Time // since when it is not

	mu     sync.Mutex
	files  []file
	note   string // what went wrong or was done
	bad    bool
	busy   bool // a stop or a pause is being made
	asking bool // the window is being closed while recording (Л11)
	leave  bool // it may close
}

// New - Run shows it.
func New(c Config) *UI {
	u := &UI{c: c, w: new(app.Window), th: material.NewTheme(), rows: map[string]*widget.Clickable{}}
	u.redraw, u.shut = u.w.Invalidate, func() { u.w.Perform(system.ActionClose) }
	u.tick[0].Value, u.tick[1].Value = c.Mic, c.Computer
	u.front = true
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

// Raise the window over the others.
func (u *UI) Raise() { u.w.Perform(system.ActionRaise) }

// Close the window as the person would.
func (u *UI) Close() { u.shut() }

// MayClose - asked by the system's «close»: false - a recording is on, the window asks about it itself (Л11).
func (u *UI) MayClose() bool {
	on := u.c.Engine.Status().On
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.leave || !on {
		return true
	}
	u.asking = true
	u.redraw()
	return false
}

// Run the window until it is closed.
func (u *UI) Run() {
	u.w.Option(app.Title(Title), app.Size(unit.Dp(480), unit.Dp(640)), app.MinSize(unit.Dp(400), unit.Dp(500)))
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			if i%50 == 0 {
				u.scan()
			}
			select {
			case <-done:
				return
			case <-t.C:
				u.redraw()
			}
		}
	}()
	var ops op.Ops
	title := ""
	for {
		switch e := u.w.Event().(type) {
		case app.DestroyEvent:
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
			if t := windowTitle(s); t != title { // seen in the taskbar while the window is behind the webinar
				title = t
				u.w.Option(app.Title(t))
			}
		case app.ConfigEvent:
			if u.front && !e.Config.Focused {
				u.left = time.Now()
			}
			u.front = e.Config.Focused
		default:
			if e != nil {
				u.c.View(e)
			}
		}
	}
}

func windowTitle(s engine.Status) string {
	switch {
	case s.Err != nil:
		return "Ошибка записи — " + Title
	case s.Paused:
		return "Пауза " + Clock(s.Length) + " — " + Title
	case s.On:
		return "● " + Clock(s.Length) + " — " + Title
	}
	return Title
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

func (u *UI) stop() (ok bool) {
	path, d, err := u.c.Engine.Stop()
	u.c.Recording(false)
	name := strings.TrimSuffix(filepath.Base(path), ".ogg")
	if err != nil {
		u.say(true, fmt.Sprintf("Запись остановлена с ошибкой: %v. Записанное до ошибки осталось в файле «%s».", err, name))
	} else {
		u.say(false, fmt.Sprintf("Сохранено: %s, %s", name, Clock(d)))
	}
	u.scan()
	return err == nil
}

// listen to the ticked sources: always while recording, else while the window is the active one (Л4) - Windows spends
// much of a processor core on a microphone that is open.
func (u *UI) listen(s engine.Status) {
	if s.On {
		return
	}
	on := u.front || time.Since(u.left) < 5*time.Second
	for k := range u.tick {
		u.c.Engine.Listen(engine.Kind(k), on && u.tick[k].Value)
	}
}

func (u *UI) update(gtx layout.Context, s engine.Status) {
	for k := range u.tick {
		if u.tick[k].Update(gtx) {
			if s.On {
				u.tick[k].Value = !u.tick[k].Value
				continue
			}
			u.c.Save(u.tick[0].Value, u.tick[1].Value)
		}
	}
	u.listen(s)
	for u.rec.Clicked(gtx) {
		if s.On {
			u.do(func() { u.stop() })
		} else if u.tick[0].Value || u.tick[1].Value {
			for k := range u.tick { // whatever the window is now
				u.c.Engine.Listen(engine.Kind(k), u.tick[k].Value)
			}
			u.do(func() {
				if err := u.c.Engine.Start(u.c.Folder, time.Now()); err != nil {
					u.say(true, "Запись не началась: "+err.Error())
					return
				}
				u.c.Recording(true)
				u.say(false, "")
			})
		}
	}
	for u.pause.Clicked(gtx) {
		if s.On {
			u.do(func() { u.c.Engine.Pause(!s.Paused) })
		}
	}
	for u.folder.Clicked(gtx) {
		err := os.MkdirAll(u.c.Folder, 0o755)
		if err == nil {
			err = u.c.Open(u.c.Folder)
		}
		if err != nil {
			u.say(true, "Папка не открылась: "+err.Error())
		}
	}
	for u.site.Clicked(gtx) {
		if err := u.c.Open(Site); err != nil {
			u.say(true, "Сайт не открылся: "+err.Error())
		}
	}
	for path, b := range u.rows {
		for b.Clicked(gtx) {
			if err := u.c.Open(path); err != nil {
				u.say(true, "Запись не открылась: "+err.Error())
			}
		}
	}
	for u.hide.Clicked(gtx) {
		u.say(false, "")
	}
	for u.closeNo.Clicked(gtx) {
		u.mu.Lock()
		u.asking = false
		u.mu.Unlock()
	}
	for u.closeYes.Clicked(gtx) {
		u.do(func() {
			ok := u.stop()
			u.mu.Lock()
			u.asking, u.leave = false, ok // an error is to be read first
			u.mu.Unlock()
			if ok {
				u.Close()
			}
		})
	}
}

// scan the folder for the list of recordings (Л14).
func (u *UI) scan() {
	ents, _ := os.ReadDir(u.c.Folder)
	now := u.c.Engine.Status().Path
	var fs []file
	for _, e := range ents {
		p := filepath.Join(u.c.Folder, e.Name())
		if e.IsDir() || !strings.EqualFold(filepath.Ext(p), ".ogg") || p == now {
			continue
		}
		if st, err := e.Info(); err == nil {
			fs = append(fs, file{name: strings.TrimSuffix(e.Name(), filepath.Ext(p)), path: p, size: st.Size(), when: st.ModTime()})
		}
	}
	sort.Slice(fs, func(i, j int) bool { return fs[i].when.After(fs[j].when) })
	if len(fs) > 100 {
		fs = fs[:100]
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
	u.files = fs
	u.mu.Unlock()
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
	note, bad, busy, asking, files := u.note, u.bad, u.busy, u.asking && s.On, u.files
	u.mu.Unlock()
	if s.Err != nil {
		note, bad = s.Err.Error()+". Остановите запись: записанное до ошибки останется в файле.", true
	}
	page := gtx
	if asking {
		page = page.Disabled()
	}
	layout.UniformInset(16).Layout(page, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(full(func(gtx layout.Context) layout.Dimensions { return u.head(gtx, s) })),
			gap(12),
			layout.Rigid(full(func(gtx layout.Context) layout.Dimensions { return u.source(gtx, engine.Mic, s) })),
			gap(8),
			layout.Rigid(full(func(gtx layout.Context) layout.Dimensions { return u.source(gtx, engine.Computer, s) })),
			gap(12),
			layout.Rigid(full(func(gtx layout.Context) layout.Dimensions { return u.buttons(gtx, s, busy) })),
			layout.Rigid(full(func(gtx layout.Context) layout.Dimensions { return u.said(gtx, note, bad) })),
			gap(14),
			layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Rigid(u.label("Записи", 16, colText, font.SemiBold)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return u.flat(gtx, &u.folder, "Открыть папку")
					}))
			})),
			gap(4),
			layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions { return u.recordings(gtx, files) })),
			layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
					layout.Rigid(u.label(Title+" "+u.c.Version, 12, colMuted, font.Normal)),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.site, "Сайт AIDevance") }))
			})),
		)
	})
	if asking {
		u.question(gtx, busy)
	}
}

func (u *UI) head(gtx layout.Context, s engine.Status) layout.Dimensions {
	state, c := "Готово к записи", colMuted
	switch {
	case s.Err != nil:
		state, c = "Запись прервана", colRed
	case s.Paused:
		state, c = "Пауза", colWarn
	case s.On:
		state, c = "●  Идёт запись", colRed
	case !u.tick[0].Value && !u.tick[1].Value:
		state = "Отметьте, что записывать"
	}
	tc := colMuted
	if s.On {
		tc = colText
	}
	return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(centre(u.label(Clock(s.Length), 44, tc, font.Normal))),
		layout.Rigid(centre(u.label(state, 15, c, font.SemiBold))))
}

// words about a source (Л5): what and in which colour.
func (u *UI) words(k engine.Kind, i engine.Info) (string, color.NRGBA) {
	mic := k == engine.Mic
	switch {
	case !i.On:
		return "Не записывается", colMuted
	case i.Err != nil && u.c.Denied != nil && i.Err == u.c.Denied && mic:
		return "Нет доступа. Включите: Параметры Windows → Конфиденциальность → Микрофон", colRed
	case i.Err != nil && mic:
		return "Микрофон: " + i.Err.Error(), colRed
	case i.Err != nil:
		return "Звук компьютера: " + i.Err.Error(), colRed
	case i.Muted && mic:
		return "Микрофон выключен в Windows", colRed
	case mic && i.Dead > 5*time.Second:
		return "Микрофон не даёт звука. Проверьте, что он включён", colWarn
	case mic && i.Silent > 3*time.Second:
		return "Тихо. Скажите что-нибудь: полоска должна сдвинуться", colMuted
	case !mic && (!i.Heard || i.Silent > 3*time.Second):
		return "Сейчас компьютер ничего не играет", colMuted
	case !i.Heard:
		return "Подключаюсь…", colMuted
	}
	return "Звук есть", colOK
}

func (u *UI) source(gtx layout.Context, k engine.Kind, s engine.Status) layout.Dimensions {
	i := u.c.Engine.Look(k)
	u.level[k] = max(bar(i.Peak), u.level[k]*0.8)
	if !i.On {
		u.level[k] = 0
	}
	name := "Микрофон"
	if k == engine.Computer {
		name = "Звук компьютера"
	}
	said, c := u.words(k, i)
	if !i.On && u.tick[k].Value {
		said = "Выбран. Уровень виден, когда это окно активно, и во время записи"
	}
	if s.On && !i.On {
		said = "Не записывается. Галочки меняются, когда запись остановлена"
	}
	return box(gtx, colCard, colBorder, 12, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if s.On {
					gtx = gtx.Disabled()
				}
				cb := material.CheckBox(u.th, &u.tick[k], name)
				cb.TextSize, cb.Font.Weight = 17, font.SemiBold
				return cb.Layout(gtx)
			}),
			gap(6),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return meter(gtx, u.level[k]) }),
			gap(6),
			layout.Rigid(u.label(said, 13, c, font.Normal)),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if i.Device == "" {
					return layout.Dimensions{}
				}
				l := material.Label(u.th, 12, i.Device)
				l.Color, l.MaxLines = colMuted, 1
				return l.Layout(gtx)
			}),
		)
	})
}

// bar - a peak as the length of the bar: -60 dB … 0 dB.
func bar(peak float64) float64 {
	if peak <= 0 {
		return 0
	}
	return min(1, max(0, 1+math.Log10(peak)/3))
}

func meter(gtx layout.Context, v float64) layout.Dimensions {
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(8))
	r := size.Y / 2
	defer clip.UniformRRect(image.Rectangle{Max: size}, r).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, colBorder)
	c := colOK
	if v > 0.98 { // at the very top: the sound is cut
		c = colRed
	}
	paint.FillShape(gtx.Ops, c, clip.Rect{Max: image.Pt(int(float64(size.X)*v), size.Y)}.Op())
	return layout.Dimensions{Size: size}
}

func (u *UI) button(gtx layout.Context, b *widget.Clickable, s string, ground color.NRGBA, on bool) layout.Dimensions {
	if !on {
		gtx = gtx.Disabled()
	}
	st := material.Button(u.th, b, s)
	st.Background, st.TextSize, st.Font.Weight = ground, 16, font.SemiBold
	st.CornerRadius, st.Inset = 8, layout.UniformInset(12)
	return st.Layout(gtx)
}

func (u *UI) flat(gtx layout.Context, b *widget.Clickable, s string) layout.Dimensions {
	st := material.Button(u.th, b, s)
	st.Background, st.Color, st.TextSize = color.NRGBA{}, colAccent, 14
	st.CornerRadius, st.Inset = 6, layout.UniformInset(6)
	return st.Layout(gtx)
}

func (u *UI) buttons(gtx layout.Context, s engine.Status, busy bool) layout.Dimensions {
	if !s.On {
		return u.button(gtx, &u.rec, "Записать", colRed, !busy && (u.tick[0].Value || u.tick[1].Value))
	}
	pause := "Пауза"
	if s.Paused {
		pause = "Продолжить"
	}
	return layout.Flex{}.Layout(gtx,
		layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, &u.pause, pause, colMuted, !busy && s.Err == nil)
		})),
		gap(8),
		layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, &u.rec, "Остановить", colRed, !busy)
		})))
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
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.hide, "Скрыть") }))
		})
	})
}

func (u *UI) recordings(gtx layout.Context, files []file) layout.Dimensions {
	if len(files) == 0 {
		return u.label("Пока нет ни одной записи", 14, colMuted, font.Normal)(gtx)
	}
	return material.List(u.th, &u.list).Layout(gtx, len(files), func(gtx layout.Context, i int) layout.Dimensions {
		f := files[i]
		b := u.rows[f.path]
		if b == nil {
			b = new(widget.Clickable)
			u.rows[f.path] = b
		}
		return material.Clickable(gtx, b, func(gtx layout.Context) layout.Dimensions {
			semantic.DescriptionOp("Прослушать " + f.name).Add(gtx.Ops)
			return layout.UniformInset(8).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
						l := material.Label(u.th, 14, f.name)
						l.MaxLines = 1
						return l.Layout(gtx)
					})),
					gap(8),
					layout.Rigid(u.label(about(f), 13, colMuted, font.Normal)))
			})
		})
	})
}

func about(f file) string {
	if f.length == 0 {
		return "пусто"
	}
	size := fmt.Sprintf("%d КБ", (f.size+999)/1000)
	if f.size >= 1e6 {
		size = strings.Replace(fmt.Sprintf("%.1f МБ", float64(f.size)/1e6), ".", ",", 1)
	}
	return Clock(f.length) + "  ·  " + size
}

// question over the window: it is being closed while recording (Л11).
func (u *UI) question(gtx layout.Context, busy bool) {
	u.scrim.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		paint.Fill(gtx.Ops, colScrim)
		return layout.Dimensions{Size: gtx.Constraints.Max}
	})
	layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X-gtx.Dp(32), gtx.Dp(380))
		return box(gtx, colCard, colBorder, 18, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label("Идёт запись", 18, colText, font.SemiBold)),
				gap(6),
				layout.Rigid(u.label("Если закрыть программу, запись остановится и сохранится.", 14, colText, font.Normal)),
				gap(16),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &u.closeNo, "Продолжить запись", colAccent, !busy)
				}),
				gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &u.closeYes, "Остановить и закрыть", colMuted, !busy)
				}))
		})
	})
}
