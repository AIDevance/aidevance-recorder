package main

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// The usual folder is the person's own, not in a cloud, and is called without the user's name.
func TestPlaces(t *testing.T) {
	d := usualFolder()
	if !filepath.IsAbs(d) || inCloud(d) || filepath.Base(d) != "AIDevance Recorder" {
		t.Error(d)
	}
	if n := folderName(d); strings.Contains(n, ":") {
		t.Errorf("%s is called %s", d, n)
	}
	if n := folderName(filepath.Join(known(windows.FOLDERID_Desktop), "а", "б")); n != `Desktop\а\б` {
		t.Error(n)
	}
	if n := folderName(`D:\Записи`); n != `D:\Записи` {
		t.Error(n)
	}
	t.Setenv("OneDrive", known(windows.FOLDERID_Music))
	if m := usualFolder(); inside(m, known(windows.FOLDERID_Music)) {
		t.Errorf("the music is in the cloud: %s", m)
	}
	if inside(`C:\Музыкант`, `C:\Музыка`) {
		t.Error("a neighbour is taken for a part")
	}
}
