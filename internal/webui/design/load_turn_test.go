// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// TestALongReadGivesTheBrowserATurn shows that only an answer that took long waits for the browser, and
// that an answer that got old during that turn is never shown.
func TestALongReadGivesTheBrowserATurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var turns atomic.Int32
		during := make(chan struct{})
		browser := giveTurn
		defer func() { giveTurn = browser }()
		giveTurn = func(ctx context.Context) error {
			turns.Add(1)
			select {
			case <-during:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}

		base, owner := rx.NewRootContext(context.Background())
		defer owner.Dispose()
		commits, takes := NewCommits(), time.Duration(0)
		stored := "first"
		ctx := Provide(base, &Runtime{Commits: commits.Version()})
		d := Read(ctx, func(context.Context) (string, error) {
			answer := stored
			time.Sleep(takes)
			return answer, nil
		})
		shows := func(want string, wantTurns int32) {
			t.Helper()
			synctest.Wait()
			if got := d.Peek(); got != want || turns.Load() != wantTurns {
				t.Fatalf("shows %q after %d turns, want %q after %d", got, turns.Load(), want, wantTurns)
			}
		}
		shows("first", 0)

		stored, takes = "second", longRead
		d.Reload()
		time.Sleep(longRead)
		shows("first", 1) // the browser has its turn

		stored, takes = "third", 0
		d.Reload()
		shows("third", 1)
		close(during)
		shows("third", 1) // and the second answer does not come back
	})
}
