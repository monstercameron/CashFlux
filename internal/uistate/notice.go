// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import "github.com/monstercameron/GoWebComponents/v8/state"

// Notice is a transient, app-wide message rendered by the toast surface. Seq is
// bumped on every post so that re-posting the same Text still re-triggers the
// toast (and its auto-dismiss timer). An empty Text means "nothing showing".
type Notice struct {
	Seq  int
	Text string
	Err  bool
	// Leaving marks the notice as animating out: the toast keeps its text/styling
	// so the exit transition (.toast.hide) can play, then a short timer clears it.
	Leaving bool
	// Undoable marks a notice whose action can be reversed (a delete or change), so
	// the toast shows an explicit "Undo" button instead of relying on a text-pattern
	// heuristic. Set it via WithUndoable / PostUndoable from delete/change handlers.
	Undoable bool
	// Durable means the caller has already awaited this dataset write's commit.
	Durable bool
	// NonDataset explicitly opts informational feedback out of dataset persistence.
	NonDataset bool
}

const noticeAtomID = "app:notice"

// UseNotice returns the shared toast-notice atom. The toast component subscribes
// to it; any component can post to it via the Notice returned by With.
//
// Reading it also captures the atom into a package var so PostNotice can post a
// toast from outside a component render (e.g. a global keyboard-shortcut handler).
func UseNotice() state.Atom[Notice] {
	a := state.UseAtom(noticeAtomID, Notice{})
	capturedNotice = a
	noticeCaptured = true
	return a
}

var (
	capturedNotice state.Atom[Notice]
	noticeCaptured bool
	boundUndoSeq   int
	boundUndoFn    func()
)

// PostNotice shows a toast from outside a component render — for global callbacks
// (keyboard shortcuts, command-palette actions, undo/redo) that aren't running
// inside a component and so can't call the UseNotice hook. It is a no-op until the
// toast surface has rendered once (always true after first paint).
func PostNotice(text string, isErr bool) {
	if noticeCaptured {
		capturedNotice.Set(capturedNotice.Get().With(text, isErr))
	}
}

// With returns n advanced to show text (Seq bumped so the toast re-fires even
// for identical text). isErr styles it as an error rather than an info notice.
func (n Notice) With(text string, isErr bool) Notice {
	return Notice{Seq: n.Seq + 1, Text: text, Err: isErr}
}

// WithUndoable returns n advanced to show an undoable info notice — the toast
// renders an explicit "Undo" button (when the undo stack is non-empty). Use it
// from delete/change handlers so the action can be reversed in one click (§6.8).
func (n Notice) WithUndoable(text string) Notice {
	return Notice{Seq: n.Seq + 1, Text: text, Undoable: true}
}

// UndoOffered reports whether the toast on screen offers to undo something. News that can wait
// must not take its place.
func UndoOffered() bool {
	if !noticeCaptured {
		return false
	}
	n := capturedNotice.Get()
	return n.Undoable && !n.Leaving && n.Text != ""
}

// PostUndoable shows an undoable toast from outside a component render (delete
// handlers run inside one, but this keeps parity with PostNotice). No-op until the
// toast surface has rendered once.
func PostUndoable(text string) {
	if noticeCaptured {
		boundUndoSeq = 0
		boundUndoFn = nil
		capturedNotice.Set(capturedNotice.Get().WithUndoable(text))
	}
}

// PostUndoableAction shows an undoable toast whose Undo button is bound
// directly to onUndo for this notice's Seq, so intervening navigation or
// unrelated state transitions cannot hijack the toast's Undo button.
func PostUndoableAction(text string, onUndo func()) {
	if noticeCaptured {
		next := capturedNotice.Get().WithUndoable(text)
		boundUndoSeq = next.Seq
		boundUndoFn = onUndo
		capturedNotice.Set(next)
	}
}

// HasBoundUndo reports whether seq has a notice-specific undo action bound.
func HasBoundUndo(seq int) bool {
	return seq != 0 && boundUndoSeq == seq && boundUndoFn != nil
}

// RunBoundUndo invokes and clears the notice-specific undo action for seq.
// Returns true if a bound action was executed.
func RunBoundUndo(seq int) bool {
	if !HasBoundUndo(seq) {
		return false
	}
	fn := boundUndoFn
	boundUndoSeq = 0
	boundUndoFn = nil
	fn()
	return true
}

// WithDurable returns feedback for a write whose strict commit already succeeded.
// undoable is true only when the committed action has a supported inverse.
func (n Notice) WithDurable(text string, undoable bool) Notice {
	return Notice{Seq: n.Seq + 1, Text: text, Undoable: undoable, Durable: true}
}

// PostDurable posts feedback only after the caller has awaited strict durability.
func PostDurable(text string, undoable bool) {
	if noticeCaptured {
		capturedNotice.Set(capturedNotice.Get().WithDurable(text, undoable))
	}
}

// WithTransient returns informational feedback unrelated to a dataset write.
// Write acknowledgements must use With or WithDurable instead.
func (n Notice) WithTransient(text string) Notice {
	return Notice{Seq: n.Seq + 1, Text: text, NonDataset: true}
}

// PostTransient posts informational feedback unrelated to a dataset write.
func PostTransient(text string) {
	if noticeCaptured {
		capturedNotice.Set(capturedNotice.Get().WithTransient(text))
	}
}

// Cleared returns n with its message removed but Seq preserved, so dismissing
// or auto-expiring a toast doesn't look like a fresh post to the effect.
func (n Notice) Cleared() Notice {
	return Notice{Seq: n.Seq}
}

// MarkLeaving returns n marked as animating out: Text/Err/Seq are preserved so
// the exit transition plays and the dismiss effect isn't treated as a fresh post.
func (n Notice) MarkLeaving() Notice {
	n.Leaving = true
	return n
}
