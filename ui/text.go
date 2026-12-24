package ui

// Speech to text in the window (LOGIC §4а): the languages of this computer and their models, a recording turned into text
// by itself after it ends or by its button in the list, the text shown and copied.

import (
	"context"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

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
	langFile = map[speech.Lang][2]string{speech.Russian: {"Russian", "русский"}, speech.English: {"English", "английский"}}
)

const none speech.Lang = "" // no text

// langWord - a language by its name; inLang - «in Russian».
func langWord(l speech.Lang) string {
	if l == speech.English {
		return T("English", "Английский")
	}
	return T("Russian", "Русский")
}

func inLang(l speech.Lang) string {
	if l == speech.English {
		return T("in English", "на английском")
	}
	return T("in Russian", "на русском")
}

// textIn - a text of a recording in a language: what a button over the recording makes.
type textIn struct {
	path string
	lang speech.Lang
}

// model - one language in the settings.
type model struct {
	tick   widget.Bool
	stop   widget.Clickable
	erase  widget.Clickable
	here   bool // installed (looked at now and then: another program may bring or erase it)
	size   int64
	cancel context.CancelFunc // being downloaded
	done   float64
	want   bool // asked for in the panel: it is the one to use when it is here
	err    string
}

type job struct {
	path   string // the recording
	lang   speech.Lang
	auto   bool      // by itself, after the recording
	live   *liveText // it was being made while the recording went on; nil - from the file
	done   float64
	cancel context.CancelFunc // nil - waits its turn
}

type textState struct {
	models  map[speech.Lang]*model
	lang    speech.Lang // the one recordings are made into text in; none - no model is here
	which   widget.Enum // the same in the panel
	now     bool        // the text comes while the recording goes on; else by its button only
	nowTick widget.Bool
	live    *liveText   // of the recording that goes on; nil - none
	run     widget.List // its paragraphs, the last ones in sight
	pick    map[speech.Lang]*widget.Clickable
	jobs    []*job
	page    string // "" - a recording, "settings"
	back    widget.Clickable
	scroll  widget.List       // of the text
	set     widget.List       // of the settings
	doc     *doc              // the text of the chosen recording
	others  map[string]string // texts made elsewhere, by the recording
	copy    widget.Clickable
	open    widget.Clickable
	again   widget.Clickable
	copied  time.Time
	toText  map[textIn]*widget.Clickable
	stopJob map[string]*widget.Clickable
}

func newTextState(c Config) textState {
	t := textState{models: map[speech.Lang]*model{}, pick: map[speech.Lang]*widget.Clickable{}, lang: c.Lang, now: c.Now,
		toText: map[textIn]*widget.Clickable{}, stopJob: map[string]*widget.Clickable{}}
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
	t.scroll.Axis, t.set.Axis, t.run.Axis = layout.Vertical, layout.Vertical, layout.Vertical
	t.run.ScrollToEnd = true
	return t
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
			defer u.tell(T("The model was not downloaded. ", "Модель не скачалась. ") + m.err)
		case m.want || u.text.lang == none: // the first language, or the one asked for in the panel
			u.text.lang = l
		}
		m.want = false
		if err == nil {
			said := T("The model is downloaded: Russian. Recordings can be turned into text.", "Модель скачана: русская. Теперь записи можно расшифровывать.")
			if l == speech.English {
				said = T("The model is downloaded: English. Recordings can be turned into text.", "Модель скачана: английская. Теперь записи можно расшифровывать.")
			}
			defer u.tell(said)
		}
		u.keep()
		u.mu.Unlock()
		u.redraw()
	}()
}

// tell beside the tray's icon, when the window is not looked at.
func (u *UI) tell(s string) {
	if u.c.Tell != nil && !u.front.Load() {
		u.c.Tell(s)
	}
}

func (u *UI) erase(l speech.Lang) {
	m := u.text.models[l]
	go func() {
		err := u.c.Speech.Erase(l)
		u.look()
		u.mu.Lock()
		m.err = ""
		if err != nil {
			m.err = T("Not erased: ", "Не стёрто: ") + err.Error()
		} else {
			m.tick.Value = false
			u.keep()
		}
		u.mu.Unlock()
		u.redraw()
	}()
}

// ---------- the work ----------

// textNames - how a text of a recording is called, by a window in English and by one in Russian.
func textNames(recording string, l speech.Lang) [2]string {
	base := strings.TrimSuffix(recording, filepath.Ext(recording))
	return [2]string{base + " — text (" + langFile[l][0] + ").txt", base + " — текст (" + langFile[l][1] + ").txt"}
}

func textFile(recording string, l speech.Lang) string {
	n := textNames(recording, l)
	return T(n[0], n[1])
}

// textsOf a recording that are there, the newest first.
func textsOf(recording string) (out []string) {
	when := map[string]time.Time{}
	for _, l := range langs {
		for _, n := range textNames(recording, l) {
			if st, err := os.Stat(n); err == nil {
				out, when[n] = append(out, n), st.ModTime()
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return when[out[i]].After(when[out[j]]) })
	return
}

// textOf - the text file a recording has, the newest; "" - none.
func textOf(recording string) string {
	if l := textsOf(recording); len(l) > 0 {
		return l[0]
	}
	return ""
}

// langOfText - the language of a text of ours; none - of another.
func langOfText(recording, file string) speech.Lang {
	for _, l := range langs {
		if n := textNames(recording, l); file == n[0] || file == n[1] {
			return l
		}
	}
	return none
}

// toText - a recording into the queue.
func (u *UI) toText(path string, l speech.Lang, auto bool, live *liveText) {
	u.mu.Lock()
	for _, j := range u.text.jobs {
		if j.path == path {
			u.mu.Unlock()
			live.drop()
			return
		}
	}
	u.text.jobs = append(u.text.jobs, &job{path: path, lang: l, auto: auto, live: live})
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
			u.say(true, F("No text: %v. The recording “%s” is whole.", "Текст не получился: %v. Запись «%s» цела.", err, name))
		case j.auto && x.Dictation() && !u.c.Engine.Status().On:
			u.choose(j.path) // a dictation: its text is what was wanted
			u.tell(T("The text is ready: ", "Текст готов: ") + titleOf(name, time.Now()))
		default:
			u.say(false, T("The text is ready: ", "Текст готов: ")+titleOf(name, time.Now()))
			u.tell(T("The text is ready: ", "Текст готов: ") + titleOf(name, time.Now()))
		}
		u.scan()
		u.redraw()
	}
}

func (u *UI) transcribe(ctx context.Context, j *job) (x transcribe.Text, err error) {
	far := func(p float64) {
		u.mu.Lock()
		j.done = p
		u.mu.Unlock()
	}
	if j.live != nil {
		if x, err = j.live.l.End(ctx, far); ctx.Err() != nil {
			return x, ctx.Err()
		}
	}
	if j.live == nil || err != nil { // from the file: the whole of it is there
		var v Voice
		if v, err = u.c.Speech.Open(j.lang); err != nil {
			return x, err
		}
		defer v.Close()
		x, err = transcribe.File(ctx, j.path, v, transcribe.Workers(), far)
	}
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
	if err := os.Rename(to+".part", to); err != nil {
		return x, err
	}
	for _, n := range textNames(j.path, j.lang) { // the one before it, called in the other language
		if n != to {
			_ = os.Remove(n)
		}
	}
	return x, nil
}

// makeText of a recording in a language the person has chosen there; a language that is not here yet is installed first, and
// then its button makes the text. What is chosen in the panel, for the new recordings, stays.
func (u *UI) makeText(path string, l speech.Lang) {
	u.mu.Lock()
	m := u.text.models[l]
	here, loading := m.here, m.cancel != nil
	if loading { // it can be stopped there
		u.text.page = "settings"
	} else {
		m.tick.Value = true
		u.keep()
	}
	u.mu.Unlock()
	switch {
	case loading:
	case here:
		u.toText(path, l, false, nil)
	default:
		go u.install(l)
	}
}

// textButton - what the button of a language over a recording says; main - it is the one to be pressed.
func (u *UI) textButton(l speech.Lang) (name string, main bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	m, here := u.text.models[l], 0
	for _, x := range u.text.models {
		if x.here {
			here++
		}
	}
	switch {
	case m.cancel != nil:
		return langWord(l) + ": " + percent(m.done), false
	case !m.here && l == speech.English:
		return T("Install English", "Установить английский"), here == 0
	case !m.here:
		return T("Install Russian", "Установить русский"), here == 0
	}
	return T("Transcribe ", "Расшифровать ") + inLang(l), here == 1 || u.text.lang == l
}

// textAgain - the language is always asked: a text is not begun in one that is not seen (the owner 24.12).
func (u *UI) textAgain(d *doc) {
	now := langOfText(d.recording, d.file)
	q := &dialog{title: T("What language is the recording in?", "На каком языке запись?"),
		text: T("The text is now ", "Сейчас текст ") + inLang(now) + T(". A new one in the same language takes its place.", ". Новый текст на этом же языке заменит его.")}
	for _, l := range langs {
		name, _ := u.textButton(l)
		if u.mu.Lock(); u.text.models[l].here {
			name = langWord(l)
		}
		u.mu.Unlock()
		q.add(name, colAccent, func() { u.makeText(d.recording, l) })
		q.buttons[len(q.buttons)-1].line = l != now
	}
	q.add(T("Cancel", "Отмена"), colMuted, nil)
	u.ask(q)
}

// useLang - a language chosen in the panel, by its mark or the button beside it; one that is not here is installed first.
func (u *UI) useLang(l speech.Lang) {
	u.mu.Lock()
	defer u.mu.Unlock()
	m := u.text.models[l]
	switch {
	case m.cancel != nil: // it comes already; it can be stopped there
		u.text.page = "settings"
		return
	case !m.here:
		m.tick.Value, m.want = true, true
		defer func() { go u.install(l) }()
	default:
		m.tick.Value, u.text.lang = true, l
	}
	u.keep()
}

// ---------- what is pressed ----------

func (u *UI) updateText(gtx layout.Context) {
	t := &u.text
	u.mu.Lock()
	if t.lang != none && !u.canUse(t.lang) && t.models[t.lang].cancel == nil { // erased or switched off
		t.lang = none
	}
	for _, l := range langs {
		if t.lang == none && u.canUse(l) {
			t.lang = l
			u.keep()
		}
	}
	u.mu.Unlock()
	if t.which.Update(gtx) {
		u.useLang(speech.Lang(t.which.Value))
	}
	if t.nowTick.Update(gtx) {
		u.mu.Lock()
		t.now = t.nowTick.Value
		u.mu.Unlock()
		if u.c.SaveNow != nil {
			u.c.SaveNow(t.now)
		}
	}
	for _, l := range langs {
		for t.pick[l].Clicked(gtx) {
			u.useLang(l)
		}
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
			d := &dialog{title: T("Erase the model from the disk?", "Стереть модель с диска?"),
				text: T("It will be gone from all the programs of AIDevance on this computer. The recordings and the texts stay. The model can be downloaded again.", "Она пропадёт во всех программах AIDevance на этом компьютере. Записи и готовые тексты останутся. Модель можно будет скачать снова.")}
			if u.c.Phone {
				d.title = T("Erase the model from the phone?", "Стереть модель с телефона?")
				d.text = T("The recordings and the texts stay. The model can be downloaded again.", "Записи и готовые тексты останутся. Модель можно будет скачать снова.")
			}
			d.add(T("Erase", "Стереть"), colRed, func() { u.erase(l) })
			d.add(T("Cancel", "Отмена"), colMuted, nil)
			u.ask(d)
		}
	}
	for k, b := range t.toText {
		for b.Clicked(gtx) {
			u.makeText(k.path, k.lang)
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
	u.mu.Lock()
	d := t.doc
	u.mu.Unlock()
	for t.copy.Clicked(gtx) {
		if d == nil {
			continue
		}
		if err := u.c.Copy(d.raw); err != nil {
			u.say(true, T("Not copied: ", "Не скопировалось: ")+err.Error())
		} else {
			t.copied = time.Now()
		}
	}
	for t.open.Clicked(gtx) {
		if d == nil {
			continue
		}
		if err := u.c.Open(d.file); err != nil {
			u.say(true, T("The file did not open: ", "Файл не открылся: ")+err.Error())
		}
	}
	for t.again.Clicked(gtx) {
		if d != nil {
			u.textAgain(d)
		}
	}
}

// ---------- what is drawn ----------

func press[K comparable](m map[K]*widget.Clickable, k K) *widget.Clickable {
	if m[k] == nil {
		m[k] = new(widget.Clickable)
	}
	return m[k]
}

func percent(v float64) string { return F("%d%%", "%d %%", int(v*100)) }

func megabytes(n int64) string { return F("%d MB", "%d МБ", (n+999_999)/1_000_000) }

func (u *UI) modelCard(gtx layout.Context, l speech.Lang) layout.Dimensions {
	m := u.text.models[l]
	u.mu.Lock()
	here, size, loading, done, bad := m.here, m.size, m.cancel != nil, m.done, m.err
	u.mu.Unlock()
	name := map[speech.Lang]string{speech.Russian: T("Russian speech to text", "Русская расшифровка"), speech.English: T("English speech to text", "Английская расшифровка")}[l]
	said, c := T("The tick downloads the model: ", "Галочка скачает модель: ")+megabytes(size), colMuted
	switch {
	case loading:
		said, c = F("Downloading: %d%% of %s", "Скачивается: %d %% из %s", int(done*100), megabytes(size)), colAccent
	case bad != "":
		said, c = bad, colRed
	case here && m.tick.Value:
		said, c = T("Ready to use", "Готова к работе"), colOK
	case here:
		said = T("Downloaded, switched off here", "Скачана, здесь выключена")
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
					return u.flat(gtx, &m.stop, T("Cancel", "Отменить"))
				}))
		} else if here {
			in = append(in, gap(4), layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = 0
				return u.act(gtx, &m.erase, T("Erase the model from the disk", "Стереть модель с диска"), colRed, false)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, in...)
	})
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
	line bool // not the main one: white with a line around it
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
