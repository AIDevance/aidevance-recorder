package ui

// The text of a recording that still goes on (the tick «Transcribe at once»): the words come under the clock of the recording,
// on a computer - on the right, and are the text of the recording when it is stopped.

import (
	"sync"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget/material"

	"aidevance-recorder/transcribe"

	"aidevance-recorder/speech"
)

type liveText struct {
	path  string
	lang  speech.Lang
	l     *transcribe.Live
	mu    sync.Mutex
	paras []*para
}

func (v *liveText) drop() {
	if v != nil {
		v.l.Cancel()
	}
}

// liveText - a recording of n sources is about to begin; nil - its text is not wanted at once.
func (u *UI) liveText(n int) *liveText {
	u.c.Engine.Tap(nil)
	u.mu.Lock()
	l, on := u.text.lang, u.text.now && u.c.Speech != nil && u.canUse(u.text.lang)
	u.mu.Unlock()
	if !on {
		return nil
	}
	v := &liveText{lang: l}
	v.l = transcribe.Listen(n, func() (transcribe.Voice, error) { return u.c.Speech.Open(l) }, max(1, transcribe.Workers()/2), func(t transcribe.Text) {
		v.mu.Lock()
		was := v.paras
		v.paras = nil
		for i, x := range t.Lines {
			p := &para{at: x.Start, text: x.Text}
			if t.Channels == 2 {
				p.who = mic + x.Channel
			}
			if i < len(was) && was[i].at == p.at && was[i].text == p.text && was[i].who == p.who {
				p = was[i] // what is marked in it with the mouse stays
			} else {
				p.sel.SetText(p.text)
			}
			v.paras = append(v.paras, p)
		}
		v.mu.Unlock()
		u.redraw()
	})
	u.c.Engine.Tap(v.l.Packet)
	return v
}

func (u *UI) liveBegun(v *liveText) {
	if v == nil {
		return
	}
	v.path = u.c.Engine.Status().Path
	u.mu.Lock()
	u.text.live = v
	u.text.run.Position = layout.Position{}
	u.mu.Unlock()
	u.choose(v.path)
}

// liveOver - the recording has ended: the text is not shown as a live one any more.
func (u *UI) liveOver() *liveText {
	u.mu.Lock()
	defer u.mu.Unlock()
	v := u.text.live
	u.text.live = nil
	return v
}

func (u *UI) liveNow() *liveText {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.text.live
}

func (u *UI) liveWords(gtx layout.Context, v *liveText) layout.Dimensions {
	v.mu.Lock()
	ps := v.paras
	v.mu.Unlock()
	if len(ps) == 0 {
		return layout.Inset{Left: 18, Right: 18, Top: 8}.Layout(gtx,
			u.label(T("The words will appear here as they are said, after each pause.", "Слова появятся здесь по ходу разговора, после каждой паузы."), 14, colMuted, font.Normal))
	}
	return material.List(u.th, &u.text.run).Layout(gtx, len(ps), func(gtx layout.Context, i int) layout.Dimensions { return u.bubble(gtx, ps[i]) })
}

// livePage - at the right of a computer's window.
func (u *UI) livePage(gtx layout.Context, v *liveText) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 18, Right: 10, Top: 10, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(u.label(T("Recording now", "Идёт запись"), 20, colText, font.Normal)),
					layout.Rigid(u.label(T("text ", "текст ")+inLang(v.lang), 13, colOK, font.Normal)))
			})
		})),
		layout.Rigid(line), gap(8),
		layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = gtx.Constraints.Max
			return u.liveWords(gtx, v)
		})))
}
