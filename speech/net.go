package speech

import (
	"errors"
	"net"
	"net/url"
	"strings"

	"aidevance-recorder/lang"
)

// proxySettings - what the system is told of the way to the network; empty - straight.
type proxySettings struct{ server, bypass string }

// pick the proxy for an address: «host:port» for everything, or «http=a:1;https=b:2;socks=c:3». nil - straight.
func (p proxySettings) pick(to *url.URL) *url.URL {
	host := strings.ToLower(to.Hostname())
	for _, b := range strings.FieldsFunc(p.bypass, func(r rune) bool { return r == ';' || r == ' ' }) {
		b = strings.ToLower(b)
		if b == "<local>" && !strings.Contains(host, ".") || b != "" && glob(b, host) {
			return nil
		}
	}
	by := map[string]string{}
	for _, s := range strings.FieldsFunc(p.server, func(r rune) bool { return r == ';' || r == ' ' }) {
		if k, v, ok := strings.Cut(s, "="); ok {
			by[strings.ToLower(k)] = v
		} else {
			by[""] = s
		}
	}
	scheme, at := "http", by[to.Scheme]
	if at == "" {
		at = by[""]
	}
	if at == "" {
		scheme, at = "socks5", by["socks"]
	}
	if at == "" {
		return nil
	}
	if !strings.Contains(at, "://") {
		at = scheme + "://" + at
	}
	u, err := url.Parse(at)
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}

// glob - «*» stands for anything.
func glob(pattern, s string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == s
	}
	if !strings.HasPrefix(s, parts[0]) {
		return false
	}
	s = s[len(parts[0]):]
	last := parts[len(parts)-1]
	for _, p := range parts[1 : len(parts)-1] {
		i := strings.Index(s, p)
		if i < 0 {
			return false
		}
		s = s[i+len(p):]
	}
	return strings.HasSuffix(s, last)
}

// NetError - why nothing came, in words for the person; Unwrap has the system's own.
type NetError struct {
	Say string
	Err error
}

func (e *NetError) Error() string { return e.Say }
func (e *NetError) Unwrap() error { return e.Err }

// explain a failure to connect. via - the proxy it went through, nil - straight.
func explain(err error, via *url.URL) error {
	var dns *net.DNSError
	var op *net.OpError
	say := lang.T("No connection to GitHub, where the model comes from. Check the internet and the VPN and put the tick again.", "Нет связи с GitHub, откуда скачивается модель. Проверьте интернет и VPN и поставьте галочку снова.")
	switch {
	case via != nil && errors.As(err, &op) && op.Op == "proxyconnect", via != nil && errors.As(err, &op) && op.Op == "dial":
		say = lang.F("Windows is set to reach the internet through a proxy or a VPN (%s), but it does not answer. Turn the VPN on and put the tick again.", "Windows настроена выходить в интернет через прокси или VPN (%s), но он не отвечает. Включите VPN и поставьте галочку снова.", via.Host)
	case forbidden(err):
		say = lang.T("The VPN or the Windows firewall does not let the program out to the internet. Check that the VPN is on and put the tick again.", "VPN или защита Windows не пускает программу в интернет. Проверьте, что VPN включён, и поставьте галочку снова.")
	case errors.As(err, &dns):
		say = lang.T("No internet, or the network does not find GitHub. Check the connection and put the tick again.", "Нет интернета, или сеть не находит GitHub. Проверьте связь и поставьте галочку снова.")
	}
	return &NetError{say, err}
}
