package ui

// The left panel, as in Pulsar Direct: the name and «⋮», what is recorded and its buttons, the list of recordings by their
// time, the state of things at the bottom.

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
	"aidevance-recorder/speech"
)

const sideWidth = 320 // dp

func (u *UI) side(gtx layout.Context, s engine.Status, note string, bad, busy bool, files []file) layout.Dimensions {
	paint.FillShape(gtx.Ops, colSide, clip.Rect{Max: gtx.Constraints.Max}.Op())
	pad := func(w layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 14, Right: 14}.Layout(gtx, full(w))
		})
	}
	return layout.Inset{Top: 10, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			pad(u.name), pad(u.newVersion), gap(8),
			pad(func(gtx layout.Context) layout.Dimensions {
				return u.block(gtx, T("What to record", "Что записывать"),
					func(gtx layout.Context) layout.Dimensions { return u.source(gtx, engine.Mic, s) },
					func(gtx layout.Context) layout.Dimensions { return u.source(gtx, engine.Computer, s) })
			}), gap(8),
			pad(u.textBlock), gap(10),
			pad(func(gtx layout.Context) layout.Dimensions { return u.buttons(gtx, s, busy) }),
			pad(func(gtx layout.Context) layout.Dimensions { return u.said(gtx, note, bad) }),
			gap(10),
			layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
				if lv := u.liveNow(); u.c.Phone && lv != nil { // the words take the place of the list
					return u.liveWords(gtx, lv)
				}
				return u.recordings(gtx, files)
			})),
			gap(6),
			pad(func(gtx layout.Context) layout.Dimensions { return u.state(gtx, s) }),
		)
	})
}

func (u *UI) name(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label(T("Meetings", "Встречи"), 20, colText, font.Normal)),
				layout.Rigid(u.label(Title+" "+u.c.Version, 13, colMuted, font.Normal)))
		})),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.dots.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				semantic.DescriptionOp(T("Menu", "Меню")).Add(gtx.Ops)
				size := image.Pt(gtx.Dp(36), gtx.Dp(36))
				if u.dots.Hovered() || u.pop != nil && u.pop.main {
					paint.FillShape(gtx.Ops, colSelected, clip.UniformRRect(image.Rectangle{Max: size}, gtx.Dp(6)).Op(gtx.Ops))
				}
				r := gtx.Dp(2)
				for i := -1; i <= 1; i++ {
					c := image.Pt(size.X/2, size.Y/2+i*gtx.Dp(7))
					paint.FillShape(gtx.Ops, colText, clip.Ellipse{Min: c.Sub(image.Pt(r, r)), Max: c.Add(image.Pt(r+1, r+1))}.Op(gtx.Ops))
				}
				return layout.Dimensions{Size: size}
			})
		}))
}

// mainMenu - «⋮».
func (u *UI) mainMenu() []*choice {
	tongue, l := "Language: Русский", "ru" // as in Pulsar Direct: each language is named in itself
	if lang.Now() == "ru" {
		tongue, l = "Язык: English", "en"
	}
	out := []*choice{
		{name: T("Settings", "Настройки"), do: func() { u.text.page = "settings" }},
	}
	if u.c.Updates != nil {
		out = append(out, &choice{name: u.UpdateName(), do: u.toUpdate})
	}
	if !u.c.Phone {
		out = append(out, &choice{name: T("Open the recordings folder", "Открыть папку с записями"), do: u.openFolder})
	}
	out = append(out, []*choice{
		{name: tongue, do: func() { u.setLang(l) }},
		{name: T("AIDevance website", "Сайт AIDevance"), do: func() {
			if err := u.c.Open(Site()); err != nil {
				u.say(true, T("The website did not open: ", "Сайт не открылся: ")+err.Error())
			}
		}},
	}...)
	if !u.c.Phone { // a phone closes its programs itself
		out = append(out, &choice{name: T("Close the program", "Закрыть программу"), do: u.Quit})
	}
	return out
}

// ---------- what is recorded ----------

// block - what belongs together, in a frame of its own with a small name over it.
func (u *UI) block(gtx layout.Context, name string, rows ...layout.Widget) layout.Dimensions {
	return box(gtx, colCard, colLine, 0, full(func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: 8, Right: 12, Top: 7, Bottom: 5}.Layout(gtx, full(func(gtx layout.Context) layout.Dimensions {
			in := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 4, Bottom: 2}.Layout(gtx, u.label(name, 12, colMuted, font.Normal))
			})}
			for _, w := range rows {
				in = append(in, layout.Rigid(full(w)))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
		}))
	}))
}

const stateWidth = 108 // dp: what stands at the right of a tick, in one column in both blocks

// ticked - a row of a block: the tick, its state at the right, and words under it when there is something to say.
func (u *UI) ticked(gtx layout.Context, mark layout.Widget, off bool, state layout.Widget, said string, c color.NRGBA) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(u.thumb(34, 44))
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.Y = 0 // the tick and its name in one line
					if off {
						gtx = gtx.Disabled()
					}
					return mark(gtx)
				})),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if state == nil {
						return layout.Dimensions{}
					}
					gtx.Constraints.Max.X = gtx.Dp(stateWidth)
					gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
					return state(gtx)
				}))
		})),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if said == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 31, Bottom: 5}.Layout(gtx, u.label(said, 12, c, font.Normal))
		}))
}

func (u *UI) source(gtx layout.Context, k engine.Kind, s engine.Status) layout.Dimensions {
	i := u.c.Engine.Look(k)
	u.level[k] = max(bar(i.Peak), u.level[k]*0.8)
	if !i.On {
		u.level[k] = 0
	}
	name := T("Microphone", "Микрофон")
	if k == engine.Computer {
		name = T("Computer sound", "Звук компьютера")
		if u.c.Phone {
			name = T("Phone sound", "Звук телефона")
		}
	}
	said, c := u.words(k, i)
	if !i.On {
		said = "" // the tick says it
		if u.tick[k].Value {
			said = T("The level is shown while the window is active and while recording", "Уровень виден, когда окно активно, и во время записи")
			if u.c.Phone && k == engine.Computer {
				said = T("Videos, music and other programs. Android asks for leave before the recording", "Видео, музыка, другие программы. Перед записью Android спросит разрешение")
			}
		}
	}
	cb := material.CheckBox(u.th, &u.tick[k], name)
	cb.IconColor, cb.TextSize, cb.Size = colAccent, 15, 22
	if k == engine.Mic && u.denied() {
		return u.ticked(gtx, cb.Layout, s.On, func(gtx layout.Context) layout.Dimensions {
			return u.plate(gtx, &u.allow, T("Allow", "Разрешить"), colWhite, true)
		}, said, c)
	}
	return u.ticked(gtx, cb.Layout, s.On, func(gtx layout.Context) layout.Dimensions { return meter(gtx, u.level[k], colOK) }, said, c)
}

// textBlock - speech to text: the language of the recordings, one of those that are here - a model knows only its own - with its
// state on a button; and whether the text comes while the recording goes on, or only when its button is pressed. (The owner
// 24.12, agreed on drawings.)
func (u *UI) textBlock(gtx layout.Context) layout.Dimensions {
	if u.c.Speech == nil {
		return layout.Dimensions{}
	}
	var rows []layout.Widget
	for _, l := range langs {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions { return u.langRow(gtx, l) })
	}
	return u.block(gtx, T("Transcription", "Расшифровка"), append(rows, u.nowRow)...)
}

func (u *UI) langRow(gtx layout.Context, l speech.Lang) layout.Dimensions {
	u.mu.Lock()
	m := u.text.models[l]
	here, loading, done, bad, on := m.here, m.cancel != nil, m.done, m.err, u.text.lang == l
	u.mu.Unlock()
	state, ink, solid := T("Install", "Установить"), colWhite, true
	switch {
	case loading:
		state, ink, solid = percent(done), colAccent, false
	case on:
		state, ink, solid = T("Selected", "Выбран"), colAccent, false
	case here:
		state, ink, solid = T("Select", "Выбрать"), colText, false
	}
	if on {
		u.text.which.Value = string(l)
	} else if u.text.which.Value == string(l) {
		u.text.which.Value = ""
	}
	rb := material.RadioButton(u.th, &u.text.which, string(l), langWord(l))
	rb.TextSize, rb.Size = 15, 22
	if rb.IconColor = colAccent; !here {
		rb.IconColor = colEmpty
	}
	return u.ticked(gtx, rb.Layout, false, func(gtx layout.Context) layout.Dimensions {
		return u.plate(gtx, u.text.pick[l], state, ink, solid)
	}, bad, colRed)
}

func (u *UI) nowRow(gtx layout.Context) layout.Dimensions {
	u.mu.Lock()
	now, live, lang := u.text.now, u.text.live != nil, u.text.lang
	u.mu.Unlock()
	u.text.nowTick.Value = now
	cb := material.CheckBox(u.th, &u.text.nowTick, T("Transcribe at once", "Расшифровывать сразу"))
	cb.IconColor, cb.TextSize, cb.Size = colAccent, 15, 22
	said := ""
	switch {
	case now && lang == none:
		said = T("Install a language first", "Сначала установите язык")
	case now && !live && u.c.Engine.Status().On:
		said = T("The text of this recording will come after the stop", "У этой записи текст появится после остановки")
	case now:
		said = T("The text appears while recording", "Текст появляется по ходу записи")
	}
	return u.ticked(gtx, cb.Layout, false, nil, said, colMuted)
}

// plate - a button of the panel that says a state: solid - it is to be pressed, else white with a line around it.
func (u *UI) plate(gtx layout.Context, b *widget.Clickable, s string, ink color.NRGBA, solid bool) layout.Dimensions {
	return u.plain(gtx, b, s, 13, image.Pt(gtx.Constraints.Max.X, gtx.Dp(u.thumb(26, 32))), ink, solid)
}

// act - a button as wide as its words: solid - the main one, else white with a line around it. All the buttons of the window
// are so (the owner 24.12): words that are pressed do not hang in the air.
func (u *UI) act(gtx layout.Context, b *widget.Clickable, s string, ink color.NRGBA, solid bool) layout.Dimensions {
	m := op.Record(gtx.Ops)
	wide := gtx
	wide.Constraints.Min = image.Point{}
	d := u.label(s, 14, ink, font.Normal)(wide)
	m.Stop()
	return u.plain(gtx, b, s, 14, image.Pt(d.Size.X+2*gtx.Dp(12), gtx.Dp(u.thumb(32, 38))), ink, solid)
}

func (u *UI) plain(gtx layout.Context, b *widget.Clickable, s string, sp float32, size image.Point, ink color.NRGBA, solid bool) layout.Dimensions {
	return b.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		all := image.Rectangle{Max: size}
		edge, ground := ink, colCard
		if ink == colText {
			edge = colEmpty
		}
		if solid {
			edge, ground = colAccent, colAccent
		} else if b.Hovered() {
			ground = colSide
		}
		r, px := size.Y/2, max(1, gtx.Dp(1))
		paint.FillShape(gtx.Ops, edge, clip.UniformRRect(all, r).Op(gtx.Ops))
		paint.FillShape(gtx.Ops, ground, clip.UniformRRect(all.Inset(px), r-px).Op(gtx.Ops))
		gtx.Constraints = layout.Exact(size)
		return layout.Center.Layout(gtx, u.label(s, sp, ink, font.Normal))
	})
}

func (u *UI) buttons(gtx layout.Context, s engine.Status, busy bool) layout.Dimensions {
	if !s.On {
		return u.button(gtx, &u.rec, T("Record", "Записать"), colRed, !busy && (u.tick[0].Value || u.tick[1].Value))
	}
	state, c, pause := T("●  Recording", "●  Идёт запись"), colRed, T("Pause", "Пауза")
	switch {
	case s.Err != nil:
		state = T("Interrupted", "Запись прервана")
	case s.Paused:
		state, c, pause = T("Paused", "Пауза"), colWarn, T("Resume", "Продолжить")
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Baseline, Spacing: layout.SpaceBetween}.Layout(gtx,
				layout.Rigid(u.label(state, 15, c, font.SemiBold)),
				layout.Rigid(u.label(Clock(s.Length), 28, colText, font.Normal)))
		})), gap(6),
		layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{}.Layout(gtx,
				layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &u.pause, pause, colAccent, !busy && s.Err == nil)
				})),
				gap(8),
				layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &u.rec, T("Stop", "Остановить"), colRed, !busy)
				})))
		})))
}

// state at the bottom, in a line.
func (u *UI) state(gtx layout.Context, s engine.Status) layout.Dimensions {
	u.mu.Lock()
	jobs, done := len(u.text.jobs), 0.0
	if jobs > 0 {
		done = u.text.jobs[0].done
	}
	u.mu.Unlock()
	said, c := T("ready to record", "готово к записи"), colOK
	switch {
	case s.Err != nil:
		said, c = T("recording interrupted", "запись прервана"), colRed
	case s.Paused:
		said, c = T("recording paused", "запись на паузе"), colWarn
	case s.On:
		said, c = T("recording", "идёт запись"), colRed
	case !u.tick[0].Value && !u.tick[1].Value:
		said, c = T("tick what to record", "отметьте, что записывать"), colMuted
	}
	if jobs > 0 {
		said += F(" · making text, %d%%", " · расшифровка %d %%", int(done*100))
	}
	return u.label("●  "+said, 13, c, font.Normal)(gtx)
}

// ---------- the list ----------

func (u *UI) recordings(gtx layout.Context, files []file) layout.Dimensions {
	if len(files) == 0 {
		return layout.Inset{Left: 14, Right: 14}.Layout(gtx, u.label(T("No recordings yet", "Пока нет ни одной записи"), 14, colMuted, font.Normal))
	}
	u.mu.Lock()
	work := map[string]*job{}
	for _, j := range u.text.jobs {
		work[j.path] = &job{done: j.done, cancel: j.cancel}
	}
	u.mu.Unlock()
	now := time.Now()
	return material.List(u.th, &u.list).Layout(gtx, len(files), func(gtx layout.Context, i int) layout.Dimensions {
		f := files[i]
		r := u.rows[f.path]
		if r == nil {
			r = new(row)
			u.rows[f.path] = r
		}
		mark, c := "", colOK
		switch j := work[f.path]; {
		case j != nil && j.cancel != nil:
			mark, c = F("  ·  to text… %d%%", "  ·  в текст… %d %%", int(j.done*100)), colAccent
		case j != nil:
			mark, c = T("  ·  waiting", "  ·  ждёт очереди"), colMuted
		case f.text:
			mark = T("  ·  has text", "  ·  есть текст")
		}
		return material.Clickable(gtx, &r.b, func(gtx layout.Context) layout.Dimensions {
			semantic.DescriptionOp(T("Recording ", "Запись ") + f.name).Add(gtx.Ops)
			rec := op.Record(gtx.Ops)
			d := layout.Inset{Left: 14, Right: 14, Top: 8, Bottom: 8}.Layout(gtx, full(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						l := material.Label(u.th, 16, titleOf(f.name, now))
						l.Color, l.MaxLines = colText, 1
						return l.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{}.Layout(gtx, layout.Rigid(u.label(about(f), 13, colMuted, font.Normal)),
							layout.Rigid(u.label(mark, 13, c, font.Normal)))
					}))
			}))
			call := rec.Stop()
			if f.path == u.sel && u.text.page == "" && !u.c.Phone || u.pop != nil && u.pop.path == f.path {
				shade(gtx, d.Size)
			}
			call.Add(gtx.Ops)
			r.rightOf(gtx, d.Size)
			return d
		})
	})
}

var months = [2][]string{
	{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
}

// titleOf a recording - when it was: «Today, 10:18», «24 December, 10:18»; a file named otherwise - its name.
func titleOf(name string, now time.Time) string {
	rest, ok := strings.CutPrefix(name, "Meeting ")
	if !ok {
		rest, ok = strings.CutPrefix(name, "Встреча ")
	}
	if !ok || len(rest) < 16 {
		return name
	}
	t, err := time.ParseInLocation("2006-01-02 15-04", rest[:16], now.Location())
	if err != nil || strings.Trim(rest[16:], "-0123456789 ()") != "" {
		return name
	}
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	names := months[0]
	if lang.Now() == "ru" {
		names = months[1]
	}
	date := fmt.Sprintf("%d %s", t.Day(), names[t.Month()-1])
	switch {
	case day(t) == day(now):
		date = T("Today", "Сегодня")
	case day(t) == day(now.AddDate(0, 0, -1)):
		date = T("Yesterday", "Вчера")
	case t.Year() != now.Year():
		date += fmt.Sprintf(" %d", t.Year())
	}
	return date + ", " + t.Format("15:04")
}

// pill - one of a few to choose from.
func (u *UI) pill(gtx layout.Context, b *widget.Clickable, s string, on bool) layout.Dimensions {
	if on {
		return u.act(gtx, b, s, colWhite, true)
	}
	return u.act(gtx, b, s, colAccent, false)
}

// button - a wide round one.
func (u *UI) button(gtx layout.Context, b *widget.Clickable, s string, ground color.NRGBA, on bool) layout.Dimensions {
	if !on {
		gtx = gtx.Disabled()
	}
	st := material.Button(u.th, b, s)
	st.Background, st.TextSize = ground, 15
	st.CornerRadius, st.Inset = 20, layout.Inset{Left: 18, Right: 18, Top: 10, Bottom: 10}
	return st.Layout(gtx)
}

func (u *UI) flat(gtx layout.Context, b *widget.Clickable, s string) layout.Dimensions {
	return u.act(gtx, b, s, colAccent, false)
}
