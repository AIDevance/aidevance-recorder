// Package update - a new version from the public releases, as Pulsar Direct does it: looked for 5 min after the start and
// every 6 h, downloaded, checked, and installed at a moment when it is in nobody's way.
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"aidevance-recorder/lang"
)

// Releases - latest.json names the version; its file is taken by that version's own path.
const Releases = "https://github.com/AIDevance/aidevance-recorder-releases/releases"

// Release - latest.json.
type Release struct {
	Version string `json:"version"`
	File    string `json:"file"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	RU      string `json:"ru"` // what is new, in short
	EN      string `json:"en"`
}

// Phases of an update.
const (
	None        = ""
	Latest      = "latest"
	Available   = "available"
	Downloading = "downloading"
	Ready       = "ready"
	Installing  = "installing"
)

// State - for the window.
type State struct {
	Phase    string
	Checking bool
	Release  Release
	Done     float64
	At       time.Time // the last answer of GitHub
	Err      string
	Asked    bool // the person has pressed «update»: installed as soon as nothing is lost by it
}

// Updater of the program.
type Updater struct {
	URL     string        // Releases
	Version string        // of this program
	First   time.Duration // to the first look; 0 - as usual
	Dir     string        // for the file
	Client  *http.Client
	List    string                // the file that names the version, "" - latest.json; a system with one of its own may be left out of a release
	Ext     string                // of the program's file, "" - .exe
	Paid    func() bool           // the network is paid by the megabyte: a file is taken by the button only; nil - never
	Quiet   func(asked bool) bool // whether the program may be closed now
	Install func(path string) error
	Changed func()

	mu   sync.Mutex
	auto bool
	s    State
	path string
	held bool // the system did not take it without the person: not tried again until asked
}

var first, every, look = 5 * time.Minute, 6 * time.Hour, 10 * time.Second

const most = 200 << 20 // no program of ours is bigger

var number = regexp.MustCompile(`^\d{1,4}(\.\d{1,4}){1,3}$`)

// Newer - whether version a is later than b.
func Newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range max(len(x), len(y)) {
		var n, m int
		if i < len(x) {
			n, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			m, _ = strconv.Atoi(y[i])
		}
		if n != m {
			return n > m
		}
	}
	return false
}

// State now.
func (u *Updater) State() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.s
}

// Auto - whether new versions come by themselves.
func (u *Updater) Auto() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.auto
}

// SetAuto by the tick.
func (u *Updater) SetAuto(on bool) {
	u.mu.Lock()
	u.auto = on
	get := on && u.s.Phase == Available
	u.mu.Unlock()
	if get {
		go u.get()
	}
}

func (u *Updater) set(f func(s *State)) {
	u.mu.Lock()
	f(&u.s)
	u.mu.Unlock()
	if u.Changed != nil {
		u.Changed()
	}
}

// Run until the program ends.
func (u *Updater) Run(ctx context.Context) {
	u.clean()
	go func() {
		t := time.NewTicker(look)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				u.settle()
			}
		}
	}()
	wait, fails := first, 0
	if u.First > 0 {
		wait = u.First
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		if err := u.Check(ctx); err != nil { // not reached - again after 15 min, 30 min … 4 h
			wait = min(15*time.Minute<<min(fails, 4), every)
			fails++
		} else {
			fails = 0
		}
	}
}

// clean the folder of the versions that are here already.
func (u *Updater) clean() {
	l, _ := filepath.Glob(filepath.Join(u.Dir, "AIDevance-Recorder-*"))
	for _, f := range l {
		v := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(f), "AIDevance-Recorder-"), u.ext())
		if !number.MatchString(v) || !Newer(v, u.Version) {
			_ = os.Remove(f)
		}
	}
}

// Check for a newer version; it is downloaded at once if that is wanted.
func (u *Updater) Check(ctx context.Context) error {
	u.mu.Lock()
	if u.s.Checking || u.s.Phase == Downloading || u.s.Phase == Installing {
		u.mu.Unlock()
		return nil
	}
	u.s.Checking = true
	u.mu.Unlock()
	u.set(func(*State) {})
	r, err := u.latest(ctx)
	get := false
	u.set(func(s *State) {
		s.Checking, s.Err = false, ""
		if err != nil {
			s.Err, s.Asked = lang.T("GitHub does not answer now. Check the internet and the VPN.", "GitHub сейчас не отвечает. Проверьте интернет и VPN."), false
			return
		}
		s.At = time.Now()
		switch {
		case !Newer(r.Version, u.Version):
			s.Phase, s.Release, s.Asked = Latest, Release{}, false
		case s.Phase != Ready || s.Release.Version != r.Version:
			s.Phase, s.Release = Available, r
			get = u.auto && (u.Paid == nil || !u.Paid()) || s.Asked
		}
	})
	if get {
		go u.get()
	}
	return err
}

var errNone = errors.New("GitHub has no such file")

func (u *Updater) ext() string {
	if u.Ext == "" {
		return ".exe"
	}
	return u.Ext
}

func (u *Updater) open(ctx context.Context, url string) (io.ReadCloser, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	r, err := u.Client.Do(q)
	if err != nil {
		return nil, err
	}
	if r.StatusCode != http.StatusOK {
		r.Body.Close()
		if r.StatusCode == http.StatusNotFound {
			return nil, errNone
		}
		return nil, fmt.Errorf("GitHub answered %s", r.Status)
	}
	return r.Body, nil
}

func (u *Updater) latest(ctx context.Context) (r Release, err error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	list := u.List
	if list == "" {
		list = "latest.json"
	}
	b, err := u.open(ctx, u.URL+"/latest/download/"+list)
	if errors.Is(err, errNone) && u.List != "" { // the latest release is for the other systems
		return Release{Version: u.Version}, nil
	}
	if err != nil {
		return r, err
	}
	defer b.Close()
	raw, err := io.ReadAll(io.LimitReader(b, 1<<16))
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, err
	}
	if !number.MatchString(r.Version) || r.File != filepath.Base(r.File) || !strings.HasSuffix(r.File, u.ext()) || len(r.SHA256) != 64 ||
		r.Size <= 0 || r.Size > most {
		return r, errors.New("latest.json is not readable")
	}
	return r, nil
}

// Update - the person wants it: what is known is taken, else it is looked for first.
func (u *Updater) Update() {
	u.mu.Lock()
	u.s.Asked = true
	p := u.s.Phase
	u.mu.Unlock()
	switch p {
	case Available:
		u.get()
	case Ready:
		u.settle()
	default:
		_ = u.Check(context.Background())
	}
}

func (u *Updater) get() {
	u.mu.Lock()
	if u.s.Phase != Available {
		u.mu.Unlock()
		return
	}
	r := u.s.Release
	u.s.Phase, u.s.Done, u.s.Err = Downloading, 0, ""
	u.mu.Unlock()
	u.set(func(*State) {})
	path, err := u.fetch(context.Background(), r)
	u.set(func(s *State) {
		if err != nil {
			s.Phase, s.Err, s.Asked = Available, lang.T("The new version was not downloaded: ", "Новая версия не скачалась: ")+err.Error(), false
			return
		}
		s.Phase = Ready
		u.path = path
	})
	u.settle()
}

// fetch the file: no more than its size, its sum the announced one; else nothing is left of it.
func (u *Updater) fetch(ctx context.Context, r Release) (string, error) {
	if err := os.MkdirAll(u.Dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(u.Dir, "AIDevance-Recorder-"+r.Version+u.ext())
	b, err := u.open(ctx, u.URL+"/download/v"+r.Version+"/"+r.File)
	if err != nil {
		return "", lang.E("GitHub does not answer", "GitHub не отвечает")
	}
	defer b.Close()
	part := path + ".part"
	f, err := os.Create(part)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	last := time.Now()
	n, err := io.Copy(io.MultiWriter(f, h, progress(func(n int64) {
		if time.Since(last) > 200*time.Millisecond {
			last = time.Now()
			u.set(func(*State) {})
		}
		u.mu.Lock()
		u.s.Done += float64(n) / float64(r.Size)
		u.mu.Unlock()
	})), io.LimitReader(b, r.Size+1))
	if e := f.Close(); err == nil {
		err = e
	}
	switch {
	case err != nil:
		err = lang.E("the connection broke", "связь прервалась")
	case n != r.Size || hex.EncodeToString(h.Sum(nil)) != strings.ToLower(r.SHA256):
		err = lang.E("the file is not the one announced", "файл не совпал с объявленным")
	default:
		err = os.Rename(part, path)
	}
	if err != nil {
		_ = os.Remove(part)
		return "", err
	}
	return path, nil
}

type progress func(int64)

func (p progress) Write(b []byte) (int, error) { p(int64(len(b))); return len(b), nil }

// Held - the system did not install the version handed to it: the person said no, or was not there to be asked. It waits for the
// button. why - for the window, "" - nothing to say.
func (u *Updater) Held(why string) {
	u.set(func(s *State) {
		if s.Phase == Installing {
			s.Phase, s.Asked, s.Err, u.held = Ready, false, why, true
		}
	})
}

// settle - a version that is here is installed when the moment has come.
func (u *Updater) settle() {
	u.mu.Lock()
	s, path := u.s, u.path
	ok := s.Phase == Ready && (u.auto && !u.held || s.Asked)
	u.mu.Unlock()
	if !ok || !u.Quiet(s.Asked) {
		return
	}
	u.mu.Lock()
	if u.s.Phase != Ready {
		u.mu.Unlock()
		return
	}
	u.s.Phase = Installing
	u.mu.Unlock()
	u.set(func(*State) {})
	if err := u.Install(path); err != nil {
		u.set(func(s *State) {
			s.Phase, s.Asked, s.Err = Available, false, lang.T("The new version was not installed: ", "Новая версия не установилась: ")+err.Error()
		})
	}
}
