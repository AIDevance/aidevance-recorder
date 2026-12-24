package ui

import "aidevance-recorder/lang"

// T - a text in the language of the window; F - with values in it.
func T(en, ru string) string           { return lang.T(en, ru) }
func F(en, ru string, a ...any) string { return lang.F(en, ru, a...) }

// Site - the program's page: what it does, new versions, the other programs of AIDevance.
func Site() string {
	return T("https://aidevance.github.io/recorder/", "https://aidevance.github.io/ru/recorder/")
}

// setLang of the window: it is kept, and all of the window says it at once.
func (u *UI) setLang(l string) {
	lang.Set(l)
	u.say(false, "") // it was said in the other one
	if u.c.SaveLang != nil {
		u.c.SaveLang(lang.Now())
	}
}
