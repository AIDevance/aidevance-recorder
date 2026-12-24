package speech

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"aidevance-recorder/lang"
)

// maxTokens of the punctuation model.
const maxTokens = 2048

// wordpiece - the vocabulary of a BERT model.
type wordpiece struct {
	vocab         map[string]int64
	cls, sep, unk int64
}

func readPunct(dir string) (w wordpiece, labels []string, err error) {
	var tok struct {
		Model struct {
			Vocab map[string]int64 `json:"vocab"`
		} `json:"model"`
	}
	var conf struct {
		Labels map[string]string `json:"id2label"`
	}
	for name, to := range map[string]any{"punct-tokenizer.json": &tok, "punct-config.json": &conf} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil {
			err = json.Unmarshal(b, to)
		}
		if err != nil {
			return w, nil, err
		}
	}
	labels = make([]string, len(conf.Labels))
	for k, v := range conf.Labels {
		i, err := strconv.Atoi(k)
		if err != nil || i < 0 || i >= len(labels) {
			return w, nil, lang.E("punctuation: an unknown list of marks", "знаки препинания: непонятный список меток")
		}
		labels[i] = v
	}
	w.vocab = tok.Model.Vocab
	var ok [3]bool
	w.cls, ok[0] = w.vocab["[CLS]"]
	w.sep, ok[1] = w.vocab["[SEP]"]
	w.unk, ok[2] = w.vocab["[UNK]"]
	if ok != [3]bool{true, true, true} || len(labels) == 0 {
		return w, nil, lang.E("punctuation: the wrong dictionary", "знаки препинания: словарь не тот")
	}
	return w, labels, nil
}

// encode - the tokens of a text, its words, and where each word begins among the tokens.
func (w wordpiece) encode(text string) (ids []int64, words []string, first []int) {
	ids = []int64{w.cls}
	for _, word := range strings.Fields(text) {
		words = append(words, word)
		first = append(first, len(ids))
		for i, part := range strings.Split(word, "-") { // as BERT does: a hyphen is a token of its own
			if i > 0 {
				ids = append(ids, w.piece("-")...)
			}
			if part != "" {
				ids = append(ids, w.piece(part)...)
			}
		}
	}
	return append(ids, w.sep), words, first
}

// piece - the longest pieces from the left.
func (w wordpiece) piece(s string) (out []int64) {
	for i := 0; i < len(s); {
		j := len(s)
		pre := ""
		if i > 0 {
			pre = "##"
		}
		for ; j > i; j-- {
			if j < len(s) && !utf8.RuneStart(s[j]) {
				continue
			}
			if id, ok := w.vocab[pre+s[i:j]]; ok {
				out = append(out, id)
				break
			}
		}
		if j == i {
			return []int64{w.unk}
		}
		i = j
	}
	return
}

var marks = map[string]string{"PERIOD": ".", "COMMA": ",", "QUESTION": "?", "TIRE": " —", "VOSKL": "!", "DVOETOCHIE": ":",
	"PERIODCOMMA": ";", "DEFIS": "", "QUESTIONVOSKL": "?!", "MNOGOTOCHIE": "…", "O": ""}

// dress the words in their marks and capitals; a sentence begins with a capital and the text ends with an end whatever the model
// thinks.
func dress(words, labels []string) string {
	var b strings.Builder
	begin := true
	for i, word := range words {
		l := labels[i]
		mark := marks[l[strings.LastIndex(l, "_")+1:]]
		if mark == " —" && i+1 < len(words) && strings.HasPrefix(labels[i+1], "UPPER_") && !strings.HasPrefix(labels[i+1], "UPPER_TOTAL_") {
			mark = "." // of a talk the model makes a play: «Да — Нет»
		}
		switch {
		case strings.HasPrefix(l, "UPPER_TOTAL_"):
			word = strings.ToUpper(word)
		case strings.HasPrefix(l, "UPPER_") || begin:
			r, n := utf8.DecodeRuneInString(word)
			word = string(unicode.ToUpper(r)) + word[n:]
		}
		if i == len(words)-1 && !strings.ContainsAny(mark, ".?!…") {
			mark = "."
		}
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(word)
		b.WriteString(mark)
		begin = strings.ContainsAny(mark, ".?!…")
	}
	return b.String()
}
