package ui

// New versions, as in Pulsar Direct: a tick «automatically», a check by hand, a yellow line when there is one to take.

import (
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget/material"

	"aidevance-recorder/update"
)

// Updates of the program: update.Updater.
type Updates interface {
	State() update.State
	Auto() bool
	SetAuto(bool)
	Update()
}

// Busy - the program is doing what closing it would spoil, or the person is in the middle of something in it.
func (u *UI) Busy() bool {
	if u.c.Engine.Status().On {
		return true
	}
	if u.c.Player != nil {
		if _, _, on, _ := u.c.Player.State(); on {
			return true
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, m := range u.text.models {
		if m.cancel != nil {
			return true
		}
	}
	return u.busy || u.dlg != nil || len(u.text.jobs) > 0
}

// newVersion - a yellow line under the name while there is a version to take.
func (u *UI) newVersion(gtx layout.Context) layout.Dimensions {
	if u.c.Updates == nil {
		return layout.Dimensions{}
	}
	s := u.c.Updates.State()
	said, do := "", ""
	switch s.Phase {
	case update.Available:
		said, do = "Есть версия "+s.Release.Version, "Обновить"
	case update.Downloading:
		said = "Скачивается версия " + s.Release.Version + ": " + percent(s.Done)
	case update.Ready:
		said, do = "Версия "+s.Release.Version+" готова", "Поставить"
		if s.Asked {
			said, do = "Версия "+s.Release.Version+" встанет, как закончится работа", ""
		}
	case update.Installing:
		said = "Ставится версия " + s.Release.Version + "…"
	default:
		return layout.Dimensions{}
	}
	return layout.Inset{Top: 8}.Layout(gtx, full(func(gtx layout.Context) layout.Dimensions {
		return box(gtx, colBanner, colBanner, 6, func(gtx layout.Context) layout.Dimensions {
			row := []layout.FlexChild{layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: 4}.Layout(gtx, u.label(said, 13, colText, font.Normal))
			}))}
			if do != "" {
				row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.upd, do) }))
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
		})
	}))
}

func (u *UI) updateCard(gtx layout.Context) layout.Dimensions {
	s := u.c.Updates.State()
	said, c, do := "", colMuted, "Проверить обновления"
	if !s.At.IsZero() {
		said, c = "У вас последняя версия. Проверено "+s.At.Format("02.01 в 15:04"), colOK
	}
	switch {
	case s.Checking:
		said, c = "Проверяю…", colMuted
	case s.Phase == update.Available:
		said, c, do = "Есть версия "+s.Release.Version+". "+s.Release.RU, colText, "Обновить до "+s.Release.Version
	case s.Phase == update.Downloading:
		said, c, do = "Скачивается версия "+s.Release.Version+": "+percent(s.Done), colAccent, ""
	case s.Phase == update.Ready:
		said, c, do = "Версия "+s.Release.Version+" скачана. "+s.Release.RU, colText, "Поставить сейчас"
	case s.Phase == update.Installing:
		said, c, do = "Ставится версия "+s.Release.Version+"…", colAccent, ""
	}
	if s.Err != "" && !s.Checking {
		said, c = s.Err, colRed
	}
	return box(gtx, colCard, colBorder, 12, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		in := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			cb := material.CheckBox(u.th, &u.auto, "Обновлять автоматически")
			cb.TextSize, cb.IconColor = 15, colAccent
			return cb.Layout(gtx)
		}), gap(4),
			layout.Rigid(u.label("Новые версии берутся с GitHub и ставятся, когда программа не нужна: окно закрыто или позади других, либо за компьютером никого нет 2 минуты. Во время записи и расшифровки — никогда.", 13, colMuted, font.Normal))}
		if said != "" {
			in = append(in, gap(8), layout.Rigid(u.label(said, 14, c, font.Normal)))
		}
		if do != "" {
			in = append(in, gap(10), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = 0
				if s.Checking {
					gtx = gtx.Disabled()
				}
				return u.button(gtx, &u.upd, do, colAccent, true)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
	})
}
