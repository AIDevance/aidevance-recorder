package ui

// The right side: one recording - its sound, and under it its text. A place in the text is a place in the sound.

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"aidevance-recorder/speech"
)

// Player of a recording: play.Player.
type Player interface {
	Play(path string, from time.Duration)
	Stop()
	State() (path string, at time.Duration, on bool, err error)
}

// para - a paragraph of a text.
type para struct {
	at    time.Duration // -1 - not said
	who   int           // mic, pc; 0 - not said
	text  string
	here  widget.Clickable // the sound from this place
	sel   widget.Selectable
	hold  bool      // its address: a finger over the paragraph
	since time.Time // it lies there since
	menu  bool      // it opened the menu: its end is not a press on the time
}

const mic, pc = 1, 2

// speaker of a paragraph: the source it was heard in.
func (u *UI) speaker(who int) string {
	switch who {
	case mic:
		return T("Microphone", "Микрофон")
	case pc:
		if u.c.Phone {
			return T("Phone", "Телефон")
		}
		return T("Computer", "Компьютер")
	}
	return ""
}

// doc - the text of a recording as it is shown.
type doc struct {
	recording, file string
	when            time.Time
	raw             string
	lang            speech.Lang // none - somebody else's text
	paras           []*para
}

type sound struct {
	play    widget.Clickable
	file    widget.Clickable
	bar     widget.Float
	pending bool          // the bar was moved
	at      time.Duration // the place when nothing is played
	told    error
}

var stamp = regexp.MustCompile(`^\[(\d+):(\d\d):(\d\d)\]\s*(.*)$`)

// parse a text: ours, or another's with the same marks of time.
func parse(raw string) (out []*para) {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.ReplaceAll(strings.TrimLeft(line, "#> "), "**", ""))
		if line == "" || strings.Trim(line, "-") == "" {
			continue
		}
		p := &para{at: -1, text: line}
		if m := stamp.FindStringSubmatch(line); m != nil {
			h, _ := strconv.Atoi(m[1])
			mi, _ := strconv.Atoi(m[2])
			s, _ := strconv.Atoi(m[3])
			p.at, p.text = time.Duration(h*3600+mi*60+s)*time.Second, m[4]
		}
		for i, w := range []string{"Microphone", "Computer", "Микрофон", "Компьютер", "", "Phone", "", "Телефон"} { // whatever the window's language was then
			if t, ok := strings.CutPrefix(p.text, w+": "); ok {
				p.who, p.text = mic+i%2, t
			}
		}
		p.sel.SetText(p.text)
		out = append(out, p)
	}
	return
}

// load the text of the chosen recording if it is another than what is shown.
func (u *UI) load() {
	u.mu.Lock()
	sel, had := u.sel, u.text.doc
	u.mu.Unlock()
	if sel == "" {
		return
	}
	f := u.anyText(sel)
	d := &doc{recording: sel, file: f, lang: langOfText(sel, f)}
	if f != "" {
		st, err := os.Stat(f)
		if err != nil {
			return
		}
		d.when = st.ModTime()
		if had != nil && had.recording == sel && had.file == f && had.when.Equal(d.when) {
			return
		}
		b, err := os.ReadFile(f)
		if err != nil {
			u.say(true, T("The text did not open: ", "Текст не открылся: ")+err.Error())
			return
		}
		d.raw = strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n"))
		d.paras = parse(d.raw)
	} else if had != nil && had.recording == sel && had.file == "" {
		return
	}
	u.mu.Lock()
	if u.sel == sel {
		if had == nil || had.recording != sel {
			u.text.scroll.Position = layout.Position{}
		}
		u.text.doc, u.text.copied = d, time.Time{}
	}
	u.mu.Unlock()
	u.redraw()
}

// anyText of a recording: ours, or one made elsewhere; "" - none.
func (u *UI) anyText(recording string) string {
	if f := textOf(recording); f != "" {
		return f
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.text.others[recording]
}

// others - texts made elsewhere: «<recording> — расшифровка.md», or one that names the recording in its first lines.
func others(dir string, recordings []file) map[string]string {
	out := map[string]string{}
	for _, ext := range []string{".md", ".txt"} {
		names, _ := filepath.Glob(filepath.Join(dir, "*расшифровка"+ext))
		for _, n := range names {
			base := strings.TrimSuffix(filepath.Base(n), " — расшифровка"+ext)
			head := ""
			if f, err := os.Open(n); err == nil {
				b := make([]byte, 1500)
				k, _ := f.Read(b)
				f.Close()
				head = string(b[:k])
			}
			for _, r := range recordings {
				if _, ok := out[r.path]; !ok && (r.name == base || strings.Contains(head, r.name+".ogg")) {
					out[r.path] = n
				}
			}
		}
	}
	return out
}

// choose a recording: it is shown at the right.
func (u *UI) choose(path string) {
	u.mu.Lock()
	if u.sel != path {
		u.sel, u.sound.at, u.sound.pending = path, 0, false
		u.text.doc = nil
	}
	u.text.page = ""
	u.mu.Unlock()
	go u.load()
}

func (u *UI) chosen() (file, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, f := range u.files {
		if f.path == u.sel {
			return f, true
		}
	}
	return file{}, false
}

// place in the sound of a recording, and whether it is played.
func (u *UI) place(f file) (time.Duration, bool) {
	if u.c.Player != nil {
		if p, at, on, _ := u.c.Player.State(); p == f.path && (on || !u.sound.pending) {
			if on {
				u.sound.at = at
			}
			return at, on
		}
	}
	return u.sound.at, false
}

func (u *UI) playFrom(f file, at time.Duration) {
	u.sound.at, u.sound.told = at, nil
	u.c.Player.Play(f.path, at)
}

func (u *UI) updateSound(gtx layout.Context) {
	f, ok := u.chosen()
	if !ok || u.c.Player == nil {
		return
	}
	path, _, on, err := u.c.Player.State()
	if on && path != f.path { // another recording was chosen: silence
		u.c.Player.Stop()
	}
	if err != nil && err != u.sound.told && path == f.path {
		u.sound.told = err
		u.say(true, T("The recording does not play: ", "Запись не играет: ")+err.Error())
	}
	at, on := u.place(f)
	for u.sound.play.Clicked(gtx) {
		if on {
			u.c.Player.Stop()
			_, u.sound.at, _, _ = u.c.Player.State()
		} else {
			u.playFrom(f, at)
		}
	}
	if u.sound.bar.Update(gtx) {
		u.sound.pending = true
	}
	if u.sound.pending && !u.sound.bar.Dragging() {
		u.sound.pending = false
		at = time.Duration(float64(u.sound.bar.Value) * float64(f.length))
		u.playFrom(f, at)
	}
	u.mu.Lock()
	d := u.text.doc
	u.mu.Unlock()
	if d != nil && d.recording == f.path {
		for _, p := range d.paras {
			for p.here.Clicked(gtx) {
				if p.menu {
					continue
				}
				u.playFrom(f, p.at)
			}
		}
	}
	for u.sound.file.Clicked(gtx) {
		if err := u.c.Open(f.path); err != nil {
			u.say(true, T("The recording did not open: ", "Запись не открылась: ")+err.Error())
		}
	}
}

func (u *UI) meeting(gtx layout.Context) layout.Dimensions {
	if lv := u.liveNow(); lv != nil {
		u.mu.Lock()
		here := u.sel == lv.path
		u.mu.Unlock()
		if here {
			return u.livePage(gtx, lv)
		}
	}
	f, ok := u.chosen()
	if !ok {
		return u.welcome(gtx)
	}
	u.mu.Lock()
	d := u.text.doc
	var work *job
	for _, j := range u.text.jobs {
		if j.path == f.path {
			work = &job{done: j.done, cancel: j.cancel, lang: j.lang}
		}
	}
	u.mu.Unlock()
	if d != nil && d.recording != f.path {
		d = nil
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(full(func(gtx layout.Context) layout.Dimensions { return u.meetingHead(gtx, f, d, work) })),
		layout.Rigid(line),
		layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 18, Right: 18, Top: 14, Bottom: 6}.Layout(gtx, full(func(gtx layout.Context) layout.Dimensions {
				return u.soundCard(gtx, f)
			}))
		})),
		layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = gtx.Constraints.Max
			switch {
			case work != nil:
				return u.working(gtx, f, work)
			case d == nil:
				return layout.Dimensions{Size: gtx.Constraints.Max}
			case d.file == "":
				return u.noText(gtx, f)
			}
			return u.paragraphs(gtx, d)
		})))
}

func line(gtx layout.Context) layout.Dimensions {
	size := image.Pt(gtx.Constraints.Max.X, max(1, gtx.Dp(1)))
	paint.FillShape(gtx.Ops, colBorder, clip.Rect{Max: size}.Op())
	return layout.Dimensions{Size: size}
}

func (u *UI) meetingHead(gtx layout.Context, f file, d *doc, work *job) layout.Dimensions {
	ready := d != nil && d.file != "" && work == nil
	var in []layout.Widget
	add := func(b *widget.Clickable, name string, c color.NRGBA, solid bool) {
		in = append(in, func(gtx layout.Context) layout.Dimensions { return u.act(gtx, b, name, c, solid) })
	}
	if ready {
		copied := T("Copy text", "Скопировать текст")
		if time.Since(u.text.copied) < 3*time.Second {
			if copied = T("Copied ✓", "Скопировано ✓"); u.c.Phone { // its font has no such sign
				copied = T("Copied", "Скопировано")
			}
		}
		add(&u.text.copy, copied, colWhite, true)
	}
	if u.c.Share != nil || u.c.CopyFile != nil {
		add(&u.share, T("Share", "Поделиться"), colAccent, false)
	}
	if ready {
		if u.c.Phone { // two lines of buttons, not three
			add(&u.text.again, T("Again", "Заново"), colAccent, false)
		} else {
			add(&u.text.open, T("Open file", "Открыть файл"), colAccent, false)
			add(&u.text.again, T("Transcribe again", "Расшифровать заново"), colAccent, false)
		}
	}
	if u.c.Recycle != nil {
		add(&u.del, T("Delete", "Удалить"), colRed, false)
	}
	return layout.Inset{Left: 18, Right: 10, Top: 10, Bottom: 12}.Layout(gtx, full(func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(u.th, 20, titleOf(f.name, time.Now()))
				l.MaxLines = 1
				if !u.c.Phone {
					return l.Layout(gtx)
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, layout.Rigid(u.arrow), gap(8), layout.Rigid(l.Layout))
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				row := []layout.FlexChild{layout.Rigid(u.label(about(f), 13, colMuted, font.Normal))}
				if ready {
					row = append(row, layout.Rigid(u.label("  ·  ", 13, colMuted, font.Normal)),
						layout.Rigid(u.label(T("text ", "текст ")+inLang(langOfText(d.recording, d.file)), 13, colOK, font.Normal)))
				}
				return layout.Flex{}.Layout(gtx, row...)
			}), gap(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return flow(gtx, gtx.Dp(6), in...) }))
	}))
}

// soundCard - the recording itself: play, the place in it, the file.
func (u *UI) soundCard(gtx layout.Context, f file) layout.Dimensions {
	at, on := u.place(f)
	if !u.sound.bar.Dragging() && !u.sound.pending && f.length > 0 {
		u.sound.bar.Value = float32(min(1, float64(at)/float64(f.length)))
	}
	if u.sound.bar.Dragging() {
		at = time.Duration(float64(u.sound.bar.Value) * float64(f.length))
	}
	return box(gtx, colCard, colBorder, 10, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if u.c.Player == nil || f.length == 0 {
					return layout.Dimensions{}
				}
				return u.sound.play.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					semantic.DescriptionOp(map[bool]string{false: T("Play", "Прослушать"), true: T("Pause the sound", "Приостановить звук")}[on]).Add(gtx.Ops)
					return playSign(gtx, on)
				})
			}), gap(12),
			layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								if u.c.Phone {
									return layout.Dimensions{Size: gtx.Constraints.Min}
								}
								l := material.Label(u.th, 14, filepath.Base(f.path))
								l.MaxLines = 1
								return l.Layout(gtx)
							}),
							layout.Rigid(u.label(Clock(at)+" / "+Clock(f.length), 13, colMuted, font.Normal)))
					})),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if u.c.Player == nil || f.length == 0 {
							return layout.Dimensions{}
						}
						sl := material.Slider(u.th, &u.sound.bar)
						sl.Color, sl.FingerSize = colAccent, 26
						return sl.Layout(gtx)
					}))
			})), gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if u.c.Phone { // no room, and no need
					return layout.Dimensions{}
				}
				return u.flat(gtx, &u.sound.file, T("In a player", "В проигрывателе"))
			}))
	})
}

// playSign - a triangle, or two bars, on a round ground.
func playSign(gtx layout.Context, on bool) layout.Dimensions {
	n := gtx.Dp(40)
	size := image.Pt(n, n)
	paint.FillShape(gtx.Ops, colOK, clip.Ellipse{Max: size}.Op(gtx.Ops))
	s := float32(n) / 40
	if on {
		for _, x := range []float32{14, 22} {
			paint.FillShape(gtx.Ops, colWhite, clip.Rect(image.Rect(int(x*s), int(13*s), int((x+4)*s), int(27*s))).Op())
		}
		return layout.Dimensions{Size: size}
	}
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(16*s, 12*s))
	p.LineTo(f32.Pt(28*s, 20*s))
	p.LineTo(f32.Pt(16*s, 28*s))
	p.Close()
	paint.FillShape(gtx.Ops, colWhite, clip.Outline{Path: p.End()}.Op())
	return layout.Dimensions{Size: size}
}

// paragraphs of the text. With two sources - as a talk: the microphone at the right, the computer at the left.
func (u *UI) paragraphs(gtx layout.Context, d *doc) layout.Dimensions {
	return material.List(u.th, &u.text.scroll).Layout(gtx, len(d.paras)+1, func(gtx layout.Context, i int) layout.Dimensions {
		if i == len(d.paras) {
			said := T("Written by the program from Russian speech. Words may be wrong: check what matters against the recording.", "Расшифровку сделала программа, язык: русский. В словах бывают ошибки: важное сверяйте с записью.")
			switch d.lang {
			case speech.English:
				said = T("Written by the program from English speech. Words may be wrong: check what matters against the recording.", "Расшифровку сделала программа, язык: английский. В словах бывают ошибки: важное сверяйте с записью.")
			case none:
				said = F("The text is from the file “%s”.", "Текст взят из файла «%s».", filepath.Base(d.file))
			}
			return layout.Inset{Left: 18, Right: 18, Top: 10, Bottom: 18}.Layout(gtx, u.label(said, 12, colMuted, font.Normal))
		}
		return u.bubble(gtx, d.paras[i])
	})
}

// bubble - a paragraph.
func (u *UI) bubble(gtx layout.Context, p *para) layout.Dimensions {
	ground, side := colPeer, layout.W
	if p.who == mic {
		ground, side = colOwn, layout.E
	}
	return layout.Inset{Left: 18, Right: 18, Top: 4, Bottom: 4}.Layout(gtx, full(func(gtx layout.Context) layout.Dimensions {
		return side.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			if p.who != 0 {
				gtx.Constraints.Max.X = gtx.Constraints.Max.X * 86 / 100
			}
			return box(gtx, ground, ground, 10, func(gtx layout.Context) layout.Dimensions {
				var in []layout.FlexChild
				if p.at >= 0 {
					in = append(in, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.mark(gtx, p) }), gap(2))
				}
				in = append(in, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Label(u.th, 15, p.text)
					if l.LineHeightScale = 1.25; !u.c.Phone { // there a finger over the words scrolls them
						l.State = &p.sel
					}
					l.SelectionColor = color.NRGBA{R: 0x00, G: 0x5f, B: 0xb8, A: 0x50}
					return l.Layout(gtx)
				}))
				rec := op.Record(gtx.Ops)
				d := layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
				call := rec.Stop()
				defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
				if u.c.Phone {
					u.held(gtx, p)
					event.Op(gtx.Ops, &p.hold)
				}
				semantic.DescriptionOp(p.text).Add(gtx.Ops) // its own, for those who hear the window
				call.Add(gtx.Ops)
				return d
			})
		})
	}))
}

// held - a finger that lies on a paragraph for half a second opens a menu of this paragraph alone; one that moves scrolls.
func (u *UI) held(gtx layout.Context, p *para) {
	for {
		e, ok := gtx.Event(pointer.Filter{Target: &p.hold, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		p.since, p.menu = time.Time{}, false
		if e, ok := e.(pointer.Event); ok && e.Kind == pointer.Press {
			p.since = gtx.Now
		}
	}
	const long = 500 * time.Millisecond
	switch {
	case p.since.IsZero():
	case gtx.Now.Sub(p.since) < long:
		gtx.Execute(op.InvalidateCmd{At: p.since.Add(long)})
	default:
		p.since, p.menu = time.Time{}, true
		u.pop = &popup{at: u.pressed, items: []*choice{{name: T("Copy this paragraph", "Скопировать этот абзац"), do: func() {
			if err := u.c.Copy(p.text); err != nil {
				u.say(true, T("Not copied: ", "Не скопировалось: ")+err.Error())
				return
			}
			u.say(false, T("The paragraph is copied", "Абзац скопирован"))
		}}}}
		gtx.Execute(op.InvalidateCmd{})
	}
}

// mark over a paragraph: its time - a press plays from there - and who speaks.
func (u *UI) mark(gtx layout.Context, p *para) layout.Dimensions {
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.here.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				semantic.DescriptionOp(T("Play from ", "Слушать с ") + Clock(p.at)).Add(gtx.Ops)
				return u.label(Clock(p.at), 13, colAccent, font.SemiBold)(gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.who == 0 {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 8}.Layout(gtx, u.label(u.speaker(p.who), 13, colMuted, font.Normal))
		}))
}

func middle(gtx layout.Context, in ...layout.FlexChild) layout.Dimensions {
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Point{}
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X-gtx.Dp(36), gtx.Dp(440))
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, in...)
	})
}

func (u *UI) working(gtx layout.Context, f file, j *job) layout.Dimensions {
	said := T("Waiting: another text is finished first", "Ждёт очереди: сначала закончится другая расшифровка")
	if j.cancel != nil {
		said = T("Writing the text ", "Пишу текст ") + inLang(j.lang) + "… " + percent(j.done)
	}
	return middle(gtx,
		layout.Rigid(u.label(said, 16, colText, font.Normal)), gap(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(300))
			return meter(gtx, min(j.done, 0.98), colAccent)
		}), gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.flat(gtx, press(u.text.stopJob, f.path), T("Stop making the text", "Остановить расшифровку"))
		}))
}

func (u *UI) noText(gtx layout.Context, f file) layout.Dimensions {
	if u.c.Speech == nil {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	said := T("This recording has no text yet.\nWhat language is it in?", "Расшифровки этой записи ещё нет.\nНа каком языке запись?")
	var in []layout.Widget
	for _, l := range langs {
		name, main := u.textButton(l)
		ink := colAccent
		if main {
			ink = colWhite
		}
		in = append(in, func(gtx layout.Context) layout.Dimensions {
			return u.act(gtx, press(u.text.toText, textIn{f.path, l}), name, ink, main)
		})
	}
	return middle(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(u.th, 16, said)
			l.Color, l.Alignment = colMuted, text.Middle
			return l.Layout(gtx)
		}), gap(12),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return flow(gtx, gtx.Dp(8), in...)
		}))
}

func (u *UI) welcome(gtx layout.Context) layout.Dimensions {
	return middle(gtx,
		layout.Rigid(u.label(T("A recording and its text will be here", "Здесь будут запись и её расшифровка"), 18, colText, font.Normal)), gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(u.th, 15, T("Tick on the left what to record and press “Record”. For a dictation the microphone is enough.", "Отметьте слева, что записывать, и нажмите «Записать». Для диктовки достаточно микрофона."))
			l.Color, l.Alignment = colMuted, text.Middle
			return l.Layout(gtx)
		}))
}
