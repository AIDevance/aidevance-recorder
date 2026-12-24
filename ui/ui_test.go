package ui

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
	"aidevance-recorder/speech"
	"aidevance-recorder/update"
)

var t0 = time.Now()

func clock() time.Duration { return time.Since(t0) }

type fake struct {
	st   engine.State
	loud bool
	talk bool // a second of sound, a second of silence: words with pauses
}

func (f fake) Run(stop <-chan struct{}, got func(engine.Block), state func(engine.State)) {
	state(f.st)
	for {
		select {
		case <-stop:
			return
		case <-time.After(10 * time.Millisecond):
		}
		if f.loud && (!f.talk || clock()%(2*time.Second) < time.Second) {
			b := make([]float32, 480)
			for i := range b {
				b[i] = 0.2 * float32(i/60%2*2-1) // 400 Hz
			}
			got(engine.Block{At: clock() - 10*time.Millisecond, PCM: b})
		}
	}
}

// The tests press what the Russian window says; the English one has its own, in lang_test.go.
func TestMain(m *testing.M) {
	lang.Set("ru")
	os.Exit(m.Run())
}

// rig - the window without a window: its frames are laid out, its buttons are pressed where they are drawn.
const rigW, rigH = 1000, 660 // dp

// tape - a player with no sound.
type tape struct {
	path string
	at   time.Duration
	on   bool
}

func (p *tape) Play(path string, from time.Duration)        { p.path, p.at, p.on = path, from, true }
func (p *tape) Stop()                                       { p.on = false }
func (p *tape) State() (string, time.Duration, bool, error) { return p.path, p.at, p.on, nil }

type rig struct {
	tape   tape
	dir    string // kept
	pick   string // what the person picks in the system's window
	binned []string
	shared [3]string // title, words, file
	pasted string    // a file copied for a chat
	window string    // the language kept
	t      *testing.T
	u      *UI
	r      input.Router
	ops    op.Ops
	saved  [2]bool
	opened []string
	on     bool
	shut   bool
	dp     int         // pixels a dp
	size   image.Point // dp
	lang   speech.Lang
	langs  map[speech.Lang]bool
	copied string
}

// tempDir - a folder of the test's own. T.TempDir's one is removed at the first try only, and a new file may still be held for
// a moment: by an antivirus, or by the window that has just read it.
func tempDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("", "recorder-ui-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		err := os.RemoveAll(d)
		for i := 0; err != nil && i < 100; i++ {
			time.Sleep(50 * time.Millisecond)
			err = os.RemoveAll(d)
		}
		if err != nil {
			t.Error("somebody holds the folder: ", err)
		}
	})
	return d
}

func newEngine(mic, pc engine.Source) *engine.Engine { return engine.New(clock, mic, pc) }

func newRig(t *testing.T, mic, pc fake, tm, tc bool) *rig {
	r := &rig{t: t, dp: 1, size: image.Pt(rigW, rigH)}
	r.u = New(Config{Engine: engine.New(clock, mic, pc), Folder: filepath.Join(tempDir(t), "Записи"), Mic: tm, Computer: tc,
		Save: func(a, b bool) { r.saved = [2]bool{a, b} }, Open: func(p string) error { r.opened = append(r.opened, p); return nil },
		Recording: func(on bool) { r.on = on }, Player: &r.tape, Usual: filepath.Join(tempDir(t), "Обычная"),
		SaveFolder: func(d string) { r.dir = d }, PickFolder: func(string) (string, error) { return r.pick, nil },
		Share:    func(title, words, path string) error { r.shared = [3]string{title, words, path}; return nil },
		CopyFile: func(p string) error { r.pasted = p; return nil }, SaveLang: func(l string) { r.window = l },
		Recycle: func(ps ...string) error {
			for _, p := range ps {
				err := os.Remove(p)
				for i := 0; err != nil && i < 50; i++ { // an antivirus looks into a new file
					time.Sleep(50 * time.Millisecond)
					err = os.Remove(p)
				}
				if err != nil {
					return err
				}
			}
			r.binned = append(r.binned, ps...)
			return nil
		}})
	r.u.redraw, r.u.shut = func() {}, func() { r.shut = true }
	t.Cleanup(func() { r.u.c.Engine.Stop() })
	return r
}

func (r *rig) frame() {
	r.ops.Reset()
	gtx := layout.Context{Ops: &r.ops, Metric: unit.Metric{PxPerDp: float32(r.dp), PxPerSp: float32(r.dp)}, Now: time.Now(), Source: r.r.Source(),
		Constraints: layout.Exact(r.size.Mul(r.dp))}
	r.u.update(gtx, r.u.c.Engine.Status())
	r.u.frame(gtx, r.u.c.Engine.Status())
	r.r.Frame(&r.ops)
}

// at - the place of what carries the words, and whether it is drawn at all.
func (r *rig) at(words string) (f32.Point, bool) {
	r.frame() // what may be pressed is told to the router by a frame, and heard from the next one
	r.frame()
	all := r.r.AppendSemantics(nil)
	i := slices.IndexFunc(all, func(n input.SemanticNode) bool { return n.Desc.Label == words || n.Desc.Description == words })
	for k, n := range all {
		if k == i || i < 0 && (strings.Contains(n.Desc.Label, words) || strings.Contains(n.Desc.Description, words)) {
			b := n.Desc.Bounds.Min.Add(image.Pt(6, 6).Mul(r.dp)) // the bounds of words reach to the edge of their room
			return f32.Pt(float32(b.X), float32(b.Y)), true
		}
	}
	return f32.Point{}, false
}

func (r *rig) press(words string) { r.t.Helper(); r.click(words, pointer.ButtonPrimary) }

// answer the question in the window with its n-th button: the same words may stand in the panel.
func (r *rig) answer(n int, name string) {
	r.t.Helper()
	r.see(name)
	r.u.mu.Lock()
	b := r.u.dlg.buttons[n]
	r.u.mu.Unlock()
	if b.name != name {
		r.t.Fatalf("the answer is «%s», not «%s»", b.name, name)
	}
	b.b.Click()
	r.frame()
	r.frame()
}

func (r *rig) click(words string, button pointer.Buttons) {
	r.t.Helper()
	p, ok := r.at(words)
	if !ok {
		r.t.Fatalf("«%s» is not in the window", words)
	}
	for _, k := range []pointer.Kind{pointer.Press, pointer.Release} {
		r.r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: button, Position: p})
	}
	r.frame()
	r.frame()
}

func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	for range 500 {
		r.frame()
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.u.mu.Lock()
	defer r.u.mu.Unlock()
	r.t.Fatalf("never: %s; said %q, busy %v, a question %v", what, r.u.note, r.u.busy, r.u.dlg != nil)
}

func (r *rig) status() engine.Status { return r.u.c.Engine.Status() }

func (r *rig) idle() bool {
	r.u.mu.Lock()
	defer r.u.mu.Unlock()
	return !r.u.busy
}

// The whole way of a recording by the buttons: start, pause, go on, stop, the row in the list.
func TestRecordByButtons(t *testing.T) {
	r := newRig(t, fake{loud: true}, fake{loud: true}, true, true)
	r.press("Записать")
	r.until("recording", func() bool { return r.status().On && r.idle() })
	if !r.on {
		t.Error("the system was not told of the recording")
	}
	r.press("Микрофон")
	if !r.u.tick[0].Value {
		t.Error("a tick changed while recording")
	}
	time.Sleep(500 * time.Millisecond)
	r.press("Пауза")
	r.until("paused", func() bool { return r.status().Paused && r.idle() })
	r.press("Продолжить")
	r.until("going on", func() bool { return !r.status().Paused && r.idle() })
	time.Sleep(500 * time.Millisecond)
	path := r.status().Path
	r.press("Остановить")
	r.until("stopped", func() bool { return !r.status().On && r.idle() })
	if r.on {
		t.Error("the system was not told of the end")
	}
	r.see("Сегодня, ")
	r.press("Прослушать")
	if r.tape.path != path || !r.tape.on || r.tape.at != 0 {
		t.Errorf("played %+v, want %q", r.tape, path)
	}
	r.press("Приостановить звук")
	if r.tape.on {
		t.Error("it plays on")
	}
	r.press("В проигрывателе")
	if len(r.opened) != 1 || r.opened[0] != path {
		t.Errorf("opened %q, want %q", r.opened, path)
	}
	r.press("Меню")
	r.press("Сайт AIDevance")
	if len(r.opened) != 2 || r.opened[1] != Site() {
		t.Errorf("the site: %q", r.opened)
	}
}

// Л1, Л2: no tick - no recording; the ticks are remembered.
func TestTicks(t *testing.T) {
	r := newRig(t, fake{}, fake{}, true, false)
	r.press("Микрофон")
	if r.saved != [2]bool{false, false} || r.u.c.Engine.Look(engine.Mic).On {
		t.Error("the tick was not taken off")
	}
	r.press("Записать")
	time.Sleep(100 * time.Millisecond)
	if r.status().On {
		t.Error("a recording of nothing began")
	}
	r.press("Звук компьютера")
	if r.saved != [2]bool{false, true} || !r.u.c.Engine.Look(engine.Computer).On {
		t.Error("the tick was not put")
	}
}

// Л4: a window that is not the active one leaves the microphone alone; a recording does not.
func TestListensInFront(t *testing.T) {
	r := newRig(t, fake{loud: true}, fake{}, true, false)
	on := func() bool { return r.u.c.Engine.Look(engine.Mic).On }
	r.frame()
	if !on() {
		t.Fatal("not listened to in front")
	}
	r.press("Записать")
	r.until("recording", func() bool { return r.status().On && r.idle() })
	r.u.front.Store(false)
	r.u.left = time.Now().Add(-time.Minute)
	r.frame()
	if !on() {
		t.Fatal("a recording lost its microphone")
	}
	if r.u.calm.Load() {
		t.Error("the clock of a recording stands still behind other windows")
	}
	r.press("Остановить")
	r.until("stopped", func() bool { return !r.status().On && r.idle() })
	if r.frame(); on() {
		t.Error("listened to behind other windows")
	}
	if !r.u.calm.Load() {
		t.Error("drawn ten times a second for nothing")
	}
}

// Л11: closing while recording asks; «go on» goes on, «stop and close» saves and closes.
func TestCloseAsks(t *testing.T) {
	r := newRig(t, fake{loud: true}, fake{}, true, false)
	if !r.u.MayClose() {
		t.Error("an idle window must close")
	}
	r.press("Записать")
	r.until("recording", func() bool { return r.status().On && r.idle() })
	if r.u.MayClose() {
		t.Fatal("closed while recording")
	}
	r.press("Продолжить запись")
	if _, ok := r.at("Остановить и закрыть"); ok || !r.status().On {
		t.Error("«go on» did not go on")
	}
	path := r.status().Path
	r.u.MayClose()
	r.press("Остановить и закрыть")
	r.until("closed", func() bool { return r.shut })
	if st, err := os.Stat(path); err != nil || st.Size() == 0 || !r.u.MayClose() {
		t.Errorf("not saved: %v", err)
	}
}

// Л5: a silent source is said in words.
func TestWords(t *testing.T) {
	denied := errors.New("denied")
	u := &UI{c: Config{Denied: denied}}
	on := func(i engine.Info) engine.Info { i.On = true; return i }
	for _, c := range []struct {
		k    engine.Kind
		i    engine.Info
		want string
	}{
		{engine.Mic, engine.Info{}, "Не записывается"},
		{engine.Mic, on(engine.Info{State: engine.State{Err: denied}}), "Нет доступа"},
		{engine.Mic, on(engine.Info{State: engine.State{Muted: true}, Heard: true}), "выключен в Windows"},
		{engine.Mic, on(engine.Info{Heard: true, Silent: time.Minute}), "Тихо"},
		{engine.Mic, on(engine.Info{Heard: true, Silent: time.Minute, Dead: time.Minute}), "не даёт звука"},
		{engine.Mic, on(engine.Info{Heard: true}), "Звук есть"},
		{engine.Computer, on(engine.Info{}), "ничего не играет"},
		{engine.Computer, on(engine.Info{Heard: true}), "Звук есть"},
	} {
		if s, _ := u.words(c.k, c.i); !strings.Contains(s, c.want) {
			t.Errorf("%v %+v: %q", c.k, c.i, s)
		}
	}
}

// Pictures of the window for a look (RECORDER_SHOT=folder), drawn off the screen.
func TestPicture(t *testing.T) {
	dir := os.Getenv("RECORDER_SHOT")
	if dir == "" {
		t.Skip("RECORDER_SHOT is not set")
	}
	r := newRig(t, fake{st: engine.State{Device: "Набор микрофонов (Realtek(R) Audio)"}, loud: true},
		fake{st: engine.State{Device: "Динамики (Realtek(R) Audio)"}, loud: true}, true, true)
	for _, f := range []string{"segoeui.ttf", "seguisb.ttf"} {
		if b, err := os.ReadFile(filepath.Join(os.Getenv("WINDIR"), "Fonts", f)); err == nil {
			r.u.c.Fonts = append(r.u.c.Fonts, b)
		}
	}
	r.u.th.Shaper = shaper(r.u.c.Fonts)
	r.u.c.Version = "0.4.0"
	w, err := headless.NewWindow(rigW*2, rigH*2)
	if err != nil {
		t.Skip("no GPU here: ", err)
	}
	defer w.Release()
	r.dp = 2
	shot := func(name string) {
		r.frame()
		r.frame()
		if err := w.Frame(&r.ops); err != nil {
			t.Fatal(err)
		}
		m := image.NewRGBA(image.Rect(0, 0, rigW*2, rigH*2))
		if err := w.Screenshot(m); err != nil {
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
	time.Sleep(300 * time.Millisecond)
	shot("ready.png")
	first := r.u.c
	r.u.c.Speech = &store{here: map[speech.Lang]bool{}}
	r.u.text = newTextState(r.u.c)
	shot("new.png")
	r.u.c = first
	r.u.text = newTextState(r.u.c)
	r.press("Записать")
	r.until("recording", func() bool { return r.status().On && r.idle() })
	time.Sleep(1200 * time.Millisecond)
	shot("recording.png")
	r.u.MayClose()
	shot("closing.png")
	r.press("Продолжить запись")
	r.press("Остановить")
	r.until("stopped", func() bool { return !r.status().On && r.idle() })
	r.u.scan()
	shot("saved.png")
	s := &store{here: map[speech.Lang]bool{speech.Russian: true}, slow: make(chan struct{})}
	r.u.c.Speech, r.u.c.SaveText = s, func(speech.Lang, map[speech.Lang]bool) {}
	r.u.c.Langs = map[speech.Lang]bool{speech.Russian: true}
	r.u.text = newTextState(r.u.c)
	r.press("Скрыть")
	r.press("Расшифровывать сразу")
	n := &news{auto: true, s: update.State{Phase: update.Available, Release: update.Release{Version: "0.4.1", RU: "Стало лучше."}}}
	r.u.c.Updates, r.u.c.SaveAuto, r.u.auto.Value = n, func(bool) {}, true
	r.press("Меню")
	shot("menu.png")
	r.press("Настройки")
	r.press("Английская расшифровка")
	shot("settings.png")
	r.press("Меню")
	r.press("Обновить до 0.4.1")
	n.s.Phase = update.Available
	shot("updates.png")
	r.u.c.Updates = nil
	r.press("← Назад")
	r.u.toText(r.u.files[0].path, speech.Russian, false, nil)
	r.see("в текст…")
	shot("text-main.png")
	close(s.slow)
	r.until("no work", func() bool { r.u.mu.Lock(); defer r.u.mu.Unlock(); return len(r.u.text.jobs) == 0 })
	if d := os.Getenv("RECORDER_SHOT_DIR"); d != "" { // recordings and texts made up for the picture
		r.press("Скрыть")
		r.u.setFolder(d)
		r.press("Скрыть")
		r.see("Вчера, 19:00")
		r.press("Вчера, 19:00")
		r.see("Осталось три вещи")
		r.tape = tape{path: r.u.sel, at: 72 * time.Second}
		shot("text.png")
		r.click("Запись Встреча 2026-12-23 19-00-22", pointer.ButtonSecondary)
		shot("right.png")
		r.press("Удалить…")
		shot("delete.png")
		r.press("Отмена")
		r.press("Расшифровать заново")
		shot("again.png")
		r.press("Отмена")
		r.press("Сегодня, 09:30")
		r.see("Расшифровать на английском")
		shot("choose.png")
	}
	if d := os.Getenv("RECORDER_SHOT_DIR_EN"); d != "" {
		lang.Set("en")
		defer lang.Set("ru")
		s.mu.Lock()
		s.here[speech.English] = true
		s.mu.Unlock()
		r.u.c.Langs = map[speech.Lang]bool{speech.Russian: true, speech.English: true}
		r.u.text = newTextState(r.u.c)
		r.press("English")
		r.u.setFolder(d)
		r.press("Hide")
		r.until("the English folder", func() bool { // the same days are in the Russian one
			r.u.mu.Lock()
			defer r.u.mu.Unlock()
			return len(r.u.files) > 0 && strings.HasPrefix(filepath.Base(r.u.files[0].path), "Meeting")
		})
		r.see("Yesterday, 19:00")
		r.press("Yesterday, 19:00")
		r.see("Three things")
		r.tape = tape{path: r.u.sel, at: 72 * time.Second}
		shot("text-en.png")
		r.press("Menu")
		shot("menu-en.png")
		r.press("Settings")
		shot("settings-en.png")
	}
}
