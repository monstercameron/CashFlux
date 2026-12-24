// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/history"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

func TestScheduleCommittedDatasetPushResolvesServerIDOffCallback(t *testing.T) {
	prevTransport := http.DefaultTransport
	prevPrefsVal := uistate.LoadPrefs()
	prevPrefsRaw := browserstore.GetString("cashflux:prefs")
	prevUser := browserstore.GetString(syncUserIDKey)
	prevGen := datasetMyGen
	prevSuspend, prevPaused := suspendAutosave, syncApplyPaused

	const endpoint = "https://push-async.example.test"
	const otherEndpoint = "https://push-async-other.example.test"
	t.Cleanup(func() {
		http.DefaultTransport = prevTransport
		uistate.PersistPrefs(prevPrefsVal)
		browserstore.SetMemory("cashflux:prefs", prevPrefsRaw)
		browserstore.SetMemory(syncUserIDKey, prevUser)
		datasetMyGen = prevGen
		suspendAutosave, syncApplyPaused = prevSuspend, prevPaused
		datasetServerIDCache.Lock()
		delete(datasetServerIDCache.ids, endpoint)
		delete(datasetServerIDCache.ids, otherEndpoint)
		datasetServerIDCache.Unlock()
	})

	setEndpoint := func(ep string) {
		p := prefs.Default()
		p.ServerURL = ep
		p.ServerToken = "tok-push-async"
		p.BackendDisabled = false
		p = p.Normalize()
		raw, _ := json.Marshal(p)
		browserstore.SetMemory("cashflux:prefs", string(raw))
		uistate.PersistPrefs(p)
	}

	datasetServerIDCache.Lock()
	delete(datasetServerIDCache.ids, endpoint)
	delete(datasetServerIDCache.ids, otherEndpoint)
	datasetServerIDCache.Unlock()

	setEndpoint(endpoint)
	browserstore.SetMemory(syncUserIDKey, "acct-push-async")
	datasetMyGen = "gen-push-async"
	suspendAutosave, syncApplyPaused = false, false

	reqStarted := make(chan struct{}, 1)
	reqRelease := make(chan struct{})
	var blockedSync atomic.Bool
	http.DefaultTransport = &blockingVersionTransport{
		onReq: func(r *http.Request) (*http.Response, error) {
			select {
			case reqStarted <- struct{}{}:
			default:
			}
			select {
			case <-reqRelease:
			case <-time.After(1500 * time.Millisecond):
				blockedSync.Store(true)
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewBufferString(`{"serverId":"srv-push-1"}`)),
			}, nil
		},
	}

	pushed := make(chan []byte, 1)
	scheduleCommittedDatasetPush(history.Snapshot{}, "gen-push-async", func(data []byte, _ time.Time) {
		pushed <- data
	})

	if blockedSync.Load() {
		t.Fatal("scheduleCommittedDatasetPush called HTTP /v1/version synchronously inside commit callback")
	}

	select {
	case <-reqStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected scheduleCommittedDatasetPush timer goroutine to resolve server ID")
	}
	close(reqRelease)

	select {
	case data := <-pushed:
		if len(data) == 0 {
			t.Fatal("expected non-empty pushed snapshot")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected push callback after async server ID resolution")
	}

	// Changing ServerURL before the scheduled timer fires must cancel the stale push.
	datasetServerIDCache.Lock()
	delete(datasetServerIDCache.ids, endpoint)
	datasetServerIDCache.Unlock()
	setEndpoint(endpoint)
	stalePushed := make(chan []byte, 1)
	scheduleCommittedDatasetPush(history.Snapshot{}, "gen-push-async", func(data []byte, _ time.Time) {
		stalePushed <- data
	})
	setEndpoint(otherEndpoint)
	select {
	case <-stalePushed:
		t.Fatal("stale push fired after ServerURL changed before timer elapsed")
	case <-time.After(100 * time.Millisecond):
	}
}
