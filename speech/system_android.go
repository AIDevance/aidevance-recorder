package speech

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
)

// A program on a phone sees only its own folder, so the models here are this program's alone; the engine is in the APK.

func needs(l Lang) []string { return []string{string(l)} }

func narrow(dir string) string { return dir }

// In - the store of this program, in its own folder.
func In(dir string) Store {
	return Store{Dir: filepath.Join(dir, "speech"), URL: Release, Lock: lock, Alive: func(int) bool { return false }}
}

var (
	useMu sync.Mutex
	uses  = map[string]int{} // folders whose files are open now
	locks sync.Map
)

type use string

func (u use) Close() error {
	useMu.Lock()
	defer useMu.Unlock()
	uses[string(u)]--
	return nil
}

// hold the folder of a file: it is not erased while it is in use.
func hold(path string) (io.Closer, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	useMu.Lock()
	defer useMu.Unlock()
	uses[filepath.Dir(path)]++
	return use(filepath.Dir(path)), nil
}

func held(dir string) bool {
	useMu.Lock()
	defer useMu.Unlock()
	return uses[dir] > 0
}

func lock(id string) (func(), error) {
	m, _ := locks.LoadOrStore(id, new(sync.Mutex))
	m.(*sync.Mutex).Lock()
	return m.(*sync.Mutex).Unlock, nil
}

// the system carries the program's connections itself, a VPN too
func systemProxy(*http.Request) (*url.URL, error) { return nil, nil }

func forbidden(error) bool { return false }
