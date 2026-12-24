package ui

// «⋮ → Настройки»: the folder of the recordings, the models of speech, the program.

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget/material"

	"aidevance-recorder/lang"
	"aidevance-recorder/speech"
)

func (u *UI) openFolder() {
	dir := u.where()
	err := os.MkdirAll(dir, 0o755)
	if err == nil {
		err = u.c.Open(dir)
	}
	if err != nil {
		u.say(true, T("The folder did not open: ", "Папка не открылась: ")+err.Error())
	}
}

func (u *UI) called(dir string) string {
	if u.c.FolderName == nil {
		return dir
	}
	return u.c.FolderName(dir)
}

func (u *UI) pickFolder() {
	go func() {
		dir, err := u.c.PickFolder(u.where())
		if err != nil {
			u.say(true, T("No folder was chosen: ", "Папка не выбрана: ")+err.Error())
		} else if dir != "" {
			u.setFolder(dir)
		}
	}()
}

// setFolder - the next recordings go there; those that are stay where they are. A folder that cannot be written to is told
// of now, not when a meeting begins.
func (u *UI) setFolder(dir string) {
	if strings.EqualFold(filepath.Clean(dir), filepath.Clean(u.where())) {
		return
	}
	err := os.MkdirAll(dir, 0o755)
	if err == nil {
		var f *os.File
		if f, err = os.CreateTemp(dir, "aidevance-*.tmp"); err == nil {
			f.Close()
			err = os.Remove(f.Name())
		}
	}
	if err != nil {
		u.say(true, T("This folder cannot be written to, the previous one stays. ", "В эту папку нельзя записывать, осталась прежняя. ")+u.called(dir))
		return
	}
	u.mu.Lock()
	u.dir = dir
	u.mu.Unlock()
	u.c.SaveFolder(dir)
	u.say(false, T("New recordings go here: ", "Новые записи пойдут сюда: ")+u.called(dir)+T(". The earlier ones stay in the old folder.", ". Прежние остались в старой папке."))
	go func() { u.scan(); u.redraw() }()
}

func (u *UI) settings(gtx layout.Context) layout.Dimensions {
	head := func(s string) layout.Widget { return u.label(s, 16, colText, font.SemiBold) }
	in := []layout.Widget{head("Language · Язык"), u.langCard, head(T("Recordings folder", "Папка для записей")), u.folderCard}
	if u.c.Phone {
		in[3] = u.label(u.called(u.where()), 14, colText, font.Normal)
	}
	if u.c.Speech != nil {
		said := T("The text is made when you press the button over a recording, or at once, with the tick “Transcribe at once”. The sound is not sent anywhere: the text is made on this computer.", "Текст делается кнопкой в самой записи или сразу, если стоит галочка «Расшифровывать сразу». Звук никуда не отправляется: расшифровка идёт на этом компьютере.")
		if u.c.Phone {
			said = T("The text is made when you press the button over a recording, or at once, with the tick “Transcribe at once”. The sound is not sent anywhere: the text is made on the phone itself.", "Текст делается кнопкой в самой записи или сразу, если стоит галочка «Расшифровывать сразу». Звук никуда не отправляется: расшифровка идёт на самом телефоне.")
		}
		in = append(in, head(T("Speech to text", "Расшифровка в текст")),
			u.label(said, 14, colText, font.Normal))
		for _, l := range langs {
			in = append(in, func(gtx layout.Context) layout.Dimensions { return u.modelCard(gtx, l) })
		}
		in = append(in, u.label(T("Each model knows one language. You choose the language of a recording yourself: in another language a model may write words nobody said.", "Каждая модель знает только один язык. Язык записи вы выбираете сами: на чужом языке модель может написать слова, которых никто не говорил."), 13, colMuted, font.Normal))
		if !u.c.Phone {
			in = append(in, u.label(T("The models are shared by the programs of AIDevance: what one has downloaded, the others find. Without the tick this program stops using a model, but it stays on the disk.", "Модели общие для программ AIDevance: что скачала одна, остальные находят сами. Если снять галочку, эта программа перестанет пользоваться моделью, но с диска она не сотрётся."), 13, colMuted, font.Normal))
		}
	}
	if u.c.Updates != nil {
		if u.toUpdates {
			u.toUpdates = false
			u.text.set.ScrollTo(len(in))
		}
		in = append(in, head(T("Updates", "Обновления")), u.updateCard)
	}
	in = append(in, head(T("About", "О программе")), func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, full(u.label(Title+" "+u.c.Version, 14, colText, font.Normal))),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.flat(gtx, &u.site, T("AIDevance website", "Сайт AIDevance"))
			}))
	})
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(full(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: 10, Right: 10, Top: 16, Bottom: 14}.Layout(gtx, full(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if u.c.Phone { // its font has no such sign: a drawn one
							return u.arrow(gtx)
						}
						return u.flat(gtx, &u.text.back, T("← Back", "← Назад"))
					}), gap(8),
					layout.Rigid(u.label(T("Settings", "Настройки"), 20, colText, font.Normal)))
			}))
		})),
		layout.Rigid(line),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(u.th, &u.text.set).Layout(gtx, len(in), func(gtx layout.Context, i int) layout.Dimensions {
				return layout.Inset{Left: 18, Right: 18, Top: 12, Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(620))
					return full(in[i])(gtx)
				})
			})
		}))
}

// langCard - the language of the window: each one is named in itself.
func (u *UI) langCard(gtx layout.Context) layout.Dimensions {
	return layout.Flex{}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.pill(gtx, &u.tongue[0], "English", lang.Now() == "en")
		}), gap(6),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.pill(gtx, &u.tongue[1], "Русский", lang.Now() == "ru")
		}))
}

func (u *UI) folderCard(gtx layout.Context) layout.Dimensions {
	dir := u.where()
	return box(gtx, colCard, colBorder, 12, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		row := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if u.c.PickFolder == nil || u.c.Engine.Status().On { // a recording is not moved in the middle
					gtx = gtx.Disabled()
				}
				return u.button(gtx, &u.pick, T("Choose another…", "Выбрать другую…"), colAccent, true)
			}), gap(8),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.folder, T("Open", "Открыть")) }),
		}
		if u.c.Usual != "" && !strings.EqualFold(filepath.Clean(dir), filepath.Clean(u.c.Usual)) && !u.c.Engine.Status().On {
			row = append(row, gap(8), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.flat(gtx, &u.back, T("Back to the usual one", "Вернуть обычную"))
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(u.label(u.called(dir), 15, colText, font.Normal)), gap(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
			}))
	})
}

// ---------- for the tray ----------

// LangState - a language as the tray's menu shows it.
type LangState struct {
	Name string
	On   bool
	Do   func() // the same as its tick in the settings
}

func (u *UI) LangStates() (out []LangState) {
	if u.c.Speech == nil {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, l := range langs {
		m := u.text.models[l]
		s := LangState{Name: map[speech.Lang]string{speech.Russian: T("Russian speech to text", "Русская расшифровка"), speech.English: T("English speech to text", "Английская расшифровка")}[l],
			On: m.tick.Value && m.here, Do: func() { u.later(func() { u.flip(l) }) }}
		switch {
		case m.cancel != nil:
			s.Name += T(" — downloading, ", " — скачивается, ") + percent(m.done)
		case !m.here:
			s.Name += T(" — download, ", " — скачать, ") + megabytes(m.size)
		}
		out = append(out, s)
	}
	return
}

// flip a language's tick from outside the window.
func (u *UI) flip(l speech.Lang) {
	m := u.text.models[l]
	u.mu.Lock()
	if m.cancel != nil { // it comes already
		u.mu.Unlock()
		return
	}
	m.tick.Value = !m.tick.Value || !m.here
	need := m.tick.Value && !m.here
	u.keep()
	u.mu.Unlock()
	if need {
		u.install(l)
	}
}

// Recording - for the tray: whether one is on, on a pause, and how long it is.
func (u *UI) Recording() (on, paused bool, long time.Duration) {
	s := u.c.Engine.Status()
	return s.On, s.Paused, s.Length
}
