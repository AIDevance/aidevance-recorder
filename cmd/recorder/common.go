package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"

	"aidevance-recorder/speech"
	"aidevance-recorder/ui"
)

var version = "dev" // the VERSION file, by build.sh

type settings struct {
	Mic      bool                 `json:"mic"`
	Computer bool                 `json:"computer"`
	Phone    bool                 `json:"phoneSound,omitempty"`    // on a phone, in place of Computer: its own sound, off at first
	Folder   string               `json:"folder,omitempty"`        // "" - the usual one
	Window   string               `json:"window,omitempty"`        // the language of the window: "en", "ru"
	Text     speech.Lang          `json:"text"`                    // the text wanted after a recording: "ru", "en", ""
	Langs    map[speech.Lang]bool `json:"langs,omitempty"`         // the languages used here
	Now      bool                 `json:"textNow,omitempty"`       // the text is made while recording
	Manual   bool                 `json:"manualUpdates,omitempty"` // new versions do not come by themselves
	Told     bool                 `json:"told,omitempty"`          // that a closed window is in the tray
}

func settingsFile(dir string) string { return filepath.Join(dir, "settings.json") }

// readSettings of the data folder. The window is in English until the person says otherwise; one that was used before 0.3.2,
// when there was only Russian, stays Russian.
func readSettings(dir string) settings {
	set := settings{Mic: true, Computer: true}
	b, err := os.ReadFile(settingsFile(dir))
	if err == nil {
		_ = json.Unmarshal(b, &set)
	}
	if set.Window == "" {
		if set.Window = "en"; err == nil {
			set.Window = "ru"
		}
	}
	return set
}

// models - the store as the window sees it.
type models struct{ speech.Store }

func (m models) Open(l speech.Lang) (ui.Voice, error) { return speech.Open(m.Store, l) }

// keeper of the settings: what it is given changes them, and they are written.
func keeper(dir string, set *settings) func(change func()) {
	var mu sync.Mutex
	return func(change func()) {
		mu.Lock()
		defer mu.Unlock()
		change()
		if b, err := json.MarshalIndent(set, "", "  "); err == nil && os.MkdirAll(dir, 0o700) == nil {
			_ = os.WriteFile(settingsFile(dir), b, 0o600)
		}
	}
}

// crashFile - a program with no console would fall silently: why it fell is written beside its settings.
func crashFile(dir string) {
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	name := filepath.Join(dir, "crash.txt")
	if st, err := os.Stat(name); err == nil && st.Size() > 0 { // the last one is kept
		_ = os.Rename(name, filepath.Join(dir, "crash-before.txt"))
	}
	if f, err := os.Create(name); err == nil {
		_ = debug.SetCrashOutput(f, debug.CrashOptions{})
		f.Close()
	}
}
