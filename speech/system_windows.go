package speech

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"

	"aidevance-recorder/lang"
)

// needs of a language: its packages. The engine is one of them here, shared by the programs.
func needs(l Lang) []string { return []string{Engine, string(l)} }

type handle windows.Handle

func (h handle) Close() error { return windows.CloseHandle(windows.Handle(h)) }

// hold a file open so that neither it nor its folder can be erased or renamed; reading is for everybody.
func hold(path string) (io.Closer, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	return handle(h), err
}

func held(string) bool { return false } // Windows itself refuses to rename its folder

// narrow - a path the engine can open: it takes 8-bit names, so a folder with other letters goes by its short name.
func narrow(dir string) string {
	for _, c := range dir {
		if c > 126 {
			p, err := windows.UTF16PtrFromString(dir)
			if err != nil {
				return dir
			}
			b := make([]uint16, 1024)
			if n, err := windows.GetShortPathName(p, &b[0], uint32(len(b))); err == nil && n > 0 && n < 1024 {
				return windows.UTF16ToString(b[:n])
			}
			return dir
		}
	}
	return dir
}

// ---------- the store on Windows ----------

// Shared - the store of this user, the same for every AIDevance program.
func Shared() Store {
	return Store{Dir: filepath.Join(os.Getenv("LOCALAPPDATA"), "AIDevance", "Speech"), URL: Release, Lock: lock, Alive: alive}
}

// lock - Local\AIDevance-Speech-<id>: one program changes a package, the others wait for it.
func lock(id string) (func(), error) {
	n, err := windows.UTF16PtrFromString(`Local\AIDevance-Speech-` + id)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateMutex(nil, false, n)
	if h == 0 {
		return nil, err
	}
	got, stop, done := make(chan error, 1), make(chan struct{}), make(chan struct{})
	go func() { // a mutex belongs to its thread: one thread takes it, holds it and lets it go
		lockThread()
		defer unlockThread()
		defer close(done)
		r, err := windows.WaitForSingleObject(h, uint32((30 * time.Minute).Milliseconds()))
		if err != nil || r != windows.WAIT_OBJECT_0 && r != windows.WAIT_ABANDONED {
			got <- lang.E("another program has been busy with this model for too long", "другая программа слишком долго занята этой моделью")
			return
		}
		got <- nil
		<-stop
		_ = windows.ReleaseMutex(h)
	}()
	if err := <-got; err != nil {
		windows.CloseHandle(h)
		return nil, err
	}
	return func() { close(stop); <-done; windows.CloseHandle(h) }, nil
}

func alive(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return errors.Is(err, windows.ERROR_ACCESS_DENIED)
	}
	defer windows.CloseHandle(h)
	var code uint32
	return windows.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}
