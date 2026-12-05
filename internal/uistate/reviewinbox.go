// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"github.com/monstercameron/CashFlux/internal/reviewscope"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

// capturedReviewInbox lets the transactions toolbar's "Review" button open the
// review-inbox flip modal from a click handler without calling UseAtom outside a
// render. Mirrors the payee-clean / task-edit shell-root modal seams.
var (
	capturedReviewInbox       state.Atom[bool]
	capturedReviewOpenSession state.Atom[ReviewSession]
	reviewInboxCaptured       bool
)

// UseReviewInbox returns the atom holding whether the transaction Review inbox
// (CG-S2) is open. ReviewInboxHost (shell root) reads it and renders the flip
// modal; the toolbar button sets it. Calling it in a render also captures the
// atom for OpenReviewInbox / CloseReviewInbox.
func UseReviewInbox() state.Atom[bool] {
	a := state.UseAtom("txn:reviewInbox", false)
	capturedReviewOpenSession = state.UseAtom(reviewSessionAtomID, ReviewSession{})
	capturedReviewInbox = a
	reviewInboxCaptured = true
	return a
}

// OpenReviewInbox opens the review inbox on the whole queue.
func OpenReviewInbox() {
	if reviewInboxCaptured {
		session := capturedReviewOpenSession.Get().Normalized()
		session.ScopeChosen = true
		session.Scope = reviewscope.ScopeEntireQueue
		session.Cursor, session.CursorKey, session.FocusTxnID = 0, "", ""
		capturedReviewOpenSession.Set(session)
		capturedReviewInbox.Set(true)
	}
}

// OpenReviewInboxForTransaction opens single-charge review directly on txID (#242)
// so clicking a ledger row's Review badge lands on that exact transaction instead
// of a 249-charge household queue.
func OpenReviewInboxForTransaction(txID string) {
	if reviewInboxCaptured {
		session := capturedReviewOpenSession.Get().Normalized()
		session.ScopeChosen = true
		session.Scope = reviewscope.ScopeEntireQueue
		session.Mode = ReviewModeSingle
		session.Commit = reviewscope.CommitCharge
		session.CommitKey = ""
		session.Cursor, session.CursorKey = 0, ""
		session.FocusTxnID = txID
		capturedReviewOpenSession.Set(session)
		capturedReviewInbox.Set(true)
	}
}

// ResumeReviewInbox reopens the review inbox while preserving the active
// ReviewSession's scope, individual/bulk mode, and cursor position (#164).
func ResumeReviewInbox() {
	if reviewInboxCaptured {
		capturedReviewInbox.Set(true)
	}
}

// CloseReviewInbox closes the review inbox.
func CloseReviewInbox() {
	if reviewInboxCaptured {
		capturedReviewInbox.Set(false)
	}
}
