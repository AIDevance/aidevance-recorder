package lang

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

func russian(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) >= 0
}

// Every text of the program has both languages, with the same values in the same order; nothing Russian is said past them.
func TestBothLanguages(t *testing.T) {
	verbs := regexp.MustCompile(`%[-+0-9.]*[a-z]`)
	free := map[string]bool{ // Russian by themselves, whatever the window's language is: names of files and folders, marks in a text
		"Встреча ": true, "Встреча *.ogg": true, "Записи встреч": true, "Аудиозаписи": true, "Микрофон": true, "Компьютер": true, "Телефон": true,
		" — текст (": true, "русский": true, "английский": true, "*расшифровка": true, " — расшифровка": true,
		"Русский": true, "Язык: English": true, "Language: Русский": true, "Language · Язык": true,
	}
	for _, m := range strings.Fields("января февраля марта апреля мая июня июля августа сентября октября ноября декабря") {
		free[m] = true
	}
	n := 0
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "third_party" || d.Name() == "tools" || d.Name() == "dist") {
			return filepath.SkipDir
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, p, nil, 0)
		if err != nil {
			return err
		}
		said := map[ast.Node]bool{}
		ast.Inspect(f, func(x ast.Node) bool {
			c, ok := x.(*ast.CallExpr)
			if !ok || len(c.Args) < 2 {
				return true
			}
			name := ""
			switch f := c.Fun.(type) {
			case *ast.Ident:
				name = f.Name
			case *ast.SelectorExpr:
				if x, ok := f.X.(*ast.Ident); ok && x.Name == "lang" {
					name = f.Sel.Name
				}
			}
			if name != "T" && name != "F" && name != "E" {
				return true
			}
			var s [2]string
			for i := range s {
				l, ok := c.Args[i].(*ast.BasicLit)
				if !ok {
					return true
				}
				s[i], _ = strconv.Unquote(l.Value)
				said[l] = true
			}
			n++
			where := set.Position(c.Pos())
			if russian(s[0]) || s[0] == "" || s[1] == "" {
				t.Errorf("%s: %q - %q", where, s[0], s[1])
			}
			if a, b := strings.Join(verbs.FindAllString(s[0], -1), ""), strings.Join(verbs.FindAllString(s[1], -1), ""); a != b {
				t.Errorf("%s: %s in English, %s in Russian", where, a, b)
			}
			return true
		})
		ast.Inspect(f, func(x ast.Node) bool {
			if l, ok := x.(*ast.BasicLit); ok && l.Kind == token.STRING && !said[l] {
				if s, _ := strconv.Unquote(l.Value); !russian(s) || free[s] {
					return true
				}
				t.Errorf("%s: only in Russian: %s", set.Position(l.Pos()), l.Value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 150 {
		t.Errorf("only %d texts found", n)
	}
}

func TestSwitch(t *testing.T) {
	t.Cleanup(func() { Set("en") })
	in := errors.New("x")
	err := E("bad: %v", "плохо: %v", in)
	if Now() != "en" || err.Error() != "bad: x" || !errors.Is(err, in) {
		t.Error(Now(), err)
	}
	Set("ru")
	if Now() != "ru" || err.Error() != "плохо: x" || F("%d s", "%d с", 5) != "5 с" {
		t.Error(Now(), err)
	}
}
