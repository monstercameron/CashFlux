// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestRetrySaveBannerLoadsLegacyProtectionAsyncWithoutBlockingRender(t *testing.T) {
	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	const endpoint1 = "https://legacy-banner-1.example.test"
	const endpoint2 = "https://legacy-banner-2.example.test"
	const accountID = "acct-legacy-banner"
	wsID := activeWorkspaceID()

	prevPrefsVal := uistate.LoadPrefs()
	prevPrefsRaw := browserstore.GetString("cashflux:prefs")
	prevUser := browserstore.GetString(syncUserIDKey)
	prevMeta := browserstore.GetString(syncMetaKey(wsID))
	prevPasscode := activePasscode
	t.Cleanup(func() {
		activePasscode = prevPasscode
		uistate.PersistPrefs(prevPrefsVal)
		browserstore.SetMemory("cashflux:prefs", prevPrefsRaw)
		browserstore.SetMemory(syncUserIDKey, prevUser)
		browserstore.SetMemory(syncMetaKey(wsID), prevMeta)
		datasetServerIDCache.Lock()
		delete(datasetServerIDCache.ids, endpoint1)
		delete(datasetServerIDCache.ids, endpoint2)
		datasetServerIDCache.Unlock()
	})

	activePasscode = ""
	datasetServerIDCache.Lock()
	delete(datasetServerIDCache.ids, endpoint1)
	delete(datasetServerIDCache.ids, endpoint2)
	datasetServerIDCache.Unlock()

	setEndpoint := func(ep string) {
		p := prefs.Default()
		p.ServerURL = ep
		p.ServerToken = "tok-legacy-banner"
		p.BackendDisabled = false
		p = p.Normalize()
		raw, _ := json.Marshal(p)
		browserstore.SetMemory("cashflux:prefs", string(raw))
		uistate.PersistPrefs(p)
	}
	setEndpoint(endpoint1)
	browserstore.SetMemory(syncUserIDKey, accountID)
	saveSyncMeta(wsID, syncMeta{Owner: accountID, Server: "srv-legacy-match", LegacyPlaintext: true})

	firstStarted := make(chan struct{}, 1)
	firstRelease := make(chan struct{})
	secondStarted := make(chan struct{}, 1)
	secondRelease := make(chan struct{})
	var callNum atomic.Int32
	var syncTimeout atomic.Bool
	var mu sync.Mutex

	http.DefaultTransport = &blockingVersionTransport{
		onReq: func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			n := callNum.Add(1)
			mu.Unlock()
			if n == 1 {
				select {
				case firstStarted <- struct{}{}:
				default:
				}
				select {
				case <-firstRelease:
				case <-time.After(1500 * time.Millisecond):
					syncTimeout.Store(true)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(bytes.NewBufferString(`{"serverId":"srv-legacy-match"}`)),
				}, nil
			}
			select {
			case secondStarted <- struct{}{}:
			default:
			}
			<-secondRelease
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewBufferString(`{"serverId":"srv-different"}`)),
			}, nil
		},
	}

	f := render.New(t)
	t.Cleanup(f.Cleanup)

	var revAtom state.Atom[int]
	host := func() uic.Node {
		revAtom = state.UseAtom(syncRevAtomID, 0)
		return Body(ID("retry-banner-body"), uic.CreateElement(retrySaveBanner))
	}

	// Render and stabilize MUST return immediately while /v1/version is blocked on firstRelease.
	f.Render(uic.CreateElement(host))
	f.Stabilize()
	if syncTimeout.Load() {
		t.Fatal("retrySaveBanner blocked render waiting on HTTP /v1/version")
	}

	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected async legacy-protection server lookup to start in a goroutine")
	}

	// Switch endpoint while request #1 (which would match srv-legacy-match) is still blocked.
	// Request #2 resolves to srv-different (does NOT match), and finishes FIRST.
	setEndpoint(endpoint2)
	revAtom.Set(revAtom.Get() + 1)
	f.Stabilize()

	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected newer legacy-protection lookup after endpoint change")
	}
	close(secondRelease)
	time.Sleep(50 * time.Millisecond)
	f.Stabilize()

	// Now release the STALE request #1 (srv-legacy-match). It MUST NOT flip the banner to protect-server-copy.
	close(firstRelease)
	time.Sleep(50 * time.Millisecond)
	f.Stabilize()
	if cloudTestID(f, "button", "protect-server-copy") != nil {
		t.Fatal("stale legacy-protection lookup overwrote newer banner state")
	}

	// Finally switch back to a fresh uncached endpoint that resolves to srv-legacy-match
	// and verify the banner upgrades asynchronously to protect-server-copy.
	const endpoint3 = "https://legacy-banner-3.example.test"
	t.Cleanup(func() {
		datasetServerIDCache.Lock()
		delete(datasetServerIDCache.ids, endpoint3)
		datasetServerIDCache.Unlock()
	})
	thirdRelease := make(chan struct{})
	http.DefaultTransport = &blockingVersionTransport{
		onReq: func(r *http.Request) (*http.Response, error) {
			<-thirdRelease
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewBufferString(`{"serverId":"srv-legacy-match"}`)),
			}, nil
		},
	}
	setEndpoint(endpoint3)
	revAtom.Set(revAtom.Get() + 1)
	f.Stabilize()
	close(thirdRelease)
	if !waitUntilWASM(t, f, 2*time.Second, func() bool {
		return cloudTestID(f, "button", "protect-server-copy") != nil
	}) {
		t.Fatal("expected retrySaveBanner to switch to protect-server-copy after async lookup matched")
	}
}
