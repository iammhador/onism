package remote

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// httpClient has sane timeouts. On Android, a Go binary built without cgo
// can't find a DNS server (there is no /etc/resolv.conf), so it uses
// $VAULT_DNS (set by the Android app), else Termux's resolv.conf, else 1.1.1.1.
func httpClient() *http.Client {
	if Web != nil {
		return &http.Client{Transport: Web, Timeout: 60 * time.Second}
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if runtime.GOOS == "android" {
		ns := androidNameserver()
		dialer.Resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				d := net.Dialer{Timeout: 5 * time.Second}
				return d.DialContext(ctx, network, ns)
			},
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = dialer.DialContext
	tr.TLSHandshakeTimeout = 10 * time.Second
	tr.ResponseHeaderTimeout = 20 * time.Second
	return &http.Client{Transport: tr, Timeout: 60 * time.Second}
}

func androidNameserver() string {
	// The Android app passes the phone's DNS servers (it can ask Android;
	// a static Go binary can't).
	for _, s := range strings.Split(os.Getenv("VAULT_DNS"), ",") {
		if s = strings.TrimSpace(s); s != "" && net.ParseIP(s) != nil {
			return net.JoinHostPort(s, "53")
		}
	}
	paths := []string{"/data/data/com.termux/files/usr/etc/resolv.conf"}
	if p := os.Getenv("PREFIX"); p != "" {
		paths = append([]string{filepath.Join(p, "etc", "resolv.conf")}, paths...)
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) >= 2 && fs[0] == "nameserver" {
				f.Close()
				return net.JoinHostPort(fs[1], "53")
			}
		}
		f.Close()
	}
	return "1.1.1.1:53"
}

// HTTPClient is the same client for other outbound calls (the leak check),
// so DNS works on Android too.
func HTTPClient() *http.Client { return httpClient() }

// Web, when set, answers every web request instead of the internet. Only the
// browser demo sets it.
var Web http.RoundTripper

// Dial opens a TCP connection. The browser demo replaces it: there, the
// servers are made up and live in the page.
var Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
	return Dialer().DialContext(ctx, network, addr)
}

// Dialer is a TCP dialer whose DNS works on Android too (see httpClient).
func Dialer() *net.Dialer {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if runtime.GOOS == "android" {
		ns := androidNameserver()
		d.Resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
				dd := net.Dialer{Timeout: 5 * time.Second}
				return dd.DialContext(ctx, network, ns)
			},
		}
	}
	return d
}
