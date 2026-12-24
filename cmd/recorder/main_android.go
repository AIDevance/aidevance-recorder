// AIDevance Recorder on a phone (LOGIC §5): the same recording, texts and window as on a computer, over Android's microphone;
// what goes on with the screen off is kept by the service of droid.
package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/io/event"

	"aidevance-recorder/droid"
	"aidevance-recorder/engine"
	"aidevance-recorder/lang"
	"aidevance-recorder/mic"
	"aidevance-recorder/play"
	"aidevance-recorder/speech"
	"aidevance-recorder/transcribe"
	"aidevance-recorder/ui"
	"aidevance-recorder/update"
)

var releases = update.Releases // a trial build looks elsewhere (RELEASES of droid/build-apk.sh)

func main() {
	dir, err := app.DataDir()
	if err != nil {
		panic(err)
	}
	time.Local = droid.Zone()
	crashFile(dir)
	set := readSettings(dir)
	lang.Set(set.Window)
	droid.Words(set.Window)
	transcribe.Phone = true
	save := keeper(dir, &set)
	folder := filepath.Join(droid.Documents(), ui.Title)
	_ = os.MkdirAll(folder, 0o755) // a failure is told of when a recording begins
	var fonts [][]byte
	if b, err := os.ReadFile("/system/fonts/Roboto-Regular.ttf"); err == nil {
		fonts = append(fonts, b)
	}
	store := speech.In(dir)
	go store.Sweep()
	var u *ui.UI
	asked := false // the system's question about the microphone was shown since the start
	allow := func() {
		if asked && !droid.MicAllowed() { // refused: now only the system's page of the program gives it
			_ = droid.OpenAppSettings()
			return
		}
		asked = true
		_ = droid.AskStart()
	}
	upd := &update.Updater{URL: releases, Version: version, Dir: filepath.Join(dir, "update"), Client: speech.Client, First: 10 * time.Second,
		List: "latest-android.json", Ext: ".apk", Paid: droid.Mobile,
		Quiet: func(asked bool) bool { return !u.Busy() && (asked || !u.InFront()) }, Changed: func() { u.Redraw() }}
	upd.Install = func(path string) error { return droid.Install(path, upd.State().Release.Version, u.InFront()) }
	upd.SetAuto(!set.Manual)
	work := make(chan struct{}, 1)
	u = ui.New(ui.Config{
		Phone: true, Allow: allow,
		Engine: engine.New(mic.Clock, mic.Microphone(droid.MicAllowed), droid.Sound()), Version: version, Folder: folder,
		Mic: set.Mic, Computer: set.Phone, Denied: mic.ErrDenied, Fonts: fonts,
		Save: func(m, phone bool) { save(func() { set.Mic, set.Phone = m, phone }) },
		Grant: func() error {
			title := lang.T("The recording is about to begin", "Запись начинается")
			err := droid.GrantSound(title)
			if err == nil {
				granted.Store(time.Now().UnixNano())
			}
			return err
		},
		Usual: folder, SaveFolder: func(string) {},
		FolderName: func(p string) string { return lang.T("Documents / ", "Документы / ") + filepath.Base(p) },
		Player:     &play.Player{}, Tell: func(s string) { _ = droid.Tell(s) },
		Updates: upd, SaveAuto: func(on bool) { save(func() { set.Manual = !on }) },
		Copy: droid.Copy, Share: droid.Share, Recycle: erase,
		SaveLang: func(l string) { save(func() { set.Window = l }); droid.Words(l) },
		Speech:   models{store}, Lang: set.Text, Langs: set.Langs,
		SaveText: func(l speech.Lang, on map[speech.Lang]bool) { save(func() { set.Text, set.Langs = l, on }) },
		Now:      set.Now, SaveNow: func(on bool) { save(func() { set.Now = on }) },
		Open: func(what string) error {
			if !filepath.IsAbs(what) {
				return droid.OpenURL(what)
			}
			if i, err := os.Stat(what); err == nil && i.IsDir() {
				return droid.OpenFolder(what)
			}
			return droid.View(what)
		},
		Recording: func(bool) { // the service is started while the window is in front: later Android gives it no microphone
			select {
			case work <- struct{}{}:
			default:
			}
		},
		View: func(e event.Event) {
			if v, ok := e.(app.AndroidViewEvent); ok {
				droid.SetView(v.View)
				if v.View != 0 {
					_ = droid.Bars(ui.Ground)
					droid.Untell()
					if s := upd.State(); !s.At.IsZero() && time.Since(s.At) > 6*time.Hour { // while it slept nobody looked
						go func() { _ = upd.Check(context.Background()) }()
					}
				}
				if v.View != 0 && !asked && !droid.MicAllowed() {
					allow()
				}
			}
		},
	})
	go follow(u, work)
	if strings.Trim(version, "0123456789.") == "" { // a build without a version has nothing to compare
		go upd.Run(context.Background())
		go answered(u, upd)
	}
	go func() {
		for a := range droid.Acts() {
			why, no := strings.CutPrefix(a, "install-no:")
			switch {
			case no:
				upd.Held(lang.T("The new version was not installed: ", "Новая версия не установилась: ") + why)
			case a == "install-held":
				upd.Held("")
			}
			switch a {
			case "record":
				u.PressRecord()
			case "pause":
				u.PressPause()
			case "stop":
				u.PressStop()
			}
		}
	}()
	go func() {
		for { // the window goes and comes; the program lives as long as Android keeps it
			u.Run()
		}
	}()
	app.Main()
}

// erase - a phone has no Recycle Bin for a program's files.
func erase(paths ...string) error {
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// granted - when the phone's sound was allowed: the service is there already, the recording begins in a moment.
var granted atomic.Int64

// follow - the notification says what goes on with the screen off, and is there only while something does.
func follow(u *ui.UI, now <-chan struct{}) {
	said := "\n"       // nothing
	var last time.Time // something was going on
	t := time.NewTicker(500 * time.Millisecond)
	for {
		select {
		case <-now:
		case <-t.C:
		}
		on, paused, long := u.Recording()
		l, done := u.Working()
		stop := droid.Button{Name: lang.T("Stop", "Остановить"), Act: "stop"}
		title, text, clock, buttons := "", "", time.Duration(-1), []droid.Button(nil)
		switch {
		case on && paused:
			title, text = lang.T("Recording paused", "Запись на паузе"), ui.Clock(long)
			buttons = []droid.Button{{Name: lang.T("Resume", "Продолжить"), Act: "pause"}, stop}
		case on:
			title, text, clock = lang.T("Recording", "Идёт запись"), u.Trouble(), long
			buttons = []droid.Button{{Name: lang.T("Pause", "Пауза"), Act: "pause"}, stop}
		case l != "":
			title, text = lang.T("Writing the text ", "Пишу текст ")+ui.InLang(l), ui.Percent(done)
		case time.Since(time.Unix(0, granted.Load())) < 5*time.Second:
			title = lang.T("The recording is about to begin", "Запись начинается")
		}
		if title != "" {
			last = time.Now()
		} else if said != "\n" && time.Since(last) < 4*time.Second {
			// after a stop the text begins a moment later, and with the screen off Android lets no new service start: the one
			// there is waits for it
			title = lang.T("The recording is saved", "Запись сохранена")
		}
		if is := title + "\n" + text; is != said {
			var err error
			if said = is; title == "" {
				err = droid.Rest()
			} else {
				err = droid.Work(title, text, clock, buttons...)
			}
			if err != nil {
				println("work: " + err.Error())
			}
		}
	}
}

// answered - the system's question about a new version was left without an answer (Home, Back): the window is in front again and
// the program still lives, so nothing is being installed; its button comes back.
func answered(u *ui.UI, upd *update.Updater) {
	n := 0
	for range time.Tick(time.Second) {
		if upd.State().Phase != update.Installing || !u.InFront() {
			n = 0
		} else if n++; n == 10 {
			upd.Held("")
		}
	}
}
