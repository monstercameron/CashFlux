// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"context"
	"math/rand"
	"time"

	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

const (
	watchPause, watchLongestPause = 2 * time.Second, 2 * time.Minute
	// watchHealthyAfter is how long a stream has to stay open to count as working when nothing comes.
	watchHealthyAfter = 30 * time.Second
)

// The pace of the two streams of changes. Renewing the sign-in ends both and starts them anew, so
// their loops cannot keep it.
var v2WatchPace, backendWatchPace syncstate.WatchPace

// openWatchStream and renewSignIn are what the loops ask of the server, and tests put their own in.
var (
	openWatchStream = openWorkerRPCStream
	renewSignIn     func(context.Context, prefs.Prefs) bool
)

// Renewing starts the loops, which renew, so that the variable cannot have its value from the start.
func init() { renewSignIn = refreshAccessToken }

// waitForWatch waits until it is time to open the stream, and is false when ctx ended before. A value
// from wake, which may be nil, ends the wait at once.
func waitForWatch(ctx context.Context, pace *syncstate.WatchPace, wake <-chan struct{}) bool {
	for ctx.Err() == nil {
		pause := pace.Pause(watchPause, watchLongestPause, rand.Float64())
		if pause == 0 {
			return true
		}
		timer := time.NewTimer(pause)
		select {
		case <-ctx.Done():
		case <-wake:
			pace.Hurry()
		case <-timer.C:
			return true
		}
		timer.Stop()
	}
	return false
}

// watchEnded notes why a stream ended or did not open, and renews a sign-in that the server refused.
func watchEnded(ctx context.Context, pr prefs.Prefs, pace *syncstate.WatchPace, err error) {
	if !isAuthError(err) {
		pace.Failed()
		return
	}
	if pace.Refused() {
		setSyncStatus(syncStatus{
			State: string(syncstate.PhaseError), Pending: pendingSyncCount(), LastSyncedAt: loadSyncStatus().LastSyncedAt,
			Message: uistate.T("sync.signInRefused"), AuthFailed: true,
		})
	}
	if !renewSignIn(ctx, pr) {
		pace.NotRenewed()
	}
}

// watchWorks notes that a stream works, and takes back the request to sign in again.
func watchWorks(pace *syncstate.WatchPace) {
	if !pace.Works() {
		return
	}
	if st := loadSyncStatus(); st.AuthFailed {
		st.AuthFailed = false
		if st.State == string(syncstate.PhaseError) {
			st.State, st.Message = string(syncstate.PhaseOffline), ""
		}
		setSyncStatus(st)
		requestV2Sync()
	}
}
