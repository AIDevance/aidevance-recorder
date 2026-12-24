package share

import (
	"os"
	"path/filepath"
	"testing"
)

// What the share window is given: a text as a text, a file as that very file; no file - an error, not an empty window.
func TestGiven(t *testing.T) {
	words, files, _, err := probe("Meeting", "Hello, мир", "")
	if err != nil || !words || files {
		t.Errorf("a text: %v %v %v", words, files, err)
	}
	p := filepath.Join(t.TempDir(), "Встреча 2026-12-24 10-18-05.ogg")
	if err := os.WriteFile(p, []byte("OggS"), 0o644); err != nil {
		t.Fatal(err)
	}
	words, files, name, err := probe("Meeting", "", p)
	if err != nil || words || !files || name != p {
		t.Errorf("a file: %v %v %q %v", words, files, name, err)
	}
	if _, _, _, err := probe("Meeting", "", p+".no"); err == nil {
		t.Error("a file that is not there was given")
	}
}
