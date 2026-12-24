// SPDX-License-Identifier: MIT

package ai

import (
	"testing"
	"testing/synctest"
	"time"
)

// An answer may take as long as it likes while pieces of it arrive, and ends after a silence.
func TestAnAnswerGoesOnWhileItIsHeard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, heard, end := whileHeard(t.Context(), serverSilence)
		defer end()
		for range 10 {
			time.Sleep(serverSilence - time.Second)
			if ctx.Err() != nil {
				t.Fatal("it ended although something was heard")
			}
			heard()
		}
		time.Sleep(serverSilence + time.Second)
		if ctx.Err() == nil || !tookTooLong(ctx) {
			t.Error("a silence did not end it")
		}
	})
}

// A person who stops an answer does not read that it took too long.
func TestAStoppedAnswerIsNotLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, _, end := whileHeard(t.Context(), serverSilence)
		end()
		time.Sleep(2 * serverSilence)
		if ctx.Err() == nil || tookTooLong(ctx) {
			t.Errorf("%v, late %v", ctx.Err(), tookTooLong(ctx))
		}
	})
}
