// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// notKept turns the message about a change into one for a window that cannot save, where "Changes saved"
// would be untrue. What else the message says stays, and so does its way back.
func notKept(ctx context.Context, toast widgets.Toast, notes string) widgets.Toast {
	text := i18n.T(ctx, "web.unsaved.here.text")
	if notes != "" {
		text += " " + notes
	}
	toast.Tone, toast.Title, toast.Text = widgets.ToneWarning, kit.Msg("web.unsaved.here"), kit.Lit(text)
	return toast
}

// showWhile shows the message that says returns for now. Reword asks again, for as long as this message is
// up and no other took its place. o is the Undo in it, or nil.
func (m *Toaster) showWhile(o *offer, says func() widgets.Toast) {
	id := m.Show(says())
	m.mu.Lock()
	defer m.mu.Unlock()
	m.says, m.saysID, m.offer = says, id, o
}

// reword shows the message of showWhile in the words for now.
func (m *Toaster) reword() {
	m.mu.Lock()
	says, o := m.says, m.offer
	m.mu.Unlock()
	if says != nil {
		m.showWhile(o, says)
	}
}

// followSaving rewords the message about the last change when this window finds out that it cannot save, or
// can again: it often finds out by trying to save that very change.
func (r *Runtime) followSaving(ctx context.Context) {
	if r.CannotSave == nil {
		return
	}
	was := r.CannotSave(rx.Untracked())
	rx.Effect(ctx, func(_ context.Context, t *rx.Track) {
		if now := r.CannotSave(t); now != was {
			was = now
			r.Toasts.reword()
		}
	})
}

// cannotSave reports that changes stay in this window for now.
func (r *Runtime) cannotSave() bool { return r.CannotSave != nil && r.CannotSave(rx.Untracked()) }
