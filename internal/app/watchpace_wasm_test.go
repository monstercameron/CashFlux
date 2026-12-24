// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/rpcworker"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// A server that renews every sign-in and refuses each renewed one is not asked without a pause, though
// each renewal starts the stream anew. After a few times the person has to sign in again.
func TestAServerThatRefusesRenewedSignInsIsAskedWithPauses(t *testing.T) {
	fixpullFixture(t)
	fixpullImportApp(t) // the settings need an open household to be kept in
	pr := prefs.Default()
	pr.ServerURL, pr.ServerToken, pr.BackendDisabled = "https://fixpull.test", "fixpull-token", false
	uistate.PersistPrefs(pr)
	if !backendConnectionActive(uistate.LoadPrefs().Normalize()) {
		t.Fatal("the household has no server")
	}
	oldOpen, oldRenew := openWatchStream, renewSignIn
	v2WatchPace.Works()
	asked := make(chan struct{}, 1000)
	openWatchStream = func(context.Context, string, string, string, any) (*rpcworker.Stream, error) {
		asked <- struct{}{}
		return nil, &rpcprotocol.Error{Code: "Unauthenticated", Message: "no"}
	}
	wake := make(chan struct{})
	end := func() {}
	start := func() {
		end()
		ctx, cancel := context.WithCancel(context.Background())
		end = cancel
		go runV2WatchLoop(ctx, conflictcheckpoint.Scope{ServerID: "s", AccountID: "a", WorkspaceID: "w"}, wake)
	}
	renewSignIn = func(context.Context, prefs.Prefs) bool { start(); return true }
	t.Cleanup(func() {
		end()
		openWatchStream, renewSignIn = oldOpen, oldRenew
		v2WatchPace.Works()
	})

	start()
	fixpullWait(t, func() bool { return len(asked) >= 2 })
	time.Sleep(200 * time.Millisecond)
	if n := len(asked); n != 2 {
		t.Fatalf("asked %d times at once, want 2: the sign-in, and the renewed one", n)
	}
	if loadSyncStatus().AuthFailed {
		t.Error("the person has to sign in again after one renewal")
	}
	for range 2 { // somebody comes back to the page
		select {
		case wake <- struct{}{}:
		case <-time.After(time.Second):
			t.Fatal("nobody waits")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if n := len(asked); n != 4 {
		t.Fatalf("asked %d times, want 4", n)
	}
	refused := uistate.T("sync.signInRefused")
	if st := loadSyncStatus(); !st.AuthFailed || st.Message != refused {
		t.Fatalf("the person does not see why: %+v", st)
	}

	// A round of the sync that fails as well does not hide it, and a stream that works ends it.
	publishV2SyncStatus(syncengine.StatusSnapshot{Phase: syncstate.PhaseError, Message: "no", NextRetryAt: time.Now().Add(time.Hour)})
	cancelV2Retry()
	if st := loadSyncStatus(); !st.AuthFailed || st.Message != refused {
		t.Errorf("a failed round hides it: %+v", st)
	}
	end()
	watchWorks(&v2WatchPace)
	if st := loadSyncStatus(); st.AuthFailed || st.State == string(syncstate.PhaseError) {
		t.Errorf("the stream works, and the page says %+v", st)
	}
}
