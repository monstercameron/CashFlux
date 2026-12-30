// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	offerOpen int32 = iota
	offerElsewhere
	offerForbidden
)

// offer is the Undo in the message about a change. It goes as soon as it would be refused, because something else
// changed a record of it since or the person lost the right to change records.
type offer struct {
	receipt kernel.Receipt
	commits uint64 // how many there were when the message came up
	state   atomic.Int32
}

func (r *Runtime) newOffer(receipt kernel.Receipt) *offer {
	return &offer{receipt: receipt, commits: r.Commits.Peek()}
}

// followOffer asks after every commit that is not the change itself whether the Undo on offer still works.
func (r *Runtime) followOffer(ctx context.Context) {
	if r.Kernel == nil {
		return
	}
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		r.refresh.version.Get(t)
		o := r.Toasts.offered()
		if o == nil || o.state.Load() != offerOpen || r.Commits.Peek() == o.commits {
			return
		}
		app.Go(r.app, func(ctx context.Context) {
			err := r.Kernel.Undoable(ctx, o.receipt)
			next := offerOpen
			switch {
			case errors.Is(err, kernel.ErrForbidden):
				next = offerForbidden
			case refusedForGood(err):
				next = offerElsewhere
			default:
				return
			}
			if r.Toasts.offered() == o && o.state.CompareAndSwap(offerOpen, next) {
				if r.Toasts.isReplacing() {
					r.Toasts.Dismiss(outcome)
					return
				}
				r.Toasts.reword()
			}
		})
	})
}

// refusedForGood reports whether an Undo is refused because of what the household is like, so that pressing once more
// does not help.
func refusedForGood(err error) bool {
	return errors.Is(err, kernel.ErrConflict) || errors.As(err, new(*kernel.InvalidError))
}

// offered is the Undo of the message that is up, or nil.
func (m *Toaster) offered() *offer {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.offer
}

// beginOutcome marks that a newer change with its own outcome message is in flight. While it runs,
// an older Undo invalidated by that change simply disappears instead of warning that something else
// changed the record.
func (m *Toaster) beginOutcome() func() {
	m.mu.Lock()
	m.replacing++
	m.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			m.replacing--
			m.mu.Unlock()
		})
	}
}

func (m *Toaster) isReplacing() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.replacing > 0
}

// elsewhere is what stands in a message in place of Undo when the change cannot be taken back alone any more: the
// way to Activity, which shows what would go with it, or why it stays.
func (c *Command) elsewhere(receipt kernel.Receipt, notes string) (text string, label kit.Text, action func()) {
	if c.router == nil || receipt.EntryID == "" {
		return strings.TrimSpace(notes + " " + i18n.T(c.runtime.app, "web.undo.gone")), kit.Text{}, nil
	}
	return strings.TrimSpace(notes + " " + i18n.T(c.runtime.app, "web.undo.elsewhere")), kit.Msg("web.undo.look"),
		func() { goTo(c.router, "/activity?undo="+url.QueryEscape(receipt.EntryID)) }
}

// refused is the message for an Undo that was pressed too late.
func (c *Command) refused(o RunOpts, receipt kernel.Receipt) widgets.Toast {
	text, label, action := c.elsewhere(receipt, "")
	return widgets.Toast{ID: "failed", Tone: widgets.ToneWarning, Title: o.Done, Text: kit.Lit(text), Duration: -1, ActionLabel: label, OnAction: action}
}
