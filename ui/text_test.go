package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"aidevance-recorder/speech"
	"aidevance-recorder/update"
)

// store - models that are not there: installed at a word, every recording says the same.
type store struct {
	mu     sync.Mutex
	here   map[speech.Lang]bool
	erased []speech.Lang
	fail   error
	slow   chan struct{} // a download or a recognition waits for it
	open   int
}

func (s *store) Installed(l speech.Lang) bool { s.mu.Lock(); defer s.mu.Unlock(); return s.here[l] }
func (s *store) Size(l speech.Lang) int64 {
	if s.Installed(l) {
		return 0
	}
	return 50_776_803
}
func (s *store) Install(ctx context.Context, l speech.Lang, p func(done, all int64)) error {
	p(34, 100)
	if s.slow != nil {
		select {
		case <-s.slow:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail == nil {
		s.here[l] = true
	}
	return s.fail
}
func (s *store) Erase(l speech.Lang) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.here, l)
	s.erased = append(s.erased, l)
	return nil
}
func (s *store) Open(l speech.Lang) (Voice, error) { s.open++; return voice{s, l}, nil }

type voice struct {
	s *store
	l speech.Lang
}

func (v voice) Recognize([]float32) (string, time.Duration, error) {
	if v.s.slow != nil {
		<-v.s.slow
	}
	if v.l == speech.English {
		return "hello", 0, nil
	}
	return "проверка связи", 0, nil
}
func (v voice) Punctuate(t string) (string, error) { return strings.ToUpper(t[:2]) + t[2:] + ".", nil }
func (v voice) Close()                             {}

func textRig(t *testing.T, s *store, on ...speech.Lang) *rig {
	r := newRig(t, fake{loud: true}, fake{loud: true}, true, false)
	r.u.c.Speech = s
	r.u.c.Langs = map[speech.Lang]bool{}
	for _, l := range on {
		s.here[l] = true
	}
	r.u.c.SaveText = func(l speech.Lang, on map[speech.Lang]bool) { r.lang, r.langs = l, on }
	r.u.c.Copy = func(s string) error { r.copied = s; return nil }
	r.u.text = newTextState(r.u.c)
	return r
}

func (r *rig) seen(words string) bool { _, ok := r.at(words); return ok }

func (r *rig) see(words string) {
	r.t.Helper()
	r.until("«"+words+"» in the window", func() bool { return r.seen(words) })
}

func (r *rig) record(d time.Duration) string {
	r.t.Helper()
	r.press(T("Record", "Записать"))
	r.until("recording", func() bool { return r.status().On && r.idle() })
	time.Sleep(d)
	p := r.status().Path
	r.press(T("Stop", "Остановить"))
	r.until("stopped", func() bool { return !r.status().On && r.idle() })
	return p
}

// Р4: nothing is downloaded unasked. The block of the panel: «install», how far it is, «on»; the tick switches it off and on;
// one language at a time.
func TestInstallInPanel(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}, slow: make(chan struct{})}
	r := textRig(t, s)
	r.see("На каком языке расшифровывать")
	r.see("Английский")
	if s.Installed(speech.Russian) || r.u.Busy() {
		t.Fatal("downloaded unasked")
	}
	r.press("Установить") // the first of the two is Russian
	r.see("34 %")
	r.press("34 %") // where it can be stopped
	r.see("Скачивается: 34 %")
	r.press("← Назад")
	close(s.slow)
	r.see("Выбран")
	if r.lang != speech.Russian || !r.langs[speech.Russian] || r.langs[speech.English] {
		t.Errorf("kept: %q %v", r.lang, r.langs)
	}
	r.press("Русский")
	r.see("Выбрать")
	if r.lang != none {
		t.Errorf("switched off: %q", r.lang)
	}
	r.press("Выбрать") // the button does what the tick does
	r.see("Выбран")
	if r.lang != speech.Russian {
		t.Errorf("on again: %q", r.lang)
	}
	r.press("Английский") // its tick installs it, and then it is the one in use
	r.until("English in use", func() bool { return r.lang == speech.English })
	r.see("Выбрать") // Russian
	r.see("Выбран")
	r.press("Русский")
	if r.lang != speech.Russian || !r.langs[speech.English] {
		t.Errorf("back: %q %v", r.lang, r.langs)
	}
}

func TestDownloadStoppedOrFailed(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}, slow: make(chan struct{})}
	r := textRig(t, s)
	r.press("Меню")
	r.press("Настройки")
	r.see("Галочка скачает модель: 51 МБ")
	r.press("Английская расшифровка")
	r.see("Скачивается")
	r.press("Отменить")
	r.until("the tick is off", func() bool { r.u.mu.Lock(); defer r.u.mu.Unlock(); return !r.u.text.models[speech.English].tick.Value })
	s.slow, s.fail = nil, errors.New("нет связи")
	r.press("Английская расшифровка")
	r.see("нет связи")
	r.press("← Назад")
	r.see("нет связи") // and in the panel
	if r.lang != none {
		t.Errorf("in use: %q", r.lang)
	}
}

// Р3: a model another program has brought is used at once.
func TestFoundModel(t *testing.T) {
	r := textRig(t, &store{here: map[speech.Lang]bool{}}, speech.English)
	r.press("Выбрать")
	if r.see("Выбран"); r.lang != speech.English {
		t.Errorf("in use: %q", r.lang)
	}
}

// A dictation: record, stop - its text is on the screen, and one press copies it.
func TestDictation(t *testing.T) {
	r := textRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	r.press("Русский")
	p := r.record(1500 * time.Millisecond)
	r.see("Проверка связи.")
	r.press("Скопировать текст")
	if r.copied != "Проверка связи." {
		t.Errorf("copied %q", r.copied)
	}
	b, err := os.ReadFile(strings.TrimSuffix(p, ".ogg") + " — текст (русский).txt")
	if err != nil || string(b) != "\ufeffПроверка связи.\r\n" {
		t.Errorf("%q, %v", b, err)
	}
	r.see("язык: русский")
	r.see("есть текст")
}

// Р5: the language is the person's choice, and it is seen over every recording: two buttons, and «again» always asks.
func TestAskLanguage(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}}
	r := textRig(t, s, speech.Russian, speech.English)
	p := r.record(1500 * time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	if s.open != 0 {
		t.Fatal("a text nobody asked for")
	}
	r.press("Скрыть")
	r.see("На каком языке запись?")
	r.see("Расшифровать на русском")
	r.press("Расшифровать на английском")
	want := strings.TrimSuffix(p, ".ogg") + " — текст (английский).txt"
	r.until("the file", func() bool { _, err := os.Stat(want); return err == nil })
	r.see("Текст готов")
	r.see("текст на английском")
	opened := s.open
	r.press("Расшифровать заново")
	r.see("Сейчас текст на английском")
	r.press("Отмена")
	if s.open != opened {
		t.Error("begun with no answer")
	}
	r.press("Расшифровать заново")
	r.answer(0, "Русский")
	r.see("текст на русском")
	if r.lang != none {
		t.Errorf("the panel was changed: %q", r.lang)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), "*.part")); len(left) > 0 {
		t.Error(left)
	}
}

// A language that is not here is installed from the recording; the panel keeps its own.
func TestInstallAtRecording(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{speech.Russian: true}, slow: make(chan struct{})}
	r := textRig(t, s, speech.Russian)
	r.press("Русский") // off: no text by itself
	if r.lang != none {
		r.press("Русский")
	}
	r.record(300 * time.Millisecond)
	r.see("Расшифровать на русском")
	r.press("Установить английский")
	r.see("Английский: 34 %")
	close(s.slow)
	r.see("Расшифровать на английском")
	if r.lang != none || !r.langs[speech.English] {
		t.Errorf("kept: %q %v", r.lang, r.langs)
	}
}

// The button of 23.12: erased only after a warning.
func TestErase(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}}
	r := textRig(t, s, speech.Russian)
	r.press("Меню")
	r.press("Настройки")
	r.press("Стереть модель с диска")
	r.see("во всех программах AIDevance")
	r.press("Отмена")
	if len(s.erased) != 0 {
		t.Fatal("erased without a yes")
	}
	r.press("Русская расшифровка") // the tick alone erases nothing
	r.see("Скачана, здесь выключена")
	if len(s.erased) != 0 {
		t.Fatal("erased by the tick")
	}
	r.press("Стереть модель с диска")
	r.u.mu.Lock()
	yes := r.u.dlg.buttons[0]
	r.u.mu.Unlock()
	yes.b.Click()
	r.until("erased", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.erased) == 1 })
}

// Closing while a text is being made asks; stopping the work leaves the recording.
func TestCloseWhileText(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}, slow: make(chan struct{})}
	r := textRig(t, s, speech.Russian)
	r.press("Русский")
	p := r.record(1500 * time.Millisecond)
	r.see("в текст…")
	if r.u.MayClose() {
		t.Fatal("closed in the middle of a text")
	}
	r.press("Дождаться текста")
	r.press("Остановить расшифровку")
	close(s.slow)
	r.until("the work ended", func() bool { r.u.mu.Lock(); defer r.u.mu.Unlock(); return len(r.u.text.jobs) == 0 })
	if textOf(p) != "" {
		t.Error("a stopped work left a text")
	}
	if _, err := os.Stat(p); err != nil {
		t.Error(err)
	}
	if !r.u.MayClose() {
		t.Error("does not close")
	}
}

// The right side: the sound and the text of the recording that is chosen; a time in the text is a place in the sound.
func TestMeeting(t *testing.T) {
	r := textRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	dir := r.u.where()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := put("Встреча 2020-12-16 14-12.ogg", "")
	put("Встреча 2020-12-16 14-12 — текст (русский).txt", "\ufeff[0:00:05] Микрофон: Добрый день.\r\n\r\n[0:01:10] Компьютер: Здравствуйте, коллеги.\r\n")
	b := put("Встреча 2020-12-17 09-30-00.ogg", "")
	put("Вебинар — расшифровка.md", "# Вебинар\n\n**Запись:** «Встреча 2020-12-17 09-30-00.ogg»\n\n[00:00:07] Чужой текст.\n")
	r.u.scan()
	r.press("16 декабря 2020, 14:12")
	r.see("Здравствуйте, коллеги.")
	if r.seen("Микрофон: ") {
		t.Error("who speaks is said twice")
	}
	r.press("Слушать с 0:01:10")
	if r.tape.path != a || r.tape.at != 70*time.Second || !r.tape.on {
		t.Errorf("played %+v", r.tape)
	}
	r.press("17 декабря 2020, 09:30")
	r.see("Чужой текст.")
	r.see("Текст взят из файла «Вебинар — расшифровка.md»")
	if r.tape.on {
		t.Error("the sound of another recording goes on")
	}
	if r.u.sel != b {
		t.Error(r.u.sel)
	}
}

// Another folder: kept, shown, recorded to; one that cannot be written to is refused.
func TestFolder(t *testing.T) {
	r := textRig(t, &store{here: map[speech.Lang]bool{}})
	r.pick = filepath.Join(tempDir(t), "Другая")
	r.press("Меню")
	r.press("Настройки")
	r.press("Выбрать другую…")
	r.until("the folder", func() bool { return r.u.where() == r.pick })
	r.until("kept", func() bool { return r.dir == r.pick })
	r.see("Новые записи пойдут сюда")
	if p := r.record(300 * time.Millisecond); filepath.Dir(p) != r.pick {
		t.Errorf("recorded to %s", p)
	}
	was := r.pick
	r.pick = filepath.Join(was, "a.txt", "нет")
	if err := os.WriteFile(filepath.Join(was, "a.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.press("Меню")
	r.press("Настройки")
	r.press("Выбрать другую…")
	r.see("нельзя записывать")
	if r.u.where() != was {
		t.Error("a bad folder was taken")
	}
	r.press("Вернуть обычную")
	r.until("the usual folder", func() bool { _, err := os.Stat(r.u.c.Usual); return err == nil && r.dir == r.u.c.Usual })
}

// The tray's menu does what the ticks do.
func TestTrayLangs(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}}
	r := textRig(t, s, speech.English)
	r.frame()
	l := r.u.LangStates()
	if len(l) != 2 || l[0].On || l[0].Name != "Русская расшифровка — скачать, 51 МБ" || !l[1].On {
		t.Fatalf("%+v", l)
	}
	l[0].Do()
	r.until("downloaded", func() bool {
		l := r.u.LangStates()
		return l[0].On && l[0].Name == "Русская расшифровка"
	})
	l[1].Do()
	r.until("switched off", func() bool { return !r.u.LangStates()[1].On })
	if len(s.erased) != 0 {
		t.Error("erased")
	}
}

func TestTitle(t *testing.T) {
	now := time.Date(2026, 12, 24, 11, 0, 0, 0, time.Local)
	for name, want := range map[string]string{
		"Встреча 2026-12-24 10-18-33": "Сегодня, 10:18", "Встреча 2026-12-23 19-00-22": "Вчера, 19:00",
		"Встреча 2026-12-16 14-12": "16 декабря, 14:12", "Встреча 2025-01-02 03-04-05": "2 января 2025, 03:04", "Планёрка": "Планёрка",
	} {
		if s := titleOf(name, now); s != want {
			t.Errorf("%s: %s", name, s)
		}
	}
}

// news - new versions as the window sees them.
type news struct {
	s     update.State
	auto  bool
	asked int
}

func (n *news) State() update.State { return n.s }
func (n *news) Auto() bool          { return n.auto }
func (n *news) SetAuto(on bool)     { n.auto = on }
func (n *news) Update()             { n.asked++; n.s.Phase = update.Downloading }

// A new version: a line with a button in the panel, the tick in the settings; nothing is installed over a work.
func TestUpdates(t *testing.T) {
	n := &news{auto: true}
	r := textRig(t, &store{here: map[speech.Lang]bool{}, slow: make(chan struct{})}, speech.Russian)
	kept := true
	r.u.c.Updates, r.u.c.SaveAuto, r.u.auto.Value = n, func(on bool) { kept = on }, true
	r.frame()
	if r.seen("Обновить") {
		t.Error("offered with nothing new")
	}
	n.s = update.State{Phase: update.Available, Release: update.Release{Version: "0.9.0", RU: "Стало лучше."}}
	r.see("Есть версия 0.9.0")
	r.press("Обновить")
	r.until("asked", func() bool { return n.asked == 1 })
	r.see("Скачивается версия 0.9.0")
	n.s.Phase = update.Latest
	r.press("Меню")
	r.press("Проверить обновления")
	r.until("asked again", func() bool { return n.asked == 2 })
	r.press("← Назад")
	n.s.Phase = update.Available
	if s := r.u.UpdateName(); s != "Обновить до 0.9.0" {
		t.Errorf("the tray says %q", s)
	}
	r.u.UpdateByHand() // the tray's menu: the window opens at the card
	r.until("asked by the tray", func() bool { return n.asked == 3 })
	r.see("Обновлять автоматически")
	n.s.Phase = update.Available
	r.see("Обновить до 0.9.0")
	r.press("Обновлять автоматически")
	if n.auto || kept {
		t.Error("the tick was not taken off")
	}
	if r.u.Busy() {
		t.Error("busy with nothing")
	}
	r.press("Русский")
	r.record(1200 * time.Millisecond)
	r.until("a text is being made", func() bool { return r.u.Busy() })
	close(r.u.c.Speech.(*store).slow)
	r.until("done", func() bool { return !r.u.Busy() })
}
