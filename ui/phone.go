package ui

// The window of a phone (agreed with the owner on a drawing, 24.12): one page at a time - the list with what is recorded over
// it, or one recording, or the settings. What stands on the pages is the same as on a computer.

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"aidevance-recorder/engine"
	"aidevance-recorder/speech"
)

// Trouble with a source of the recording that goes on, in a few words; "" - none.
func (u *UI) Trouble() string {
	names := [2]string{T("The microphone is not recorded", "Микрофон не пишется"), T("The phone's sound is not recorded", "Звук телефона не пишется")}
	for k, name := range names {
		if i := u.c.Engine.Look(engine.Kind(k)); i.On && i.Err != nil {
			return name
		}
	}
	return ""
}

// Working - the text being made now: of which language and how far it is; "" - none.
func (u *UI) Working() (l speech.Lang, done float64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.text.jobs) == 0 {
		return none, 0
	}
	return u.text.jobs[0].lang, u.text.jobs[0].done
}

// Percent of a work done.
func Percent(v float64) string { return percent(v) }

// InLang - «in Russian», for the notification.
func InLang(l speech.Lang) string { return inLang(l) }

func (u *UI) updatePhone(gtx layout.Context) {
	if !u.c.Phone {
		return
	}
	for u.allow.Clicked(gtx) {
		u.c.Allow()
	}
	up := false
	for u.leaveB.Clicked(gtx) {
		up = true
	}
	u.mu.Lock()
	d := u.dlg
	u.mu.Unlock()
	if d != nil || u.pop != nil || u.text.page != "" || u.inside { // on the list the phone's «back» leaves the program, as it does everywhere
		for {
			e, ok := gtx.Event(key.Filter{Name: key.NameBack})
			if !ok {
				break
			}
			if e, ok := e.(key.Event); ok && e.State == key.Press {
				up = true
			}
		}
	}
	if !up {
		return
	}
	switch {
	case d != nil: // as if the question had not been asked
		u.mu.Lock()
		if u.dlg == d {
			u.dlg = nil
		}
		u.mu.Unlock()
	case u.pop != nil:
		u.pop = nil
	case u.text.page != "":
		u.text.page = ""
	default:
		u.inside = false
		u.moved()
	}
}

func (u *UI) phone(gtx layout.Context, s engine.Status, note string, bad, busy bool, files []file) {
	gtx.Constraints.Min = gtx.Constraints.Max
	_, open := u.chosen()
	switch {
	case u.text.page == "settings":
		u.settings(gtx)
	case u.inside && open:
		layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !bad {
					return layout.Dimensions{}
				}
				return layout.Inset{Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return u.said(gtx, note, bad) })
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = gtx.Constraints.Max
				return u.meeting(gtx)
			}))
	default:
		// the strip under the clock of the phone is the panel's too
		paint.FillShape(gtx.Ops, colSide, beyond(gtx))
		u.side(gtx, s, note, bad, busy, files)
	}
}

// arrow back to the list.
func (u *UI) arrow(gtx layout.Context) layout.Dimensions {
	return u.leaveB.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		semantic.DescriptionOp(T("Back to the list", "Назад к списку")).Add(gtx.Ops)
		n := gtx.Dp(34)
		at := func(x, y float32) f32.Point { return f32.Pt(x*float32(n)/34, y*float32(n)/34) }
		stroke := func(c color.NRGBA, pts ...f32.Point) {
			var p clip.Path
			p.Begin(gtx.Ops)
			p.MoveTo(pts[0])
			for _, q := range pts[1:] {
				p.LineTo(q)
			}
			paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: float32(gtx.Dp(2))}.Op())
		}
		stroke(colText, at(17, 8), at(8, 17), at(17, 26))
		stroke(colText, at(8, 17), at(27, 17))
		return layout.Dimensions{Size: image.Pt(n, n)}
	})
}

// opened - a recording that has just been stopped is shown at once: its text is being made there.
func (u *UI) opened() {
	if u.c.Phone {
		u.later(func() { u.inside, u.text.page = true, "" })
	}
}

// denied - the person has not let the program use the phone's microphone yet.
func (u *UI) denied() bool {
	err := u.c.Engine.Look(engine.Mic).Err
	return u.c.Phone && err != nil && err == u.c.Denied
}

// Ground of the window, for the phone's bars.
const Ground = "#eaf0f8" // colSide

// beyond the window's own room: a phone draws it under its bars as well.
func beyond(gtx layout.Context) clip.Op {
	more := image.Pt(gtx.Dp(200), gtx.Dp(200))
	return clip.Rect{Min: image.Point{}.Sub(more), Max: gtx.Constraints.Max.Add(more)}.Op()
}

// moved to another page: what was said on the one before is not said on this one; a trouble stays until it is hidden.
func (u *UI) moved() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.bad {
		u.note = ""
	}
}

// thumb - a height for a mouse, or on a phone for a finger.
func (u *UI) thumb(mouse, finger unit.Dp) unit.Dp {
	if u.c.Phone {
		return finger
	}
	return mouse
}
