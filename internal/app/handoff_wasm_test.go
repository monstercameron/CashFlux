// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

type noRequests struct{ asked *[]string }

func (n noRequests) RoundTrip(req *http.Request) (*http.Response, error) {
	*n.asked = append(*n.asked, req.URL.String())
	return nil, errors.New("no request is expected")
}

// handoffPage is a page that was opened with this link.
type handoffPage struct {
	address  string // what the address bar shows, empty while nobody has changed it
	requests []string
	dialog   state.Atom[*uistate.DialogRequest]
	notice   state.Atom[uistate.Notice]
	fixture  *render.Fixture
	app      *appstate.App
}

func openLink(t *testing.T, link string) *handoffPage {
	t.Helper()
	return openLinkWith(t, link, func() uic.Node {
		return Div(uic.CreateElement(DialogHost))
	})
}

func openLinkWith(t *testing.T, link string, host func() uic.Node) *handoffPage {
	t.Helper()
	enc39Page(t)
	enc35ResetPage()
	// enc31FakeDocument omits document listeners used by overlay effects.
	js.Global().Call("eval", `if (globalThis.document && !globalThis.document.addEventListener) {
		globalThis.document.addEventListener = function() {};
		globalThis.document.removeEventListener = function() {};
	}`)
	page, oldApp := &handoffPage{}, appstate.Default
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	page.app, appstate.Default = app, app
	if err := uistate.PersistPrefs(prefs.Default()); err != nil {
		t.Fatal(err)
	}
	names := []string{"location", "history", "fetch"}
	old := make(map[string]js.Value)
	for _, name := range names {
		old[name] = js.Global().Get(name)
	}
	oldTransport := http.DefaultTransport
	http.DefaultTransport = noRequests{&page.requests}
	address := js.Global().Get("URL").New(link)
	js.Global().Set("location", map[string]any{"origin": address.Get("origin"), "href": link, "search": address.Get("search")})
	replace := js.FuncOf(func(_ js.Value, args []js.Value) any { page.address = args[2].String(); return nil })
	js.Global().Set("history", map[string]any{"replaceState": replace})
	fetch := js.FuncOf(func(_ js.Value, args []js.Value) any {
		page.requests = append(page.requests, js.Global().Get("String").Invoke(args[0]).String())
		return js.Global().Get("Promise").Call("reject", "no request is expected")
	})
	js.Global().Set("fetch", fetch)
	t.Cleanup(func() {
		appstate.Default, http.DefaultTransport = oldApp, oldTransport
		for _, name := range names {
			js.Global().Set(name, old[name])
		}
		replace.Release()
		fetch.Release()
	})

	oldStaleNotice, oldStaleLive := staleDatasetNotice, staleDatasetNoticeLive
	oldHostedRev, oldHostedRevLive := capturedHostedHydrationRev, hostedHydrationRevCaptured
	oldSyncAct, oldSyncActLive := capturedSyncActivity, syncActivityCaptured
	page.fixture = render.New(t)
	t.Cleanup(func() {
		staleDatasetNotice, staleDatasetNoticeLive = oldStaleNotice, oldStaleLive
		capturedHostedHydrationRev, hostedHydrationRevCaptured = oldHostedRev, oldHostedRevLive
		capturedSyncActivity, syncActivityCaptured = oldSyncAct, oldSyncActLive
		page.fixture.Cleanup()
	})
	page.fixture.Render(uic.CreateElement(func() uic.Node {
		page.dialog, page.notice = uistate.UseDialog(), uistate.UseNotice()
		return Body(host())
	}, nil))
	page.fixture.Stabilize()
	page.dialog.Set(nil)
	page.fixture.Stabilize()
	return page
}

// question waits until the person is asked.
func (p *handoffPage) question(t *testing.T) *uistate.DialogRequest {
	t.Helper()
	enc39WaitUntil(t, func() bool { return p.dialog.Get() != nil }, "nobody was asked")
	p.fixture.Stabilize()
	return p.dialog.Get()
}

// sent returns what went to a server: the calls of the services worker and all other requests.
func (p *handoffPage) sent() []string {
	out := slices.Clone(p.requests)
	calls := js.Global().Get("__enc35RPC").Get("calls")
	for i := range calls.Length() {
		out = append(out, calls.Index(i).Get("endpoint").String()+" "+calls.Index(i).Get("method").String()+" "+calls.Index(i).Get("payload").String())
	}
	return out
}

// Anybody can send a sign-in link. Until the person says yes it only leads to a question: no server is
// asked, nothing is saved, and the code is gone from the address bar.
func TestASignInLinkAsksFirst(t *testing.T) {
	page := openLink(t, "https://app.test/budget?activate=123456&view=month#top")
	before := prefs.Default()
	before.ServerURL, before.BackendDisabled = "https://old.test", true
	if err := uistate.PersistPrefs(before); err != nil {
		t.Fatal(err)
	}
	before = uistate.LoadPrefs()
	if err := page.app.PutAccount(domain.Account{
		ID: "jar", Name: "Jar", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		Currency: "USD", Type: domain.TypeCash, Class: domain.ClassAsset,
	}); err != nil {
		t.Fatal(err)
	}

	TryActivationHandoff()
	asked := page.question(t)
	if page.address != "/budget?view=month#top" {
		t.Errorf("the address bar shows %q", page.address)
	}
	if want := uistate.T("authCards.linkQuestion", "https://app.test"); asked.Message != want {
		t.Errorf("asked %q, want %q", asked.Message, want)
	}
	for _, want := range []string{uistate.T("authCards.linkHousehold"), uistate.T("authCards.linkBefore", "https://old.test"), "https://app.test"} {
		if !strings.Contains(page.fixture.Text(), want) {
			t.Errorf("%q is not on screen", want)
		}
	}
	unchanged := func(when string) {
		t.Helper()
		if got := page.sent(); len(got) != 0 {
			t.Errorf("%s this was sent: %v", when, got)
		}
		now := uistate.LoadPrefs()
		if now.ServerURL != before.ServerURL || now.ServerMode != before.ServerMode || now.BackendDisabled != before.BackendDisabled {
			t.Errorf("%s the connection is %q, %q, off %t", when, now.ServerURL, now.ServerMode, now.BackendDisabled)
		}
		if backendConnectionActive(now) || signedInForHandoff() {
			t.Errorf("%s the device is signed in", when)
		}
	}
	unchanged("before the answer")
	asked.OnResult(false, "")
	page.fixture.Stabilize()
	unchanged("after no")
}

// After yes the code goes to the server of this page, once. When it does not work the person is told.
func TestASignInLinkSignsInAfterYes(t *testing.T) {
	page := openLink(t, "https://app.test/?activate=123456")
	js.Global().Get("__enc35RPC").Set("error", "Unauthenticated")
	TryActivationHandoff()
	asked := page.question(t)
	if slices.Contains(asked.Lines, uistate.T("authCards.linkHousehold")) {
		t.Error("an empty device is said to have a household")
	}
	asked.OnResult(true, "")
	enc39WaitUntil(t, func() bool { return page.notice.Get().Text == uistate.T("authCards.linkUsed") }, "nobody was told that the link did not work")
	sent := page.sent()
	if len(sent) != 1 || !strings.HasPrefix(sent[0], "https://app.test ") || !strings.Contains(sent[0], "RedeemPairingCode") || !strings.Contains(sent[0], "123456") {
		t.Errorf("sent %v", sent)
	}
	if uistate.LoadPrefs().ServerURL == "https://app.test" {
		t.Error("a link that did not work has changed the server")
	}
}

// A device that is signed in is not asked, and the code is gone all the same.
func TestASignInLinkLeavesASignedInDeviceAlone(t *testing.T) {
	page := openLink(t, "https://app.test/?activate=123456")
	p := prefs.Default()
	p.ServerURL, p.ServerToken = "https://old.test", "made-up-code"
	if err := uistate.PersistPrefs(p); err != nil {
		t.Fatal(err)
	}
	TryActivationHandoff()
	page.fixture.Stabilize()
	if asked := page.dialog.Get(); asked != nil {
		t.Errorf("asked %q", asked.Message)
	}
	if got := page.sent(); len(got) != 0 || page.address != "/" {
		t.Errorf("sent %v, the address bar shows %q", got, page.address)
	}
}

// The page of a server shows its sign-in in place of the app, and the question has to appear there too.
func TestTheSignInOfAServerCanAsk(t *testing.T) {
	page := openLinkWith(t, "https://app.test/?activate=123456", func() uic.Node {
		return uic.CreateElement(hostedAuthGateActive, HostedAuthGateProps{Content: Div()})
	})
	TryActivationHandoff()
	asked := page.question(t)
	if !strings.Contains(page.fixture.Text(), asked.Message) {
		t.Errorf("the question is not on screen: %s", page.fixture.Text())
	}
}
