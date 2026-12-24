// Package speech - speech to text on this computer, without a window and without a file format of its own: the models, one
// set for every AIDevance program (store.go), a recording cut into pieces at its pauses (cut.go), the words of a piece
// (speech_windows.go) and their punctuation (punct.go). The rule of the shared models is in the canon: PROJECTS/Direct
// Messenger/LOGIC/VOICE-MODELS-SHARED-V1.md.
package speech

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aidevance-recorder/lang"
)

// Release - where the packages are published.
const Release = "https://github.com/AIDevance/voice-models/releases/download/v1/"

// File of a package.
type File struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Package of the catalogue: the engine or a language.
type Package struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Description string `json:"description"`
	File        string `json:"file"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	Files       []File `json:"files"`
}

// Catalog of the release.
type Catalog struct {
	Schema   int       `json:"schema"`
	Packages []Package `json:"packages"`
}

//go:embed catalog.json
var catalogJSON []byte // of the release: with it come the sums every download is checked by

// Lang - a language of speech to text. The person chooses it: a model of another language invents words never said.
type Lang string

const (
	Russian Lang = "ru"
	English Lang = "en"
	// Engine - the package both languages need on Windows; in the APK it is a part of the program.
	Engine = "engine-windows-amd64"
)

var catalog = func() map[string]Package {
	c, err := ParseCatalog(catalogJSON)
	if err != nil {
		panic(err)
	}
	m := map[string]Package{}
	for _, p := range c.Packages {
		m[p.ID] = p
	}
	return m
}()

func (s Store) pack(id string) Package { return catalog[id] }

// Installed - whether this language can be used now, whoever downloaded it.
func (s Store) Installed(l Lang) bool {
	for _, id := range needs(l) {
		if _, ok := s.Ready(catalog[id]); !ok {
			return false
		}
	}
	return true
}

// Size of the download a language needs now, in bytes; 0 - it is here.
func (s Store) Size(l Lang) (n int64) {
	for _, id := range needs(l) {
		if _, ok := s.Ready(catalog[id]); !ok {
			n += catalog[id].Size
		}
	}
	return
}

// Install a language, and the engine with the first one. What is here already is not downloaded.
func (s Store) Install(ctx context.Context, l Lang, progress func(done, all int64)) error {
	all, before := s.Size(l), int64(0)
	for _, id := range needs(l) {
		p := catalog[id]
		if _, ok := s.Ready(p); ok {
			continue
		}
		if _, err := s.Get(ctx, p, func(n, _ int64) { progress(before+n, all) }); err != nil {
			return err
		}
		before += p.Size
	}
	return nil
}

// ErrBusy - a model that is being used now is not erased.
var ErrBusy = lang.E("a transcription is on: wait for its end", "сейчас идёт расшифровка: дождитесь её конца")

// Erase a language from the disk, for every AIDevance program; the engine goes with the last language. ErrBusy - some
// program uses it now.
func (s Store) Erase(l Lang) error {
	if err := s.erase(string(l)); err != nil {
		return err
	}
	for _, other := range []Lang{Russian, English} {
		if _, ok := s.Ready(catalog[string(other)]); ok {
			return nil
		}
	}
	// this program may have used the engine and still have it loaded: then its files go when the program has ended (Sweep)
	if err := s.erase(Engine); err != nil && !errors.Is(err, ErrBusy) {
		return err
	}
	return nil
}

func (s Store) erase(id string) error {
	unlock, err := s.Lock(id)
	if err != nil {
		return err
	}
	defer unlock()
	dir := s.path(catalog[id])
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if held(dir) {
		return ErrBusy
	}
	gone := fmt.Sprintf("%s.part-%d", dir, os.Getpid())
	if err := os.Rename(dir, gone); err != nil { // whole or not at all: a used file holds its folder
		return ErrBusy
	}
	if err := os.RemoveAll(gone); err != nil {
		return ErrBusy
	}
	_ = os.Remove(filepath.Dir(dir)) // only if nothing else is in it
	return nil
}

// Sweep what programs that run no more left behind; at the start of a program.
func (s Store) Sweep() {
	for id, p := range catalog {
		if unlock, err := s.Lock(id); err == nil {
			s.sweep(s.path(p))
			unlock()
		}
	}
}

// sweep what programs that run no more left half done beside dir.
func (s Store) sweep(dir string) {
	old, _ := filepath.Glob(dir + ".part-*")
	for _, o := range old {
		if pid, err := strconv.Atoi(o[strings.LastIndex(o, "-")+1:]); err == nil && pid != os.Getpid() && !s.Alive(pid) {
			_ = os.RemoveAll(o)
		}
	}
}

// proxyFor a request - the system's way to the network; the tests have their own.
var proxyFor = systemProxy

// Client - to the network the way the system goes; for the programs' own needs too.
var Client = &http.Client{Transport: &http.Transport{
	Proxy: func(r *http.Request) (*url.URL, error) { return proxyFor(r) }, DisableKeepAlives: true, ResponseHeaderTimeout: 30 * time.Second,
	TLSHandshakeTimeout: 20 * time.Second}} // it waits for an answer, not for the whole of a long download

// Store - the folder every AIDevance program keeps the models in, and finds them in: what one has downloaded no other
// downloads again.
type Store struct {
	Dir   string
	URL   string                                     // Release; tests have their own
	Lock  func(id string) (unlock func(), err error) // between programs: one changes a package, the others wait
	Alive func(pid int) bool                         // whether a program still runs
}

func (s Store) path(p Package) string { return filepath.Join(s.Dir, p.ID, p.Version) }

// Ready - the folder of the package, if every file of it is there whole (by size: the sums were checked when it came).
func (s Store) Ready(p Package) (dir string, ok bool) {
	dir = s.path(p)
	if _, err := os.Stat(filepath.Join(dir, "pack.json")); err != nil {
		return dir, false
	}
	for _, f := range p.Files {
		st, err := os.Stat(filepath.Join(dir, f.Name))
		if err != nil || st.Size() != f.Size {
			return dir, false
		}
	}
	return dir, len(p.Files) > 0
}

// Get the package: found here, or downloaded. progress - bytes that came.
func (s Store) Get(ctx context.Context, p Package, progress func(done, all int64)) (string, error) {
	if dir, ok := s.Ready(p); ok {
		return dir, nil
	}
	unlock, err := s.Lock(p.ID)
	if err != nil {
		return "", err
	}
	defer unlock()
	dir, ok := s.Ready(p) // another program brought it while we waited
	if ok {
		return dir, nil
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return "", err
	}
	s.sweep(dir)
	part := fmt.Sprintf("%s.part-%d", dir, os.Getpid())
	if err := os.RemoveAll(part); err != nil { // ours, of a time before
		return "", err
	}
	if err := os.Mkdir(part, 0o755); err != nil {
		return "", err
	}
	defer os.RemoveAll(part)
	file := filepath.Join(part, "package.tmp")
	if err := s.download(ctx, p, file, progress); err != nil {
		return "", err
	}
	if err := unpack(file, part, p.Files); err != nil {
		return "", err
	}
	if err := os.Remove(file); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(p, "", " ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(part, "pack.json"), b, 0o644); err != nil { // the last: with it the package is whole
		return "", err
	}
	if err := os.RemoveAll(dir); err != nil { // a broken one of this very version
		return "", err
	}
	return dir, os.Rename(part, dir)
}

func (s Store) download(ctx context.Context, p Package, to string, progress func(done, all int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+p.File, nil)
	if err != nil {
		return err
	}
	r, err := Client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		via, _ := proxyFor(req)
		return explain(err, via)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return lang.E("GitHub, where the model comes from, answered with an error: %s", "GitHub, откуда скачивается модель, ответил ошибкой: %s", r.Status)
	}
	f, err := os.Create(to)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	var n int64
	buf := make([]byte, 128<<10)
	for {
		k, err := r.Body.Read(buf)
		n += int64(k)
		if n > p.Size {
			return lang.E("a wrong download: the file is bigger than it must be", "скачалось не то: файл больше, чем должен быть")
		}
		h.Write(buf[:k])
		if _, err := f.Write(buf[:k]); err != nil {
			return err
		}
		if progress != nil {
			progress(n, p.Size)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return lang.E("the connection broke, put the tick again: %v", "связь прервалась, поставьте галочку снова: %v", err)
		}
	}
	if n != p.Size || hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return lang.E("a wrong download: the checksum differs", "скачалось не то: контрольная сумма не совпала")
	}
	return f.Close()
}

// unpack exactly the files of the catalogue, each checked; anything else in the archive is an error.
func unpack(file, to string, files []File) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	in := map[string]*zip.File{}
	for _, f := range z.File {
		in[f.Name] = f
	}
	if len(in) != len(files) {
		return lang.E("the package has other files in it", "в пакете не те файлы")
	}
	for _, f := range files {
		zf := in[f.Name]
		if zf == nil || f.Name != filepath.Base(f.Name) || strings.ContainsAny(f.Name, `/\:`) {
			return lang.E("the package has no file %q", "в пакете нет файла %q", f.Name)
		}
		if err := one(zf, filepath.Join(to, f.Name), f); err != nil {
			return err
		}
	}
	return nil
}

func one(zf *zip.File, to string, f File) error {
	r, err := zf.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.Create(to)
	if err != nil {
		return err
	}
	defer w.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), io.LimitReader(r, f.Size+1))
	if err != nil {
		return err
	}
	if n != f.Size || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
		return lang.E("the file %s is damaged", "файл %s повреждён", f.Name)
	}
	return w.Close()
}

// ParseCatalog of the release.
func ParseCatalog(b []byte) (Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if c.Schema != 1 {
		return c, lang.E("a models catalog of a new kind (%d): update the program", "каталог моделей нового вида (%d): обновите программу", c.Schema)
	}
	return c, nil
}
