package speech

import (
	"errors"
	"net/http"
	"net/url"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winhttp    = windows.NewLazySystemDLL("winhttp.dll")
	globalFree = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalFree")
)

// systemProxy - the way Windows itself and the browsers go: a VPN program sets it, and may let nobody out past it. It is
// asked for at every download: a VPN is switched on and off while the program runs.
func systemProxy(r *http.Request) (*url.URL, error) {
	if u, err := http.ProxyFromEnvironment(r); u != nil || err != nil {
		return u, err
	}
	return windowsProxy(r.URL.String()).pick(r.URL), nil
}

func windowsProxy(to string) proxySettings {
	var c struct { // WINHTTP_CURRENT_USER_IE_PROXY_CONFIG
		detect            int32
		auto, server, not *uint16
	}
	if r, _, _ := winhttp.NewProc("WinHttpGetIEProxyConfigForCurrentUser").Call(uintptr(unsafe.Pointer(&c))); r == 0 {
		return proxySettings{}
	}
	auto, p := take(c.auto), proxySettings{take(c.server), take(c.not)}
	if auto != "" {
		if a, ok := byScript(auto, to); ok {
			return a
		}
	}
	return p
}

// byScript - a network with a proxy script (offices have them).
func byScript(script, to string) (proxySettings, bool) {
	ses, _, _ := winhttp.NewProc("WinHttpOpen").Call(0, 1 /* no proxy */, 0, 0, 0)
	if ses == 0 {
		return proxySettings{}, false
	}
	defer winhttp.NewProc("WinHttpCloseHandle").Call(ses)
	s, err1 := windows.UTF16PtrFromString(script)
	u, err2 := windows.UTF16PtrFromString(to)
	if err1 != nil || err2 != nil {
		return proxySettings{}, false
	}
	opt := struct { // WINHTTP_AUTOPROXY_OPTIONS
		flags, detect uint32
		url           *uint16
		reserved      uintptr
		reserved2     uint32
		logon         int32
	}{flags: 2 /* CONFIG_URL */, url: s, logon: 1}
	var info struct { // WINHTTP_PROXY_INFO
		access      uint32
		server, not *uint16
	}
	if r, _, _ := winhttp.NewProc("WinHttpGetProxyForUrl").Call(ses, uintptr(unsafe.Pointer(u)), uintptr(unsafe.Pointer(&opt)),
		uintptr(unsafe.Pointer(&info))); r == 0 {
		return proxySettings{}, false
	}
	return proxySettings{take(info.server), take(info.not)}, true
}

// take a string that Windows has given: ours to free.
func take(p *uint16) string {
	if p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	globalFree.Call(uintptr(unsafe.Pointer(p)))
	return s
}

// forbidden - a firewall or a VPN's guard has not let the program out.
func forbidden(err error) bool { return errors.Is(err, windows.WSAEACCES) }
