// Made-up recordings for the window's picture: go run ./tools/demo <folder>.
package main

import (
	"os"
	"path/filepath"
	"time"

	"aidevance-recorder/oggopus"
)

const talk = "[0:00:04] Микрофон: Коллеги, добрый день. Сегодня обсудим запуск новой программы записи встреч.\n\n" +
	"[0:00:21] Компьютер: Добрый день. Я посмотрела первую версию. Запись идёт, оба источника слышно хорошо.\n\n" +
	"[0:00:48] Микрофон: Отлично. Что осталось сделать до выпуска?\n\n" +
	"[0:01:12] Компьютер: Осталось три вещи: проверить длинную запись, посмотреть расшифровку на вашем компьютере и написать короткую инструкцию.\n\n" +
	"[0:01:55] Микрофон: Тогда так: длинную запись проверим завтра на вебинаре, инструкцию я возьму на себя. Срок — пятница.\n\n" +
	"[0:02:20] Компьютер: Договорились. Я пришлю замечания по расшифровке до четверга.\n"

func main() {
	dir := os.Args[1]
	for _, r := range []struct {
		name string
		sec  int64
		text string
	}{
		{"2026-12-24 09-30-12", 1512, ""}, {"2026-12-23 19-00-22", 7441, talk}, {"2026-12-21 08-59", 8890, talk},
		{"2026-12-18 16-05-40", 42, "Купить бумагу и позвонить в сервис.\n"}, {"2026-12-16 14-12", 2946, talk},
	} {
		p := filepath.Join(dir, "Встреча "+r.name)
		f, err := os.Create(p + ".ogg")
		if err != nil {
			panic(err)
		}
		w, err := oggopus.NewWriter(f, 1, 2, 312, "demo")
		if err != nil {
			panic(err)
		}
		n := r.sec * 48000 / 1000
		for range 1000 { // the length is what the pages say; the packets are silence
			if err := w.Packet(append([]byte{0xfc}, make([]byte, r.sec*6)[:min(r.sec*6, 1200)]...), int(n)); err != nil {
				panic(err)
			}
		}
		if err := w.Close(r.sec * 48000); err != nil {
			panic(err)
		}
		f.Close()
		if r.text != "" {
			if err := os.WriteFile(p+" — текст (русский).txt", []byte("\ufeff"+r.text), 0o644); err != nil {
				panic(err)
			}
		}
		t, _ := time.ParseInLocation("2006-01-02 15-04", r.name[:16], time.Local)
		_ = os.Chtimes(p+".ogg", t, t)
	}
}
