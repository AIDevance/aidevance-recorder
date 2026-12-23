package transcribe

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"aidevance-recorder/speech"
)

// Live with the models (TRANSCRIBE_FILE, TRANSCRIBE_STORE - the store's folder, TRANSCRIBE_LANG, TRANSCRIBE_OUT).
func TestLive(t *testing.T) {
	file := os.Getenv("TRANSCRIBE_FILE")
	if file == "" {
		t.Skip("TRANSCRIBE_FILE is not set")
	}
	s := speech.Shared()
	if d := os.Getenv("TRANSCRIBE_STORE"); d != "" {
		s.Dir = d
	}
	lang := speech.Lang(os.Getenv("TRANSCRIBE_LANG"))
	t0 := time.Now()
	if err := s.Install(t.Context(), lang, func(int64, int64) {}); err != nil {
		t.Fatal(err)
	}
	t.Log("installed in ", time.Since(t0))
	t0 = time.Now()
	r, err := speech.Open(s, lang)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	t.Log("opened in ", time.Since(t0))
	n, _ := strconv.Atoi(os.Getenv("TRANSCRIBE_WORKERS"))
	if n == 0 {
		n = Workers()
	}
	t0 = time.Now()
	last := 0
	x, err := File(context.Background(), file, r, n, func(p float64) {
		if k := int(p * 20); k > last {
			last = k
			t.Logf("%d %% at %v", k*5, time.Since(t0).Round(time.Second))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%v of sound in %v, %d workers, %d paragraphs", x.Length, time.Since(t0), n, len(x.Lines))
	if err := os.WriteFile(os.Getenv("TRANSCRIBE_OUT"), []byte(x.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}
