package speech

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// site - a store with its own small packages, and how many times the site was asked.
func site(t *testing.T, files map[string]string, spoil func([]byte) []byte) (Store, *int) {
	old, asked := catalog, new(int)
	t.Cleanup(func() { catalog = old })
	catalog = map[string]Package{}
	zips := map[string][]byte{}
	for _, id := range []string{Engine, "ru", "en"} {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		p := Package{ID: id, Version: "1", File: id + ".zip"}
		for n, s := range files {
			w, _ := z.Create(n)
			_, _ = w.Write([]byte(id + s))
			p.Files = append(p.Files, File{n, int64(len(id + s)), sum([]byte(id + s))})
		}
		z.Close()
		p.Size, p.SHA256 = int64(b.Len()), sum(b.Bytes())
		catalog[id], zips["/"+p.File] = p, spoil(b.Bytes())
	}
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*asked++
		mu.Unlock()
		_, _ = w.Write(zips[r.URL.Path])
	}))
	t.Cleanup(srv.Close)
	return Store{Dir: filepath.Join(t.TempDir(), "Speech"), URL: srv.URL + "/", Lock: lock, Alive: alive}, asked
}

func same(b []byte) []byte { return b }

var small = map[string]string{"a.dll": "engine", "LICENSE.txt": "free"}

func nothing(int64, int64) {}

// Downloaded once: a second program, and the second language's engine, take what is there.
func TestInstallOnce(t *testing.T) {
	s, asked := site(t, small, same)
	if s.Installed(Russian) {
		t.Fatal("installed before it is")
	}
	var wg sync.WaitGroup
	for range 4 { // four programs at the same moment
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Install(context.Background(), Russian, nothing); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if !s.Installed(Russian) || s.Installed(English) || *asked != 2 {
		t.Fatalf("ru %v, en %v, asked %d times", s.Installed(Russian), s.Installed(English), *asked)
	}
	if err := s.Install(context.Background(), English, nothing); err != nil || *asked != 3 {
		t.Fatal(err, *asked)
	}
	if left, _ := filepath.Glob(filepath.Join(s.Dir, "*", "*.part-*")); len(left) > 0 {
		t.Error("left:", left)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "ru", "1", "pack.json")); err != nil {
		t.Error(err)
	}
}

// What came spoilt, cut or with strange files is never installed.
func TestSpoilt(t *testing.T) {
	for name, spoil := range map[string]func([]byte) []byte{
		"cut":     func(b []byte) []byte { return b[:len(b)-5] },
		"changed": func(b []byte) []byte { c := bytes.Clone(b); c[40] ^= 1; return c },
		"longer":  func(b []byte) []byte { return append(bytes.Clone(b), 0) },
	} {
		s, _ := site(t, small, spoil)
		if err := s.Install(context.Background(), Russian, nothing); err == nil || s.Installed(Russian) {
			t.Errorf("%s: installed, %v", name, err)
		}
	}
	s, _ := site(t, map[string]string{"../evil.dll": "x"}, same)
	if err := s.Install(context.Background(), Russian, nothing); err == nil {
		t.Error("a file outside the folder was taken")
	}
}

// A half-made package is not taken for a whole one, and is brought anew.
func TestBroken(t *testing.T) {
	s, _ := site(t, small, same)
	if err := s.Install(context.Background(), Russian, nothing); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Dir, "ru", "1")
	os.Remove(filepath.Join(dir, "a.dll"))
	dead := dir + ".part-999999"
	os.Mkdir(dead, 0o755)
	if s.Installed(Russian) {
		t.Fatal("a file is missing and it is «installed»")
	}
	if err := s.Install(context.Background(), Russian, nothing); err != nil || !s.Installed(Russian) {
		t.Fatal(err)
	}
	if _, err := os.Stat(dead); err == nil {
		t.Error("the leavings of a dead program stay")
	}
}

// Erased by the button only: not while it is used; the engine goes with the last language.
func TestErase(t *testing.T) {
	s, _ := site(t, small, same)
	for _, l := range []Lang{Russian, English} {
		if err := s.Install(context.Background(), l, nothing); err != nil {
			t.Fatal(err)
		}
	}
	h, err := hold(filepath.Join(s.Dir, "ru", "1", "pack.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Erase(Russian); !errors.Is(err, ErrBusy) || !s.Installed(Russian) {
		t.Fatalf("erased while used: %v", err)
	}
	closeHandle(h)
	if err := s.Erase(Russian); err != nil || s.Installed(Russian) || !s.Installed(English) {
		t.Fatal(err)
	}
	if err := s.Erase(English); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(s.Dir)
	var names []string
	for _, l := range left {
		names = append(names, l.Name())
	}
	if len(left) > 0 {
		t.Error("left: ", strings.Join(names, ", "))
	}
}

func TestCatalogue(t *testing.T) {
	for _, id := range []string{Engine, "ru", "en"} {
		if p := catalog[id]; p.Size == 0 || len(p.SHA256) != 64 || len(p.Files) < 5 {
			t.Errorf("%s: %+v", id, p)
		}
	}
}
