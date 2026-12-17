// Command demo is the online demo: ONISM's own engine, running inside the
// visitor's browser with made-up data (internal/demo). `make demo` builds it.
//
// The page (demo/demo.js) hands it the requests that the app's page makes.
// Everything lives in the page's memory and is gone when it is closed.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall/js"
	"time"

	"vault/internal/cli"
	"vault/internal/demo"
	"vault/internal/remote"
	"vault/internal/vcrypto"
)

const (
	token = "demo"
	host  = "127.0.0.1:8787"
)

func main() {
	page := js.Global().Get("OnismDemo")
	step := func(n int) { page.Call("step", n) }
	if err := start(page, step); err != nil {
		page.Call("failed", err.Error())
		return
	}
	select {}
}

func start(page js.Value, step func(int)) error {
	// Nothing here is secret, and a phone's browser shouldn't need 128 MB.
	vcrypto.MinMemKiB, vcrypto.DefaultKDF.MemKiB, vcrypto.DefaultKDF.Time = 1024, 4096, 1
	_ = os.Setenv("HOME", "/home/demo")
	_ = os.Setenv("VAULT_HOME", "/home/demo/vault")
	_ = os.Setenv("VAULT_CONFIG", "/home/demo/config.toml")
	if err := os.MkdirAll("/home/demo", 0o700); err != nil {
		return err
	}
	if err := os.WriteFile("/home/demo/config.toml", []byte("device = \"demo\"\ncheck_updates = false\nlock_minutes = 120\n"), 0o600); err != nil {
		return err
	}
	w := demo.NewWorld()
	remote.Dial, remote.Web = w.Dial, w.Internet()
	home, h, err := cli.DemoHandler(token)
	if err != nil {
		return err
	}

	n := 0 // things set up so far
	call := func(method, path string, body any) (map[string]any, error) {
		n++
		step(n)
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r := httptest.NewRequest(method, "http://"+host+path, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code/100 != 2 {
			return nil, &demo.CallError{Status: rec.Code, Body: rec.Body.Bytes()}
		}
		var m map[string]any
		err = json.Unmarshal(rec.Body.Bytes(), &m)
		return m, err
	}
	if err := w.Seed(home, call); err != nil {
		return err
	}

	step = func(int) {}
	// The servers are looked at every minute, as the app's timer does.
	go func() {
		for range time.Tick(time.Minute) {
			_, _ = call("POST", "/api/x/monitor/run", map[string]any{})
		}
	}()
	page.Call("ready", token, js.FuncOf(func(_ js.Value, a []js.Value) any { // (method, path, headers, body, done)
		method, path, done := a[0].String(), a[1].String(), a[4]
		head := http.Header{}
		for _, k := range []string{"Authorization", "Content-Type", "X-Onism-Bg", "X-Demo-Socket"} {
			if v := a[2].Get(strings.ToLower(k)); v.Type() == js.TypeString {
				head.Set(k, v.String())
			}
		}
		var body []byte
		if a[3].Truthy() {
			body = make([]byte, a[3].Length())
			js.CopyBytesToGo(body, a[3])
		}
		go answer(h, method, path, head, body, done)
		return nil
	}))
	return nil
}

func answer(h http.Handler, method, path string, head http.Header, body []byte, done js.Value) {
	r, err := http.NewRequest(method, "http://"+host+path, bytes.NewReader(body))
	if err != nil {
		done.Invoke(400, js.Null(), js.Null())
		return
	}
	r.Header, r.RemoteAddr, r.RequestURI = head, "127.0.0.1:40000", path
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			if p := recover(); p != nil {
				fmt.Fprintln(os.Stderr, "demo:", p)
				rec = httptest.NewRecorder()
				rec.WriteHeader(500)
			}
		}()
		h.ServeHTTP(rec, r)
	}()
	res := rec.Result()
	b, _ := io.ReadAll(res.Body)
	out := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(out, b)
	hs := js.Global().Get("Object").New()
	for k := range res.Header {
		hs.Set(k, res.Header.Get(k))
	}
	done.Invoke(res.StatusCode, hs, out)
}
