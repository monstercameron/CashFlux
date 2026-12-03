// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"encoding/json"
	"time"

	"github.com/monstercameron/CashFlux/internal/reviewqueue"
	"github.com/monstercameron/GoWebComponents/v8/state"
)

var (
	capturedReviewResRev    state.Atom[int]
	reviewResRevCaptured    bool
	reviewResolutionsSeqNum int
)

// UseReviewResolutionsVersion subscribes a component to changes in persisted
// review snooze/dismiss resolutions so Review badge counts update immediately.
func UseReviewResolutionsVersion() state.Atom[int] {
	a := state.UseAtom("txn:reviewResolutionsRev", reviewResolutionsSeqNum)
	capturedReviewResRev = a
	reviewResRevCaptured = true
	return a
}

// reviewResolutionsKey stores the user's snooze/dismiss decisions for the review
// queue (C493). It lives in the PRESERVED settings KV alongside the correction
// tally: a decision about what needs your attention is learned behaviour, not
// transaction data, and must survive a dataset reset.
const reviewResolutionsKey = "cashflux:review-resolutions"

// LoadReviewResolutions reads the persisted decisions, pruning any snooze that
// has since expired so the map cannot grow without bound. Returns an empty
// (non-nil) map when the key is absent or unparseable.
func LoadReviewResolutions() reviewqueue.Resolutions {
	raw := SettingKVGet(reviewResolutionsKey)
	if raw == "" {
		return reviewqueue.Resolutions{}
	}
	var rs reviewqueue.Resolutions
	if err := json.Unmarshal([]byte(raw), &rs); err != nil || rs == nil {
		return reviewqueue.Resolutions{}
	}
	rs.Prune(time.Now())
	return rs
}

// SaveReviewResolutions persists the decisions. Silent on marshal error.
func SaveReviewResolutions(rs reviewqueue.Resolutions) {
	b, err := json.Marshal(rs)
	if err != nil {
		return
	}
	SettingKVSet(reviewResolutionsKey, string(b))
	reviewResolutionsSeqNum++
	if reviewResRevCaptured {
		capturedReviewResRev.Set(reviewResolutionsSeqNum)
	}
}

// SnoozeReviewItem hides a transaction from the queue until `until`, durably —
// the previous skip list was in-memory and lost on reload, so a skipped charge
// re-blocked the head of the queue on the next visit.
func SnoozeReviewItem(txnID string, until time.Time) {
	if txnID == "" {
		return
	}
	rs := LoadReviewResolutions()
	rs.Snooze(txnID, until)
	SaveReviewResolutions(rs)
}

// SnoozeReviewItems hides a batch of transactions from the queue until `until`.
func SnoozeReviewItems(txnIDs []string, until time.Time) {
	if len(txnIDs) == 0 {
		return
	}
	rs := LoadReviewResolutions()
	for _, id := range txnIDs {
		if id != "" {
			rs.Snooze(id, until)
		}
	}
	SaveReviewResolutions(rs)
}

// ReopenReviewItems restores snoozed or dismissed transactions to the review queue (#57).
func ReopenReviewItems(txnIDs []string) {
	if len(txnIDs) == 0 {
		return
	}
	rs := LoadReviewResolutions()
	for _, id := range txnIDs {
		if id != "" {
			rs.Reopen(id)
		}
	}
	SaveReviewResolutions(rs)
}

// DismissReviewItem hides a transaction from the queue permanently: the user has
// looked at it and judged it fine as it is.
func DismissReviewItem(txnID string) {
	if txnID == "" {
		return
	}
	rs := LoadReviewResolutions()
	rs.Dismiss(txnID)
	SaveReviewResolutions(rs)
}
