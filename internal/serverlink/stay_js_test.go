// SPDX-License-Identifier: MIT

//go:build js && wasm

package serverlink

import (
	"context"
	"io"
	"strconv"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/serverlink/likebrowser"
)

func init() { likebrowser.Done() }

// asked is what fetch was called with.
type asked struct{ url, redirect, credentials, authorization string }

// fetches puts a stand-in in the place of fetch. body makes the answer.
func fetches(t *testing.T, body func() any) *[]asked {
	t.Helper()
	var all []asked
	before := js.Global().Get("fetch")
	stand := js.FuncOf(func(_ js.Value, args []js.Value) any {
		o := args[1]
		a := asked{url: args[0].String(), redirect: o.Get("redirect").String(), credentials: o.Get("credentials").String()}
		if v := o.Get("headers").Call("get", "Authorization"); v.Type() == js.TypeString {
			a.authorization = v.String()
		}
		all = append(all, a)
		return js.Global().Get("Promise").Call("resolve", js.Global().Get("Response").New(body()))
	})
	js.Global().Set("fetch", stand)
	t.Cleanup(func() { js.Global().Set("fetch", before); stand.Release() })
	return &all
}

// fetch follows a redirect by itself when it is not told otherwise.
func TestFetchIsToldToFollowNoRedirect(t *testing.T) {
	all := fetches(t, func() any {
		return `{"serverId":"s","apiVersion":"1","userId":"u","accessToken":"new","expiresIn":900}`
	})
	const address = "https://one.example"
	server, code := connection.Server{ID: "s", Address: address}, connection.NewSecret("a-made-up-credential")
	link := New(Options{Page: address, Cookie: func(string) string { return "mark" }})
	if _, err := link.Look(t.Context(), address); err != nil {
		t.Fatal(err)
	}
	if _, err := link.SignIn(t.Context(), server, connection.Way{Kind: connection.WithAccessCode, Code: code.Open()}); err != nil {
		t.Fatal(err)
	}
	answer, err := link.Send(t.Context(), server, code, connection.Request{Method: "POST", Path: "/v1/files", Body: []byte("x")})
	if err != nil {
		t.Fatal(err)
	}
	_ = answer.Body.Close()
	grant, err := link.Renew(t.Context(), connection.Record{Server: server, Credential: connection.Cookie})
	if err != nil {
		t.Fatal(err)
	}
	// The server must not hear from the new credential before the record has it.
	if last := (*all)[len(*all)-1]; last.url != address+"/v1/auth/refresh" {
		t.Errorf("the renewal went on to ask %+v", last)
	}
	if _, err := link.Subscription(t.Context(), server, grant.Short); err != nil {
		t.Fatal(err)
	}
	if err := link.End(t.Context(), connection.Record{Server: server, Credential: connection.Cookie}, code); err != nil {
		t.Fatal(err)
	}
	want := []asked{
		{address + "/v1/version", "error", "omit", ""},
		{address + "/v1/me", "error", "omit", "Bearer " + code.Open()},
		{address + "/v1/files", "error", "omit", "Bearer " + code.Open()},
		{address + "/v1/auth/refresh", "error", "same-origin", ""},
		{address + "/v1/me", "error", "omit", "Bearer new"},
		{address + "/v1/auth/refresh/logout", "error", "same-origin", ""},
	}
	if len(*all) != len(want) {
		t.Fatalf("fetch was called %d times: %+v", len(*all), *all)
	}
	for i := range want {
		if (*all)[i] != want[i] {
			t.Errorf("call %d: %+v, want %+v", i, (*all)[i], want[i])
		}
	}
}

// The other half: what fetch does when it is told so. Here it is the fetch of Node, with a server that
// sends every request on to another address.
func TestFetchStopsAtARedirect(t *testing.T) {
	asked, reached := 0, 0
	http := js.Global().Get("process").Call("getBuiltinModule", "node:http")
	listen := func(answer func(request, response js.Value)) string {
		handle := js.FuncOf(func(_ js.Value, args []js.Value) any { answer(args[0], args[1]); return nil })
		server := http.Call("createServer", handle)
		ready := make(chan struct{})
		up := js.FuncOf(func(js.Value, []js.Value) any { close(ready); return nil })
		server.Call("listen", 0, "127.0.0.1", up)
		<-ready
		t.Cleanup(func() { server.Call("closeAllConnections"); server.Call("close"); handle.Release(); up.Release() })
		return "http://127.0.0.1:" + strconv.Itoa(server.Call("address").Get("port").Int())
	}
	other := listen(func(_, response js.Value) {
		reached++
		response.Call("end", "{}")
	})
	status := 302
	first := listen(func(_, response js.Value) {
		asked++
		response.Call("writeHead", status, map[string]any{"Location": other + "/taken"})
		response.Call("end")
	})
	link := New(Options{})
	for _, status = range []int{301, 302, 303, 307, 308} {
		if _, err := link.Look(t.Context(), first); err == nil {
			t.Errorf("%d: looking worked", status)
		}
		answer, err := link.Send(t.Context(), connection.Server{ID: "s", Address: first}, connection.NewSecret("a-made-up-credential"), connection.Request{Method: "POST", Path: "/v1/files", Body: []byte("x")})
		if err == nil {
			_ = answer.Body.Close()
			t.Errorf("%d: sending worked", status)
		}
	}
	if asked != 10 || reached != 0 {
		t.Errorf("%d requests arrived at the server, want 10, and %d at the other address, want none", asked, reached)
	}
}

// The browser ends a body that is given up as if it were complete.
func TestABodyStopsWithTheSignIn(t *testing.T) {
	start := js.FuncOf(func(_ js.Value, args []js.Value) any {
		args[0].Call("enqueue", js.Global().Get("TextEncoder").New().Call("encode", "part"))
		return nil
	})
	defer start.Release()
	fetches(t, func() any {
		return js.Global().Get("ReadableStream").New(map[string]any{"start": start})
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	answer, err := New(Options{}).Send(ctx, connection.Server{Address: "https://one.example"}, connection.NewSecret("x"), connection.Request{Method: "GET", Path: "/x"})
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, cancel)
	if _, err := io.ReadAll(answer.Body); err != context.Canceled {
		t.Errorf("%v, want that it was given up", err)
	}
}
