package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.3.1", "0.3.0", true}, {"0.10.0", "0.9.9", true}, {"1.0", "1.0.0", false}, {"0.3.0", "0.3.1", false}, {"0.3.0.1", "0.3.0", true}} {
		if Newer(c.a, c.b) != c.want {
			t.Error(c)
		}
	}
}

// rig - a GitHub of our own with one release.
func rig(t *testing.T, r Release, body string) (u *Updater, installed *[]string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/latest.json", func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(r) })
	mux.HandleFunc("/download/v"+r.Version+"/"+r.File, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	installed = new([]string)
	u = &Updater{URL: s.URL, Version: "0.3.1", Dir: t.TempDir(), Client: s.Client(), Quiet: func(bool) bool { return true },
		Install: func(p string) error { *installed = append(*installed, p); return nil }}
	return
}

func sum(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func until(t *testing.T, u *Updater, phase string) {
	t.Helper()
	for range 200 {
		if u.State().Phase == phase {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("never %q: %+v", phase, u.State())
}

func TestAutomatic(t *testing.T) {
	u, in := rig(t, Release{Version: "0.3.2", File: "a.exe", Size: 5, SHA256: sum("hello")}, "hello")
	quiet := false
	u.Quiet = func(asked bool) bool { return quiet && !asked }
	u.SetAuto(true)
	if err := u.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	until(t, u, Ready)
	if u.settle(); len(*in) != 0 {
		t.Fatal("installed in the person's way")
	}
	quiet = true
	u.settle()
	u.settle()
	if len(*in) != 1 || filepath.Base((*in)[0]) != "AIDevance-Recorder-0.3.2.exe" {
		t.Fatal(*in)
	}
	if b, _ := os.ReadFile((*in)[0]); string(b) != "hello" {
		t.Errorf("%q", b)
	}
}

func TestByButton(t *testing.T) {
	u, in := rig(t, Release{Version: "0.4.0", File: "a.exe", Size: 5, SHA256: sum("hello")}, "hello")
	_ = u.Check(t.Context())
	time.Sleep(50 * time.Millisecond)
	if u.State().Phase != Available || len(*in) != 0 {
		t.Fatalf("taken without a tick or a press: %+v", u.State())
	}
	u.Update()
	if len(*in) != 1 {
		t.Fatalf("%+v", u.State())
	}
	u, in = rig(t, Release{Version: "0.4.0", File: "a.exe", Size: 5, SHA256: sum("hello")}, "hello")
	u.Update() // nothing was known yet
	until(t, u, Installing)
	u.Install = nil
	_ = in
}

// What is not the announced file is not kept and not started.
func TestRefused(t *testing.T) {
	for _, body := range []string{"hellO", "hello and more", "hel"} {
		u, in := rig(t, Release{Version: "0.3.2", File: "a.exe", Size: 5, SHA256: sum("hello")}, body)
		u.Update()
		until(t, u, Available)
		for range 100 {
			if u.State().Err != "" {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		left, _ := os.ReadDir(u.Dir)
		if len(*in) != 0 || u.State().Err == "" || len(left) != 0 {
			t.Errorf("%q: %v %+v %v", body, *in, u.State(), left)
		}
	}
	for _, r := range []Release{{Version: "0.3.1", File: "a.exe", Size: 5, SHA256: sum("")}, {Version: "0.2.9", File: "a.exe", Size: 5, SHA256: sum("")}} {
		u, _ := rig(t, r, "")
		if err := u.Check(t.Context()); err != nil || u.State().Phase != Latest {
			t.Errorf("%s: %v %+v", r.Version, err, u.State())
		}
	}
	for _, r := range []Release{{Version: "9..9", File: "a.exe", Size: 5, SHA256: sum("")}, {Version: "9.9", File: `..\a.exe`, Size: 5, SHA256: sum("")},
		{Version: "9.9", File: "a.exe", Size: 5, SHA256: "1"}, {Version: "9.9", File: "a.exe", Size: most + 1, SHA256: sum("")}} {
		u, _ := rig(t, Release{Version: "1.1", File: "x.exe"}, "")
		mux := http.NewServeMux()
		mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(r) })
		s := httptest.NewServer(mux)
		u.URL = s.URL
		if err := u.Check(t.Context()); err == nil || u.State().Phase != None {
			t.Errorf("taken: %+v", r)
		}
		s.Close()
	}
}

func TestInstallFails(t *testing.T) {
	u, _ := rig(t, Release{Version: "0.3.2", File: "a.exe", Size: 5, SHA256: sum("hello")}, "hello")
	u.Install = func(string) error { return errors.New("нет места") }
	u.Update()
	for range 200 {
		if u.State().Err != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s := u.State(); s.Phase != Available || s.Err == "" || s.Asked {
		t.Errorf("%+v", s)
	}
	_ = os.WriteFile(filepath.Join(u.Dir, "AIDevance-Recorder-0.3.1.exe"), nil, 0o600)
	u.clean()
	if l, _ := os.ReadDir(u.Dir); len(l) != 1 { // 0.3.2 stays
		t.Error(l)
	}
}

// A phone: a list and a file of its own; by the megabyte only the button takes it; what the system did not install waits.
func TestPhone(t *testing.T) {
	r := Release{Version: "0.4.1", File: "a.apk", Size: 5, SHA256: sum("hello")}
	u, in := rig(t, r, "hello")
	u.List, u.Ext = "latest-android.json", ".apk"
	u.SetAuto(true)
	if err := u.Check(t.Context()); err != nil || u.State().Phase != Latest { // a release with no program for a phone
		t.Fatalf("%v %+v", err, u.State())
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/latest-android.json", func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(r) })
	mux.HandleFunc("/download/v0.4.1/a.apk", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hello")) })
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	paid := true
	u.URL, u.Paid = s.URL, func() bool { return paid }
	_ = u.Check(t.Context())
	time.Sleep(50 * time.Millisecond)
	if u.State().Phase != Available {
		t.Fatalf("taken over the mobile network: %+v", u.State())
	}
	paid = false
	_ = u.Check(t.Context())
	until(t, u, Installing)
	if len(*in) != 1 || filepath.Base((*in)[0]) != "AIDevance-Recorder-0.4.1.apk" {
		t.Fatal(*in)
	}
	u.Held("")
	if u.settle(); u.State().Phase != Ready || len(*in) != 1 {
		t.Fatalf("handed over again unasked: %+v", u.State())
	}
	if u.Update(); u.State().Phase != Installing || len(*in) != 2 {
		t.Fatalf("the button: %+v", u.State())
	}
}
