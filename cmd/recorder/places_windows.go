package main

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// known - a folder of this very person, wherever Windows keeps it; "" - there is none.
func known(id *windows.KNOWNFOLDERID) string {
	d, err := windows.KnownFolderPath(id, 0)
	if err != nil {
		return ""
	}
	return d
}

// usualFolder of the recordings on any computer: «Музыка\Аудиозаписи». Not the documents nor the desktop: OneDrive often
// carries those off to its cloud, and a recording is to stay on the computer. Is the music there too - the downloads.
func usualFolder() string {
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_Music, windows.FOLDERID_Downloads} {
		if d := known(id); d != "" && !inCloud(d) {
			return filepath.Join(d, "Аудиозаписи")
		}
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "Аудиозаписи")
}

func inCloud(dir string) bool {
	for _, v := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial"} {
		if root := os.Getenv(v); root != "" && inside(dir, root) {
			return true
		}
	}
	return false
}

func inside(dir, root string) bool {
	dir, root = strings.ToLower(filepath.Clean(dir)), strings.ToLower(filepath.Clean(root))
	return dir == root || strings.HasPrefix(dir, root+`\`)
}

// oldFolder - where the versions before 0.3.1 kept the recordings.
func oldFolder() string {
	return filepath.Join(known(windows.FOLDERID_Desktop), "Записи встреч")
}

func hasRecordings(dir string) bool {
	l, _ := filepath.Glob(filepath.Join(dir, "Встреча *.ogg"))
	return len(l) > 0
}

// folderName - a folder as a person calls it: «Музыка\Аудиозаписи», not the whole path with the name of the user.
func folderName(dir string) string {
	for _, k := range []struct {
		id   *windows.KNOWNFOLDERID
		name string
	}{{windows.FOLDERID_Music, "Музыка"}, {windows.FOLDERID_Downloads, "Загрузки"}, {windows.FOLDERID_Documents, "Документы"},
		{windows.FOLDERID_Desktop, "Рабочий стол"}, {windows.FOLDERID_Videos, "Видео"}} {
		if d := known(k.id); d != "" && inside(dir, d) {
			return k.name + filepath.Clean(dir)[len(filepath.Clean(d)):]
		}
	}
	return dir
}
