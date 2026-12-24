// SPDX-License-Identifier: MIT

//go:build js && wasm

package main

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminrpc"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResp(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

func waitAdmin(t *testing.T, f *render.Fixture, timeout time.Duration, ok func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		f.Stabilize()
		if ok() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func findButtonByText(f *render.Fixture, want string) *render.QueryNode {
	for _, btn := range f.AllByTag("button") {
		if strings.TrimSpace(btn.Text()) == want {
			return btn
		}
	}
	return nil
}

// Regression test for #905: auditView and readyView share the same leading DOM
// shape. Returning both with distinct keys ensures navigating to Audit log and
// back keeps every overview stat card populated, including Total users.
func TestAuditLogBackKeepsTotalUsers(t *testing.T) {
	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Path == "/v1/admin/session":
			return jsonResp(`{"authenticated":true,"userId":"owner-1","username":"owner","role":"admin","expiresIn":3600}`), nil
		case strings.HasSuffix(r.URL.Path, adminrpc.ProcGetOverview):
			return jsonResp(`{"totalUsers":42,"subsActive":10,"subsTrialing":2,"subsPastDue":1,"subsCanceled":3,"estimatedMrrCents":12345,"totalBlobBytes":2048,"todayRequests":7,"todayTokens":900,"day":"2026-12-24"}`), nil
		case strings.HasSuffix(r.URL.Path, adminrpc.ProcListUsers):
			return jsonResp(`{"users":[],"hasMore":false}`), nil
		case strings.HasSuffix(r.URL.Path, adminrpc.ProcListPendingDevices):
			return jsonResp(`{"devices":[]}`), nil
		case strings.HasSuffix(r.URL.Path, adminrpc.ProcListAuditEvents):
			return jsonResp(`{"events":[{"id":1,"timestamp":"2026-12-24T05:00:00Z","actorId":"owner-1","action":"login","targetType":"session","targetId":"s1","ip":"127.0.0.1"}]}`), nil
		default:
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{}`)),
			}, nil
		}
	})

	prevLS := js.Global().Get("localStorage")
	getItem := js.FuncOf(func(js.Value, []js.Value) any { return js.Null() })
	setItem := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	removeItem := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	ls := js.Global().Get("Object").New()
	ls.Set("getItem", getItem)
	ls.Set("setItem", setItem)
	ls.Set("removeItem", removeItem)
	js.Global().Set("localStorage", ls)
	t.Cleanup(func() {
		js.Global().Set("localStorage", prevLS)
		getItem.Release()
		setItem.Release()
		removeItem.Release()
	})

	f := render.New(t)
	defer f.Cleanup()
	f.Render(ui.CreateElement(App))

	if !waitAdmin(t, f, 3*time.Second, func() bool {
		return findButtonByText(f, "Audit log") != nil
	}) {
		t.Fatalf("overview did not load: %s", f.Text())
	}
	checkStatCards := func(when string) {
		t.Helper()
		var cards []*render.QueryNode
		for _, div := range f.AllByTag("div") {
			if strings.Contains(div.Attr("class"), "stat-card") {
				cards = append(cards, div)
			}
		}
		if len(cards) == 0 {
			t.Fatalf("%s: no stat-card elements rendered: %s", when, f.Text())
		}
		var sawTotalUsers bool
		for _, card := range cards {
			var label, value string
			for _, child := range card.Children() {
				cls := child.Attr("class")
				if strings.Contains(cls, "stat-label") {
					label = strings.TrimSpace(child.Text())
				}
				if strings.Contains(cls, "stat-value") {
					value = strings.TrimSpace(child.Text())
				}
			}
			if value == "" {
				t.Errorf("%s: stat card %q is empty", when, label)
			}
			if label == "Total users" {
				sawTotalUsers = true
				if value != "42" {
					t.Errorf("%s: Total users = %q, want %q", when, value, "42")
				}
			}
		}
		if !sawTotalUsers {
			t.Fatalf("%s: Total users stat card missing: %s", when, f.Text())
		}
	}

	checkStatCards("initial overview")

	findButtonByText(f, "Audit log").Click()
	if !waitAdmin(t, f, 3*time.Second, func() bool {
		return findButtonByText(f, "← Back") != nil
	}) {
		t.Fatalf("audit log did not open: %s", f.Text())
	}

	findButtonByText(f, "← Back").Click()
	if !waitAdmin(t, f, 3*time.Second, func() bool {
		return findButtonByText(f, "Audit log") != nil
	}) {
		t.Fatalf("overview did not return after closing audit log: %s", f.Text())
	}

	checkStatCards("after returning from audit log")
}
