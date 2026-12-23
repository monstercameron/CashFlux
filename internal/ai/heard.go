// SPDX-License-Identifier: MIT

package ai

import (
	"context"
	"errors"
	"time"
)

// serverSilence is how long the app waits for the next piece of an answer from the household's server.
// The server waits three minutes for the service, and says so itself when that was not enough.
const serverSilence = 4 * time.Minute

// whileHeard returns a context that ends when nothing was heard for the time of silence. heard starts
// that time again, and end frees it.
func whileHeard(ctx context.Context, silence time.Duration) (heardCtx context.Context, heard, end func()) {
	heardCtx, cancel := context.WithCancelCause(ctx)
	quiet := time.AfterFunc(silence, func() { cancel(context.DeadlineExceeded) })
	return heardCtx, func() { quiet.Reset(silence) }, func() { quiet.Stop(); cancel(nil) }
}

// tookTooLong reports whether the silence ended the context.
func tookTooLong(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), context.DeadlineExceeded)
}
