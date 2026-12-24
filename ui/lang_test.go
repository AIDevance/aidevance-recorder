package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
	"aidevance-recorder/speech"
)

// The window begins in English; «Language: Русский» in «⋮» makes it Russian, and it is kept; the settings have it too.
func TestLanguage(t *testing.T) {
	lang.Set("en")
	t.Cleanup(func() { lang.Set("ru") })
	r := textRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	for _, s := range []string{"Meetings", "Microphone", "Computer sound", "Record", "No recordings yet"} {
		r.see(s)
	}
	r.press("Transcribe at once") // the speech of a recording has nothing to do with the language of the window
	p := r.record(1500 * time.Millisecond)
	if n := filepath.Base(p); !strings.HasPrefix(n, "Meeting 20") {
		t.Error(n)
	}
	r.see("Today, ")
	r.see("Проверка связи.")
	want := strings.TrimSuffix(p, ".ogg") + " — text (Russian).txt"
	if _, err := os.Stat(want); err != nil {
		t.Error(err)
	}
	r.press("Menu")
	r.press("Language: Русский")
	r.see("Встречи")
	r.see("Сегодня, ")
	r.see("язык: русский") // the text made by the English window is found by the Russian one
	if r.window != "ru" || lang.Now() != "ru" {
		t.Errorf("kept %q", r.window)
	}
	r.press("Расшифровать заново") // the same text by its Russian name: one file, not two
	r.see("Сейчас текст на русском")
	r.answer(0, "Русский")
	r.until("again", func() bool {
		l := textsOf(p)
		return len(l) == 1 && strings.HasSuffix(l[0], " — текст (русский).txt")
	})
	r.press("Меню")
	r.press("Настройки")
	r.press("English")
	r.see("Recordings folder")
	if r.window != "en" {
		t.Errorf("kept %q", r.window)
	}
	now := time.Date(2026, 12, 24, 11, 0, 0, 0, time.Local)
	for name, want := range map[string]string{"Meeting 2026-12-24 10-18-33": "Today, 10:18", "Встреча 2026-12-23 19-00-22": "Yesterday, 19:00",
		"Встреча 2025-01-02 03-04-05": "2 January 2025, 03:04", "Planning": "Planning"} {
		if s := titleOf(name, now); s != want {
			t.Errorf("%s: %s", name, s)
		}
	}
}

// Started in the tray there is no window: what the tray asks for is done at once, and the program closes; shown, it is as any.
func TestHidden(t *testing.T) {
	begin := func() (*UI, chan struct{}) {
		u := New(Config{Hidden: true, Engine: engine.New(clock, fake{}, fake{})})
		ended := make(chan struct{})
		go func() { u.Run(); close(ended) }()
		return u, ended
	}
	u, ended := begin()
	done := false
	u.later(func() { done = true })
	if !done || u.wasShown() || u.front.Load() {
		t.Error("it waits for a window that is not there")
	}
	select {
	case <-ended:
		t.Fatal("closed by itself")
	case <-time.After(50 * time.Millisecond):
	}
	u.Quit()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("does not close")
	}
	if u = New(Config{Engine: engine.New(clock, fake{}, fake{})}); !u.wasShown() {
		t.Error("an ordinary start has no window")
	}
}
