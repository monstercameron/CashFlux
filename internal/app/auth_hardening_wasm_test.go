// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

type captureHTTPTransport struct {
	mu   sync.Mutex
	reqs []*http.Request
	body string
}

func (c *captureHTTPTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	c.mu.Lock()
	c.reqs = append(c.reqs, req)
	body := c.body
	c.mu.Unlock()
	if body == "" {
		body = `{}`
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}, nil
}

func TestSessionFetchCallsRefuseRedirects(t *testing.T) {
	oldFetch := js.Global().Get("fetch")
	var redirects []string
	fetch := js.FuncOf(func(_ js.Value, args []js.Value) any {
		r := ""
		if len(args) > 1 && args[1].Truthy() {
			v := args[1].Get("redirect")
			if v.Type() == js.TypeString {
				r = v.String()
			}
		}
		redirects = append(redirects, r)
		return js.Global().Get("Promise").Call("reject", js.Global().Get("Error").New("redirect blocked"))
	})
	js.Global().Set("fetch", fetch)
	t.Cleanup(func() {
		js.Global().Set("fetch", oldFetch)
		fetch.Release()
	})

	_ = sessionHTTP(context.Background(), "https://server.test", "/v1/auth/session/csrf", "tok", "", true, nil, nil)
	_, _ = fetchCookieRefresh(context.Background(), "https://server.test", "csrf-1")
	_ = fetchRequestStatus("https://server.test/v1/auth/refresh/logout", js.Global().Get("Object").New(), "sign-out")
	_, _, _ = fetchResponseBody("https://server.test/v1/auth/refresh/sessions", js.Global().Get("Object").New(), "devices")

	if len(redirects) != 4 {
		t.Fatalf("captured %d fetch calls, want 4", len(redirects))
	}
	for i, got := range redirects {
		if got != "error" {
			t.Errorf("fetch call %d redirect = %q, want %q", i, got, "error")
		}
	}
}

func TestHTTPHelpersRefuseRedirects(t *testing.T) {
	oldClientRT, oldDefaultRT := http.DefaultClient.Transport, http.DefaultTransport
	rt := &captureHTTPTransport{body: `{"serverId":"srv-1","userId":"usr-1","status":"active"}`}
	http.DefaultClient.Transport = rt
	http.DefaultTransport = rt
	t.Cleanup(func() {
		http.DefaultClient.Transport = oldClientRT
		http.DefaultTransport = oldDefaultRT
	})

	if _, err := stableSessionServerID(context.Background(), "https://server.test"); err != nil {
		t.Fatalf("stableSessionServerID: %v", err)
	}
	if _, ok := refreshSignedInUserID("https://server.test", "tok-1"); !ok {
		t.Fatal("refreshSignedInUserID did not succeed")
	}
	done := make(chan struct{}, 1)
	fetchBillingStatus("https://server.test", "tok-1", func(billingStatus) { done <- struct{}{} })
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("fetchBillingStatus timed out")
	}

	rt.mu.Lock()
	reqs := append([]*http.Request(nil), rt.reqs...)
	rt.mu.Unlock()
	if len(reqs) < 3 {
		t.Fatalf("captured %d HTTP requests, want at least 3", len(reqs))
	}
	for _, req := range reqs {
		if got := req.Header.Get("js.fetch:redirect"); got != "error" {
			t.Errorf("%s %s: js.fetch:redirect = %q, want error", req.Method, req.URL, got)
		}
	}
}

func TestEffectiveServerTokenRefusesOtherOrigin(t *testing.T) {
	enc35ResetPage()
	t.Cleanup(enc35ResetPage)

	uistate.SetAuthAccessToken("https://one.test", "rotating-one")

	same := prefs.Default()
	same.ServerURL = "https://one.test"
	if got := effectiveServerToken(same); got != "rotating-one" {
		t.Fatalf("same origin token = %q, want rotating-one", got)
	}

	other := prefs.Default()
	other.ServerURL = "https://two.test"
	other.ServerToken = "static-two"
	if got := effectiveServerToken(other); got != "static-two" {
		t.Fatalf("other origin token = %q, want static-two", got)
	}
	other.ServerToken = ""
	if got := effectiveServerToken(other); got != "" {
		t.Fatalf("other origin without static token = %q, want empty", got)
	}
}

func setActiveRefreshScope(scope refreshScope) {
	s := scope
	pageRefreshState.Lock()
	pageRefreshState.scope, pageRefreshState.ready, pageRefreshState.blocked = &s, true, false
	pageRefreshState.Unlock()
}

func TestSignOutSurfacesUnreachableServerAfterReload(t *testing.T) {
	enc39Page(t)
	enc35ResetPage()
	js.Global().Call("eval", `if (globalThis.document && !globalThis.document.addEventListener) {
		globalThis.document.addEventListener = function() {};
		globalThis.document.removeEventListener = function() {};
	}`)
	browserstore.Remove(signOutRevokeNoticeKey)
	t.Cleanup(func() { browserstore.Remove(signOutRevokeNoticeKey) })

	scope := refreshScope{
		ServerID:  "srv-offline-signout",
		AccountID: "acct-offline-signout",
		Endpoint:  "https://offline-signout.test",
		Mode:      authRefreshModeEncrypted,
	}
	pair := backendrpc.TokenPairResponse{AccessToken: "acc-1", RefreshToken: "ref-1", ExpiresInSeconds: 900}
	if err := enc33Result(t, func(done func(error)) { saveScopedSessionThen(nil, scope, pair, done) }); err != nil {
		t.Fatal(err)
	}
	setActiveRefreshScope(scope)
	uistate.SetAuthAccessToken(scope.Endpoint, pair.AccessToken)
	browserstore.SetMemory(authRefreshTokenKey, pair.RefreshToken)
	browserstore.SetMemory(authRefreshModeKey, scope.Mode)

	// Server unreachable during logout: local sign-out succeeds, and a post-reload warning is recorded.
	js.Global().Get("__enc35RPC").Set("error", "Unavailable")
	pr := prefs.Default()
	pr.ServerURL = scope.Endpoint
	if err := enc33Result(t, func(done func(error)) { endPageSessionThen(pr, done) }); err != nil {
		t.Fatalf("endPageSessionThen: %v", err)
	}

	var dialog state.Atom[*uistate.DialogRequest]
	f := render.New(t)
	t.Cleanup(f.Cleanup)
	f.Render(uic.CreateElement(func() uic.Node {
		dialog = uistate.UseDialog()
		uistate.UseNotice()
		return Body(uic.CreateElement(DialogHost))
	}))
	f.Stabilize()
	dialog.Set(nil)
	f.Stabilize()

	ShowPendingSignOutNotice()
	enc39WaitUntil(t, func() bool { return dialog.Get() != nil }, "sign-out offline warning dialog did not appear")
	f.Stabilize()
	asked := dialog.Get()
	text := asked.Message + "\n" + strings.Join(asked.Lines, "\n")
	for _, want := range []string{"https://offline-signout.test", "30 days", "Devices"} {
		if !strings.Contains(text, want) {
			t.Errorf("sign-out warning missing %q:\n%s", want, text)
		}
	}
	asked.OnResult(true, "")
	f.Stabilize()
	dialog.Set(nil)
	f.Stabilize()

	// Consumed once (durably removed): calling ShowPendingSignOutNotice again does not re-open it.
	browserstore.Barrier()
	if _, present, err := browserstore.GetSecure(signOutRevokeNoticeKey); err != nil || present {
		t.Fatalf("sign-out notice still persisted after consumption: present=%v err=%v", present, err)
	}
	ShowPendingSignOutNotice()
	time.Sleep(50 * time.Millisecond)
	if dialog.Get() != nil {
		t.Fatal("sign-out notice reappeared after being shown")
	}
}

func TestFallbackTokenLockCoordinatesWithoutWebLocks(t *testing.T) {
	oldNavDesc := js.Global().Get("Object").Call("getOwnPropertyDescriptor", js.Global(), "navigator")
	oldLS := js.Global().Get("localStorage")
	oldTTL, oldRenew, oldClaim, oldPoll, oldTimeout := tokenLockLeaseTTL, tokenLockRenewInterval, tokenLockClaimWait, tokenLockPollInterval, tokenLockAcquireTimeout
	t.Cleanup(func() {
		if oldNavDesc.Truthy() {
			js.Global().Get("Object").Call("defineProperty", js.Global(), "navigator", oldNavDesc)
		} else {
			js.Global().Delete("navigator")
		}
		js.Global().Set("localStorage", oldLS)
		tokenLockLeaseTTL, tokenLockRenewInterval, tokenLockClaimWait, tokenLockPollInterval, tokenLockAcquireTimeout = oldTTL, oldRenew, oldClaim, oldPoll, oldTimeout
	})

	enc33SetGlobal("navigator", map[string]any{})
	js.Global().Call("eval", `(function(){
		var m = new Map();
		globalThis.localStorage = {
			getItem: function(k){ return m.has(k) ? m.get(k) : null; },
			setItem: function(k, v){ m.set(String(k), String(v)); },
			removeItem: function(k){ m.delete(String(k)); }
		};
	})()`)
	tokenLockLeaseTTL = 120 * time.Millisecond
	tokenLockRenewInterval = 35 * time.Millisecond
	tokenLockClaimWait = 10 * time.Millisecond
	tokenLockPollInterval = 10 * time.Millisecond
	tokenLockAcquireTimeout = 2 * time.Second

	// Two simulated tabs (distinct owners sharing localStorage) must not overlap,
	// and a long holder renews its lease past the initial TTL.
	var active, maxActive atomic.Int32
	var wg sync.WaitGroup
	wg.Add(2)
	for _, owner := range []string{"tab-A", "tab-B"} {
		go func(id string) {
			defer wg.Done()
			if !withStorageRefreshLock(id, func() {
				cur := active.Add(1)
				for {
					prev := maxActive.Load()
					if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
						break
					}
				}
				time.Sleep(160 * time.Millisecond) // longer than lease TTL: tests renewal
				active.Add(-1)
			}) {
				t.Errorf("%s failed to acquire fallback lock", id)
			}
		}(owner)
	}
	wg.Wait()
	if maxActive.Load() != 1 {
		t.Fatalf("max concurrent holders = %d, want 1", maxActive.Load())
	}

	// Expired lease left behind by a crashed tab is taken over cleanly.
	expired, _ := connection.NewLease("crashed-tab", time.Now(), -time.Second).Encode()
	js.Global().Get("localStorage").Call("setItem", tokenRefreshLockStorageKey, expired)
	ran := false
	withTokenRefreshLock(func() { ran = true })
	if !ran {
		t.Fatal("withTokenRefreshLock did not take over expired lease")
	}

	// Active lease held by another tab past acquire timeout fails closed.
	tokenLockAcquireTimeout = 40 * time.Millisecond
	held, _ := connection.NewLease("other-live-tab", time.Now(), time.Minute).Encode()
	js.Global().Get("localStorage").Call("setItem", tokenRefreshLockStorageKey, held)
	ran = false
	withTokenRefreshLock(func() { ran = true })
	if ran {
		t.Fatal("withTokenRefreshLock ran while another tab held an active lease")
	}
}

func TestRejectedRefreshReReadsRotatedCredential(t *testing.T) {
	enc39Page(t)
	enc35ResetPage()
	oldApp := appstate.Default
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	appstate.Default = app
	t.Cleanup(func() { appstate.Default = oldApp })

	scope := refreshScope{
		ServerID:  "srv-reread",
		AccountID: "acct-reread",
		Endpoint:  "https://reread.test",
		Mode:      authRefreshModeEncrypted,
	}
	initial := backendrpc.TokenPairResponse{AccessToken: "acc-old", RefreshToken: "ref-old", ExpiresInSeconds: 900}
	if err := enc33Result(t, func(done func(error)) { saveScopedSessionThen(nil, scope, initial, done) }); err != nil {
		t.Fatal(err)
	}
	setActiveRefreshScope(scope)
	uistate.SetAuthAccessToken(scope.Endpoint, initial.AccessToken)
	browserstore.SetMemory(authRefreshTokenKey, initial.RefreshToken)
	browserstore.SetMemory(authRefreshModeKey, scope.Mode)

	// Simulate another tab rotating the stored credential right as the first attempt fails Unauthenticated.
	s := scopedRefreshSession{scope: scope}
	_, rawBefore, _, err := s.load()
	if err != nil {
		t.Fatal(err)
	}
	attempt := 0
	var seenTokens []string
	err = s.refreshFirst(context.Background(), func(_ context.Context, tok string) (backendrpc.TokenPairResponse, error) {
		attempt++
		seenTokens = append(seenTokens, tok)
		if attempt == 1 {
			if saveErr := saveRefreshCredential(scope, "ref-from-other-tab", rawBefore); saveErr != nil {
				t.Fatal(saveErr)
			}
			return backendrpc.TokenPairResponse{}, &rpcprotocol.Error{Code: "Unauthenticated", Message: "token already rotated"}
		}
		return backendrpc.TokenPairResponse{AccessToken: "acc-fresh", RefreshToken: "ref-fresh", ExpiresInSeconds: 900}, nil
	})
	if err != nil {
		t.Fatalf("refreshFirst failed despite newer stored token: %v", err)
	}
	if len(seenTokens) != 2 || seenTokens[0] != "ref-old" || seenTokens[1] != "ref-from-other-tab" {
		t.Fatalf("seen refresh tokens = %v, want [ref-old ref-from-other-tab]", seenTokens)
	}
	if got := uistate.EffectiveServerToken(scope.Endpoint, ""); got != "acc-fresh" {
		t.Fatalf("active token = %q, want acc-fresh", got)
	}
}
