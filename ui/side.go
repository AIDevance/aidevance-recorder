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
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"aidevance-recorder/engine"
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
			pad(func(gtx layout.Context) layout.Dimensions { return u.source(gtx, engine.Mic, s) }), gap(4),
			pad(func(gtx layout.Context) layout.Dimensions { return u.source(gtx, engine.Computer, s) }), gap(6),
			pad(u.textRow), gap(8),
			pad(func(gtx layout.Context) layout.Dimensions { return u.buttons(gtx, s, busy) }),
			pad(func(gtx layout.Context) layout.Dimensions { return u.said(gtx, note, bad) }),
			gap(10),
			layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions { return u.recordings(gtx, files) })),
			gap(6),
			pad(func(gtx layout.Context) layout.Dimensions { return u.state(gtx, s) }),
		)
	})
}

func (u *UI) name(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label("Встречи", 20, colText, font.Normal)),
				layout.Rigid(u.label(Title+" "+u.c.Version, 13, colMuted, font.Normal)))
		})),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.dots.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				semantic.DescriptionOp("Меню").Add(gtx.Ops)
				size := image.Pt(gtx.Dp(36), gtx.Dp(36))
				if u.dots.Hovered() || u.menu {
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

// ---------- «⋮» ----------

type choice struct {
	name string
	b    widget.Clickable
	do   func()
}

func (u *UI) newMenu() []*choice {
	return []*choice{
		{name: "Настройки", do: func() { u.text.page = "settings" }},
		{name: "Открыть папку с записями", do: u.openFolder},
		{name: "Сайт AIDevance", do: func() {
			if err := u.c.Open(Site); err != nil {
				u.say(true, "Сайт не открылся: "+err.Error())
			}
		}},
		{name: "Проверить обновления", do: func() {
			if u.c.Updates != nil {
				u.text.page, u.toUpdates = "settings", true
				go u.c.Updates.Update()
			}
		}},
		{name: "Закрыть программу", do: u.Quit},
	}
}

// menuOver the window, under the dots.
func (u *UI) menuOver(gtx layout.Context) {
	u.away.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Max} })
	w := gtx.Dp(250)
	defer op.Offset(image.Pt(gtx.Dp(sideWidth-14)-w, gtx.Dp(48))).Push(gtx.Ops).Pop()
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, gtx.Constraints.Max.Y)}
	box(gtx, colCard, colBorder, 4, func(gtx layout.Context) layout.Dimensions {
		var in []layout.FlexChild
		for _, c := range u.choices {
			in = append(in, layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
				return material.Clickable(gtx, &c.b, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 12, Right: 12, Top: 9, Bottom: 9}.Layout(gtx, full(u.label(c.name, 15, colText, font.Normal)))
				})
			})))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
	})
}

// ---------- what is recorded ----------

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
	if !i.On {
		said = "" // the tick says it
		if u.tick[k].Value {
			said = "Уровень виден, когда окно активно, и во время записи"
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if s.On {
						gtx = gtx.Disabled()
					}
					gtx.Constraints.Min.X = gtx.Dp(190)
					cb := material.CheckBox(u.th, &u.tick[k], name)
					cb.TextSize, cb.Size, cb.IconColor = 15, 22, colAccent
					return cb.Layout(gtx)
				}),
				layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions { return meter(gtx, u.level[k], colOK) })))
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if said == "" {
				return layout.Dimensions{}
			}
			return layout.Inset{Left: 4}.Layout(gtx, u.label(said, 12, c, font.Normal))
		}))
}

// textRow - whether a recording becomes a text, and in which language. It may be changed while recording.
func (u *UI) textRow(gtx layout.Context) layout.Dimensions {
	if u.c.Speech == nil {
		return layout.Dimensions{}
	}
	u.mu.Lock()
	ls, lang := u.ready(), u.text.lang
	u.mu.Unlock()
	if len(ls) == 0 { // not set up yet: that is to be seen; afterwards the row is a quiet one
		u.mu.Lock()
		loading, done := false, 0.0
		for _, l := range langs {
			if m := u.text.models[l]; m.cancel != nil {
				loading, done = true, m.done
			}
		}
		u.mu.Unlock()
		if loading {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(u.label("Скачивается модель речи: "+percent(done), 13, colAccent, font.Normal)), gap(4),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return meter(gtx, min(done, 0.98), colAccent) }))
		}
		return u.button(gtx, &u.text.setup, "Включить голос в текст", colAccent, true)
	}
	row := []layout.FlexChild{layout.Flexed(1, full(u.label("Текст", 14, colMuted, font.Normal)))}
	for i, l := range append([]speech.Lang{none}, ls...) {
		name := langName[l]
		if l == none {
			name = "Нет"
		}
		if i > 0 {
			row = append(row, gap(4))
		}
		row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.pill(gtx, u.text.pick[l], name, l == lang)
		}))
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
}

func (u *UI) buttons(gtx layout.Context, s engine.Status, busy bool) layout.Dimensions {
	if !s.On {
		return u.button(gtx, &u.rec, "Записать", colRed, !busy && (u.tick[0].Value || u.tick[1].Value))
	}
	state, c, pause := "●  Идёт запись", colRed, "Пауза"
	switch {
	case s.Err != nil:
		state = "Запись прервана"
	case s.Paused:
		state, c, pause = "Пауза", colWarn, "Продолжить"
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
					return u.button(gtx, &u.rec, "Остановить", colRed, !busy)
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
	said, c := "готово к записи", colOK
	switch {
	case s.Err != nil:
		said, c = "запись прервана", colRed
	case s.Paused:
		said, c = "запись на паузе", colWarn
	case s.On:
		said, c = "идёт запись", colRed
	case !u.tick[0].Value && !u.tick[1].Value:
		said, c = "отметьте, что записывать", colMuted
	}
	if jobs > 0 {
		said += fmt.Sprintf(" · расшифровка %d %%", int(done*100))
	}
	return u.label("●  "+said, 13, c, font.Normal)(gtx)
}

// ---------- the list ----------

func (u *UI) recordings(gtx layout.Context, files []file) layout.Dimensions {
	if len(files) == 0 {
		return layout.Inset{Left: 14, Right: 14}.Layout(gtx, u.label("Пока нет ни одной записи", 14, colMuted, font.Normal))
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
		b := u.rows[f.path]
		if b == nil {
			b = new(widget.Clickable)
			u.rows[f.path] = b
		}
		mark, c := "", colOK
		switch j := work[f.path]; {
		case j != nil && j.cancel != nil:
			mark, c = fmt.Sprintf("  ·  в текст… %d %%", int(j.done*100)), colAccent
		case j != nil:
			mark, c = "  ·  ждёт очереди", colMuted
		case f.text:
			mark = "  ·  есть текст"
		}
		return material.Clickable(gtx, b, func(gtx layout.Context) layout.Dimensions {
			semantic.DescriptionOp("Запись " + f.name).Add(gtx.Ops)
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
			if f.path == u.sel && u.text.page == "" {
				paint.FillShape(gtx.Ops, colSelected, clip.Rect{Max: d.Size}.Op())
			}
			call.Add(gtx.Ops)
			return d
		})
	})
}

var months = []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

// titleOf a recording - when it was: «Сегодня, 10:18», «24 декабря, 10:18»; a file named otherwise - its name.
func titleOf(name string, now time.Time) string {
	rest, ok := strings.CutPrefix(name, "Встреча ")
	if !ok || len(rest) < 16 {
		return name
	}
	t, err := time.ParseInLocation("2006-01-02 15-04", rest[:16], now.Location())
	if err != nil || strings.Trim(rest[16:], "-0123456789 ()") != "" {
		return name
	}
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	date := fmt.Sprintf("%d %s", t.Day(), months[t.Month()-1])
	switch {
	case day(t) == day(now):
		date = "Сегодня"
	case day(t) == day(now.AddDate(0, 0, -1)):
		date = "Вчера"
	case t.Year() != now.Year():
		date += fmt.Sprintf(" %d", t.Year())
	}
	return date + ", " + t.Format("15:04")
}

// pill - one of a few to choose from.
func (u *UI) pill(gtx layout.Context, b *widget.Clickable, s string, on bool) layout.Dimensions {
	st := material.Button(u.th, b, s)
	st.Background, st.Color = colCard, colText
	if on {
		st.Background, st.Color = colAccent, colWhite
	}
	st.TextSize, st.CornerRadius = 13, 14
	st.Inset = layout.Inset{Left: 11, Right: 11, Top: 5, Bottom: 5}
	return st.Layout(gtx)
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
	st := material.Button(u.th, b, s)
	st.Background, st.Color, st.TextSize = color.NRGBA{}, colAccent, unit.Sp(14)
	st.CornerRadius, st.Inset = 6, layout.UniformInset(6)
	return st.Layout(gtx)
}
