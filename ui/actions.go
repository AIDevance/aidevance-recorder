package ui

// What is done with a recording: it is shared - its text or its sound, - copied, deleted. By the buttons over it, or by the
// right mouse button on it in the list, as in Pulsar Direct.

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// row of the list.
type row struct {
	b     widget.Clickable
	right bool      // its address is the tag of the right button
	since time.Time // a finger lies on it: held, it opens the menu of the right button
	held  bool
}

// ---------- a menu over the window ----------

type choice struct {
	name string
	b    widget.Clickable
	do   func()
	red  bool
}

// popup - a menu that is open.
type popup struct {
	at    image.Point // px of the window
	left  bool        // it opens to the left of the place
	main  bool        // «⋮»
	path  string      // the recording it is about
	items []*choice
}

// mouse notes where in the window a button of the mouse was pressed: a menu opens there.
func (u *UI) mouse(gtx layout.Context) {
	for {
		e, ok := gtx.Event(pointer.Filter{Target: &u.pressed, Kinds: pointer.Press})
		if !ok {
			return
		}
		if e, ok := e.(pointer.Event); ok {
			u.pressed = e.Position.Round()
		}
	}
}

func (u *UI) mouseOver(gtx layout.Context) {
	defer pointer.PassOp{}.Push(gtx.Ops).Pop()
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &u.pressed)
}

func (u *UI) updateMenus(gtx layout.Context) {
	u.mouse(gtx)
	for u.away.Clicked(gtx) {
		u.pop = nil
	}
	if p := u.pop; p != nil {
		for _, c := range p.items {
			for c.b.Clicked(gtx) {
				u.pop = nil
				c.do()
			}
		}
	}
	for u.dots.Clicked(gtx) {
		if u.pop != nil {
			u.pop = nil
		} else {
			at := gtx.Dp(sideWidth - 14)
			if u.c.Phone {
				at = gtx.Constraints.Max.X - gtx.Dp(14)
			}
			u.pop = &popup{at: image.Pt(at, gtx.Dp(48)), left: true, main: true, items: u.mainMenu()}
		}
	}
	for path, r := range u.rows {
		for r.b.Clicked(gtx) {
			if r.held {
				r.held = false
				continue
			}
			u.choose(path)
			if u.inside = true; u.c.Phone {
				u.moved()
			}
		}
		for {
			e, ok := gtx.Event(pointer.Filter{Target: &r.right, Kinds: pointer.Press | pointer.Release | pointer.Cancel})
			if !ok {
				break
			}
			p, ok := e.(pointer.Event)
			switch {
			case !ok:
			case p.Kind != pointer.Press:
				r.since = time.Time{}
			case p.Source == pointer.Touch:
				r.since, r.held = gtx.Now, false
			case p.Buttons.Contain(pointer.ButtonSecondary):
				u.menuOf(path)
			}
		}
		if !r.since.IsZero() && gtx.Now.Sub(r.since) > 500*time.Millisecond {
			r.since, r.held = time.Time{}, true
			u.menuOf(path)
		}
	}
	for u.share.Clicked(gtx) {
		if f, ok := u.chosen(); ok {
			u.pop = &popup{at: u.pressed, items: u.shareMenu(f)}
		}
	}
	for u.del.Clicked(gtx) {
		if f, ok := u.chosen(); ok {
			u.askDelete(f)
		}
	}
}

// menuOf a recording, where it was pressed.
func (u *UI) menuOf(path string) {
	if f, ok := u.fileOf(path); ok {
		u.pop = &popup{at: u.pressed, path: path, items: u.recordingMenu(f)}
	}
}

// menuOver the window at its place, the whole of it in sight.
func (u *UI) menuOver(gtx layout.Context, p *popup) {
	u.away.Layout(gtx, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Max} })
	room := gtx.Constraints.Max
	w := gtx.Dp(290)
	gtx.Constraints = layout.Constraints{Min: image.Pt(w, 0), Max: image.Pt(w, room.Y)}
	m := op.Record(gtx.Ops)
	d := box(gtx, colCard, colBorder, 4, func(gtx layout.Context) layout.Dimensions {
		var in []layout.FlexChild
		for _, c := range p.items {
			in = append(in, layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
				ink := colText
				if c.red {
					ink = colRed
				}
				return material.Clickable(gtx, &c.b, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: 12, Right: 12, Top: 9, Bottom: 9}.Layout(gtx, full(u.label(c.name, 15, ink, font.Normal)))
				})
			})))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
	})
	call := m.Stop()
	at := p.at
	if p.left {
		at.X -= d.Size.X
	}
	at.X, at.Y = max(0, min(at.X, room.X-d.Size.X)), max(0, min(at.Y, room.Y-d.Size.Y))
	defer op.Offset(at).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

// flow - buttons in a line, and in the next one what has no room in it.
func flow(gtx layout.Context, space int, in ...layout.Widget) layout.Dimensions {
	var at image.Point
	room, size, high := gtx.Constraints.Max.X, image.Point{}, 0
	gtx.Constraints.Min = image.Point{}
	for _, w := range in {
		m := op.Record(gtx.Ops)
		d := w(gtx)
		c := m.Stop()
		if at.X > 0 && at.X+d.Size.X > room {
			at = image.Pt(0, at.Y+high+space)
			high = 0
		}
		s := op.Offset(at).Push(gtx.Ops)
		c.Add(gtx.Ops)
		s.Pop()
		size.X = max(size.X, at.X+d.Size.X)
		at.X += d.Size.X + space
		high = max(high, d.Size.Y)
		size.Y = max(size.Y, at.Y+high)
	}
	return layout.Dimensions{Size: size}
}

// rightOf a row: its right button. In the row's own place of the operations.
func (r *row) rightOf(gtx layout.Context, size image.Point) {
	defer clip.Rect{Max: size}.Push(gtx.Ops).Pop()
	event.Op(gtx.Ops, &r.right)
}

func (u *UI) fileOf(path string) (file, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, f := range u.files {
		if f.path == path {
			return f, true
		}
	}
	return file{}, false
}

// ---------- sharing ----------

func (u *UI) shareMenu(f file) (out []*choice) {
	add := func(name string, do func()) { out = append(out, &choice{name: name, do: do}) }
	if u.c.Share != nil {
		if f.text {
			add(T("Share the text…", "Поделиться текстом…"), func() { u.shareText(f) })
		}
		add(T("Share the recording…", "Поделиться аудиозаписью…"), func() { u.give(f, "", f.path) })
	}
	if u.c.CopyFile != nil {
		add(T("Copy the recording for a chat", "Скопировать аудиозапись для чата"), func() {
			if err := u.c.CopyFile(f.path); err != nil {
				u.say(true, T("Not copied: ", "Не скопировалось: ")+err.Error())
				return
			}
			u.say(false, T("The recording is copied. Open a chat and press Ctrl+V.", "Аудиозапись скопирована. Откройте чат и нажмите Ctrl+V."))
		})
	}
	return
}

func (u *UI) recordingMenu(f file) []*choice {
	out := u.shareMenu(f)
	if u.c.Recycle != nil {
		out = append(out, &choice{name: T("Delete…", "Удалить…"), red: true, do: func() { u.askDelete(f) }})
	}
	return out
}

// message - the longest text that goes as a message: messengers cut one off at four thousand signs. A longer one is a file.
const message = 3500

func (u *UI) shareText(f file) {
	t := u.anyText(f.path)
	b, err := os.ReadFile(t)
	if err != nil {
		u.say(true, T("The text did not open: ", "Текст не открылся: ")+err.Error())
		return
	}
	if s := strings.TrimSpace(strings.TrimPrefix(string(b), "\ufeff")); utf8.RuneCountInString(s) <= message {
		u.give(f, s, "")
	} else {
		u.give(f, "", t)
	}
}

// give words or a file to the system's share window.
func (u *UI) give(f file, words, path string) {
	title := T("Recording: ", "Запись: ") + titleOf(f.name, time.Now())
	go func() {
		if err := u.c.Share(title, words, path); err != nil {
			u.say(true, T("Not shared: ", "Не получилось поделиться: ")+err.Error())
		}
	}()
}

// ---------- deleting ----------

// askDelete - never without a yes. The files go to the Recycle Bin; a phone has none.
func (u *UI) askDelete(f file) {
	if u.c.Recycle == nil {
		return
	}
	what, both := T("The recording will go to the Recycle Bin; it can be taken back from there.", "Запись уйдёт в корзину Windows, оттуда её можно вернуть."),
		T("The recording and its text will go to the Recycle Bin; they can be taken back from there.", "Запись и её текст уйдут в корзину Windows, оттуда их можно вернуть.")
	if u.c.Phone {
		what, both = T("It will be gone for good: a phone has no Recycle Bin.", "Она удалится насовсем: корзины на телефоне нет."),
			T("The recording and its text will be gone for good: a phone has no Recycle Bin.", "Запись и её текст удалятся насовсем: корзины на телефоне нет.")
	}
	if len(textsOf(f.path)) > 0 {
		what = both
	} else if t := u.anyText(f.path); t != "" { // made elsewhere: not ours to delete
		what += F(" The file “%s” stays.", " Файл «%s» останется.", filepath.Base(t))
	}
	d := &dialog{title: T("Delete this recording?", "Удалить эту запись?"), text: titleOf(f.name, time.Now()) + "  ·  " + about(f) + "\n\n" + what}
	d.add(T("Yes, delete", "Да, удалить"), colRed, func() { u.remove(f) })
	d.add(T("Cancel", "Отмена"), colMuted, nil)
	u.ask(d)
}

func (u *UI) remove(f file) {
	u.do(func() {
		if !u.dropJob(f.path) {
			u.say(true, T("Not deleted: its text is still being made. Try again in a moment.", "Не удалено: ещё пишется её текст. Попробуйте чуть позже."))
			return
		}
		if u.c.Player != nil {
			if p, _, _, _ := u.c.Player.State(); p == f.path {
				u.c.Player.Stop()
			}
		}
		u.mu.Lock()
		next := "" // the one after it in the list, or before
		for i := range u.files {
			if u.files[i].path == f.path {
				if i+1 < len(u.files) {
					next = u.files[i+1].path
				} else if i > 0 {
					next = u.files[i-1].path
				}
			}
		}
		was := u.sel == f.path
		u.mu.Unlock()
		if err := u.c.Recycle(append([]string{f.path}, textsOf(f.path)...)...); err != nil {
			u.say(true, T("Not deleted: ", "Не удалено: ")+err.Error())
			return
		}
		if was && next != "" {
			u.mu.Lock()
			u.sel, u.sound.at, u.sound.pending, u.text.doc = next, 0, false, nil
			u.mu.Unlock()
		}
		if u.c.Phone {
			u.later(func() { u.inside = false })
			u.say(false, T("Deleted: ", "Удалено: ")+titleOf(f.name, time.Now()))
		} else {
			u.say(false, T("In the Recycle Bin: ", "В корзине: ")+titleOf(f.name, time.Now()))
		}
		u.scan()
	})
}

// dropJob - stop making the text of a recording; false - it goes on.
func (u *UI) dropJob(path string) bool {
	for i := range 100 {
		if i > 0 {
			time.Sleep(100 * time.Millisecond)
		}
		u.mu.Lock()
		on := false
		for k, j := range u.text.jobs {
			if j.path != path {
				continue
			}
			if j.cancel == nil && k > 0 { // it waits its turn
				u.text.jobs = append(u.text.jobs[:k:k], u.text.jobs[k+1:]...)
			} else {
				on = true
				if j.cancel != nil {
					j.cancel()
				}
			}
			break
		}
		u.mu.Unlock()
		if !on {
			return true
		}
	}
	return false
}

// shade under a row of the list.
func shade(gtx layout.Context, size image.Point) {
	paint.FillShape(gtx.Ops, colSelected, clip.Rect{Max: size}.Op())
}
