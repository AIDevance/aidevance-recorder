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

// InFront - the person sees the window.
func (u *UI) InFront() bool { return u.front.Load() }

// UpdateName - the item «update» of the menus, as it is now.
func (u *UI) UpdateName() string {
	switch s := u.c.Updates.State(); s.Phase {
	case update.Available, update.Ready:
		return F("Update to %s", "Обновить до %s", s.Release.Version)
	case update.Downloading:
		return F("Downloading version %s: %s", "Скачивается версия %s: %s", s.Release.Version, percent(s.Done))
	case update.Installing:
		return F("Installing version %s…", "Ставится версия %s…", s.Release.Version)
	}
	return T("Check for updates", "Проверить обновления")
}

// toUpdate by hand: the card of the updates is opened, it says what comes of it.
func (u *UI) toUpdate() {
	u.text.page, u.toUpdates = "settings", true
	go u.c.Updates.Update()
}

// UpdateByHand - the same from the tray; the window is to be shown by who asks.
func (u *UI) UpdateByHand() { u.later(u.toUpdate) }

// newVersion - a yellow line under the name while there is a version to take.
func (u *UI) newVersion(gtx layout.Context) layout.Dimensions {
	if u.c.Updates == nil {
		return layout.Dimensions{}
	}
	s := u.c.Updates.State()
	said, do := "", ""
	switch s.Phase {
	case update.Available:
		said, do = F("Version %s is out", "Есть версия %s", s.Release.Version), T("Update", "Обновить")
	case update.Downloading:
		said = F("Downloading version %s: %s", "Скачивается версия %s: %s", s.Release.Version, percent(s.Done))
	case update.Ready:
		said, do = F("Version %s is ready", "Версия %s готова", s.Release.Version), T("Install", "Поставить")
		if s.Asked {
			said, do = F("Version %s will be installed when the work ends", "Версия %s встанет, как закончится работа", s.Release.Version), ""
		}
	case update.Installing:
		said = F("Installing version %s…", "Ставится версия %s…", s.Release.Version)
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
	said, c, do := "", colMuted, T("Check for updates", "Проверить обновления")
	if !s.At.IsZero() {
		said, c = F("You have the latest version. Checked on %s", "У вас последняя версия. Проверено %s", s.At.Format(T("2 Jan at 15:04", "02.01 в 15:04"))), colOK
	}
	switch {
	case s.Checking:
		said, c = T("Checking…", "Проверяю…"), colMuted
	case s.Phase == update.Available:
		said, c, do = F("Version %s is out. %s", "Есть версия %s. %s", s.Release.Version, T(s.Release.EN, s.Release.RU)), colText, F("Update to %s", "Обновить до %s", s.Release.Version)
	case s.Phase == update.Downloading:
		said, c, do = F("Downloading version %s: %s", "Скачивается версия %s: %s", s.Release.Version, percent(s.Done)), colAccent, ""
	case s.Phase == update.Ready:
		said, c, do = F("Version %s is downloaded. %s", "Версия %s скачана. %s", s.Release.Version, T(s.Release.EN, s.Release.RU)), colText, T("Install now", "Поставить сейчас")
	case s.Phase == update.Installing:
		said, c, do = F("Installing version %s…", "Ставится версия %s…", s.Release.Version), colAccent, ""
	}
	if s.Err != "" && !s.Checking {
		said, c = s.Err, colRed
	}
	how := T("New versions come from GitHub and are installed when the program is not needed: its window is closed or behind others, or nobody has touched the computer for 2 minutes. Never while recording or making a text.", "Новые версии берутся с GitHub и ставятся, когда программа не нужна: окно закрыто или позади других, либо за компьютером никого нет 2 минуты. Во время записи и расшифровки — никогда.")
	if u.c.Phone {
		how = T("New versions come from GitHub: over Wi-Fi by themselves, over the mobile network by the button. They are installed when the window is closed, never while recording or making a text. The first time Android asks for your leave. After an update by the button open the program again.", "Новые версии берутся с GitHub: по Wi-Fi сами, по мобильной сети — кнопкой. Ставятся, когда окно закрыто, и никогда во время записи и расшифровки. В первый раз Android спросит разрешение. После обновления кнопкой откройте программу снова.")
	}
	return box(gtx, colCard, colBorder, 12, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		in := []layout.FlexChild{layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			cb := material.CheckBox(u.th, &u.auto, T("Update automatically", "Обновлять автоматически"))
			cb.TextSize, cb.IconColor = 15, colAccent
			return cb.Layout(gtx)
		}), gap(4),
			layout.Rigid(u.label(how, 13, colMuted, font.Normal))}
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
