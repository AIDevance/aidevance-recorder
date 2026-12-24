package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"aidevance-recorder/speech"
)

// The owner 24.12: a text is not made by itself. Its button makes it; the tick «at once» - while the recording goes on.
func TestOnlyByButton(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}}
	r := textRig(t, s, speech.Russian)
	p := r.record(1500 * time.Millisecond)
	time.Sleep(200 * time.Millisecond)
	if r.frame(); s.open != 0 || textOf(p) != "" {
		t.Fatal("a text nobody asked for")
	}
	r.press("Расшифровать на русском")
	r.see("Проверка связи.")
	if s.open != 1 {
		t.Error("opened ", s.open)
	}
}

func TestAtOnce(t *testing.T) {
	s := &store{here: map[speech.Lang]bool{}}
	r := textRig(t, s, speech.Russian)
	kept := false
	r.u.c.SaveNow = func(on bool) { kept = on }
	r.u.c.Engine = newEngine(fake{loud: true, talk: true}, fake{})
	r.press("Расшифровывать сразу")
	if !kept {
		t.Error("the tick is not kept")
	}
	r.press("Записать")
	r.until("recording", func() bool { return r.status().On && r.idle() })
	r.see("Текст появляется по ходу записи")
	r.see("Проверка связи") // the recording is still on
	if !r.status().On {
		t.Fatal("the words came after the recording")
	}
	p := r.status().Path
	r.press("Остановить")
	r.until("the text of the whole", func() bool { return textOf(p) != "" && r.idle() })
	b, _ := os.ReadFile(textOf(p))
	if !strings.Contains(string(b), "Проверка связи") {
		t.Errorf("%q", b)
	}
	if s.open != 1 { // not made anew from the file
		t.Error("the model was opened ", s.open)
	}
	r.see("текст на русском")

	// another language meanwhile: the text is made in it, from the file
	s.here[speech.English] = true
	r.u.look()
	r.press("Записать")
	r.until("recording", func() bool { return r.status().On && r.idle() })
	p = r.status().Path
	time.Sleep(2500 * time.Millisecond)
	r.press("Английский")
	r.press("Остановить")
	r.until("in English", func() bool { return textOf(p) != "" })
	if !strings.HasSuffix(textOf(p), " — текст (английский).txt") {
		t.Error(filepath.Base(textOf(p)))
	}
}
