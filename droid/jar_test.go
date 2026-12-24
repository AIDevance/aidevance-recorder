package droid

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The jar is kept in the repository: one older than java/ would go into an APK unnoticed (it happened to Pulsar Direct).
func TestTheBridgeJarIsBuiltFromTheJavaOfTheRepository(t *testing.T) {
	var files []string
	err := filepath.WalkDir("java", func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".java") {
			files = append(files, filepath.ToSlash(p))
		}
		return err
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("java/: %v (%d files)", err, len(files))
	}
	sort.Strings(files)
	h := sha256.New()
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(h, f+"\n")
		h.Write(b)
	}
	want := hex.EncodeToString(h.Sum(nil))
	z, err := zip.OpenReader("recorder-bridge.jar")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	got := ""
	for _, f := range z.File {
		if f.Name == "recorder-bridge.sources" {
			r, _ := f.Open()
			b, _ := io.ReadAll(r)
			r.Close()
			got = strings.TrimSpace(string(b))
		}
	}
	if got != want {
		t.Fatalf("recorder-bridge.jar was built from other Java (%q, java/ is %s) - run droid/build-jar.sh", got, want)
	}
}
