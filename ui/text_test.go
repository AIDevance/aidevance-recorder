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
	r.press("Записать")
	r.until("recording", func() bool { return r.status().On && r.idle() })
	time.Sleep(d)
	p := r.status().Path
	r.press("Остановить")
	r.until("stopped", func() bool { return !r.status().On && r.idle() })
	return p
}

// Р4: nothing is downloaded until a tick asks for it; the first language downloaded is the one used.
func TestDownloadByTick(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}, slow: make(chan struct{})}
	r := textRig(t, s)
	r.press("Включить…")
	r.see("Галочка скачает модель: 51 МБ")
	r.press("Русская расшифровка")
	r.see("Скачивается: 34 %")
	close(s.slow)
	r.see("Готова к работе")
	if r.lang != speech.Russian || !r.langs[speech.Russian] || r.langs[speech.English] {
		t.Errorf("kept: %q %v", r.lang, r.langs)
	}
	r.press("← Назад")
	r.see("Русский")
	if r.seen("English") {
		t.Error("a language that is not here is offered")
	}
}

func TestDownloadStoppedOrFailed(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}, slow: make(chan struct{})}
	r := textRig(t, s)
	r.press("Включить…")
	r.press("Английская расшифровка")
	r.see("Скачивается")
	r.press("Отменить")
	r.until("the tick is off", func() bool { r.u.mu.Lock(); defer r.u.mu.Unlock(); return !r.u.text.models[speech.English].tick.Value })
	s.slow, s.fail = nil, errors.New("нет связи")
	r.press("Английская расшифровка")
	r.see("нет связи")
}

// Р3: a model another program has brought is used at once.
func TestFoundModel(t *testing.T) {
	r := textRig(t, &store{here: map[speech.Lang]bool{}}, speech.English)
	r.see("English")
}

// A dictation: record, stop - its text is on the screen, and one press copies it.
func TestDictation(t *testing.T) {
	r := textRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	r.press("Русский")
	p := r.record(1500 * time.Millisecond)
	r.until("the text page", func() bool { return r.u.text.page == "text" })
	r.press("Скопировать")
	if r.copied != "Проверка связи." {
		t.Errorf("copied %q", r.copied)
	}
	b, err := os.ReadFile(strings.TrimSuffix(p, ".ogg") + " — текст (русский).txt")
	if err != nil || string(b) != "\ufeffПроверка связи.\r\n" {
		t.Errorf("%q, %v", b, err)
	}
	r.see("Язык расшифровки: русский")
	r.press("← Назад")
	r.see("Записать")
}

// Р5: the language is the person's choice: with two of them an old recording asks; «Нет» makes no text by itself.
func TestAskLanguage(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}}
	r := textRig(t, s, speech.Russian, speech.English)
	p := r.record(1500 * time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	if s.open != 0 {
		t.Fatal("a text nobody asked for")
	}
	r.press("Скрыть")
	r.press("В текст")
	r.see("На каком языке запись?")
	r.press("Отмена")
	r.press("В текст")
	r.u.mu.Lock()
	en := r.u.dlg.buttons[1]
	r.u.mu.Unlock()
	en.b.Click()
	r.frame()
	want := strings.TrimSuffix(p, ".ogg") + " — текст (английский).txt"
	r.until("the file", func() bool { _, err := os.Stat(want); return err == nil })
	r.see("Текст готов")
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), "*.part")); len(left) > 0 {
		t.Error(left)
	}
}

// The button of 23.12: erased only after a warning.
func TestErase(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}}
	r := textRig(t, s, speech.Russian)
	r.press("Настроить")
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
	r.press("Стоп")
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
