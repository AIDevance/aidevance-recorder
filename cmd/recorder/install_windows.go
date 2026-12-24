package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"aidevance-recorder/lang"
	"aidevance-recorder/ui"
)

const appsKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\AIDevanceRecorder`

// installer - LOGIC Л15-Л17: for this user only, no administrator. The recordings are never touched.
type installer struct {
	dir, app, exe, self string
	links               []string // the Desktop and Start menu shortcuts
	real                bool     // false - a test folder: no shortcuts, no entry in «Apps»
	yes                 bool
	hidden              bool // the program is to start in the tray
}

func newInstaller(dir, self string, real, yes bool) *installer {
	in := &installer{dir: dir, app: filepath.Join(dir, "app"), self: self, real: real, yes: yes}
	in.exe = filepath.Join(in.app, ui.Title+".exe")
	if real {
		in.links = []string{filepath.Join(known(windows.FOLDERID_Desktop), ui.Title+".lnk"),
			filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, ui.Title+".lnk")}
	}
	return in
}

func (in *installer) installed() bool {
	return strings.EqualFold(filepath.Clean(in.self), filepath.Clean(in.exe))
}

func (in *installer) box(text string, flags uint32) bool {
	if in.yes {
		fmt.Fprintln(os.Stderr, text)
		return true
	}
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(ui.Title)
	r, _ := windows.MessageBox(0, t, c, flags|windows.MB_SETFOREGROUND)
	return r == 1 || r == 6 // OK, Yes
}

func (in *installer) fail(text string) {
	in.box(text, windows.MB_OK|windows.MB_ICONERROR)
	os.Exit(1)
}

// quiet - the running program is closed; never while it records (Л16).
func (in *installer) quiet() error {
	if exists(in.dir, "recording") {
		return lang.E("a recording is on. Stop it and start this again", "сейчас идёт запись. Остановите её и запустите ещё раз")
	}
	signal(in.dir, "quit")
	for range 100 {
		if !exists(in.dir, "run") {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return lang.E("the program is open. Close it and start this again", "программа открыта. Закройте её и запустите ещё раз")
}

func (in *installer) install() {
	have, _ := os.ReadFile(filepath.Join(in.app, "version.txt"))
	text := lang.T("Install ", "Установить ") + ui.Title + " " + version + "?"
	if len(have) > 0 {
		text += lang.T("\n\nThe version installed now is ", "\n\nСейчас установлена версия ") + string(have) + "."
	}
	if !in.box(text+lang.T("\n\nThe recordings stay where they are.", "\n\nЗаписи останутся на месте."), windows.MB_YESNO|windows.MB_ICONQUESTION) {
		return
	}
	if err := in.quiet(); err != nil {
		in.fail(lang.T("Not installed: ", "Не установлено: ") + err.Error() + ".")
	}
	if err := in.put(); err != nil {
		if _, e := os.Stat(in.exe); e == nil && in.yes { // an update: the version that was goes on
			_ = in.start()
		}
		in.fail(lang.T("Not installed: ", "Не установлено: ") + err.Error())
	}
	if err := in.entries(); err != nil {
		in.box(lang.T("The program is installed, but its shortcuts are not made: ", "Программа установлена, но ярлыки не созданы: ")+err.Error()+lang.T("\n\nIt is here: ", "\n\nОна здесь: ")+in.exe,
			windows.MB_OK|windows.MB_ICONWARNING)
	}
	if err := in.start(); err != nil {
		in.fail(lang.T("The program is installed, but it did not start: ", "Программа установлена, но не запустилась: ") + err.Error())
	}
}

func (in *installer) start() error { return exec.Command(in.exe, in.args()...).Start() }

// args of the program that is started after it.
func (in *installer) args() (a []string) {
	if !in.real {
		a = append(a, "-dir", in.dir)
	}
	if in.hidden {
		a = append(a, "-hidden")
	}
	return
}

// put this file into its place; the one there before stays until the new one is whole.
func (in *installer) put() error {
	b, err := os.ReadFile(in.self)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(in.app, 0o700); err != nil {
		return err
	}
	tmp := in.exe + ".new"
	if err := os.WriteFile(tmp, b, 0o700); err != nil {
		return err
	}
	if got, err := os.ReadFile(tmp); err != nil || !bytes.Equal(got, b) {
		_ = os.Remove(tmp)
		return lang.E("the copy of the file differs", "копия файла отличается")
	}
	for i := 0; ; i++ { // Windows lets go of the file a moment after the program ends
		if err = os.Rename(tmp, in.exe); err == nil {
			break
		}
		if i == 40 {
			_ = os.Remove(tmp)
			return err
		}
		time.Sleep(250 * time.Millisecond)
	}
	return os.WriteFile(filepath.Join(in.app, "version.txt"), []byte(version), 0o600)
}

func hidden(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return c
}

func (in *installer) entries() error {
	if !in.real {
		return nil
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	script := "$ErrorActionPreference='Stop';$w=New-Object -ComObject WScript.Shell;"
	for _, l := range in.links {
		script += "$s=$w.CreateShortcut(" + q(l) + ");$s.TargetPath=" + q(in.exe) + ";$s.WorkingDirectory=" + q(in.app) +
			";$s.IconLocation=" + q(in.exe+",0") + ";$s.Description=" + q(lang.T("Records the sound of meetings and webinars", "Запись звука встреч и вебинаров")) + ";$s.Save();"
	}
	if out, err := hidden("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, appsKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for n, v := range map[string]string{"DisplayName": ui.Title, "DisplayVersion": version, "Publisher": "AIDevance",
		"DisplayIcon": in.exe + ",0", "InstallLocation": in.app, "UninstallString": `"` + in.exe + `" -uninstall`} {
		if err := k.SetStringValue(n, v); err != nil {
			return err
		}
	}
	_ = k.SetDWordValue("NoModify", 1)
	_ = k.SetDWordValue("NoRepair", 1)
	return nil
}

func (in *installer) uninstall() {
	if !in.installed() {
		in.fail(lang.T("The removal is started from the installed program.", "Удаление запускается из установленной программы."))
	}
	if !in.box(lang.T("Remove ", "Удалить ")+ui.Title+lang.T("?\n\nThe recordings stay where they are.", "?\n\nЗаписи останутся на месте."), windows.MB_YESNO|windows.MB_ICONQUESTION) {
		return
	}
	if err := in.quiet(); err != nil {
		in.fail(lang.T("Not removed: ", "Не удалено: ") + err.Error() + ".")
	}
	if in.real {
		for _, l := range in.links {
			_ = os.Remove(l)
		}
		_ = registry.DeleteKey(registry.CURRENT_USER, appsKey)
	}
	for _, f := range []string{"settings.json", "crash.txt", "crash-before.txt"} {
		_ = os.Remove(filepath.Join(in.dir, f))
	}
	_ = os.RemoveAll(filepath.Join(in.dir, "update"))
	// this file is running: its own folder goes a moment after it ends
	c := hidden("cmd.exe")
	c.SysProcAttr.CmdLine = `cmd.exe /d /c ping -n 3 127.0.0.1 >nul & del /q "` + in.exe + `" "` +
		filepath.Join(in.app, "version.txt") + `" & rmdir "` + in.app + `" & rmdir "` + in.dir + `"`
	c.Dir = os.Getenv("WINDIR")
	_ = c.Start()
}
