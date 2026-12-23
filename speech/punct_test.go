package speech

import (
	"reflect"
	"testing"
)

func TestDress(t *testing.T) {
	w := []string{"привет", "как", "дела", "у", "нас", "в", "сша", "всё", "какие-то"}
	l := []string{"UPPER_PERIOD", "LOWER_O", "LOWER_QUESTION", "UPPER_O", "LOWER_O", "LOWER_O", "UPPER_TOTAL_TIRE", "LOWER_COMMA", "LOWER_COMMA"}
	if got := dress(w, l); got != "Привет. Как дела? У нас в США — всё, какие-то." {
		t.Error(got)
	}
	if got := dress([]string{"да", "нет", "это", "дом"}, []string{"UPPER_TIRE", "UPPER_COMMA", "LOWER_TIRE", "LOWER_O"}); got != "Да. Нет, это — дом." {
		t.Error(got)
	}
	if dress(nil, nil) != "" {
		t.Error("not empty")
	}
}

func TestEncode(t *testing.T) {
	v := wordpiece{vocab: map[string]int64{"как": 5, "##ие": 6, "-": 7, "то": 8, "я": 9}, cls: 2, sep: 3, unk: 1}
	ids, words, first := v.encode(" какие-то я  ъъ ")
	if !reflect.DeepEqual(ids, []int64{2, 5, 6, 7, 8, 9, 1, 3}) || len(words) != 3 || !reflect.DeepEqual(first, []int{1, 5, 6}) {
		t.Error(ids, words, first)
	}
}
