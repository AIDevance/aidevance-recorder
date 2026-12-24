package ui

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
	"aidevance-recorder/speech"
	"aidevance-recorder/update"
)

// phoneRig - the window as a phone has it: narrow, a finger, only the microphone.
func phoneRig(t *testing.T, s *store, on ...speech.Lang) *rig {
	r := newRig(t, fake{loud: true}, fake{}, true, false)
	r.size = image.Pt(360, 740)
	for _, l := range on {
		s.here[l] = true
	}
	r.u.c.Phone, r.u.c.Allow, r.u.c.Speech, r.u.c.Langs, r.u.c.CopyFile = true, func() {}, s, map[speech.Lang]bool{}, nil
	r.u.c.SaveText = func(l speech.Lang, on map[speech.Lang]bool) { r.lang, r.langs = l, on }
	r.u.c.Copy = func(s string) error { r.copied = s; return nil }
	r.u.text = newTextState(r.u.c)
	return r
}

// touch with a finger, for so long.
func (r *rig) touch(words string, long time.Duration) {
	r.t.Helper()
	p, ok := r.at(words)
	if !ok {
		r.t.Fatalf("«%s» is not in the window", words)
	}
	r.r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, Position: p})
	r.frame()
	for end := time.Now().Add(long); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		r.frame()
	}
	r.r.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, Position: p})
	r.frame()
	r.frame()
}

func (r *rig) goBack() {
	r.r.Queue(key.Event{Name: key.NameBack, State: key.Press})
	r.frame()
	r.frame()
}

// One page at a time: the list; the recording that was stopped or touched; back by the arrow or the phone's key. A finger
// held on a recording opens its menu, and not the recording.
func TestPhone(t *testing.T) {
	r := phoneRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	r.see("Что записывать")
	if r.seen("Звук компьютера") || !r.seen("Звук телефона") {
		t.Error("the second source is the phone's own sound")
	}
	r.touch("Расшифровывать сразу", 0)
	r.record(1200 * time.Millisecond)
	r.see("Проверка связи.") // at once, with no choosing
	r.see("текст на русском")
	if r.seen("Что записывать") || r.seen("В проигрывателе") {
		t.Error("two pages at once")
	}
	r.touch("Назад к списку", 0)
	r.see("Что записывать")
	if r.seen("Проверка связи.") {
		t.Error("the recording is still there")
	}
	r.touch("Сегодня, ", 0)
	r.see("Проверка связи.")
	r.goBack()
	r.see("Что записывать")
	r.touch("Сегодня, ", 700*time.Millisecond)
	r.see("Поделиться текстом…")
	if r.seen("Проверка связи.") {
		t.Error("held, it was opened too")
	}
	r.goBack()
	if r.seen("Поделиться текстом…") {
		t.Error("the menu stays")
	}
	r.touch("Меню", 0)
	r.touch("Настройки", 0)
	r.see("Русская расшифровка")
	r.goBack()
	r.see("Что записывать")

	r.touch("Сегодня, ", 0)
	r.touch("Удалить", 0)
	r.see("удалятся насовсем")
	r.goBack()
	if r.seen("удалятся насовсем") || !r.seen("Проверка связи.") {
		t.Error("«back» is not «no»")
	}
	r.touch("Удалить", 0)
	r.touch("Да, удалить", 0)
	r.until("deleted", func() bool { return len(r.binned) == 2 })
	r.see("Пока нет ни одной записи")
}

// The buttons of the notification: with no window they do their work all the same.
func TestPhoneNotification(t *testing.T) {
	r := phoneRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	r.touch("Расшифровывать сразу", 0)
	r.touch("Записать", 0)
	r.until("recording", func() bool { return r.status().On && r.idle() })
	r.u.PressPause()
	wait := func(what string, ok func() bool) {
		t.Helper()
		for range 300 {
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("never: %s; said «%s»", what, r.u.note)
	}
	wait("paused", func() bool { return r.status().Paused && r.idle() })
	r.u.PressPause()
	wait("on again", func() bool { return !r.status().Paused && r.idle() })
	time.Sleep(1200 * time.Millisecond) // a word is not shorter
	r.u.PressStop()
	wait("stopped", func() bool { return !r.status().On && r.idle() })
	wait("its text", func() bool { // and no frame was drawn since
		t, _ := filepath.Glob(filepath.Join(r.u.where(), "*.txt"))
		return len(t) == 1
	})
	r.see("Назад к списку")
}

// Pictures of the phone's window: RECORDER_SHOT=folder RECORDER_SHOT_DIR=recordings made up for it.
func TestPicturePhone(t *testing.T) {
	dir, demo := os.Getenv("RECORDER_SHOT"), os.Getenv("RECORDER_SHOT_DIR")
	if dir == "" || demo == "" {
		t.Skip("RECORDER_SHOT is not set")
	}
	const w, h, k = 360, 740, 3
	s := &store{here: map[speech.Lang]bool{}}
	r := phoneRig(t, s, speech.Russian)
	r.u.c.Version = "0.4.0"
	win, err := headless.NewWindow(w*k, h*k)
	if err != nil {
		t.Skip("no GPU here: ", err)
	}
	defer win.Release()
	r.dp = k
	shot := func(name string) {
		r.frame()
		r.frame()
		if err := win.Frame(&r.ops); err != nil {
			t.Fatal(err)
		}
		m := image.NewRGBA(image.Rect(0, 0, w*k, h*k))
		if err := win.Screenshot(m); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, m); err != nil {
			t.Fatal(err)
		}
	}
	lang.Set("ru")
	r.u.setFolder(demo)
	r.touch("Скрыть", 0)
	r.touch("Расшифровывать сразу", 0)
	r.see("Вчера, ")
	shot("phone-list.png")
	r.touch("Вчера, ", 0)
	r.see("текст на русском")
	r.goBack()
	r.touch("18 декабря", 0)
	time.Sleep(300 * time.Millisecond)
	shot("phone-text.png")
	r.goBack()
	r.touch("Сегодня, 09:30", 0)
	r.see("Расшифровать на русском")
	shot("phone-notext.png")
	r.goBack()
	r.touch("Меню", 0)
	r.touch("Настройки", 0)
	shot("phone-settings.png")
}

// The phone's sound: Android is asked before every recording, not before it is wanted; a «no» is said, and nothing begins.
func TestPhoneSound(t *testing.T) {
	r := phoneRig(t, &store{here: map[speech.Lang]bool{}})
	asked, answer := 0, errors.New("не разрешили")
	r.u.c.Grant = func() error { asked++; return answer }
	r.touch("Звук телефона", 0)
	time.Sleep(100 * time.Millisecond)
	r.see("Перед записью Android спросит разрешение")
	if asked > 0 || r.u.c.Engine.Look(engine.Computer).On {
		t.Error("asked before a recording")
	}
	r.touch("Записать", 0)
	r.see("Запись не началась: не разрешили")
	if r.status().On || asked != 1 {
		t.Fatal("began without leave, or was not asked: ", asked)
	}
	answer = nil
	r.touch("Записать", 0)
	r.until("recording", func() bool { return r.status().On && r.idle() })
	if !r.u.c.Engine.Look(engine.Computer).On || asked != 2 {
		t.Error("the phone's sound is not in the recording; asked ", asked)
	}
	r.touch("Остановить", 0)
	r.until("silent again", func() bool { return !r.status().On && r.idle() && !r.u.c.Engine.Look(engine.Computer).On })
}

// From the tray, or a phone's shade: the recording begins with the window closed, and nothing stays open after it.
func TestRecordWithoutWindow(t *testing.T) {
	r := newRig(t, fake{loud: true}, fake{loud: true}, true, true)
	r.u.front.Store(false)
	wait := func(what string, ok func() bool) {
		t.Helper()
		for range 300 {
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("never: %s; said «%s»", what, r.u.note)
	}
	r.u.PressRecord()
	wait("recording", func() bool { return r.status().On && r.idle() })
	r.u.PressStop()
	wait("stopped", func() bool { return !r.status().On && r.idle() })
	for _, k := range []engine.Kind{engine.Mic, engine.Computer} {
		if r.u.c.Engine.Look(k).On {
			t.Error("a source is still open: ", k)
		}
	}
}

// The update is there on a phone as on a computer (the owner 24.12): in «⋮», a line with a button, a card in the settings.
func TestPhoneUpdate(t *testing.T) {
	r := phoneRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	n := &news{auto: true}
	r.u.c.Updates, r.u.c.SaveAuto, r.u.auto.Value = n, func(bool) {}, true
	r.touch("Меню", 0)
	r.touch("Проверить обновления", 0)
	r.until("asked", func() bool { return n.asked == 1 })
	r.see("Обновлять автоматически")
	r.see("по мобильной сети — кнопкой")
	if r.seen("←") {
		t.Error("the phone's font has no arrow")
	}
	n.s = update.State{Phase: update.Ready, Release: update.Release{Version: "0.9.0", RU: "Стало лучше."}}
	r.see("Поставить сейчас")
	r.touch("Назад к списку", 0)
	r.see("Версия 0.9.0 готова")
	r.touch("Поставить", 0)
	r.until("asked again", func() bool { return n.asked == 2 })
}

// A finger held on a paragraph copies it alone; a short touch does nothing. The folder is opened from «⋮» as on a computer.
func TestPhoneParagraph(t *testing.T) {
	r := phoneRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	opened := ""
	r.u.c.Open = func(p string) error { opened = p; return nil }
	dir := r.u.where()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for n, s := range map[string]string{".ogg": "", " — текст (русский).txt": "\ufeff[0:00:05] Микрофон: Первый абзац.\r\n\r\n[0:01:10] Телефон: Второй абзац.\r\n"} {
		if err := os.WriteFile(filepath.Join(dir, "Встреча 2026-12-16 14-12-00"+n), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.u.scan()
	r.touch("16 декабря, 14:12", 0)
	r.see("Второй абзац.")
	r.touch("Второй абзац.", 0)
	if r.seen("Скопировать этот абзац") {
		t.Fatal("a short touch opened the menu")
	}
	r.touch("Второй абзац.", 700*time.Millisecond)
	r.touch("Скопировать этот абзац", 0)
	if r.copied != "Второй абзац." {
		t.Errorf("copied %q", r.copied)
	}
	r.touch("Скопировать текст", 0)
	r.see("Скопировано")
	if r.seen("✓") {
		t.Error("the phone's font has no tick")
	}
	r.tape.on = false // the short touch may have been on the time
	r.touch("Слушать с 0:01:10", 700*time.Millisecond)
	if !r.seen("Скопировать этот абзац") {
		t.Error("a finger held on the time: no menu")
	}
	if r.tape.on {
		t.Error("a finger held on the time played the sound")
	}
	r.goBack()
	r.goBack()
	r.touch("Меню", 0)
	r.touch("Открыть папку с записями", 0)
	if opened != dir {
		t.Errorf("opened %q", opened)
	}
}
