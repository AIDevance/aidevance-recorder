package ui

// The right side: one recording - its sound, and under it its text. A place in the text is a place in the sound.

import (
	"fmt"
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
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// Player of a recording: play.Player.
type Player interface {
	Play(path string, from time.Duration)
	Stop()
	State() (path string, at time.Duration, on bool, err error)
}

// para - a paragraph of a text.
type para struct {
	at   time.Duration // -1 - not said
	who  string
	text string
	here widget.Clickable // the sound from this place
	sel  widget.Selectable
}

// doc - the text of a recording as it is shown.
type doc struct {
	recording, file string
	when            time.Time
	raw             string
	lang            string // as our own files are named; "" - somebody else's text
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
		for _, w := range []string{"Микрофон", "Компьютер"} {
			if t, ok := strings.CutPrefix(p.text, w+": "); ok {
				p.who, p.text = w, t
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
	f := textOf(sel)
	if f == "" {
		u.mu.Lock()
		f = u.text.others[sel]
		u.mu.Unlock()
	}
	d := &doc{recording: sel, file: f}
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
			u.say(true, "Текст не открылся: "+err.Error())
			return
		}
		d.raw = strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n"))
		if i := strings.LastIndex(f, " — текст ("); i > 0 {
			d.lang = strings.TrimSuffix(f[i+len(" — текст ("):], ").txt")
		}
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
		u.say(true, "Запись не играет: "+err.Error())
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
				u.playFrom(f, p.at)
			}
		}
	}
	for u.sound.file.Clicked(gtx) {
		if err := u.c.Open(f.path); err != nil {
			u.say(true, "Запись не открылась: "+err.Error())
		}
	}
}

func (u *UI) meeting(gtx layout.Context) layout.Dimensions {
	f, ok := u.chosen()
	if !ok {
		return u.welcome(gtx)
	}
	u.mu.Lock()
	d := u.text.doc
	var work *job
	for _, j := range u.text.jobs {
		if j.path == f.path {
			work = &job{done: j.done, cancel: j.cancel}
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
	return layout.Inset{Left: 18, Right: 10, Top: 10, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		row := []layout.FlexChild{layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Label(u.th, 20, titleOf(f.name, time.Now()))
					l.MaxLines = 1
					return l.Layout(gtx)
				}),
				layout.Rigid(u.label(about(f), 13, colMuted, font.Normal)))
		}))}
		if d != nil && d.file != "" && work == nil {
			copied := "Скопировать текст"
			if time.Since(u.text.copied) < 3*time.Second {
				copied = "Скопировано ✓"
			}
			row = append(row,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &u.text.copy, copied, colAccent, true)
				}), gap(6),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.flat(gtx, &u.text.open, "Открыть файл")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.flat(gtx, &u.text.again, "Расшифровать заново")
				}))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
	})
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
					semantic.DescriptionOp(map[bool]string{false: "Прослушать", true: "Приостановить звук"}[on]).Add(gtx.Ops)
					return playSign(gtx, on)
				})
			}), gap(12),
			layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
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
				return u.flat(gtx, &u.sound.file, "В проигрывателе")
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
			said := "Расшифровку сделала программа, язык: " + d.lang + ". В словах бывают ошибки: важное сверяйте с записью."
			if d.lang == "" {
				said = "Текст взят из файла «" + filepath.Base(d.file) + "»."
			}
			return layout.Inset{Left: 18, Right: 18, Top: 10, Bottom: 18}.Layout(gtx, u.label(said, 12, colMuted, font.Normal))
		}
		p := d.paras[i]
		ground, side := colPeer, layout.W
		if p.who == "Микрофон" {
			ground, side = colOwn, layout.E
		}
		return layout.Inset{Left: 18, Right: 18, Top: 4, Bottom: 4}.Layout(gtx, full(func(gtx layout.Context) layout.Dimensions {
			return side.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Point{}
				if p.who != "" {
					gtx.Constraints.Max.X = gtx.Constraints.Max.X * 86 / 100
				}
				return box(gtx, ground, ground, 10, func(gtx layout.Context) layout.Dimensions {
					var in []layout.FlexChild
					if p.at >= 0 {
						in = append(in, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.mark(gtx, p) }), gap(2))
					}
					in = append(in, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Label(u.th, 15, p.text)
						l.State, l.LineHeightScale = &p.sel, 1.25
						l.SelectionColor = color.NRGBA{R: 0x00, G: 0x5f, B: 0xb8, A: 0x50}
						return l.Layout(gtx)
					}))
					rec := op.Record(gtx.Ops)
					d := layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
					call := rec.Stop()
					defer clip.Rect{Max: d.Size}.Push(gtx.Ops).Pop()
					semantic.DescriptionOp(p.text).Add(gtx.Ops) // its own, for those who hear the window
					call.Add(gtx.Ops)
					return d
				})
			})
		}))
	})
}

// mark over a paragraph: its time - a press plays from there - and who speaks.
func (u *UI) mark(gtx layout.Context, p *para) layout.Dimensions {
	return layout.Flex{Alignment: layout.Baseline}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.here.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				semantic.DescriptionOp("Слушать с " + Clock(p.at)).Add(gtx.Ops)
				return u.label(Clock(p.at), 13, colAccent, font.SemiBold)(gtx)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if p.who == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 8}.Layout(gtx, u.label(p.who, 13, colMuted, font.Normal))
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
	said := "Ждёт очереди: сначала закончится другая расшифровка"
	if j.cancel != nil {
		said = fmt.Sprintf("Пишу текст… %d %%", int(j.done*100))
	}
	return middle(gtx,
		layout.Rigid(u.label(said, 16, colText, font.Normal)), gap(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(300))
			return meter(gtx, min(j.done, 0.98), colAccent)
		}), gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.flat(gtx, press(u.text.stopJob, f.path), "Остановить расшифровку")
		}))
}

func (u *UI) noText(gtx layout.Context, f file) layout.Dimensions {
	if u.c.Speech == nil {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	}
	u.mu.Lock()
	can := len(u.ready()) > 0
	u.mu.Unlock()
	said, do := "Расшифровки этой записи ещё нет.", "Сделать текст"
	if !can {
		said, do = "Расшифровки этой записи нет. Чтобы программа писала текст, скачайте модель: русскую или английскую.", "Выбрать модель…"
	}
	return middle(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(u.th, 16, said)
			l.Color, l.Alignment = colMuted, text.Middle
			return l.Layout(gtx)
		}), gap(12),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.button(gtx, press(u.text.toText, f.path), do, colAccent, true)
		}))
}

func (u *UI) welcome(gtx layout.Context) layout.Dimensions {
	return middle(gtx,
		layout.Rigid(u.label("Здесь будут запись и её расшифровка", 18, colText, font.Normal)), gap(8),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(u.th, 15, "Отметьте слева, что записывать, и нажмите «Записать». Для диктовки достаточно микрофона.")
			l.Color, l.Alignment = colMuted, text.Middle
			return l.Layout(gtx)
		}))
}
