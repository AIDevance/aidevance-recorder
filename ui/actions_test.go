package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/pointer"

	"aidevance-recorder/speech"
)

// shelf - three recordings: the newest has a short text, the next a long one, the last a text made elsewhere.
func shelf(t *testing.T, r *rig) (paths, texts []string) {
	t.Helper()
	dir := r.u.where()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(name, s string, at time.Time) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	at := time.Date(2020, 12, 18, 9, 0, 0, 0, time.Local)
	paths = []string{put("Встреча 2020-12-18 09-00-00.ogg", "a", at), put("Meeting 2020-12-17 09-00-00.ogg", "b", at.AddDate(0, 0, -1)),
		put("Встреча 2020-12-16 09-00-00.ogg", "c", at.AddDate(0, 0, -2))}
	texts = []string{put("Встреча 2020-12-18 09-00-00 — текст (русский).txt", "\ufeffКоротко.\r\n", at),
		put("Meeting 2020-12-17 09-00-00 — text (Russian).txt", "\ufeff"+strings.Repeat("Длинно. ", 1000), at),
		put("Встреча 2020-12-16 09-00-00 — расшифровка.md", "Чужое.", at)}
	r.u.scan()
	return
}

// The right button on a recording: its text or its sound is shared, or copied for a chat.
func TestShare(t *testing.T) {
	r := textRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	paths, texts := shelf(t, r)
	menu := func(row string) { t.Helper(); r.click("Запись "+row, pointer.ButtonSecondary) }
	got := func(title, words, path string) {
		t.Helper()
		r.until("shared", func() bool { return r.shared[0] != "" })
		if r.shared != [3]string{title, words, path} {
			t.Errorf("shared %q", r.shared)
		}
		r.shared = [3]string{}
	}
	menu("Встреча 2020-12-18 09-00-00")
	r.press("Поделиться текстом…")
	got("Запись: 18 декабря 2020, 09:00", "Коротко.", "")
	menu("Meeting 2020-12-17 09-00-00")
	r.press("Поделиться текстом…")
	got("Запись: 17 декабря 2020, 09:00", "", texts[1]) // too long for a message
	menu("Meeting 2020-12-17 09-00-00")
	r.press("Поделиться аудиозаписью…")
	got("Запись: 17 декабря 2020, 09:00", "", paths[1])
	if r.u.sel != paths[0] {
		t.Error("the right button chose the recording")
	}
	menu("Встреча 2020-12-16 09-00-00")
	r.press("Скопировать аудиозапись для чата")
	if r.pasted != paths[2] {
		t.Errorf("copied %q", r.pasted)
	}
	r.see("нажмите Ctrl+V")
	r.press("Поделиться") // the button over the recording that is shown
	r.press("Поделиться аудиозаписью…")
	got("Запись: 18 декабря 2020, 09:00", "", paths[0])
	menu("Встреча 2020-12-16 09-00-00")
	r.see("Удалить…")
	r.click("Встречи", pointer.ButtonPrimary) // anywhere else: the menu closes
	if r.seen("Удалить…") {
		t.Error("the menu stays")
	}
}

// A recording is deleted only by a yes; its text goes with it, a text made elsewhere does not; the next one is shown.
func TestDelete(t *testing.T) {
	r := textRig(t, &store{here: map[speech.Lang]bool{}}, speech.Russian)
	paths, texts := shelf(t, r)
	r.press("17 декабря 2020, 09:00")
	r.press("Удалить")
	r.see("Удалить эту запись?")
	r.see("Запись и её текст уйдут в корзину")
	r.press("Отмена")
	if r.seen("Удалить эту запись?") || len(r.binned) != 0 {
		t.Fatal("deleted without a yes")
	}
	r.tape = tape{path: paths[1], on: true} // it is being listened to
	r.press("Удалить")
	r.press("Да, удалить")
	r.until("deleted", func() bool { return r.idle() && len(r.binned) > 0 })
	if !slices.Equal(r.binned, []string{paths[1], texts[1]}) {
		t.Errorf("to the bin: %q", r.binned)
	}
	if r.tape.on {
		t.Error("it plays on")
	}
	r.see("В корзине: 17 декабря 2020, 09:00")
	if r.u.sel != paths[2] || len(r.u.files) != 2 {
		t.Errorf("shown %q of %d", r.u.sel, len(r.u.files))
	}
	r.click("Запись Встреча 2020-12-16 09-00-00", pointer.ButtonSecondary)
	r.press("Удалить…")
	r.see("расшифровка.md» останется")
	r.binned = nil
	r.press("Да, удалить")
	r.until("deleted", func() bool { return r.idle() && len(r.binned) > 0 })
	if _, err := os.Stat(texts[2]); err != nil || r.u.sel != paths[0] {
		t.Errorf("%v, shown %q", err, r.u.sel)
	}
	r.u.c.Recycle = func(...string) error { return errors.New("занят") }
	r.press("Удалить")
	r.press("Да, удалить")
	r.see("Не удалено: занят")
	if _, err := os.Stat(paths[0]); err != nil || len(r.u.files) != 1 {
		t.Error("a failure lost it from the list")
	}
}

// Deleted in the middle of its text: the work stops first.
func TestDeleteWhileText(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}, slow: make(chan struct{})}
	r := textRig(t, s, speech.Russian)
	r.press("Расшифровывать сразу")
	p := r.record(1500 * time.Millisecond)
	r.see("в текст…")
	bin := r.u.c.Recycle
	r.u.c.Recycle = func(ps ...string) error {
		if r.u.mu.Lock(); len(r.u.text.jobs) != 0 {
			t.Error("deleted under the work")
		}
		r.u.mu.Unlock()
		return bin(ps...)
	}
	r.press("Удалить")
	r.press("Да, удалить")
	close(s.slow)
	r.until("deleted", func() bool { return r.idle() && len(r.binned) > 0 })
	if textOf(p) != "" || r.u.Busy() {
		t.Error("the work goes on")
	}
}
