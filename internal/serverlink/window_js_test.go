// SPDX-License-Identifier: MIT

//go:build js && wasm

package serverlink

import (
	"context"
	"os"
	"regexp"
	"syscall/js"
	"testing"
	"time"
)

// popups stands in for window.open. It keeps what was asked of it.
type popups struct {
	address, closed string
	last            js.Value
}

func opens(t *testing.T, blocked bool) *popups {
	t.Helper()
	p := &popups{}
	object := js.Global().Get("Object")
	goes := js.FuncOf(func(_ js.Value, args []js.Value) any { p.address = args[0].String(); return nil })
	closes := js.FuncOf(func(js.Value, []js.Value) any { p.closed += "x"; return nil })
	open := js.FuncOf(func(_ js.Value, args []js.Value) any {
		if args[0].String() != "about:blank" {
			t.Errorf("it opens %s", args[0].String())
		}
		if blocked {
			return nil
		}
		at := object.New()
		at.Set("replace", goes)
		p.last = object.New()
		p.last.Set("location", at)
		p.last.Set("closed", false)
		p.last.Set("opener", "the app")
		p.last.Set("close", closes)
		return p.last
	})
	js.Global().Set("open", open)
	t.Cleanup(func() { js.Global().Delete("open"); open.Release(); goes.Release(); closes.Release() })
	return p
}

var script = regexp.MustCompile(`(?s)<script>(.*)</script>`)

// lands runs the script of the page that the window ends on.
func lands(t *testing.T, address string) (left string, closed bool) {
	t.Helper()
	page, err := os.ReadFile("../../web/signed-in.html")
	if err != nil {
		t.Fatal(err)
	}
	m := script.FindSubmatch(page)
	if m == nil {
		t.Fatal("the page has no script")
	}
	run := js.Global().Get("Function").New("address", `
		const location = new URL(address), window = { close() { this.closed = true; } }, history = { replaceState(a, b, to) { this.to = to; } };
		`+string(m[1])+`
		return { left: history.to, closed: window.closed === true };`)
	said := run.Invoke(address)
	return said.Get("left").String(), said.Get("closed").Bool()
}

func TestTheWindowComesBack(t *testing.T) {
	p := opens(t, false)
	windows := Windows{Landing: "https://app.example/signed-in.html"}
	other, err := windows.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	window, err := windows.Open()
	if err != nil || !p.last.Get("opener").IsNull() {
		t.Fatalf("a page in the window can reach the app: %v", err)
	}
	if other.Back() == window.Back() {
		t.Error("two tries have the same name")
	}
	go func() {
		time.Sleep(20 * time.Millisecond)
		lands(t, other.Back()+"#oauthCode=of-another-try")
		if left, closed := lands(t, window.Back()+"#oauthCode=the-code"); left != "/signed-in.html" || !closed {
			t.Errorf("the page leaves %q in the address and is closed: %v", left, closed)
		}
		lands(t, window.Back()+"#oauthCode=a-second-one")
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	code, err := window.Visit(ctx, "https://one.example/v1/auth/github?x=1")
	if err != nil || code != "the-code" || p.address != "https://one.example/v1/auth/github?x=1" {
		t.Errorf("%q, %v, at %s", code, err, p.address)
	}
	window.Close()
	window.Close()
	if p.closed != "x" {
		t.Errorf("closed %d times", len(p.closed))
	}
	if _, err := window.Visit(ctx, "https://one.example"); err != errClosed {
		t.Errorf("a closed window: %v", err)
	}
}

// At the address of the app the server gives a cookie, and the window comes back without a code.
func TestTheWindowComesBackWithoutACode(t *testing.T) {
	opens(t, false)
	window, err := Windows{Landing: "https://app.example/signed-in.html"}.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer window.Close()
	go func() { time.Sleep(20 * time.Millisecond); lands(t, window.Back()) }()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if code, err := window.Visit(ctx, "https://app.example/v1/auth/github"); err != nil || code != "" {
		t.Errorf("%q, %v", code, err)
	}
}

func TestAWindowThatDoesNotComeBack(t *testing.T) {
	p := opens(t, false)
	window, err := Windows{Landing: "https://app.example/signed-in.html"}.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer window.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := window.Visit(ctx, "https://one.example"); err != context.DeadlineExceeded {
		t.Errorf("nobody came back: %v", err)
	}
	p.last.Set("closed", true)
	if _, err := window.Visit(t.Context(), "https://one.example"); err != errClosed {
		t.Errorf("the person closed it: %v", err)
	}
	opens(t, true)
	if _, err := (Windows{}).Open(); err != errNoWindow {
		t.Errorf("a blocked window: %v", err)
	}
}
