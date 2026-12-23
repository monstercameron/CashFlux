// SPDX-License-Identifier: MIT

package routines

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// askAgain is how long the helpers of the assistant wait before they are looked at again. One that could
// not reach its service stays due.
const askAgain = time.Hour

// The names of what only one window does at a time.
const (
	aloneWork    = "cashflux:routines"
	aloneHelpers = "cashflux:helpers"
)

// errWaits means that this window may not go on by itself now.
var errWaits = errors.New("routines: this window may not work now")

// Keep returns when everything is on the device and this window may still work by itself. It is
// apphost.Options.Keep: the assistant asks nobody for a helper before that.
func (r *Routines) Keep(ctx context.Context) error {
	if err := r.o.Saving.Save(ctx); err != nil {
		return fmt.Errorf("%w: %w", errWaits, err)
	}
	if !r.free() {
		return errWaits
	}
	return nil
}

// lookAtHelpers plans the helpers when their hour has come. An answer can take minutes, so it holds up
// nothing else: neither the bills of this window nor those of another one.
func (r *Routines) lookAtHelpers() {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.host.Kernel.Now()
	if r.asking || !r.asked.IsZero() && now.Sub(r.asked) < askAgain && now.Format(time.DateOnly) == r.asked.Format(time.DateOnly) {
		return
	}
	r.asking = true
	r.o.After(settle, r.helpers)
}

// idle says that what is due today is done, so that an answer is not about the day before.
func (r *Routines) idle() bool {
	if !r.turn.TryLock() {
		return false
	}
	defer r.turn.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.wanted.all
}

// helpers lets the assistant do what is due. The assistant decides whom it asks, and asks nobody without the
// consent of a person. It notes that a helper has run and has that kept before it asks, so the next window
// finds it. The hour counts from when they could work: until then it is tried every minute.
func (r *Routines) helpers() {
	done := false
	defer func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.asking = false; done {
			r.asked = r.host.Kernel.Now()
		}
	}()
	if !r.free() || !r.idle() {
		return
	}
	ctx := context.Background()
	err := r.o.Alone(ctx, aloneHelpers, func() {
		if r.o.Saving.Elsewhere(ctx) != nil || r.o.Saving.Save(ctx) != nil || !r.free() {
			return
		}
		err := r.host.Assistant.RunDue(ctx)
		if done = !errors.Is(err, errWaits); err != nil && !errors.Is(err, kernel.ErrForbidden) {
			r.o.Log.WarnContext(ctx, "a helper of the assistant did not run", "err", err)
		}
	})
	if err != nil {
		r.o.Log.WarnContext(ctx, "the helpers of the assistant wait", "err", err)
	}
}
