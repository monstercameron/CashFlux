// SPDX-License-Identifier: MIT

package syncengine

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/store"
)

const (
	// historyRetentionMonths matches historyMonths in internal/kernel/history.go, where TrimHistory
	// deletes every audit entry older than twelve calendar months.
	historyRetentionMonths = 12
	// historyClockSkewDays tolerates up to one day of timezone or wall-clock drift between devices
	// so an entry deleted by TrimHistory on another device is never mistaken for a dropped change.
	historyClockSkewDays = 1
)

// ageFilter identifies audit entries missing from another dataset solely because Kernel.TrimHistory
// deleted entries older than twelve calendar months.
type ageFilter struct {
	oldestOther time.Time
	cutoff      time.Time
}

func newAgeFilter(allLocal, other []auditlog.Entry, refTime time.Time) ageFilter {
	newest := refTime
	var oldestOther time.Time
	for _, e := range other {
		if e.At.IsZero() {
			continue
		}
		if e.At.After(newest) {
			newest = e.At
		}
		if oldestOther.IsZero() || e.At.Before(oldestOther) {
			oldestOther = e.At
		}
	}
	for _, e := range allLocal {
		if !e.At.IsZero() && e.At.After(newest) {
			newest = e.At
		}
	}
	var cutoff time.Time
	if !newest.IsZero() {
		cutoff = newest.AddDate(0, -historyRetentionMonths, historyClockSkewDays)
	}
	return ageFilter{oldestOther: oldestOther, cutoff: cutoff}
}

// cleared reports whether e could have been removed from other by TrimHistory:
//  1. TrimHistory never deletes entries with a zero timestamp.
//  2. TrimHistory removes every entry older than its cutoff together, so if other still holds an
//     entry at or before e.At, e was not cleared by age.
//  3. e.At must lie before the 12-month retention cutoff (with 1-day clock-skew margin).
func (f ageFilter) cleared(e auditlog.Entry) bool {
	if e.At.IsZero() || f.cutoff.IsZero() {
		return false
	}
	if !f.oldestOther.IsZero() && !e.At.Before(f.oldestOther) {
		return false
	}
	return e.At.Before(f.cutoff)
}

// ClearedByAge reports whether an audit entry present on one device and absent from otherEntries
// was removed by Kernel.TrimHistory rather than dropped by a conflict choice.
func ClearedByAge(e auditlog.Entry, otherEntries []auditlog.Entry, refTime time.Time) bool {
	return newAgeFilter([]auditlog.Entry{e}, otherEntries, refTime).cleared(e)
}

// droppedElsewhere returns audit entries still present on local that are neither pending here nor
// present on the server (by ID or as an identical command) and were not cleared by age. Such
// entries belong to commands that another device's conflict choice dropped while this device was
// offline; coupling them keeps those commands whole (either brought back whole or dropped whole).
func droppedElsewhere(
	allLocal, localPendingEntries, serverAll []auditlog.Entry,
	hasPending bool,
	localDS, serverDS store.Dataset,
	refTime time.Time,
) []auditlog.Entry {
	if !hasPending {
		return nil
	}
	have := make(map[string]bool, len(localPendingEntries)+len(serverAll))
	for _, e := range localPendingEntries {
		have[e.ID] = true
	}
	for _, e := range serverAll {
		have[e.ID] = true
	}
	af := newAgeFilter(allLocal, serverAll, refTime)

	var candidates []auditlog.Entry
	wantCmds := map[string]bool{}
	needListTrans := false
	for _, e := range allLocal {
		if have[e.ID] || e.Whole || len(e.Changes) == 0 || nonCoupledCommand(e.Command) || af.cleared(e) {
			continue
		}
		candidates = append(candidates, e)
		wantCmds[e.Command] = true
		if !needListTrans && entryTouchesSavedList(e) {
			needListTrans = true
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	var serverCandidates []auditlog.Entry
	for _, s := range serverAll {
		if !s.Whole && len(s.Changes) > 0 && wantCmds[s.Command] {
			serverCandidates = append(serverCandidates, s)
		}
	}
	var localTrans, serverTrans map[string]map[RecordKey][2]string
	if needListTrans && len(serverCandidates) > 0 {
		localTrans = reconstructSideListTransitions(allLocal, localDS)
		serverTrans = reconstructSideListTransitions(serverAll, serverDS)
	}
	serverIdx := newCommandIndex(serverCandidates, serverTrans)

	out := make([]auditlog.Entry, 0, len(candidates))
	for _, e := range candidates {
		if serverIdx.hasMatch(e, localTrans[e.ID]) {
			continue
		}
		out = append(out, e)
	}
	slices.SortStableFunc(out, func(a, b auditlog.Entry) int {
		if a.Later(b) {
			return 1
		}
		if b.Later(a) {
			return -1
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out
}

// DroppedAuditEntries returns audit entries present in beforeDS that are missing from afterDS
// because another device's choice dropped them — excluding entries cleared by TrimHistory
// (ClearedByAge) and commands that still exist in afterDS under another device's entry ID.
// It also returns the set of afterDS entry IDs that matched an identical entry in beforeDS so
// callers do not treat an identical recorded entry as explaining away an overwritten view field.
func DroppedAuditEntries(beforeDS, afterDS store.Dataset, refTime time.Time) (dropped []auditlog.Entry, identicalAfterIDs map[string]bool) {
	afterIDs := make(map[string]bool, len(afterDS.AuditEntries))
	for _, e := range afterDS.AuditEntries {
		afterIDs[e.ID] = true
	}
	af := newAgeFilter(beforeDS.AuditEntries, afterDS.AuditEntries, refTime)

	var candidates []auditlog.Entry
	wantCmds := map[string]bool{}
	needListTrans := false
	for _, e := range beforeDS.AuditEntries {
		if afterIDs[e.ID] || e.Whole || len(e.Changes) == 0 || e.Command == "history.trim" || e.Command == "sync.join" || af.cleared(e) {
			continue
		}
		candidates = append(candidates, e)
		wantCmds[e.Command] = true
		if !needListTrans && entryTouchesSavedList(e) {
			needListTrans = true
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	var afterCandidates []auditlog.Entry
	for _, a := range afterDS.AuditEntries {
		if !a.Whole && len(a.Changes) > 0 && wantCmds[a.Command] {
			afterCandidates = append(afterCandidates, a)
		}
	}
	var beforeTrans, afterTrans map[string]map[RecordKey][2]string
	if needListTrans && len(afterCandidates) > 0 {
		beforeTrans = reconstructSideListTransitions(beforeDS.AuditEntries, beforeDS)
		afterTrans = reconstructSideListTransitions(afterDS.AuditEntries, afterDS)
	}
	afterIdx := newCommandIndex(afterCandidates, afterTrans)

	dropped = make([]auditlog.Entry, 0, len(candidates))
	for _, e := range candidates {
		if matchedID, ok := afterIdx.findMatchID(e, beforeTrans[e.ID]); ok {
			if identicalAfterIDs == nil {
				identicalAfterIDs = map[string]bool{}
			}
			identicalAfterIDs[matchedID] = true
			continue
		}
		dropped = append(dropped, e)
	}
	return dropped, identicalAfterIDs
}
