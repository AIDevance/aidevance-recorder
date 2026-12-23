package ui

// Speech to text in the window (LOGIC §4а): the languages of this computer and their models, a recording turned into text
// by itself after it ends or by its button in the list, the text shown and copied.

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"aidevance-recorder/engine"
	"aidevance-recorder/speech"
	"aidevance-recorder/transcribe"
)

// Voice - a model in memory.
type Voice interface {
	transcribe.Voice
	Close()
}

// Speech - the models of this computer: speech.Store.
type Speech interface {
	Installed(speech.Lang) bool
	Size(speech.Lang) int64
	Install(ctx context.Context, l speech.Lang, progress func(done, all int64)) error
	Erase(speech.Lang) error
	Open(speech.Lang) (Voice, error)
}

var (
	langs    = []speech.Lang{speech.Russian, speech.English}
	langName = map[speech.Lang]string{speech.Russian: "Русский", speech.English: "English"}
	langFile = map[speech.Lang]string{speech.Russian: "русский", speech.English: "английский"}
	langOf   = map[speech.Lang]string{speech.Russian: "русская", speech.English: "английская"}
)

const none speech.Lang = "" // no text

// model - one language in the settings.
type model struct {
	tick   widget.Bool
	stop   widget.Clickable
	erase  widget.Clickable
	here   bool // installed (looked at now and then: another program may bring or erase it)
	size   int64
	cancel context.CancelFunc // being downloaded
	done   float64
	err    string
}

type job struct {
	path   string // the recording
	lang   speech.Lang
	auto   bool // by itself, after the recording
	done   float64
	cancel context.CancelFunc // nil - waits its turn
}

type textState struct {
	models  map[speech.Lang]*model
	lang    speech.Lang // the text wanted after a recording
	pick    map[speech.Lang]*widget.Clickable
	jobs    []*job
	page    string // "" - the main one, "models", "text"
	back    widget.Clickable
	setup   widget.Clickable
	scroll  widget.List
	words   widget.Editor
	shown   string // the text file on the page «text»
	copy    widget.Clickable
	open    widget.Clickable
	again   widget.Clickable
	copied  time.Time
	toText  map[string]*widget.Clickable // the rows' buttons, by the recording
	stopJob map[string]*widget.Clickable
	load    *string // a text to be put on the page by the next frame
}

func newTextState(c Config) textState {
	t := textState{models: map[speech.Lang]*model{}, pick: map[speech.Lang]*widget.Clickable{none: {}}, lang: c.Lang,
		toText: map[string]*widget.Clickable{}, stopJob: map[string]*widget.Clickable{}}
	for _, l := range langs {
		m := &model{}
		if c.Speech != nil {
			m.here, m.size = c.Speech.Installed(l), c.Speech.Size(l)
		}
		if on, ok := c.Langs[l]; ok {
			m.tick.Value = on
		} else {
			m.tick.Value = m.here // another program has brought it
		}
		t.models[l], t.pick[l] = m, &widget.Clickable{}
	}
	t.words.ReadOnly = true
	t.scroll.Axis = layout.Vertical
	return t
}

// ready - the languages that can be used now. Under mu.
func (u *UI) ready() (out []speech.Lang) {
	for _, l := range langs {
		if m := u.text.models[l]; m.tick.Value && m.here {
			out = append(out, l)
		}
	}
	return
}

func (u *UI) canUse(l speech.Lang) bool {
	m := u.text.models[l]
	return m != nil && m.tick.Value && m.here
}

// look at the store: another program may have brought or erased a model.
func (u *UI) look() {
	if u.c.Speech == nil {
		return
	}
	for _, l := range langs {
		here, size := u.c.Speech.Installed(l), u.c.Speech.Size(l)
		u.mu.Lock()
		u.text.models[l].here, u.text.models[l].size = here, size
		u.mu.Unlock()
	}
}

func (u *UI) keep() {
	on := map[speech.Lang]bool{}
	for _, l := range langs {
		on[l] = u.text.models[l].tick.Value
	}
	u.c.SaveText(u.text.lang, on)
}

// ---------- the models ----------

func (u *UI) install(l speech.Lang) {
	m := u.text.models[l]
	u.mu.Lock()
	if m.cancel != nil || m.here {
		u.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel, m.done, m.err = cancel, 0, ""
	u.mu.Unlock()
	go func() {
		err := u.c.Speech.Install(ctx, l, func(done, all int64) {
			u.mu.Lock()
			if all > 0 {
				m.done = float64(done) / float64(all)
			}
			u.mu.Unlock()
		})
		cancel()
		u.look()
		u.mu.Lock()
		m.cancel = nil
		switch {
		case errors.Is(err, context.Canceled):
			m.tick.Value = false
		case err != nil:
			m.err = err.Error()
			m.tick.Value = false
		case u.text.lang == none: // the first language: it was downloaded to be used
			u.text.lang = l
		}
		u.keep()
		u.mu.Unlock()
		u.redraw()
	}()
}

func (u *UI) erase(l speech.Lang) {
	m := u.text.models[l]
	go func() {
		err := u.c.Speech.Erase(l)
		u.look()
		u.mu.Lock()
		m.err = ""
		if err != nil {
			m.err = "Не стёрто: " + err.Error()
		} else {
			m.tick.Value = false
			u.keep()
		}
		u.mu.Unlock()
		u.redraw()
	}()
}

// ---------- the work ----------

func textFile(recording string, l speech.Lang) string {
	return strings.TrimSuffix(recording, filepath.Ext(recording)) + " — текст (" + langFile[l] + ").txt"
}

// textOf - the text file a recording has, the newest; "" - none.
func textOf(recording string) string {
	best, when := "", time.Time{}
	for _, l := range langs {
		if st, err := os.Stat(textFile(recording, l)); err == nil && st.ModTime().After(when) {
			best, when = textFile(recording, l), st.ModTime()
		}
	}
	return best
}

// toText - a recording into the queue.
func (u *UI) toText(path string, l speech.Lang, auto bool) {
	u.mu.Lock()
	for _, j := range u.text.jobs {
		if j.path == path {
			u.mu.Unlock()
			return
		}
	}
	u.text.jobs = append(u.text.jobs, &job{path: path, lang: l, auto: auto})
	first := len(u.text.jobs) == 1
	u.mu.Unlock()
	if first {
		go u.work()
	}
	u.redraw()
}

// work through the queue, one recording at a time: a model takes a tenth of a gigabyte.
func (u *UI) work() {
	for {
		u.mu.Lock()
		if len(u.text.jobs) == 0 {
			u.mu.Unlock()
			return
		}
		j := u.text.jobs[0]
		ctx, cancel := context.WithCancel(context.Background())
		j.cancel = cancel
		u.mu.Unlock()
		x, err := u.transcribe(ctx, j)
		cancel()
		name := strings.TrimSuffix(filepath.Base(j.path), filepath.Ext(j.path))
		u.mu.Lock()
		u.text.jobs = u.text.jobs[1:]
		u.mu.Unlock()
		switch {
		case errors.Is(err, context.Canceled):
		case err != nil:
			u.say(true, "Текст не получился: "+err.Error()+". Запись «"+name+"» цела.")
		case j.auto && x.Dictation() && !u.c.Engine.Status().On:
			u.show(textFile(j.path, j.lang)) // a dictation: its text is what was wanted
		default:
			u.say(false, "Текст готов: "+name)
		}
		u.scan()
		u.redraw()
	}
}

func (u *UI) transcribe(ctx context.Context, j *job) (x transcribe.Text, err error) {
	v, err := u.c.Speech.Open(j.lang)
	if err != nil {
		return x, err
	}
	defer v.Close()
	x, err = transcribe.File(ctx, j.path, v, transcribe.Workers(), func(p float64) {
		u.mu.Lock()
		j.done = p
		u.mu.Unlock()
	})
	if err != nil {
		return x, err
	}
	if len(x.Lines) == 0 {
		return x, transcribe.ErrNothing
	}
	to := textFile(j.path, j.lang)
	if err := os.WriteFile(to+".part", []byte("\ufeff"+strings.ReplaceAll(x.String(), "\n", "\r\n")+"\r\n"), 0o644); err != nil {
		return x, err
	}
	return x, os.Rename(to+".part", to)
}

// show a text file on its page.
func (u *UI) show(file string) {
	b, err := os.ReadFile(file)
	if err != nil {
		u.say(true, "Текст не открылся: "+err.Error())
		return
	}
	s := strings.TrimSpace(strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n"))
	u.mu.Lock()
	u.text.load, u.text.shown, u.text.page = &s, file, "text"
	u.mu.Unlock()
	u.redraw()
}

// recordingOf the text file shown.
func recordingOf(text string) string {
	if i := strings.LastIndex(text, " — текст ("); i > 0 {
		return text[:i] + ".ogg"
	}
	return ""
}

// wantText of a recording: in the only language there is, or the person is asked.
func (u *UI) wantText(path string) {
	u.mu.Lock()
	ls := u.ready()
	u.mu.Unlock()
	switch len(ls) {
	case 0:
		u.text.page = "models"
	case 1:
		u.toText(path, ls[0], false)
	default:
		d := &dialog{title: "На каком языке запись?", text: "На другом языке модель напишет слова, которых никто не говорил."}
		for _, l := range ls {
			d.add(langName[l], colAccent, func() { u.toText(path, l, false) })
		}
		d.add("Отмена", colMuted, nil)
		u.ask(d)
	}
}

// ---------- what is pressed ----------

func (u *UI) updateText(gtx layout.Context) {
	t := &u.text
	u.mu.Lock()
	if t.load != nil {
		t.words.SetText(*t.load)
		t.words.SetCaret(0, 0)
		t.load, t.copied = nil, time.Time{}
	}
	if t.lang != none && !u.canUse(t.lang) && t.models[t.lang].cancel == nil { // erased or switched off
		t.lang = none
	}
	u.mu.Unlock()
	for l, b := range t.pick {
		for b.Clicked(gtx) {
			u.mu.Lock()
			if l == none || u.canUse(l) {
				t.lang = l
				u.keep()
			}
			u.mu.Unlock()
		}
	}
	for t.setup.Clicked(gtx) {
		t.page = "models"
	}
	for t.back.Clicked(gtx) {
		t.page = ""
	}
	for _, l := range langs {
		m := t.models[l]
		if m.tick.Update(gtx) {
			u.mu.Lock()
			need := m.tick.Value && !m.here
			u.keep()
			u.mu.Unlock()
			if need {
				u.install(l)
			}
		}
		for m.stop.Clicked(gtx) {
			u.mu.Lock()
			if m.cancel != nil {
				m.cancel()
			}
			u.mu.Unlock()
		}
		for m.erase.Clicked(gtx) {
			d := &dialog{title: "Стереть модель с диска?",
				text: "Расшифровка (" + langOf[l] + ") пропадёт во всех программах AIDevance на этом компьютере. Записи и готовые тексты останутся. Модель можно будет скачать снова."}
			d.add("Стереть", colRed, func() { u.erase(l) })
			d.add("Отмена", colMuted, nil)
			u.ask(d)
		}
	}
	for path, b := range t.toText {
		for b.Clicked(gtx) {
			if f := textOf(path); f != "" {
				u.show(f)
			} else {
				u.wantText(path)
			}
		}
	}
	for path, b := range t.stopJob {
		for b.Clicked(gtx) {
			u.mu.Lock()
			for i, j := range t.jobs {
				if j.path == path && j.cancel != nil {
					j.cancel()
				} else if j.path == path {
					t.jobs = append(t.jobs[:i:i], t.jobs[i+1:]...)
					break
				}
			}
			u.mu.Unlock()
		}
	}
	for t.copy.Clicked(gtx) {
		if err := u.c.Copy(t.words.Text()); err != nil {
			u.say(true, "Не скопировалось: "+err.Error())
		} else {
			t.copied = time.Now()
		}
	}
	for t.open.Clicked(gtx) {
		if err := u.c.Open(t.shown); err != nil {
			u.say(true, "Файл не открылся: "+err.Error())
		}
	}
	for t.again.Clicked(gtx) {
		t.page = ""
		u.wantText(recordingOf(t.shown))
	}
}

// ---------- what is drawn ----------

// textCard on the main page: whether a recording becomes a text, and in which language. It may be changed while recording.
func (u *UI) textCard(gtx layout.Context) layout.Dimensions {
	u.mu.Lock()
	ls, lang := u.ready(), u.text.lang
	u.mu.Unlock()
	return box(gtx, colCard, colBorder, 10, func(gtx layout.Context) layout.Dimensions {
		row := []layout.FlexChild{layout.Flexed(1, full(u.label("Голос в текст", 16, colText, font.SemiBold)))}
		if len(ls) == 0 {
			row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.text.setup, "Включить…") }))
		} else {
			for _, l := range append([]speech.Lang{none}, ls...) {
				name := langName[l]
				if l == none {
					name = "Нет"
				}
				row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.choice(gtx, u.text.pick[l], name, l == lang)
				}), gap(4))
			}
			row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.text.setup, "Настроить") }))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, row...)
	})
}

func (u *UI) choice(gtx layout.Context, b *widget.Clickable, s string, on bool) layout.Dimensions {
	st := material.Button(u.th, b, s)
	st.Background, st.Color = color.NRGBA{R: 0xe9, G: 0xed, B: 0xf2, A: 0xff}, colText
	if on {
		st.Background, st.Color = colAccent, colWhite
	}
	st.TextSize, st.CornerRadius, st.Inset = 14, 14, layout.Inset{Top: 5, Bottom: 5, Left: 11, Right: 11}
	return st.Layout(gtx)
}

// rowEnd - the right end of a recording's row: its button «В текст» / «Текст», or how far the work is.
func (u *UI) rowEnd(gtx layout.Context, f file) layout.Dimensions {
	if u.c.Speech == nil || f.length == 0 {
		return layout.Dimensions{}
	}
	said := ""
	u.mu.Lock()
	for _, j := range u.text.jobs {
		if j.path == f.path {
			said = "в очереди"
			if j.cancel != nil {
				said = fmt.Sprintf("в текст… %d %%", int(j.done*100))
			}
		}
	}
	u.mu.Unlock()
	if said == "" {
		name := "В текст"
		if f.text {
			name = "Текст"
		}
		return u.flat(gtx, press(u.text.toText, f.path), name)
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(u.label(said, 13, colOK, font.SemiBold)),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return u.flat(gtx, press(u.text.stopJob, f.path), "Стоп")
		}))
}

func press(m map[string]*widget.Clickable, k string) *widget.Clickable {
	if m[k] == nil {
		m[k] = new(widget.Clickable)
	}
	return m[k]
}

func (u *UI) top(title string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.text.back, "← Назад") }),
			gap(8),
			layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
				l := material.Label(u.th, 17, title)
				l.Font.Weight, l.MaxLines = font.SemiBold, 1
				return l.Layout(gtx)
			})))
	}
}

// strip - a recording goes on while another page is open: that is seen on every page.
func (u *UI) strip(gtx layout.Context, s engine.Status) layout.Dimensions {
	if !s.On {
		return layout.Dimensions{}
	}
	return layout.Inset{Bottom: 8}.Layout(gtx, full(u.label("●  Идёт запись "+Clock(s.Length), 14, colRed, font.SemiBold)))
}

func (u *UI) modelsPage(gtx layout.Context, s engine.Status) layout.Dimensions {
	in := []layout.Widget{
		u.label("После записи встречи или диктовки программа сама напишет текст. Звук никуда не отправляется: расшифровка идёт на этом компьютере.", 14, colText, font.Normal),
	}
	for _, l := range langs {
		in = append(in, func(gtx layout.Context) layout.Dimensions { return u.modelCard(gtx, l) })
	}
	in = append(in, u.label("Каждая модель знает только один язык. Язык записи вы выбираете сами: на чужом языке модель может написать слова, которых никто не говорил.", 13, colMuted, font.Normal),
		u.label("Модели общие для программ AIDevance: что скачала одна, остальные находят сами. Если снять галочку, эта программа перестанет пользоваться моделью, но с диска она не сотрётся.", 13, colMuted, font.Normal))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.strip(gtx, s) }),
		layout.Rigid(u.top("Голос в текст")), gap(10),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(u.th, &u.text.scroll).Layout(gtx, len(in), func(gtx layout.Context, i int) layout.Dimensions {
				return layout.Inset{Bottom: 12}.Layout(gtx, full(in[i]))
			})
		}))
}

func megabytes(n int64) string { return fmt.Sprintf("%d МБ", (n+999_999)/1_000_000) }

func (u *UI) modelCard(gtx layout.Context, l speech.Lang) layout.Dimensions {
	m := u.text.models[l]
	u.mu.Lock()
	here, size, loading, done, bad := m.here, m.size, m.cancel != nil, m.done, m.err
	u.mu.Unlock()
	name := map[speech.Lang]string{speech.Russian: "Русская расшифровка", speech.English: "Английская расшифровка"}[l]
	said, c := "Галочка скачает модель: "+megabytes(size), colMuted
	switch {
	case loading:
		said, c = fmt.Sprintf("Скачивается: %d %% из %s", int(done*100), megabytes(size)), colAccent
	case bad != "":
		said, c = bad, colRed
	case here && m.tick.Value:
		said, c = "Готова к работе", colOK
	case here:
		said = "Скачана, здесь выключена"
	}
	return box(gtx, colCard, colBorder, 12, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		in := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if loading {
					gtx = gtx.Disabled()
				}
				cb := material.CheckBox(u.th, &m.tick, name)
				cb.TextSize, cb.Font.Weight = 16, font.SemiBold
				return cb.Layout(gtx)
			}),
			gap(4),
			layout.Rigid(u.label(said, 13, c, font.Normal)),
		}
		if loading {
			in = append(in, gap(6), layout.Rigid(func(gtx layout.Context) layout.Dimensions { return meter(gtx, min(done, 0.98), colAccent) }),
				gap(4), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = 0
					return u.flat(gtx, &m.stop, "Отменить")
				}))
		} else if here {
			in = append(in, gap(4), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return u.flat(gtx, &m.erase, "Стереть модель с диска")
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
	})
}

func (u *UI) textPage(gtx layout.Context, s engine.Status) layout.Dimensions {
	name := strings.TrimSuffix(filepath.Base(u.text.shown), ".txt")
	lang := ""
	if i := strings.LastIndex(name, " — текст ("); i > 0 {
		name, lang = name[:i], strings.TrimSuffix(name[i+len(" — текст ("):], ")")
	}
	copied := "Скопировать"
	if time.Since(u.text.copied) < 3*time.Second {
		copied = "Скопировано ✓"
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.strip(gtx, s) }),
		layout.Rigid(u.top(name)), gap(4),
		layout.Rigid(u.label("Язык расшифровки: "+lang+". Модель может ошибаться в словах и знаках.", 13, colMuted, font.Normal)), gap(8),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = gtx.Constraints.Max
			return box(gtx, colCard, colBorder, 12, func(gtx layout.Context) layout.Dimensions {
				e := material.Editor(u.th, &u.text.words, "")
				e.TextSize, e.LineHeightScale = unit.Sp(15), 1.3
				return e.Layout(gtx)
			})
		}), gap(10),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, full(func(gtx layout.Context) layout.Dimensions {
					return u.button(gtx, &u.text.copy, copied, colAccent, true)
				})),
				gap(8),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return u.flat(gtx, &u.text.open, "Открыть файл")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return u.flat(gtx, &u.text.again, "Заново") }))
		}))
}

// ---------- a question over the window ----------

type dialog struct {
	title, text string
	buttons     []*answer
	still       func() bool // the question still stands; nil - always
}

type answer struct {
	name string
	c    color.NRGBA
	do   func()
	b    widget.Clickable
}

func (d *dialog) add(name string, c color.NRGBA, do func()) {
	d.buttons = append(d.buttons, &answer{name: name, c: c, do: do})
}

func (u *UI) ask(d *dialog) {
	u.mu.Lock()
	u.dlg = d
	u.mu.Unlock()
	u.redraw()
}
