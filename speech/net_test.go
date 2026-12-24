package speech

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestProxyPick(t *testing.T) {
	for _, c := range []struct{ server, bypass, to, want string }{
		{"127.0.0.1:10809", "<local>;*.pulsar;100.96.*", "https://github.com/x", "http://127.0.0.1:10809"},
		{"127.0.0.1:10809", "<local>;*.pulsar;100.96.*", "https://a.pulsar/x", ""},
		{"127.0.0.1:10809", "<local>;*.pulsar;100.96.*", "http://100.96.1.2/x", ""},
		{"127.0.0.1:10809", "<local>", "http://printer/x", ""},
		{"http=a:1;https=b:2", "", "https://github.com", "http://b:2"},
		{"socks=c:3", "", "https://github.com", "socks5://c:3"},
		{"http://d:4", "", "https://github.com", "http://d:4"},
		{"", "", "https://github.com", ""},
	} {
		to, _ := url.Parse(c.to)
		got := ""
		if u := (proxySettings{c.server, c.bypass}).pick(to); u != nil {
			got = u.String()
		}
		if got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

// The person is told what to do, not what the system calls it.
func TestExplain(t *testing.T) {
	via, _ := url.Parse("http://127.0.0.1:9")
	refused := &url.Error{Op: "Get", URL: "x", Err: &net.OpError{Op: "proxyconnect", Err: errors.New("refused")}}
	barred := &url.Error{Op: "Get", URL: "x", Err: &net.OpError{Op: "dial", Err: windows.WSAEACCES}}
	for _, c := range []struct {
		err  error
		via  *url.URL
		want string
	}{{refused, via, "(127.0.0.1:9), but it does not answer"}, {barred, nil, "does not let"}, {&net.DNSError{}, nil, "No internet"}, {errors.New("?"), nil, "No connection"}} {
		e := explain(c.err, c.via)
		if !strings.Contains(e.Error(), c.want) || !errors.Is(e, c.err) {
			t.Errorf("%v: %v", c.err, e)
		}
	}
}

// A download goes through the proxy the system names.
func TestDownloadThroughProxy(t *testing.T) {
	asked := ""
	p := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { asked = r.URL.String() }))
	defer p.Close()
	was := proxyFor
	defer func() { proxyFor = was }()
	proxyFor = func(r *http.Request) (*url.URL, error) {
		return proxySettings{server: strings.TrimPrefix(p.URL, "http://")}.pick(r.URL), nil
	}
	s := Store{URL: "http://models.invalid/"}
	_ = s.download(t.Context(), Package{File: "a.zip", Size: 1}, t.TempDir()+"/a", nil)
	if asked != "http://models.invalid/a.zip" {
		t.Errorf("the proxy was asked for %q", asked)
	}
}
