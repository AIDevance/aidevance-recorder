// Package lang - the languages of the window, as in Pulsar Direct: English, or Russian by the item in «⋮». Both texts stand
// side by side at the place where they are said, so that neither can be forgotten.
package lang

import (
	"fmt"
	"sync/atomic"
)

var ru atomic.Bool

// Set the language: "ru", or anything else - English.
func Set(l string) { ru.Store(l == "ru") }

// Now - "en" or "ru".
func Now() string { return T("en", "ru") }

// T - the text in the language of the window.
func T(en, r string) string {
	if ru.Load() {
		return r
	}
	return en
}

// F - T with values in it.
func F(en, r string, a ...any) string { return fmt.Sprintf(T(en, r), a...) }

// Error in both languages: it is said in the one the window has when it is shown.
type Error struct {
	en, ru string
	a      []any
}

// E - an error of a text with values in it; an error among them is what it wraps.
func E(en, r string, a ...any) error { return &Error{en, r, a} }

func (e *Error) Error() string { return F(e.en, e.ru, e.a...) }

func (e *Error) Unwrap() error {
	for _, a := range e.a {
		if err, ok := a.(error); ok {
			return err
		}
	}
	return nil
}
